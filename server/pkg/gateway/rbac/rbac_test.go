package rbac

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
)

type stubChecker struct {
	resp   *innerCheckResponse
	status int
	err    error
	req    innerCheckRequest
}

func (s *stubChecker) Check(_ context.Context, req innerCheckRequest) (*innerCheckResponse, int, error) {
	s.req = req
	return s.resp, s.status, s.err
}

type nextHandler func(http.ResponseWriter, *http.Request) error

func (h nextHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) error {
	return h(w, r)
}

func TestMiddlewareServeHTTPAllowsRequest(t *testing.T) {
	token := mustToken(t, "user-123")
	m := &Middleware{
		Action:       "app_view_layout",
		ResourceType: "app",
		ResourceID:   "app-123",
		checker: &stubChecker{
			resp:   &innerCheckResponse{Allowed: true},
			status: http.StatusOK,
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/console/api/apps/app-123", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	called := false

	err := m.ServeHTTP(rec, req, nextHandler(func(w http.ResponseWriter, r *http.Request) error {
		called = true
		return nil
	}))
	if err != nil {
		t.Fatalf("ServeHTTP() error = %v", err)
	}
	if !called {
		t.Fatal("next handler not called")
	}
}

func TestMiddlewareServeHTTPForbidsDeniedRequest(t *testing.T) {
	token := mustToken(t, "user-123")
	checker := &stubChecker{
		resp:   &innerCheckResponse{Allowed: false, Reason: "no matching role"},
		status: http.StatusOK,
	}
	m := &Middleware{
		Action:       "workspace_role_manage",
		ResourceType: "",
		checker:      checker,
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/dashboard/api/rbac/roles", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	err := m.ServeHTTP(rec, req, nextHandler(func(w http.ResponseWriter, r *http.Request) error {
		t.Fatal("next handler should not be called")
		return nil
	}))
	if err != nil {
		t.Fatalf("ServeHTTP() error = %v", err)
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
	if checker.req.AccountID != "user-123" {
		t.Fatalf("account_id = %q, want %q", checker.req.AccountID, "user-123")
	}
	if checker.req.Scene != "workspace_role_manage" {
		t.Fatalf("scene = %q, want %q", checker.req.Scene, "workspace_role_manage")
	}
}

func TestMiddlewareServeHTTPRejectsMissingToken(t *testing.T) {
	m := &Middleware{
		Action:  "app_delete",
		checker: &stubChecker{resp: &innerCheckResponse{Allowed: true}, status: http.StatusOK},
	}

	req := httptest.NewRequest(http.MethodDelete, "/console/api/apps/app-123", nil)
	rec := httptest.NewRecorder()

	err := m.ServeHTTP(rec, req, nextHandler(func(w http.ResponseWriter, r *http.Request) error {
		t.Fatal("next handler should not be called")
		return nil
	}))
	if err != nil {
		t.Fatalf("ServeHTTP() error = %v", err)
	}
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestMiddlewareUnmarshalCaddyfile(t *testing.T) {
	d := caddyfile.NewTestDispenser(`dify_rbac app_delete app {re.app.1}`)
	var m Middleware
	if err := m.UnmarshalCaddyfile(d); err != nil {
		t.Fatalf("UnmarshalCaddyfile() error = %v", err)
	}
	if m.Action != "app_delete" || m.ResourceType != "app" || m.ResourceID != "{re.app.1}" {
		t.Fatalf("parsed middleware = %+v", m)
	}
}

func TestHTTPCheckerCheck(t *testing.T) {
	var got innerCheckRequest
	h := &httpChecker{
		url:       "http://rbac-inner.local/check-access",
		apiSecret: "inner-secret",
		client: &http.Client{
			Timeout: time.Second,
			Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("Enterprise-Api-Secret-Key") != "inner-secret" {
					t.Fatalf("api secret header missing")
				}
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Fatalf("decode body: %v", err)
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"allowed":true}`)),
				}, nil
			}),
		},
	}
	resp, status, err := h.Check(context.Background(), innerCheckRequest{
		AccountID:    "user-123",
		Scene:        "app_view_layout",
		ResourceType: "app",
		ResourceID:   "app-123",
	})
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if status != http.StatusOK || resp == nil || !resp.Allowed {
		t.Fatalf("Check() = %#v, %d", resp, status)
	}
	if got.AccountID != "user-123" || got.ResourceID != "app-123" {
		t.Fatalf("request = %+v", got)
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestProvisionUsesEnvironment(t *testing.T) {
	t.Setenv(envRBACInnerCheckURL, "http://example.com/check")
	t.Setenv(envRBACInnerAPIKey, "secret")
	m := &Middleware{Action: "app_view_layout"}
	var ctx caddy.Context
	if err := m.Provision(ctx); err != nil {
		t.Fatalf("Provision() error = %v", err)
	}
	if m.checker == nil {
		t.Fatal("checker not initialized")
	}
}

func mustToken(t *testing.T, userID string) string {
	t.Helper()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"user_id":"` + userID + `","exp":1750157241,"iss":"SELF_HOSTED","sub":"Console API Passport"}`))
	return header + "." + payload + ".dummy"
}

func TestExtractAccessTokenFromCookie(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "__Host-access_token", Value: "cookie-token"})
	got := extractAccessToken(req)
	if got != "cookie-token" {
		t.Fatalf("token = %q, want %q", got, "cookie-token")
	}
}

func TestExtractAccessTokenFromAuthorizationMatchesAuditBehavior(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer header-token")
	if got := extractAccessToken(req); got != "header-token" {
		t.Fatalf("token = %q, want %q", got, "header-token")
	}

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Token header-token")
	if got := extractAccessToken(req); got != "" {
		t.Fatalf("token = %q, want empty string", got)
	}
}
