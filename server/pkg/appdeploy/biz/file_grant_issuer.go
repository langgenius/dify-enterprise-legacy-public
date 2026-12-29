package biz

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"
)

type DifyFileGrantRepo interface {
	MintFileGrant(ctx context.Context, req MintFileGrantCmd) (*FileGrant, error)
	ResolveChatMessageFileURL(context.Context, ChatMessageFileResolveQuery) (string, error)
	OpenServiceAPIFile(context.Context, ServiceAPIFileQuery) (*ServiceAPIFile, error)
}

type MintFileGrantCmd struct {
	TenantID    uuid.UUID
	AppID       uuid.UUID
	Subject     string
	IsAnonymous bool
	Scopes      []string
	TTL         time.Duration
	RunDeadline time.Time
	Files       []RunFileRef
	// OptionalFiles are checked one by one rather than as a batch: they come
	// from turns already answered, and a file deleted since then must not take
	// the current run down with it.
	OptionalFiles []RunFileRef
}

type FileGrant struct {
	Grant     string
	ExpiresAt time.Time
	Limits    RunFileLimits
	Files     []RunFile
	// OptionalFiles holds only the optional refs Dify still recognises; others
	// are omitted.
	OptionalFiles []RunFile
}

type RunPrincipalType string

const (
	RunPrincipalWebAppEndUser  RunPrincipalType = "webapp_end_user"
	RunPrincipalServiceAPIUser RunPrincipalType = "service_api_user"
)

type RunPrincipal struct {
	Type           RunPrincipalType
	EndUserID      string
	ServiceAPIUser string
	IsAnonymous    bool
}

var (
	sessionGrantScopes = []string{"upload"}
	runGrantScopes     = []string{"resolve", "produce"}
)

// maxSessionGrantTTL mirrors the ceiling dify puts on a minted grant. A
// passport may outlive a grant: route resolution re-mints per request and
// reuses the grant, so uploads continue across grants.
const maxSessionGrantTTL = 2 * time.Hour

type SessionGrantCmd struct {
	TenantID    uuid.UUID
	AppID       uuid.UUID
	Subject     string
	IsAnonymous bool
}

type RunGrantCmd struct {
	TenantID      uuid.UUID
	AppID         uuid.UUID
	Subject       string
	IsAnonymous   bool
	RunDeadline   time.Time
	TTL           time.Duration
	Files         []RunFileRef
	OptionalFiles []RunFileRef
}

// FileGrantIssuer mints file grants through Dify. A mint is a Dify round trip,
// and RunAdmission, WebAppRoute, and the service-api grant exchange all call it
// far more often than a grant's ownership assertion actually changes, so
// identical mints in flight together are merged and a session's grant is
// reused until it nears its expiry.
type FileGrantIssuer struct {
	minter     DifyFileGrantRepo
	sessionTTL time.Duration
	minting    singleflight.Group

	mu     sync.Mutex
	cached map[string]cachedFileGrant
}

func NewFileGrantIssuer(minter DifyFileGrantRepo, sessionTTL WebAppPassportTTL) *FileGrantIssuer {
	return &FileGrantIssuer{
		minter:     minter,
		sessionTTL: time.Duration(sessionTTL),
		cached:     map[string]cachedFileGrant{},
	}
}

type cachedFileGrant struct {
	grant         *FileGrant
	reusableUntil time.Time
}

const (
	fileGrantReuseNumerator   = 4
	fileGrantReuseDenominator = 5

	fileGrantCacheCapacity = 8192
)

// MintSessionGrant reuses a grant until it nears expiry: it belongs to the
// passport whose lifetime it was cut to.
func (i *FileGrantIssuer) MintSessionGrant(ctx context.Context, cmd SessionGrantCmd) (*FileGrant, error) {
	mint := MintFileGrantCmd{
		TenantID:    cmd.TenantID,
		AppID:       cmd.AppID,
		Subject:     cmd.Subject,
		IsAnonymous: cmd.IsAnonymous,
		Scopes:      sessionGrantScopes,
		TTL:         min(i.sessionTTL, maxSessionGrantTTL),
	}
	key := fileGrantKey(mint)
	if cached := i.cachedGrant(key); cached != nil {
		return cached, nil
	}
	return i.mintOnce(ctx, key, mint, true)
}

// MintRunGrant is cut to one run's time budget and never reused: a run
// admitted late would otherwise inherit what is left of an earlier run's, and
// a request that names files is an ownership assertion only Dify may answer.
func (i *FileGrantIssuer) MintRunGrant(ctx context.Context, cmd RunGrantCmd) (*FileGrant, error) {
	mint := MintFileGrantCmd{
		TenantID:      cmd.TenantID,
		AppID:         cmd.AppID,
		Subject:       cmd.Subject,
		IsAnonymous:   cmd.IsAnonymous,
		Scopes:        runGrantScopes,
		TTL:           cmd.TTL,
		RunDeadline:   cmd.RunDeadline,
		Files:         cmd.Files,
		OptionalFiles: cmd.OptionalFiles,
	}
	return i.mintOnce(ctx, fileGrantKey(mint), mint, false)
}

