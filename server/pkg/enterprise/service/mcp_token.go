package service

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	auditevents "github.com/langgenius/dify-enterprise/pkg/audit/events"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

// maxIssueTokenBodyBytes caps the request body to a generous-but-finite size.
// Inner-API callers send a tiny JSON object (user_id + tenant_id + audience);
// anything past this is malformed or hostile.
const maxIssueTokenBodyBytes = 16 << 10

const maxVerifyTokenBodyBytes = 64 << 10

// EnterpriseAPISecretKeyHeader is the shared-secret header used by the OSS
// Dify api/ to authenticate calls to /inner/api/* endpoints.
const EnterpriseAPISecretKeyHeader = "Enterprise-Api-Secret-Key"

// MCPTokenIssueRequest is the JSON body for POST /inner/api/mcp/issue-token.
type MCPTokenIssueRequest struct {
	UserID   string `json:"user_id"`
	TenantID string `json:"tenant_id"`
	AppID    string `json:"app_id"`
	Audience string `json:"audience"`
	// UserType routes issuance: "account" (default) → console store keyed by
	// Account.id; "end_user" → published-webapp store keyed by (tenant,app,end-user).
	UserType string `json:"user_type"`
	// EndUserID is the dify end_users.id for webapp forwarding. Optional;
	// defaults to UserID (which dify-api sets to the EndUser.id for webapp runs).
	EndUserID string `json:"end_user_id"`
}

// MCPTokenIssueResponse is the JSON body returned by the same endpoint.
type MCPTokenIssueResponse struct {
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expires_at"`
	TokenType string `json:"token_type"`
}

type MCPTokenVerifyRequest struct {
	Token string `json:"token"`
	AppID string `json:"app_id"`
}

type MCPTokenVerifyResponse struct {
	Email string `json:"email"`
}

// MCPTokenService implements POST /inner/api/mcp/issue-token. It is
// registered as a raw HTTP handler on the Kratos server because the
// /inner/api/* selector-based middleware applies by RPC operation name,
// which raw routes don't have. The handler performs its own shared-secret
// check at the top to match the security posture of proto-generated inner
// endpoints.
type MCPTokenService struct {
	manager          biz.SSOTokenManager
	identityVerifier biz.MCPIdentityVerifier
	auditEmitter     *auditevents.AuditEmitter
	logger           *slog.Logger
	apiSecretKey     string
}

// NewMCPTokenService is registered in service.ProviderSet.
//
// Note: this endpoint does not validate the supplied user_id against any
// enterprise user table. The OSS Dify api/ is the source of truth for user
// identity (it has already verified the user via PassportService before
// calling us with the shared ApiSecretKey), and the user_id it forwards is
// an OSS Account.id from dify.accounts — not an enterprise sys_users row.
// "Does this user have a stored SSO refresh_token" is verified naturally by
// manager.IssueForUser (returns ErrNoRefreshToken otherwise).
func NewMCPTokenService(
	manager biz.SSOTokenManager,
	identityVerifier biz.MCPIdentityVerifier,
	auditEmitter *auditevents.AuditEmitter,
	logger *slog.Logger,
	c *conf.Server,
) *MCPTokenService {
	return &MCPTokenService{
		manager:          manager,
		identityVerifier: identityVerifier,
		auditEmitter:     auditEmitter,
		logger:           logger,
		apiSecretKey:     c.Enterprise.ApiSecretKey,
	}
}

// Issue returns the http.Handler for POST /inner/api/mcp/issue-token. It is
// mounted via srv.Handle("/inner/api/mcp/issue-token", svc.Issue()) in
// pkg/enterprise/server/http.go.
func (s *MCPTokenService) Issue() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req MCPTokenIssueRequest
		if !s.decodeInnerRequest(w, r, &req, maxIssueTokenBodyBytes) {
			return
		}

		resp, status, code, err := s.handle(r.Context(), &req)
		if err != nil {
			writeMCPErrorJSON(w, status, code, err.Error())
			return
		}

		s.emitAudit(r, &req, http.StatusOK)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
}

func (s *MCPTokenService) Verify() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req MCPTokenVerifyRequest
		if !s.decodeInnerRequest(w, r, &req, maxVerifyTokenBodyBytes) {
			return
		}

		resp, status, code, err := s.verify(r.Context(), &req)
		if err != nil {
			writeMCPErrorJSON(w, status, code, err.Error())
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
}

func (s *MCPTokenService) decodeInnerRequest(w http.ResponseWriter, r *http.Request, v any, maxBodyBytes int64) bool {
	if r.Method != http.MethodPost {
		writeMCPErrorJSON(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return false
	}

	// Auth: shared-secret header check, constant-time to deny timing
	// oracles that would otherwise leak the secret one byte at a time.
	// Reject empty configured secret outright — `""` matching `""` would
	// let an unconfigured deployment accept any caller.
	gotKey := r.Header.Get(EnterpriseAPISecretKeyHeader)
	if s.apiSecretKey == "" ||
		subtle.ConstantTimeCompare([]byte(gotKey), []byte(s.apiSecretKey)) != 1 {
		writeMCPErrorJSON(w, http.StatusUnauthorized, "unauthorized", "missing or invalid Enterprise-Api-Secret-Key")
		return false
	}

	// Bound the body before decoding so a hostile or buggy caller can't
	// exhaust process memory by sending a multi-GB JSON.
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)

	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeMCPErrorJSON(w, http.StatusBadRequest, "invalid_json", "request body must be valid JSON")
		return false
	}
	return true
}

