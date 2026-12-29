package biz

import (
	"log/slog"

	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/langgenius/dify-enterprise/pkg/account"
	accounttypes "github.com/langgenius/dify-enterprise/pkg/account"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/credentialsync"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/membersync"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"github.com/langgenius/dify-enterprise/pkg/util/contextkeys"
	"github.com/langgenius/dify-enterprise/pkg/util/password"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"github.com/pkg/errors"
)

const REFRESH_TOKEN_PREFIX = "refresh_token:"
const ACCOUNT_REFRESH_TOKEN_PREFIX = "account_refresh_token:"
const webSSOExternalUserID = "sso_external_user"

type AccountMeta struct {
	ID     string
	Email  string
	Name   string
	Status string
}

type MemberUsecase struct {
	repo             account.MemberRepo
	workspaceRepo    workspace.WorkspaceRepo
	sysRepo          sysconf.SysConfigRepo
	appRepo          app.AppRepo
	logger           *slog.Logger
	difyEndpoint     string
	apiKey           string
	difyClient       difyclient.DifyInterface
	rbacMemberRole   rbacclient.MemberRoleClient
	secretKey        []byte
	difyRedis        *redisutil.DifyRedis
	accessTokenTTL   time.Duration
	sysConfigUsecase *SysConfigUsecase
	defaultWorkspace *DefaultWorkspaceUsecase
	licenseUc        *LicenseUsecase
}

func NewMemberUsecase(appRepo app.AppRepo, difyRedis *redisutil.DifyRedis, repo account.MemberRepo, wrepo workspace.WorkspaceRepo, rbacMemberRole rbacclient.MemberRoleClient, logger *slog.Logger, c *conf.Server, cd *conf.Data, sysConfigUsecase *SysConfigUsecase, defaultWorkspace *DefaultWorkspaceUsecase, licenseUc *LicenseUsecase) *MemberUsecase {
	timeout := difyclient.DefaultTimeout
	if c.Dify.GetTimeout() != nil {
		timeout = c.Dify.GetTimeout().AsDuration()
	}
	clientset, err := difyclient.NewForConfig(&difyclient.DifyConfig{
		Endpoint: c.Dify.Endpoint,
		ApiKey:   c.Dify.ApiKey,
		Timeout:  timeout,
	})
	if err != nil {
		panic(err)
	}

	return &MemberUsecase{
		repo:             repo,
		logger:           logger,
		difyEndpoint:     c.Dify.Endpoint,
		apiKey:           c.Dify.ApiKey,
		workspaceRepo:    wrepo,
		difyClient:       clientset,
		rbacMemberRole:   rbacMemberRole,
		secretKey:        []byte(c.Dify.SecretKey),
		difyRedis:        difyRedis,
		sysConfigUsecase: sysConfigUsecase,
		accessTokenTTL:   time.Minute * time.Duration(c.Enterprise.TokenPeriod),
		appRepo:          appRepo,
		defaultWorkspace: defaultWorkspace,
		licenseUc:        licenseUc,
	}
}

func (m *MemberUsecase) List(ctx context.Context, req account.ListOption) (account.AccountList, *account.Pagination, error) {
	as, pagination, err := m.repo.ListAll(ctx, req)
	if err != nil {
		return account.AccountList{}, nil, err
	}
	if len(as) == 0 {
		return account.AccountList{Items: as}, pagination, nil
	}

	accountIDs := make([]string, 0, len(as))
	for _, v := range as {
		accountIDs = append(accountIDs, v.ID)
	}
	summaries, err := m.workspaceRepo.FindByAccountIDs(ctx, accountIDs)
	if err != nil {
		return account.AccountList{}, nil, err
	}

	for _, v := range as {
		summary := summaries[v.ID]
		if summary == nil {
			v.Workspaces = []*account.AccountInWorkspace{}
			v.OwnsAnyWorkspace = false
			continue
		}
		v.OwnsAnyWorkspace = summary.OwnsAnyWorkspace
		v.Workspaces = make([]*account.AccountInWorkspace, len(summary.Workspaces))
		for i, aiw := range summary.Workspaces {
			v.Workspaces[i] = &account.AccountInWorkspace{
				TenantID:   aiw.TenantID,
				TenantName: aiw.TenantName,
				Role:       aiw.Role,
				Current:    aiw.Current,
			}
		}
	}
	return account.AccountList{
		Items: as,
	}, pagination, nil
}

