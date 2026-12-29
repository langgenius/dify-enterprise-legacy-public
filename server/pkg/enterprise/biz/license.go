package biz

import (
	"context"
	b64 "encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/apis/license"
	"github.com/langgenius/dify-enterprise/pkg/clusterid"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/util"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
)

const (
	EnterpriseOnlineMode  = "online"
	EnterpriseOfflineMode = "offline"
)

const (
	LimitWorkspaces       = "workspaces"
	LimitWorkspaceMembers = "workspaceMembers"
	LimitLicensedSeats    = "licensedSeats"
)

var productLimitFeatures = map[string]map[string]bool{
	license.LICENSE_PRODUCT_UNLIMITED: {
		LimitWorkspaces:       false,
		LimitWorkspaceMembers: false,
		LimitLicensedSeats:    false,
	},
	license.LICENSE_PRODUCT_STANDARD: {
		LimitWorkspaces:       true,
		LimitWorkspaceMembers: true,
		LimitLicensedSeats:    false,
	},
	license.LICENSE_PRODUCT_SEAT: {
		LimitWorkspaces:       true,
		LimitWorkspaceMembers: false,
		LimitLicensedSeats:    true,
	},
}

// ResourceQuota represents a usage quota with limit controls
type ResourceQuota struct {
	Used      int
	Limit     int
	Unlimited bool // explicit flag for unlimited resources
	Enabled   bool
}

// Available returns the number of available resources
// Returns -1 when resources are unlimited
func (rq ResourceQuota) Available() int {
	if rq.Unlimited || rq.Limit == 0 {
		return -1 // convention: -1 indicates unlimited
	}
	return rq.Limit - rq.Used
}

// IsAllowed checks if the current usage is within limits
func (rq ResourceQuota) IsAllowed() bool {
	if rq.Unlimited || rq.Limit == 0 {
		return true
	}
	return rq.Used < rq.Limit
}

type licenseTicketOption struct {
	maxAttempts           int
	localDuration         time.Duration
	connectServerDuration time.Duration
	attentionDuration     time.Duration
}

type LicenseTicket struct {
	mu           sync.RWMutex
	alive        bool
	tick         *time.Ticker
	expireAt     time.Time
	attempts     int
	licenseExist bool

	// overLimit is a derived flag: the license is alive but a global quota
	// (seats or workspaces) is exceeded. Cached with a short TTL because it is
	// read on every dashboard request but needs two COUNT queries to compute.
	overLimit         bool
	overLimitCachedAt time.Time
}

type PermissionStatus struct {
	Valid    bool
	ExpireAt time.Time
	Inactive bool
}

type ClusterInfo struct {
	ClusterID   string
	VerifyMode  string
	ClusterMode string
}

type LicenseRepo interface {
	FindRaw(ctx context.Context, clusterID string) ([]byte, error)
	Update(ctx context.Context, clusterID string, data []byte) error
}

type LicenseUsecase struct {
	repo                LicenseRepo
	workspaceRepo       AdminWorkspaceRepo
	workspaceMemberRepo AdminWorkspaceMemberRepo
	memberRepo          AdminMemberRepo
	logger              *slog.Logger
	clusterMode         string
	clusterID           string
	checkMode           string
	licenseServer       string
	libPath             string

	lt                  *LicenseTicket
	op                  licenseTicketOption
	licenseCheckChannel chan struct{}
}

func NewLicenseUsecase(repo LicenseRepo, wRepo AdminWorkspaceRepo, wmRepo AdminWorkspaceMemberRepo, mRepo AdminMemberRepo, logger *slog.Logger, c *conf.Server) *LicenseUsecase {
	mode, id, err := clusterid.ClusterID()
	if err != nil {
		panic(err)
	}
	tickOpt := licenseTicketOption{
		maxAttempts:           3,
		localDuration:         time.Hour * 1,
		connectServerDuration: time.Hour * 14,
		attentionDuration:     time.Hour * 24 * 30,
	}

	licenseTicket := &LicenseTicket{
		tick:         time.NewTicker(tickOpt.localDuration),
		attempts:     0,
		licenseExist: false,
	}

	return &LicenseUsecase{
		repo:                repo,
		workspaceRepo:       wRepo,
		workspaceMemberRepo: wmRepo,
		memberRepo:          mRepo,
		logger:              logger,
		clusterMode:         mode,
		clusterID:           id,
		checkMode:           c.Enterprise.EnterpriseLicenseMode,
		licenseServer:       c.Enterprise.EnterpriseLicenseServer,
		libPath:             c.Enterprise.EnterpriseVerifyLib,
		lt:                  licenseTicket,
		op:                  tickOpt,
		licenseCheckChannel: make(chan struct{}, 1),
	}
}

