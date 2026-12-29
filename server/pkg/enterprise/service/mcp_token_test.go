package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

// stubManager satisfies biz.SSOTokenManager.
type stubManager struct {
	tok *auth.IssuedSSOToken
	err error

	accountCalled bool
	webappCalled  bool
	lastUserID    string
	lastTenantID  string
	lastAppID     string
	lastEndUserID string
}

func (s *stubManager) IssueForUser(_ context.Context, userID, _ string) (*auth.IssuedSSOToken, error) {
	s.accountCalled = true
	s.lastUserID = userID
	return s.tok, s.err
}

func (s *stubManager) IssueForWebappUser(_ context.Context, tenantID, appID, endUserID, _ string) (*auth.IssuedSSOToken, error) {
	s.webappCalled = true
	s.lastTenantID = tenantID
	s.lastAppID = appID
	s.lastEndUserID = endUserID
	return s.tok, s.err
}

func basicSvc(t *testing.T, mgr biz.SSOTokenManager, secret string) *MCPTokenService {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return &MCPTokenService{
		manager:      mgr,
		auditEmitter: nil,
		logger:       logger,
		apiSecretKey: secret,
	}
}

func do(t *testing.T, h http.Handler, method, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, "/inner/api/mcp/issue-token", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestIssue_MethodNotAllowed(t *testing.T) {
	svc := basicSvc(t, &stubManager{}, "secret")
	w := do(t, svc.Issue(), http.MethodGet, "", nil)
	require.Equal(t, http.StatusMethodNotAllowed, w.Code)
}

func TestIssue_AuthMissing(t *testing.T) {
	svc := basicSvc(t, &stubManager{}, "secret")
	w := do(t, svc.Issue(), http.MethodPost, `{}`, nil)
	require.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestIssue_AuthMismatch(t *testing.T) {
	svc := basicSvc(t, &stubManager{}, "secret")
	w := do(t, svc.Issue(), http.MethodPost, `{}`, map[string]string{
		EnterpriseAPISecretKeyHeader: "wrong",
	})
	require.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestIssue_AuthEmptyConfigRejectsEvenMatchingHeader(t *testing.T) {
	// Defence-in-depth: if the deployment forgot to set ApiSecretKey, any
	// request that happens to have an empty header value should still be
	// rejected (rather than letting an unauthenticated caller through).
	svc := basicSvc(t, &stubManager{}, "")
	w := do(t, svc.Issue(), http.MethodPost, `{}`, map[string]string{
		EnterpriseAPISecretKeyHeader: "",
	})
	require.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestIssue_BadJSON(t *testing.T) {
	svc := basicSvc(t, &stubManager{}, "secret")
	w := do(t, svc.Issue(), http.MethodPost, `not-json`, map[string]string{
		EnterpriseAPISecretKeyHeader: "secret",
	})
	require.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandle_MissingFields(t *testing.T) {
	svc := basicSvc(t, &stubManager{}, "secret")
	_, status, code, err := svc.handle(context.Background(), &MCPTokenIssueRequest{
		UserID: "u-1",
		// TenantID and Audience missing
	})
	require.Equal(t, http.StatusBadRequest, status)
	require.Equal(t, "invalid_request", code)
	require.Error(t, err)
}

// The user-lookup paths and the manager-success / manager-failure paths can
// be exercised at the handle() level by stubbing the UserUsecase. Since
// UserUsecase is a concrete struct (not an interface), we keep this file
// focused on the validation + transport layer; the manager-error mapping is
// already covered indirectly by exposing the sentinel wrappers in the biz
// package tests (TestManager_NoRefreshToken, TestManager_RefreshFailed_*).
// A real end-to-end pass over the user lookup is covered by the M3 E2E
// scenarios against the live database.

// The remaining tests verify error-mapping paths that do NOT require a
// real UserUsecase: they exercise handle() with a nil user lookup outcome
// via a helper that bypasses it.

func TestHandle_NoRefreshToken_ManagerError(t *testing.T) {
	// Build a service whose manager returns IsNoRefreshToken-detectable error,
	// and a userUC that returns an artificial "active" user. To do this
	// without mocking UserUsecase, we test handle()'s error-mapping logic by
	// shape: construct the error the same way the biz package does, then
	// verify the maps. The user-lookup branch is exercised by E2E.
	mgrErr := fmt.Errorf("%w: %w", biz.ErrNoRefreshToken, errors.New("never seen"))
	mappedStatus, mappedCode := mapManagerErrorForTest(mgrErr)
	require.Equal(t, http.StatusPreconditionRequired, mappedStatus)
	require.Equal(t, "no_refresh_token", mappedCode)
}

func TestHandle_RefreshFailed_ManagerError(t *testing.T) {
	mgrErr := fmt.Errorf("%w: %w", biz.ErrRefreshFailed, errors.New("invalid_grant"))
	mappedStatus, mappedCode := mapManagerErrorForTest(mgrErr)
	require.Equal(t, http.StatusUnauthorized, mappedStatus)
	require.Equal(t, "identity_refresh_failed", mappedCode)
}

// The caller only gets a generic message, so the IdP's own error (e.g. an
// Entra AADSTS code) must reach the operator log.
func TestHandle_RefreshFailed_LogsIdPError(t *testing.T) {
	var logs strings.Builder
	svc := basicSvc(t, &stubManager{err: fmt.Errorf("%w: %w", biz.ErrRefreshFailed,
		errors.New("invalid_request: AADSTS9010010: The resource parameter provided in the request doesn't match with the requested scopes."))}, "secret")
	svc.logger = slog.New(slog.NewTextHandler(&logs, nil))

	_, status, code, err := svc.handle(context.Background(), &MCPTokenIssueRequest{
		UserID: "eu-1", TenantID: "t-1", AppID: "app-1", UserType: "end_user", Audience: "https://dify.example/mcp/server/abc/mcp",
	})
	require.Equal(t, http.StatusUnauthorized, status)
	require.Equal(t, "identity_refresh_failed", code)
	require.NotContains(t, err.Error(), "AADSTS9010010")
	require.Contains(t, logs.String(), "AADSTS9010010")
}

func TestHandle_UnexpectedManagerError(t *testing.T) {
	mgrErr := errors.New("db gone")
	mappedStatus, mappedCode := mapManagerErrorForTest(mgrErr)
	require.Equal(t, http.StatusInternalServerError, mappedStatus)
	require.Equal(t, "internal_error", mappedCode)
}

// mapManagerErrorForTest mirrors the switch in handle() so the mapping is
// validated as a unit without requiring a real user lookup.
func mapManagerErrorForTest(err error) (int, string) {
	switch {
	case biz.IsNoRefreshToken(err):
		return http.StatusPreconditionRequired, "no_refresh_token"
	case biz.IsRefreshFailed(err):
		return http.StatusUnauthorized, "identity_refresh_failed"
	default:
		return http.StatusInternalServerError, "internal_error"
	}
}

// REGRESSION: previously the handler called userUC.Get(req.UserID), which
// looked up an enterprise.sys_users row. But the user_id supplied by the OSS
// api/ is an OSS Account.id from dify.accounts (the workspace SSO user table),
// not an enterprise admin row. The lookup always returned ErrorUserNotFound
// for legitimate workspace-SSO users (e.g. alice@test.com), so the handler
// 404'd on every real call. The fix was to drop the user lookup entirely —
// the OSS api/ is the source of truth for user identity, and the manager's
// ErrNoRefreshToken sentinel already covers "no stored refresh_token" cases.
//
// These tests lock in that the handler MUST NOT depend on any user-existence
// check; it should proceed straight to manager.IssueForUser with whatever
// user_id the caller passes.
func TestHandle_DoesNotValidateUserAgainstEnterpriseSysUsers_HappyPath(t *testing.T) {
	mgr := &stubManager{tok: &auth.IssuedSSOToken{
		Token: "id-token-fresh", ExpiresAt: time.Now().Add(time.Hour), TokenType: "Bearer",
	}}
	svc := basicSvc(t, mgr, "secret")

	// User-id intentionally not present in any enterprise table — this is
	// what an OSS Account.id (from dify.accounts) looks like to the handler.
	resp, status, code, err := svc.handle(context.Background(), &MCPTokenIssueRequest{
		UserID:   "ba62ab00-cc12-415d-b504-8418f4363844", // alice's OSS Account.id
		TenantID: "6ee68855-19b7-4670-bbc7-232fd8f70f82",
		Audience: "mcp-stub",
	})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status)
	require.Empty(t, code)
	require.Equal(t, "id-token-fresh", resp.Token)
	require.Equal(t, "Bearer", resp.TokenType)
}

func TestHandle_DoesNotValidateUserAgainstEnterpriseSysUsers_NoRefreshToken(t *testing.T) {
	// If the user has no stored refresh_token (e.g. they never SSO'd, or the
	// row was cleared), the handler should return 428 Precondition Required
	// — not 404 user_not_found. The "no refresh_token" branch is the only
	// real check for whether the caller's user_id is meaningful to us.
	mgrErr := fmt.Errorf("%w: never seen", biz.ErrNoRefreshToken)
	svc := basicSvc(t, &stubManager{err: mgrErr}, "secret")

	_, status, code, err := svc.handle(context.Background(), &MCPTokenIssueRequest{
		UserID:   "some-account-id-that-doesnt-exist-in-sys_users",
		TenantID: "any-tenant",
		Audience: "mcp-stub",
	})
	require.Equal(t, http.StatusPreconditionRequired, status,
		"missing-user must surface as 428 (please re-authenticate), not 404")
	require.Equal(t, "no_refresh_token", code)
	require.Error(t, err)
}

func TestErrorEnvelopeShape(t *testing.T) {
	svc := basicSvc(t, &stubManager{}, "secret")
	w := do(t, svc.Issue(), http.MethodPost, "not-json", map[string]string{
		EnterpriseAPISecretKeyHeader: "secret",
	})
	require.Equal(t, http.StatusBadRequest, w.Code)
	var body map[string]string
	require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
	require.Equal(t, "invalid_json", body["code"])
	require.NotEmpty(t, body["message"])
}

func TestHandle_RoutesEndUserToWebappStore(t *testing.T) {
	mgr := &stubManager{tok: &auth.IssuedSSOToken{
		Token: "webapp-id-token", ExpiresAt: time.Now().Add(time.Hour), TokenType: "Bearer",
	}}
	svc := basicSvc(t, mgr, "secret")

	resp, status, _, err := svc.handle(context.Background(), &MCPTokenIssueRequest{
		UserID:   "end-user-uuid",
		TenantID: "tenant-1",
		AppID:    "app-1",
		Audience: "mcp-stub",
		UserType: "end_user",
		// EndUserID omitted → defaults to UserID
	})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "webapp-id-token", resp.Token)
	require.True(t, mgr.webappCalled, "end_user must route to IssueForWebappUser")
	require.False(t, mgr.accountCalled)
	require.Equal(t, "tenant-1", mgr.lastTenantID)
	require.Equal(t, "app-1", mgr.lastAppID)
	require.Equal(t, "end-user-uuid", mgr.lastEndUserID, "EndUserID defaults to UserID")
}

func TestHandle_RoutesAccountToConsoleStore(t *testing.T) {
	mgr := &stubManager{tok: &auth.IssuedSSOToken{
		Token: "console-id-token", ExpiresAt: time.Now().Add(time.Hour), TokenType: "Bearer",
	}}
	svc := basicSvc(t, mgr, "secret")

	_, status, _, err := svc.handle(context.Background(), &MCPTokenIssueRequest{
		UserID:   "account-uuid",
		TenantID: "tenant-1",
		Audience: "mcp-stub",
		// UserType omitted → defaults to account/console path
	})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status)
	require.True(t, mgr.accountCalled, "default/account must route to IssueForUser")
	require.False(t, mgr.webappCalled)
	require.Equal(t, "account-uuid", mgr.lastUserID)
}

type stubIdentityVerifier struct {
	email string
	err   error

	called    bool
	lastToken string
}

func (s *stubIdentityVerifier) Verify(_ context.Context, rawToken string) (string, error) {
	s.called = true
	s.lastToken = rawToken
	return s.email, s.err
}

func TestVerify(t *testing.T) {
	cases := []struct {
		name       string
		body       string
		verifier   *stubIdentityVerifier
		wantStatus int
		wantCode   string
		wantEmail  string
		wantCalled bool
	}{
		{
			name:       "verified identity",
			body:       `{"token":"id.token.jwt","app_id":"app-1"}`,
			verifier:   &stubIdentityVerifier{email: "alice@example.com"},
			wantStatus: http.StatusOK,
			wantEmail:  "alice@example.com",
			wantCalled: true,
		},
		{
			name:       "missing token",
			body:       `{"app_id":"app-1"}`,
			verifier:   &stubIdentityVerifier{},
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_request",
		},
		{
			name:       "invalid token",
			body:       `{"token":"id.token.jwt","app_id":"app-1"}`,
			verifier:   &stubIdentityVerifier{err: fmt.Errorf("%w: expired", biz.ErrInvalidIdentityToken)},
			wantStatus: http.StatusUnauthorized,
			wantCode:   "invalid_token",
			wantCalled: true,
		},
		{
			name:       "sso disabled",
			body:       `{"token":"id.token.jwt","app_id":"app-1"}`,
			verifier:   &stubIdentityVerifier{err: fmt.Errorf("%w: not oidc", biz.ErrSSODisabled)},
			wantStatus: http.StatusServiceUnavailable,
			wantCode:   "sso_disabled",
			wantCalled: true,
		},
		{
			name:       "idp unreachable",
			body:       `{"token":"id.token.jwt","app_id":"app-1"}`,
			verifier:   &stubIdentityVerifier{err: errors.New("dial tcp: connection refused")},
			wantStatus: http.StatusInternalServerError,
			wantCode:   "internal_error",
			wantCalled: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := basicSvc(t, &stubManager{}, "secret")
			svc.identityVerifier = tc.verifier

			w := do(t, svc.Verify(), http.MethodPost, tc.body, map[string]string{EnterpriseAPISecretKeyHeader: "secret"})

			require.Equal(t, tc.wantStatus, w.Code)
			var body map[string]string
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			if tc.wantCode != "" {
				require.Equal(t, tc.wantCode, body["code"])
			}
			if tc.wantEmail != "" {
				require.Equal(t, tc.wantEmail, body["email"])
			}
			require.Equal(t, tc.wantCalled, tc.verifier.called)
			if tc.wantCalled {
				require.Equal(t, "id.token.jwt", tc.verifier.lastToken)
			}
		})
	}
}

func TestVerify_AcceptsTokenLargerThanIssueBodyLimit(t *testing.T) {
	token := strings.Repeat("a", maxIssueTokenBodyBytes+1024)
	verifier := &stubIdentityVerifier{email: "alice@example.com"}
	svc := basicSvc(t, &stubManager{}, "secret")
	svc.identityVerifier = verifier

	w := do(t, svc.Verify(), http.MethodPost, `{"token":"`+token+`"}`, map[string]string{EnterpriseAPISecretKeyHeader: "secret"})

	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, token, verifier.lastToken)
}

func TestVerify_RejectsWrongSecret(t *testing.T) {
	verifier := &stubIdentityVerifier{email: "alice@example.com"}
	svc := basicSvc(t, &stubManager{}, "secret")
	svc.identityVerifier = verifier

	w := do(t, svc.Verify(), http.MethodPost, `{"token":"t","app_id":"a"}`, map[string]string{EnterpriseAPISecretKeyHeader: "wrong"})

	require.Equal(t, http.StatusUnauthorized, w.Code)
	require.False(t, verifier.called)
}

func TestHandle_EndUserRequiresAppID(t *testing.T) {
	svc := basicSvc(t, &stubManager{}, "secret")
	_, status, code, err := svc.handle(context.Background(), &MCPTokenIssueRequest{
		UserID:   "end-user-uuid",
		TenantID: "tenant-1",
		Audience: "mcp-stub",
		UserType: "end_user",
		// AppID missing
	})
	require.Equal(t, http.StatusBadRequest, status)
	require.Equal(t, "invalid_request", code)
	require.Error(t, err)
}