// ListOptions returns a lightweight paginated list of accounts with fixed
// deterministic ordering (created_at ASC, id ASC) and no workspace, group,
// IM, or RBAC lookups.
func (m *MemberUsecase) ListOptions(ctx context.Context, req account.ListOption) (account.AccountList, *account.Pagination, error) {
	req.Reverse = false
	as, pagination, err := m.repo.ListAll(ctx, req)
	if err != nil {
		return account.AccountList{}, nil, err
	}
	return account.AccountList{
		Items: as,
	}, pagination, nil
}

func (m *MemberUsecase) ListWorkspaces(ctx context.Context, accountID string) ([]*account.AccountInWorkspace, error) {
	return m.workspaceRepo.FindByAccountID(ctx, accountID)
}

// FindByID fetches a member account without extra ownership queries.
func (m *MemberUsecase) FindByID(ctx context.Context, id string) (*account.Account, error) {
	return m.repo.FindByID(ctx, id)
}

func (m *MemberUsecase) Logger() *slog.Logger {
	if m != nil && m.logger != nil {
		return m.logger
	}
	return slog.Default()
}

func (m *MemberUsecase) Get(ctx context.Context, id string) (*account.Account, error) {
	acc, err := m.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	isOwner, err := m.repo.IsOwnerOfAnyWorkspace(ctx, acc.ID)
	if err != nil {
		return nil, err
	}
	acc.OwnsAnyWorkspace = isOwner
	return acc, nil
}

func (m *MemberUsecase) Create(ctx context.Context, am AccountMeta) (*account.Account, error) {
	seatQuota, err := m.licenseUc.GetLicensedSeatQuota(ctx)
	if err != nil {
		return nil, err
	}
	if !seatQuota.IsAllowed() {
		return nil, errors2.ErrorLicensedSeatLimitExceeded
	}
	if strings.TrimSpace(am.Name) == "" {
		return nil, errors.Wrap(errors2.ErrorInvalidRequestParameter, "name is required")
	}
	taken, err := m.repo.EmailTakenByOther(ctx, am.Email, "")
	if err != nil {
		return nil, err
	}
	if taken {
		return nil, errors2.ErrorMemberAlreadyExists
	}
	password, hashed, salt, err := password.InitPassword("")
	if err != nil {
		return nil, err
	}
	if !IsValidMemberStatus(am.Status) {
		return nil, errors2.ErrorInvalidMemberStatus
	}
	newAccount, err := m.repo.Create(ctx, &account.Account{
		Email:        am.Email,
		Name:         am.Name,
		Status:       am.Status,
		Password:     hashed,
		PasswordSalt: salt,
	})
	if err != nil {
		return nil, err
	}

	return &account.Account{
		ID:           newAccount.ID,
		Name:         newAccount.Name,
		Email:        newAccount.Email,
		Status:       newAccount.Status,
		CreatedAt:    newAccount.CreatedAt,
		LastActiveAt: newAccount.LastActiveAt,
		Password:     password,
		PasswordSalt: salt,
	}, nil
}

func (m *MemberUsecase) Update(ctx context.Context, ac *account.Account) error {
	account, err := m.repo.FindByID(ctx, ac.ID)
	if err != nil {
		return err
	}
	if !IsValidMemberStatus(ac.Status) {
		return errors2.ErrorInvalidMemberStatus
	}
	if ac.Email != account.Email {
		taken, err := m.repo.EmailTakenByOther(ctx, ac.Email, account.ID)
		if err != nil {
			return err
		}
		if taken {
			return errors2.ErrorEmailAlreadyExists
		}
	}
	account.Name = ac.Name
	account.Email = ac.Email
	account.Status = ac.Status

	err = m.repo.Update(ctx, account)
	if err != nil {
		return err
	}
	return nil
}

func (m *MemberUsecase) Delete(ctx context.Context, id string) (*account.Account, error) {
	account, err := m.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if !m.IsMemberDeletable(ctx, id) {
		return nil, errors2.ErrorMemberIsOwner
	}

	workspaces, err := m.workspaceRepo.FindByAccountID(ctx, id)
	if err != nil {
		m.logger.Warn("Failed to get workspaces for member sync", "member_id", id, "error", err)
		workspaces = []*accounttypes.AccountInWorkspace{}
	}

	for _, ws := range workspaces {
		if err := m.deleteMemberRBACBindings(ctx, ws.TenantID, id); err != nil {
			return nil, err
		}
	}

	err = m.repo.Delete(ctx, id)
	if err != nil {
		return nil, err
	}

	for _, ws := range workspaces {
		if err := membersync.QueueMemberSyncTask(ctx, m.difyRedis, ws.TenantID, id, "dashboard_member_delete", m.logger); err != nil {
			m.logger.Warn("Failed to queue member sync task", "workspace_id", ws.TenantID, "member_id", id, "error", err)
		}
	}

	return account, nil
}