func (l *LicenseUsecase) GetLicense(ctx context.Context) (license.License, error) {
	lic, _, _, err := l.GetLicenseAndSign(ctx)
	if err != nil {
		return license.License{Limits: &license.LimitFields{}}, err
	}
	return lic, nil
}

// GetAppRunnerEnvCPULimit returns the whole-core app-runner environment CPU
// quota carried by the active license.
func (l *LicenseUsecase) GetAppRunnerEnvCPULimit(ctx context.Context) (int, error) {
	lic, err := l.GetLicense(ctx)
	if err != nil {
		return 0, err
	}
	return license.AppRunnerEnvCPULimit(lic)
}

// GetLicenseAndSign returns the license object, license bytes, sign bytes, error
func (l *LicenseUsecase) GetLicenseAndSign(ctx context.Context) (license.License, []byte, []byte, error) {
	data, err := l.repo.FindRaw(ctx, l.clusterID)
	if err != nil {
		return license.License{}, nil, nil, err
	}
	if len(data) == 0 {
		return license.License{Limits: &license.LimitFields{}}, nil, nil, nil
	}
	lic, licStr, sign, err := ParseSignedLicense(string(data))
	if err != nil {
		return license.License{}, nil, nil, err
	}
	return lic, licStr, sign, nil
}

// OriginalStrToOfflineCode extracts the "license" object and "sign" field from a JSON string,
// and concatenates the license object string and the sign string using the separator ":::".
// This implementation does not use JSON deserialization.
func OriginalStrToOfflineCode(jsonStr string) ([]byte, error) {
	type Raw struct {
		License json.RawMessage `json:"license"`
		Sign    string          `json:"sign"`
	}
	var r Raw
	if err := json.Unmarshal([]byte(jsonStr), &r); err != nil {
		return nil, err
	}
	type LegacyLimitFields struct {
		TeamMembers     int `json:"teamMembers"`
		Apps            int `json:"apps"`
		WorkflowNodes   int `json:"workflowNodes"`
		VectorStorage   int `json:"vectorStorage"`
		AnnotationLimit int `json:"annotationLimit"`
		AppRunCount     int `json:"appRunCount"`
	}

	type LegacyLicense struct {
		UUID      uuid.UUID          `json:"uuid"`
		ExpireAt  time.Time          `json:"expireAt"`
		ClusterID string             `json:"clusterID"`
		Product   string             `json:"product"`
		Limits    *LegacyLimitFields `json:"limits,omitempty"`
	}
	var l LegacyLicense
	if err := json.Unmarshal(r.License, &l); err != nil {
		return nil, err
	}
	var licenseStr string
	if l.Product == "DIFY_ENTERPRISE" {
		ls, err := json.Marshal(l)
		if err != nil {
			return nil, err
		}
		licenseStr = string(ls)
	} else {
		licenseStr = string(r.License)
	}

	sign, err := b64.StdEncoding.DecodeString(string(r.Sign))
	if err != nil {
		// todo
		panic(err)
	}
	offlineCodeBytes := append(append([]byte(licenseStr), []byte(":::")...), sign...)
	offlineCode := b64.StdEncoding.EncodeToString(offlineCodeBytes)

	return []byte(offlineCode), err
}

func (l *LicenseUsecase) UpdateLicense(ctx context.Context, licenseID string) error {
	if l.checkMode != EnterpriseOnlineMode {
		return errors2.ErrorLicenseModeNotOnline
	}
	originalStr, err := util.GetSignedLicenseFromServer(l.licenseServer, licenseID, l.clusterID)
	if err != nil {
		l.logger.Error("online license update: failed to get license from server", "license_id", licenseID, "error", err)
		return errors2.ErrorLicenseServerLost.WithCause(err).WithMetadata(map[string]string{"reason": err.Error()})
	}
	offlinecode, err := OriginalStrToOfflineCode(string(originalStr))
	if err != nil {
		l.logger.Error("online license update: invalid license from server", "license_id", licenseID, "error", err)
		return errors2.ErrorLicenseServerLost.WithCause(err)
	}
	lic, _, _, err := ParseSignedLicense(string(offlinecode))
	if err != nil {
		l.logger.Error("online license update: failed to parse offline code", "license_id", licenseID, "error", err)
		return errors2.ErrorLicenseServerLost.WithCause(err)
	}
	if lic.ClusterID != l.clusterID {
		l.logger.Warn(
			"online license update: cluster mismatch",
			"license_id", licenseID,
			"license_cluster_id", lic.ClusterID,
			"cluster_id", l.clusterID,
		)
		return errors2.ErrorLicenseClusterIdChanged
	}
	err = l.repo.Update(ctx, l.clusterID, offlinecode)
	if err != nil {
		l.logger.Error("online license update: failed to update license", "license_id", licenseID, "error", err)
		return err
	}

	l.lt.mu.Lock()
	l.lt.licenseExist = true
	l.lt.mu.Unlock()
	l.invalidateOverLimit()

	select {
	case l.licenseCheckChannel <- struct{}{}:
	default:
	}
	return nil
}