// mintOnce answers identical concurrent requests with one Dify round trip.
func (i *FileGrantIssuer) mintOnce(ctx context.Context, key string, cmd MintFileGrantCmd, cache bool) (*FileGrant, error) {
	minted, err, _ := i.minting.Do(key, func() (any, error) {
		grant, err := i.minter.MintFileGrant(ctx, cmd)
		if err != nil {
			return nil, err
		}
		if cache {
			i.cacheGrant(key, grant)
		}
		return grant, nil
	})
	if err != nil {
		return nil, err
	}
	return minted.(*FileGrant), nil
}

func (i *FileGrantIssuer) cachedGrant(key string) *FileGrant {
	i.mu.Lock()
	defer i.mu.Unlock()
	entry, ok := i.cached[key]
	if !ok {
		return nil
	}
	if !timeNow().Before(entry.reusableUntil) {
		delete(i.cached, key)
		return nil
	}
	return entry.grant
}

func (i *FileGrantIssuer) cacheGrant(key string, grant *FileGrant) {
	now := timeNow()
	reusable := grant.ExpiresAt.Sub(now) * fileGrantReuseNumerator / fileGrantReuseDenominator
	if reusable <= 0 {
		return
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if len(i.cached) >= fileGrantCacheCapacity {
		for cachedKey, entry := range i.cached {
			if !now.Before(entry.reusableUntil) {
				delete(i.cached, cachedKey)
			}
		}
		if len(i.cached) >= fileGrantCacheCapacity {
			return
		}
	}
	i.cached[key] = cachedFileGrant{grant: grant, reusableUntil: now.Add(reusable)}
}

// fileGrantKey names everything Dify would answer differently, so two requests
// that share it are one request.
func fileGrantKey(req MintFileGrantCmd) string {
	segments := []string{
		req.TenantID.String(),
		req.AppID.String(),
		req.Subject,
		strconv.FormatBool(req.IsAnonymous),
		req.TTL.String(),
		req.RunDeadline.String(),
		strings.Join(req.Scopes, ","),
	}
	for _, file := range req.Files {
		segments = append(segments, "f"+file.ID.String()+string(file.Kind))
	}
	for _, file := range req.OptionalFiles {
		segments = append(segments, "o"+file.ID.String()+string(file.Kind))
	}
	return strings.Join(segments, "\x00")
}

type runSubject struct {
	encoded       string
	isAnonymous   bool
	principalType RunPrincipalType
	// id is the principal as this deployment knows it, before the environment
	// and kind are folded into the opaque encoding Dify sees. Conversation
	// ownership is expressed in these terms.
	id      string
	channel string
}

const (
	ChatChannelWebApp     = "web_app"
	ChatChannelServiceAPI = "service_api"
)

func newSubject(environmentID uuid.UUID, principal RunPrincipal) (runSubject, error) {
	switch principal.Type {
	case RunPrincipalWebAppEndUser:
		parsed, err := uuid.Parse(principal.EndUserID)
		if err != nil {
			return runSubject{}, ErrInvalidArgument
		}
		return runSubject{
			encoded:       encodeRunSubject(environmentID, string(principal.Type), parsed.String()),
			isAnonymous:   principal.IsAnonymous,
			principalType: principal.Type,
			id:            parsed.String(),
			channel:       ChatChannelWebApp,
		}, nil
	case RunPrincipalServiceAPIUser:
		if err := validateRunUser(principal.ServiceAPIUser); err != nil {
			return runSubject{}, err
		}
		return runSubject{
			encoded:       encodeRunSubject(environmentID, string(principal.Type), principal.ServiceAPIUser),
			principalType: principal.Type,
			id:            principal.ServiceAPIUser,
			channel:       ChatChannelServiceAPI,
		}, nil
	default:
		return runSubject{}, ErrInvalidArgument
	}
}

// encodeRunSubject length-prefixes every segment so no separator can be forged
// out of a segment's own bytes. Dify treats the result as opaque.
func encodeRunSubject(environmentID uuid.UUID, kind, subjectID string) string {
	var encoded bytes.Buffer
	for _, segment := range []string{environmentID.String(), kind, subjectID} {
		var length [4]byte
		binary.BigEndian.PutUint32(length[:], uint32(len(segment)))
		encoded.Write(length[:])
		encoded.WriteString(segment)
	}
	return base64.RawURLEncoding.EncodeToString(encoded.Bytes())
}

const maxRunUserBytes = 512

// validateRunUser rejects, but never rewrites: trimming or folding a user string
// merges two owners that the caller meant to keep apart.
func validateRunUser(user string) error {
	if user == "" ||
		len(user) > maxRunUserBytes ||
		strings.TrimSpace(user) == "" ||
		strings.ContainsRune(user, 0) {
		return ErrInvalidArgument
	}
	return nil
}