func (m *MemberUsecase) deleteMemberRBACBindings(ctx context.Context, workspaceID, accountID string) error {
	if !IsRBACEnabled() || m.rbacMemberRole == nil {
		return nil
	}
	return m.rbacMemberRole.DeleteMemberBindings(ctx, workspaceID, accountID, accountID)
}

func (m *MemberUsecase) IsMemberDeletable(ctx context.Context, id string) bool {
	isOwner, err := m.repo.IsOwnerOfAnyWorkspace(ctx, id)
	if err != nil {
		m.logger.Info("IsMemberDeletable check failed", "member_id", id, "error", err)
		return false
	}
	return !isOwner
}

func (m *MemberUsecase) ResetPassword(ctx context.Context, id string) (*account.Account, error) {
	acc, err := m.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}

	password, hashed, salt, err := password.InitPassword("")
	if err != nil {
		return nil, err
	}

	acc.Password = hashed
	acc.PasswordSalt = salt
	err = m.repo.Update(ctx, acc)
	if err != nil {
		return nil, err
	}

	return &account.Account{
		ID:           acc.ID,
		Email:        acc.Email,
		Name:         acc.Name,
		Status:       acc.Status,
		CreatedAt:    acc.CreatedAt,
		LastActiveAt: acc.LastActiveAt,
		Password:     password,
	}, nil

}

type SSOLoginResult struct {
	Account        *account.Account
	Workspace      *gen.WorkspaceResponse
	IsAccountNew   bool
	IsWorkspaceNew bool
	Token          string
	RefreshToken   string
}

func (m *MemberUsecase) SSOLoginWithEmail(ctx context.Context, email string, allowRegister bool, allowCreateWorkspace bool, workspaceLimitReached bool, refreshTokenExpiry time.Duration) (*SSOLoginResult, error) {
	var err error
	result := &SSOLoginResult{}
	if email == "" {
		return nil, errors.Wrap(errors2.ErrorInvalidArgument, "missing email")
	}

	// we deliberately ignore case when finding the account in console sso login
	acc, err := m.repo.FindByEmailIgnoreCase(ctx, email)
	if err != nil && !errors2.ErrorMemberNotFound.Is(err) {
		return nil, err
	}
	if acc == nil {
		if allowRegister {
			acc, err = m.Create(ctx, AccountMeta{
				Email:  email,
				Name:   email,
				Status: "active",
			})
			if err != nil {
				return nil, err
			}
			result.IsAccountNew = true
		} else {
			return nil, errors.New("account not found, please contact system admin to invite you to join in a workspace")
		}
	}

	if acc.Status == account.MemberStatusBanned.String() {
		return nil, errors.New("account is banned")
	}

	if acc.Status == account.MemberStatusPending.String() {
		acc.Status = account.MemberStatusActive.String()
		err = m.repo.Update(ctx, acc)
		if err != nil {
			return nil, err
		}
	}

	result.Account = acc

	aiw, err := m.workspaceRepo.FindByAccountID(ctx, acc.ID)
	if err != nil {
		return nil, err
	}

	shouldCreateWorkspace := len(aiw) == 0
	if !shouldCreateWorkspace && m.defaultWorkspace != nil {
		// SCIM might have added the account to the default workspace with current=false.
		// Keep existing behavior (create a personal workspace) for those accounts.
		defaultID, derr := m.defaultWorkspace.GetDefaultWorkspaceID(ctx)
		if derr != nil {
			// Best-effort: ignore error and keep existing behavior.
			m.logger.Warn("failed to get default workspace ID during SSO login", "account_id", acc.ID, "error", derr)
		} else if defaultID != "" &&
			len(aiw) == 1 &&
			aiw[0].TenantID == defaultID &&
			aiw[0].Role == account.WorkspaceMemberRoleNormal.String() &&
			!aiw[0].Current {
			shouldCreateWorkspace = true
		}
	}

	if shouldCreateWorkspace {
		switch {
		case allowCreateWorkspace && !workspaceLimitReached:
			workspaceName := email + "'s Workspace"
			result.Workspace, err = m.difyClient.APIV1().Workspace().Create(ctx, gen.WorkspaceCreatePayload{
				Name: workspaceName, OwnerEmail: acc.Email,
			})
			if err != nil {
				return nil, err
			}
			result.IsWorkspaceNew = true
			workspaceID := result.Workspace.Id
			if err := credentialsync.QueueWorkspaceSyncTask(ctx, m.difyRedis, workspaceID, "sso_signup", m.logger); err != nil {
				m.logger.Warn("Failed to queue credential sync for new workspace", "workspace_id", workspaceID,
					"error", err)
			}
		case !allowCreateWorkspace:
			joined := false
			if m.defaultWorkspace != nil {
				joined, err = m.defaultWorkspace.JoinDefaultWorkspace(ctx, acc.ID)
				if err != nil {
					return nil, err
				}
			}
			if !joined {
				if workspaceLimitReached {
					return nil, errors.New("Unable to create workspace because the maximum workspace limit was exceeded")
				}
				return nil, errors.New("workspace not found, please contact system admin to invite you to join in a workspace")
			}
		default:
			return nil, errors.New("Unable to create workspace because the maximum workspace limit was exceeded")
		}
	}

	// Best-effort: ensure the account also belongs to the default workspace, but
	// do NOT switch current away from the personal workspace.
	if m.defaultWorkspace != nil {
		m.defaultWorkspace.TryAddToDefaultWorkspace(ctx, acc.ID, false)
	}
	token, refreshToken, err := m.GenerateAccountJwtToken(ctx, acc, refreshTokenExpiry)
	if err != nil {
		m.logger.Error("failed to generate JWT token during SSO login", "error", err)
		return nil, err
	}
	result.Token = token
	result.RefreshToken = refreshToken

	remoteIP, err := getRemoteIP(ctx)
	if err != nil {
		m.logger.Error("failed to get remote IP", "error", err)
		return nil, err
	}
	acc.LastLoginIp = remoteIP
	err = m.repo.Update(ctx, acc)
	if err != nil {
		m.logger.Error("failed to update account's last login IP", "error", err)
		return nil, err
	}
	return result, nil
}