func (l *LicenseUsecase) UpdateOfflineLicense(ctx context.Context, offlineCode string) (*license.License, error) {
	if l.checkMode != EnterpriseOfflineMode {
		return nil, errors2.ErrorLicenseModeNotOffline
	}

	lic, _, _, err := ParseSignedLicense(offlineCode)
	if err != nil {
		l.logger.Error("offline license update: invalid offline code", "error", err)
		return nil, err
	}
	if lic.ClusterID != l.clusterID {
		l.logger.Error("offline license update: cluster mismatch", "license_cluster_id", lic.ClusterID, "cluster_id", l.clusterID)
		return nil, errors2.ErrorLicenseClusterIdChanged
	}
	err = l.repo.Update(ctx, l.clusterID, []byte(offlineCode))
	if err != nil {
		l.logger.Error("offline license update: failed to update offline license", "license_uuid", lic.UUID, "error", err)
		return nil, err
	}

	l.lt.mu.Lock()
	l.lt.licenseExist = true
	l.lt.mu.Unlock()
	l.invalidateOverLimit()

	select {
	case l.licenseCheckChannel <- struct{}{}:
	default:
	}
	return &lic, nil
}

func (l *LicenseUsecase) LicenseStatus(ctx context.Context) (*sysconf.LicenseInfo, error) {
	st, err := l.LicenseCurrentStatus()
	if err != nil {
		return nil, err
	}
	return &sysconf.LicenseInfo{
		Status: st,
	}, nil
}

func (l *LicenseUsecase) ClusterInfo(ctx context.Context) (*ClusterInfo, error) {
	return &ClusterInfo{
		ClusterID:   l.clusterID,
		VerifyMode:  l.checkMode,
		ClusterMode: l.clusterMode,
	}, nil
}

func (l *LicenseUsecase) CheckLicense() (PermissionStatus, error) {
	lic, licStr, sign, err := l.GetLicenseAndSign(context.Background())
	if err != nil {
		l.logger.Error("license check: unable to load license", "error", err)
		return PermissionStatus{}, err
	}
	if lic.UUID == uuid.Nil {
		l.logger.Error("license check: license record missing or uuid is nil")
		return PermissionStatus{
			Inactive: true,
		}, errors.New("license not found")
	}
	err = util.Verify(l.libPath, string(licStr), sign)
	if err != nil {
		l.logger.Error("license check: verification failed", "error", err)
		return PermissionStatus{
			Valid:    false,
			ExpireAt: lic.ExpireAt,
		}, err
	}
	if lic.ClusterID != l.clusterID {
		l.logger.Error("license check: cluster ID mismatch", "license_cluster_id", lic.ClusterID, "cluster_id", l.clusterID)
		return PermissionStatus{
			Inactive: true,
			ExpireAt: lic.ExpireAt,
		}, errors2.ErrorLicenseClusterIdChanged
	}

	return PermissionStatus{
		Valid:    true,
		ExpireAt: lic.ExpireAt,
	}, nil
}

// ParseSignedLicense return License, license_str, sign, err
func ParseSignedLicense(data string) (license.License, []byte, []byte, error) {
	if data == "" {
		return license.License{}, nil, nil, nil
	}
	oc, licStr, err := license.StringToOfflineCode(data)
	if err != nil {
		return license.License{}, nil, nil, err
	}
	return oc.License, licStr, oc.Sign, nil
}

func (l *LicenseUsecase) IsLicenseAvailable() bool {
	l.lt.mu.RLock()
	defer l.lt.mu.RUnlock()
	return l.lt.alive
}

func (l *LicenseUsecase) LicenseCurrentStatus() (sysconf.LicenseStatus, error) {
	l.lt.mu.RLock()
	alive := l.lt.alive
	expireAt := l.lt.expireAt
	attempts := l.lt.attempts
	licenseExist := l.lt.licenseExist
	l.lt.mu.RUnlock()

	if alive {
		if l.isOverLimit(context.Background()) {
			return sysconf.LicenseStatusOverLimit, nil
		}
		if time.Now().Add(l.op.attentionDuration).After(expireAt) {
			return sysconf.LicenseStatusExpiring, nil
		}
		return sysconf.LicenseStatusActive, nil
	}
	if attempts > l.op.maxAttempts {
		return sysconf.LicenseStatusLost, nil
	}
	if !licenseExist {
		return sysconf.LicenseStatusInactive, nil
	}
	return sysconf.LicenseStatusExpired, nil
}