func (s *MCPTokenService) verify(ctx context.Context, req *MCPTokenVerifyRequest) (*MCPTokenVerifyResponse, int, string, error) {
	if req.Token == "" {
		return nil, http.StatusBadRequest, "invalid_request", errors.New("token is required")
	}

	email, err := s.identityVerifier.Verify(ctx, req.Token)
	if err != nil {
		s.logger.Warn("mcp verify: identity rejected", "app_id", req.AppID, "error", err)
		switch {
		case biz.IsSSODisabled(err):
			return nil, http.StatusServiceUnavailable, "sso_disabled",
				errors.New("MCP identity verification requires OIDC SSO in Dify Enterprise")
		case errors.Is(err, biz.ErrInvalidIdentityToken):
			return nil, http.StatusUnauthorized, "invalid_token",
				errors.New("forwarded identity token is invalid or expired")
		default:
			return nil, http.StatusInternalServerError, "internal_error", err
		}
	}

	return &MCPTokenVerifyResponse{Email: email}, http.StatusOK, "", nil
}

// handle does the validation + manager call. Split out so it's easy to
// unit-test without spinning up the HTTP layer.
func (s *MCPTokenService) handle(ctx context.Context, req *MCPTokenIssueRequest) (*MCPTokenIssueResponse, int, string, error) {
	if req.UserID == "" || req.TenantID == "" || req.Audience == "" {
		return nil, http.StatusBadRequest, "invalid_request",
			errors.New("user_id, tenant_id, audience are required")
	}

	// The user_id is the OSS Dify Account.id (from dify.accounts), NOT an
	// enterprise sys_users row. The OSS api/ is the source of truth for who
	// the user is — it already verified them via PassportService before
	// calling us with the shared ApiSecretKey. The only check we still want
	// is "does this user actually have a stored SSO refresh_token", which
	// manager.IssueForUser performs (returns ErrNoRefreshToken otherwise).
	var (
		tok *auth.IssuedSSOToken
		err error
	)
	if req.UserType == "end_user" {
		// Published-webapp end-user: refresh the (tenant, app, end-user)-keyed
		// token. app_id selects the IdP (workspace vs external) at refresh time.
		if req.AppID == "" {
			return nil, http.StatusBadRequest, "invalid_request",
				errors.New("app_id is required for end_user identity forwarding")
		}
		endUserID := req.EndUserID
		if endUserID == "" {
			endUserID = req.UserID
		}
		tok, err = s.manager.IssueForWebappUser(ctx, req.TenantID, req.AppID, endUserID, req.Audience)
	} else {
		tok, err = s.manager.IssueForUser(ctx, req.UserID, req.Audience)
	}
	if err != nil {
		switch {
		case biz.IsSSODisabled(err):
			// 503 Service Unavailable: SSO not configured at enterprise
			// startup. Remedy is an admin action (configure SSO + restart);
			// telling the end-user to re-SSO wouldn't help.
			return nil, http.StatusServiceUnavailable, "sso_disabled",
				errors.New("SSO is not configured on this deployment; contact your administrator")
		case biz.IsNoRefreshToken(err):
			// 428 Precondition Required: the user has never been issued a
			// refresh_token by the IdP (typically because they last logged in
			// before offline_access was wired into the SSO scope, or the
			// stored row was cleared). Ask them to re-SSO.
			return nil, http.StatusPreconditionRequired, "no_refresh_token",
				errors.New("user has no stored SSO refresh token; please re-authenticate")
		case biz.IsRefreshFailed(err):
			// The caller only sees the generic message; log the IdP's
			// error/error_description (e.g. AADSTS codes) or transport error.
			s.logger.Warn("mcp issue: IdP refresh failed",
				"user_id", req.UserID, "user_type", req.UserType, "audience", req.Audience, "error", err)
			return nil, http.StatusUnauthorized, "identity_refresh_failed",
				errors.New("IdP refresh failed; please re-authenticate")
		default:
			s.logger.Warn("mcp issue: refresh orchestration failed",
				"user_id", req.UserID, "audience", req.Audience, "error", err)
			return nil, http.StatusInternalServerError, "internal_error", err
		}
	}

	return &MCPTokenIssueResponse{
		Token:     tok.Token,
		ExpiresAt: tok.ExpiresAt.Unix(),
		TokenType: tok.TokenType,
	}, http.StatusOK, "", nil
}

// emitAudit emits an audit-event entry mirroring the shape used by SSO
// services. Failures are logged and swallowed.
func (s *MCPTokenService) emitAudit(r *http.Request, req *MCPTokenIssueRequest, status int) {
	if s.auditEmitter == nil {
		return
	}
	body, _ := json.Marshal(map[string]any{
		"audience":  req.Audience,
		"tenant_id": req.TenantID,
		"app_id":    req.AppID,
	})
	if err := s.auditEmitter.Emit(&auditevents.AuditEntryV1{
		Method:     r.Method,
		Path:       r.URL.Path,
		Request:    body,
		StatusCode: status,
		UserId:     req.UserID,
		ClientIP:   auditevents.GetClientIP(r),
		Timestamp:  time.Now().Unix(),
	}); err != nil {
		s.logger.Warn("mcp issue: audit emit failed", "error", err)
	}
}

func writeMCPErrorJSON(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"code":    code,
		"message": msg,
	})
}