func (m *MemberUsecase) GenerateAccountJwtToken(ctx context.Context, account *account.Account, refreshTokenExpiry time.Duration) (string, string, error) {
	// console access token has a fixed ttl
	// leave this for now
	expireTime := time.Now().UTC().Add(m.accessTokenTTL)
	payload := jwt.MapClaims{
		"user_id": account.ID,
		"exp":     expireTime.Unix(),
		"iss":     "SELF_HOSTED",
		"sub":     "Console API Passport",
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, payload)

	signedToken, err := token.SignedString(m.secretKey)
	if err != nil {
		return "", "", err
	}

	refreshToken, err := GenerateAccountRefreshToken(64)
	if err != nil {
		return "", "", err
	}

	err = m.storeRefreshToken(ctx, account.ID, refreshToken, refreshTokenExpiry)
	if err != nil {
		return "", "", err
	}

	loginCacheKeyStatus := m.difyRedis.Client().SetEx(context.Background(), getLoginCacheKey(account.ID, signedToken), "1", time.Until(expireTime))
	m.logger.Info("loginCacheKeyStatus", "status", fmt.Sprintf("%v", loginCacheKeyStatus))

	return signedToken, refreshToken, nil
}

func (m *MemberUsecase) storeRefreshToken(ctx context.Context, accountID string, refreshToken string, refreshTokenExpiry time.Duration) error {
	refreshTokenStatus := m.difyRedis.Client().SetEx(context.Background(), getRefreshTokenKey(refreshToken), accountID, refreshTokenExpiry)
	m.logger.Info("storeRefreshToken status", "status", fmt.Sprintf("%v", refreshTokenStatus))
	accountRefreshTokenKeyStatus := m.difyRedis.Client().SetEx(context.Background(), getAccountRefreshTokenKey(accountID), refreshToken, refreshTokenExpiry)
	m.logger.Info("accountRefreshTokenKey status", "status", fmt.Sprintf("%v", accountRefreshTokenKeyStatus))
	return nil
}

func getLoginCacheKey(accountID string, token string) string {
	return "account_login:" + accountID + ":" + token
}
func getRefreshTokenKey(refreshToken string) string {
	return REFRESH_TOKEN_PREFIX + refreshToken
}