const overLimitCacheTTL = 30 * time.Second

// isOverLimit reports whether any enforced global quota (seats or workspaces)
// is currently exceeded. Result is cached for overLimitCacheTTL so the status,
// read on every dashboard request, does not issue two COUNTs each time.
func (l *LicenseUsecase) isOverLimit(ctx context.Context) bool {
	l.lt.mu.RLock()
	fresh := time.Since(l.lt.overLimitCachedAt) < overLimitCacheTTL
	cached := l.lt.overLimit
	l.lt.mu.RUnlock()
	if fresh {
		return cached
	}
	over := l.computeOverLimit(ctx)
	l.lt.mu.Lock()
	l.lt.overLimit = over
	l.lt.overLimitCachedAt = time.Now()
	l.lt.mu.Unlock()
	return over
}

// computeOverLimit compares live usage against the license quotas. On any query
// error it returns false (fail-open): an unreadable count must not lock admins
// out of the console over a transient DB hiccup.
func (l *LicenseUsecase) computeOverLimit(ctx context.Context) bool {
	seatQuota, err := l.GetLicensedSeatQuota(ctx)
	if err != nil {
		l.logger.Warn("over-limit check: seat quota unavailable", "error", err)
		return false
	}
	if quotaExceeded(seatQuota) {
		return true
	}
	workspaceQuota, err := l.GetWorkspaceQuota(ctx)
	if err != nil {
		l.logger.Warn("over-limit check: workspace quota unavailable", "error", err)
		return false
	}
	return quotaExceeded(workspaceQuota)
}

// quotaExceeded is true when usage has passed an enforced, finite quota
// (Used > Limit). Being exactly at the limit is "full", not over.
// Unlimited/disabled/zero-limit quotas never exceed.
func quotaExceeded(rq *ResourceQuota) bool {
	if rq == nil || !rq.Enabled || rq.Unlimited || rq.Limit == 0 {
		return false
	}
	return rq.Used > rq.Limit
}

// invalidateOverLimit forces the next status read to recompute, used right
// after a license activation so the new quotas take effect immediately.
func (l *LicenseUsecase) invalidateOverLimit() {
	l.lt.mu.Lock()
	l.lt.overLimitCachedAt = time.Time{}
	l.lt.mu.Unlock()
}

// IsOverLimit reports whether the console must run in restricted (over-limit)
// mode: a valid, alive license whose live usage exceeds a global quota. A dead
// license is not over-limit — LicenseAuth handles that case.
func (l *LicenseUsecase) IsOverLimit(ctx context.Context) bool {
	if !l.IsLicenseAvailable() {
		return false
	}
	return l.isOverLimit(ctx)
}

func (l *LicenseUsecase) doCheck() {
	l.lt.mu.RLock()
	attempts := l.lt.attempts
	l.lt.mu.RUnlock()

	if attempts > l.op.maxAttempts {
		l.logger.Warn("license check: attempts exceed max", "attempts", attempts, "max_attempts", l.op.maxAttempts)
		l.lt.mu.Lock()
		l.lt.alive = false
		l.lt.mu.Unlock()
		return
	}

	licStatus, err := l.CheckLicense()

	l.lt.mu.Lock()
	defer l.lt.mu.Unlock()

	if err != nil {
		if licStatus.Inactive {
			l.logger.Warn("license check: inactive license, resetting licenseExist flag")
			l.lt.licenseExist = false
		}
		l.logger.Warn("license check: validation error, setting alive=false", "error", err)
		l.lt.alive = false
	}

	l.lt.expireAt = licStatus.ExpireAt
	if licStatus.ExpireAt.After(time.Now()) {
		l.lt.alive = true
	} else {
		l.lt.alive = false
	}
	if !licStatus.Valid {
		l.lt.alive = false
	}
}