func getAccountRefreshTokenKey(accountID string) string {
	return ACCOUNT_REFRESH_TOKEN_PREFIX + accountID
}

type WebSSOLoginResult struct {
	Token     string
	User      *account.Account
	SessionID string
	App       *app.Site
	EndUserID string // dify end_users.id resolved during login
	TenantID  string
	AppID     string
}

func (m *MemberUsecase) WebSSOLogin(ctx context.Context, sessionID string, appCode string, accessTokenExpiry time.Duration) (*WebSSOLoginResult, error) {
	if sessionID == "" {
		m.logger.Error("empty session ID provided for WebSSOLogin")
		return nil, errors2.ErrorSSOLoginFailed
	}

	app, err := m.appRepo.GetAppByCode(ctx, appCode)
	if err != nil {
		return nil, err
	}
	token, account, enduser, err := m.GenerateWebSSOToken(ctx, sessionID, appCode, accessTokenExpiry)
	if err != nil {
		return nil, err
	}
	return &WebSSOLoginResult{
		Token:     token,
		User:      account,
		SessionID: sessionID,
		App:       app,
		EndUserID: enduser.ID,
		TenantID:  enduser.TenantID,
		AppID:     enduser.AppID,
	}, nil
}

func (m *MemberUsecase) GenerateWebSSOToken(ctx context.Context, sessionID string, appCode string, accessTokenExpiry time.Duration) (string, *account.Account, *account.EndUser, error) {
	enduser, err := m.repo.EndUser(ctx, appCode, sessionID)
	if err != nil {
		m.logger.Error("failed to get end user data", "error", err)
		return "", nil, nil, err
	}

	// we deliberately ignore case when finding the account in web sso login
	user, err := m.repo.FindByEmailIgnoreCase(ctx, sessionID)
	if err != nil {
		return "", nil, nil, err
	}

	payload := jwt.MapClaims{
		"sub":          "Web API Passport",
		"user_id":      user.ID,
		"session_id":   sessionID,
		"end_user_id":  enduser.ID,
		"auth_type":    "internal",
		"token_source": "webapp_login_token",
		"exp":          time.Now().UTC().Add(accessTokenExpiry).Unix(),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, payload)
	signedToken, err := token.SignedString(m.secretKey)
	if err != nil {
		m.logger.Error("failed to sign JWT token", "error", err)
		return "", nil, nil, errors2.ErrorGenerateTokenFailed
	}
	return signedToken, user, enduser, nil
}

type WebSSOExternalLoginResult struct {
	Token     string
	Email     string
	App       *app.Site
	SessionID string
	EndUserID string // dify end_users.id resolved during login
	TenantID  string
	AppID     string
}

func (m *MemberUsecase) WebSSOExternalLogin(ctx context.Context, sessionID string, appCode string, accessTokenExpiry time.Duration) (*WebSSOExternalLoginResult, error) {
	if sessionID == "" {
		m.logger.Error("empty session ID provided for WebSSOExternalLogin")
		return nil, errors2.ErrorSSOLoginFailed
	}
	token, enduser, err := m.GenerateWebSSOExternalToken(ctx, sessionID, appCode, accessTokenExpiry)
	if err != nil {
		return nil, err
	}
	app, err := m.appRepo.GetAppByCode(ctx, appCode)
	if err != nil {
		return nil, err
	}
	return &WebSSOExternalLoginResult{
		Token:     token,
		Email:     sessionID,
		App:       app,
		SessionID: sessionID,
		EndUserID: enduser.ID,
		TenantID:  enduser.TenantID,
		AppID:     enduser.AppID,
	}, nil
}

// WebSSOExternalLoginForApp is WebSSOExternalLogin for a caller that already
// knows the owning (tenant, app) — an appdeploy environment web app has no
// dify site row to resolve the code through. The minted token is the same
// shape either way.
func (m *MemberUsecase) WebSSOExternalLoginForApp(ctx context.Context, sessionID string, appCode string, tenantID string, appID string, accessTokenExpiry time.Duration) (*WebSSOExternalLoginResult, error) {
	if sessionID == "" {
		m.logger.Error("empty session ID provided for WebSSOExternalLogin")
		return nil, errors2.ErrorSSOLoginFailed
	}
	enduser, err := m.repo.EndUserByApp(ctx, tenantID, appID, sessionID)
	if err != nil {
		m.logger.Error("failed to get end user data", "error", err)
		return nil, err
	}
	token, err := m.signWebSSOExternalToken(sessionID, enduser.ID, accessTokenExpiry)
	if err != nil {
		return nil, err
	}
	return &WebSSOExternalLoginResult{
		Token:     token,
		Email:     sessionID,
		App:       &app.Site{AppCode: appCode, AppID: appID},
		SessionID: sessionID,
		EndUserID: enduser.ID,
		TenantID:  enduser.TenantID,
		AppID:     enduser.AppID,
	}, nil
}

func (m *MemberUsecase) GenerateWebSSOExternalToken(ctx context.Context, sessionID string, appCode string, accessTokenExpiry time.Duration) (string, *account.EndUser, error) {
	enduser, err := m.repo.EndUser(ctx, appCode, sessionID)
	if err != nil {
		m.logger.Error("failed to get end user data", "error", err)
		return "", nil, err
	}

	signedToken, err := m.signWebSSOExternalToken(sessionID, enduser.ID, accessTokenExpiry)
	if err != nil {
		return "", nil, err
	}
	return signedToken, enduser, nil
}

func (m *MemberUsecase) signWebSSOExternalToken(sessionID string, endUserID string, accessTokenExpiry time.Duration) (string, error) {
	payload := jwt.MapClaims{
		"sub":          "Web API Passport",
		"user_id":      webSSOExternalUserID,
		"auth_type":    "external",
		"session_id":   sessionID,
		"end_user_id":  endUserID,
		"token_source": "webapp_login_token",
		"exp":          time.Now().UTC().Add(accessTokenExpiry).Unix(),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, payload)
	signedToken, err := token.SignedString(m.secretKey)
	if err != nil {
		m.logger.Error("failed to sign JWT token", "error", err)
		return "", errors2.ErrorGenerateTokenFailed
	}
	return signedToken, nil
}

func (m *MemberUsecase) CurrentDifyUser(ctx context.Context) (*account.Account, error) {
	difyUserID, err := getDifyUserIDFromCtx(ctx)
	if err != nil {
		return nil, err
	}

	user, err := m.repo.FindByID(ctx, difyUserID)
	if err != nil {
		return nil, err
	}
	return user, nil
}

// GetCurrentUserId returns current dashboard user id
func (m *MemberUsecase) GetCurrentUserId(ctx context.Context) (string, error) {
	userID, err := getUserIDFromCtx(ctx)
	if err != nil {
		return "", err
	}

	return userID, nil
}

func (m *MemberUsecase) CurrentUserAndWorkspace(ctx context.Context) (*account.Account, *workspace.Workspace, error) {
	user, err := m.CurrentDifyUser(ctx)
	if err != nil {
		return nil, nil, err
	}
	ws, err := m.workspaceRepo.GetCurrentWorkspace(ctx, user.ID)
	if err != nil || ws == nil {
		return nil, nil, errors2.ErrorCurrentWorkspaceNotFound
	}
	return user, ws, nil
}

func getRemoteIP(ctx context.Context) (string, error) {
	cfConnectingIP, err := getHeader(ctx, "CF-Connecting-IP")
	if err != nil {
		return "", err
	}
	if cfConnectingIP != "" {
		return cfConnectingIP, nil
	}

	return getClientIP(ctx)
}

func getHeader(ctx context.Context, name string) (string, error) {
	r, ok := ctx.Value(contextkeys.CallbackRequestKey).(*http.Request)
	if !ok {
		return "", fmt.Errorf("http.Request is nil")
	}
	return r.Header.Get(name), nil
}

func getClientIP(ctx context.Context) (string, error) {
	r, ok := ctx.Value(contextkeys.CallbackRequestKey).(*http.Request)
	if !ok {
		return "", fmt.Errorf("http.Request is nil")
	}

	if xForwardedFor := r.Header.Get("X-Forwarded-For"); xForwardedFor != "" {
		ips := strings.Split(xForwardedFor, ",")
		return strings.TrimSpace(ips[0]), nil
	}

	if xRealIP := r.Header.Get("X-Real-IP"); xRealIP != "" {
		return xRealIP, nil
	}
	ipPort := r.RemoteAddr
	ip := strings.Split(ipPort, ":")[0]
	return ip, nil
}

func GenerateAccountRefreshToken(length int) (string, error) {
	bytes := make([]byte, length)

	_, err := rand.Read(bytes)
	if err != nil {
		return "", err
	}

	refreshToken := hex.EncodeToString(bytes)
	return refreshToken, nil
}