func (l *LicenseUsecase) Run(ctx context.Context, mode string) {
	defer close(l.licenseCheckChannel)
	l.logger.Info("dify enterprise running in mode", "mode", mode)
	l.doCheck()

	var remoteTicker *time.Ticker
	if mode == EnterpriseOnlineMode {
		remoteTicker = time.NewTicker(l.op.connectServerDuration)

		go func() {
			for {
				select {
				case <-remoteTicker.C:
					licenseID, err := l.GetLicense(ctx)
					if err != nil || licenseID.UUID == uuid.Nil {
						l.lt.mu.Lock()
						l.lt.licenseExist = false
						l.lt.mu.Unlock()
						continue
					}

					err = l.UpdateLicense(ctx, licenseID.UUID.String())
					if err != nil {
						if errors.Is(err, errors2.ErrorLicenseClusterIdChanged) {
							l.logger.Warn("dify enterprise license refresh skipped due to cluster mismatch", "license_id", licenseID.UUID.String())
							continue
						}
						l.lt.mu.Lock()
						l.lt.attempts += 1
						attempts := l.lt.attempts
						l.lt.mu.Unlock()
						l.logger.Warn("dify enterprise license check failed", "error", err, "attempts", attempts)
						continue
					}
					l.lt.mu.Lock()
					l.lt.attempts = 0
					l.lt.mu.Unlock()
					l.logger.Info("dify enterprise license refresh succeed")
				}
			}
		}()
	}

	go func() {
		for {
			select {
			case <-l.lt.tick.C:
				select {
				case l.licenseCheckChannel <- struct{}{}:
				default:
				}
			}
		}

	}()

	for range l.licenseCheckChannel {
		l.doCheck()
	}
}

func (l *LicenseUsecase) GetUsedWorkspaceCount(ctx context.Context) (int, error) {
	return l.workspaceRepo.CountAll(ctx)
}

func (l *LicenseUsecase) GetUsedMemberCount(ctx context.Context) (int, error) {
	return l.memberRepo.CountAll(ctx)
}

// GetWorkspaceMemberQuota checks if adding a new member is allowed based on license limits
func (l *LicenseUsecase) GetWorkspaceMemberQuota(ctx context.Context, workspaceID string) (*ResourceQuota, error) {
	lic, err := l.GetLicense(ctx)
	if err != nil {
		return &ResourceQuota{}, err
	}

	if lic.Product == license.LICENSE_PRODUCT_UNLIMITED {
		return &ResourceQuota{
			Enabled:   false,
			Unlimited: true,
		}, nil
	}

	currentMembers, err := l.workspaceMemberRepo.CountMemberByWorkspaceID(ctx, workspaceID)
	if err != nil {
		return &ResourceQuota{}, err
	}

	return &ResourceQuota{
		Used: currentMembers,
		Limit: func() int {
			if lic.Limits != nil {
				return lic.Limits.WorkspaceMembers
			}
			return 0
		}(),
		Enabled: func() bool {
			if lic.Limits != nil {
				return productLimitFeatures[lic.Product][LimitWorkspaceMembers]
			}
			return false
		}(),
	}, nil
}

// GetLicensedSeatQuota returns the enterprise-wide licensed seat quota.
// A seat is one entry in the admin Members list (one dify account),
// regardless of how many workspaces the member has joined.
func (l *LicenseUsecase) GetLicensedSeatQuota(ctx context.Context) (*ResourceQuota, error) {
	lic, err := l.GetLicense(ctx)
	if err != nil {
		return &ResourceQuota{}, err
	}
	if lic.Limits == nil || !productLimitFeatures[lic.Product][LimitLicensedSeats] {
		return &ResourceQuota{Enabled: false, Unlimited: true}, nil
	}
	used, err := l.memberRepo.CountAll(ctx)
	if err != nil {
		return &ResourceQuota{}, err
	}
	return &ResourceQuota{Used: used, Limit: lic.Limits.LicensedSeats, Enabled: true}, nil
}

// GetWorkspaceQuota checks if creating a new workspace is allowed based on license limits
func (l *LicenseUsecase) GetWorkspaceQuota(ctx context.Context) (*ResourceQuota, error) {
	lic, err := l.GetLicense(ctx)
	if err != nil {
		return &ResourceQuota{}, err
	}

	if lic.Product == license.LICENSE_PRODUCT_UNLIMITED {
		return &ResourceQuota{
			Enabled:   false,
			Unlimited: true,
		}, nil
	}

	currentWorkspaces, err := l.workspaceRepo.CountAll(ctx)
	if err != nil {
		return &ResourceQuota{}, err
	}

	return &ResourceQuota{
		Used: currentWorkspaces,
		Limit: func() int {
			if lic.Limits != nil {
				return lic.Limits.Workspaces
			}
			return 0
		}(),
		Enabled: func() bool {
			if lic.Limits != nil {
				return productLimitFeatures[lic.Product][LimitWorkspaces]
			}
			return false
		}(),
	}, nil
}
