package resourcegroup

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/resource-group/enforcement"
)

type stubRequestResolver struct {
	resolved *RequestResolution
	err      error
}

func (s stubRequestResolver) Resolve(context.Context, enforcement.ExtractedIdentity) (*RequestResolution, error) {
	return s.resolved, s.err
}

type nextHandler func(http.ResponseWriter, *http.Request) error

func (h nextHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) error {
	return h(w, r)
}

type stubReleaseResolver struct {
	stubRequestResolver
	releaseCalls int
	released     *enforcement.RequestAdmission
	releaseErr   error
}

func (s *stubReleaseResolver) Resolve(ctx context.Context, identity enforcement.ExtractedIdentity) (*RequestResolution, error) {
	return s.stubRequestResolver.Resolve(ctx, identity)
}

func (s *stubReleaseResolver) ReleaseAdmission(_ context.Context, admission *enforcement.RequestAdmission) error {
	s.releaseCalls++
	s.released = admission
	return s.releaseErr
}

func (s *stubReleaseResolver) Close() {}

func newTestMiddleware(resolved *RequestResolution, err error) (*Middleware, *stubReleaseResolver) {
	client := &stubReleaseResolver{stubRequestResolver: stubRequestResolver{resolved: resolved, err: err}}
	return &Middleware{resolver: client, client: client, logger: slogDiscard()}, client
}

func TestMiddlewareServeHTTPReturnsServiceUnavailableOnResolveError(t *testing.T) {
	m := &Middleware{
		resolver: stubRequestResolver{err: errors.New("boom")},
		logger:   slogDiscard(),
	}
	req := httptest.NewRequest(http.MethodPost, "/api/chat-messages", nil)
	req.Header.Set("X-App-Code", "code-123")
	rec := httptest.NewRecorder()
	called := false

	err := m.ServeHTTP(rec, req, nextHandler(func(w http.ResponseWriter, r *http.Request) error {
		called = true
		return nil
	}))
	if err != nil {
		t.Fatalf("ServeHTTP() error = %v", err)
	}
	if called {
		t.Fatal("next handler called for failed resolve")
	}
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
}

// A request that carries no app identity must reach the next handler without the
// resolver being consulted. The resolver here fails on every call, so a 503 would
// mean the middleware asked it about traffic that is none of its business.
func TestMiddlewareServeHTTPSkipsIrrelevantRequests(t *testing.T) {
	m := &Middleware{
		resolver: stubRequestResolver{err: errors.New("boom")},
		logger:   slogDiscard(),
	}
	req := httptest.NewRequest(http.MethodGet, "/console/api/workspaces/current", nil)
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
		t.Fatal("next handler not called for irrelevant request")
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
}

func slogDiscard() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestMiddlewareServeHTTPBlocksOnEnterpriseAdmissionDecision(t *testing.T) {
	m, client := newTestMiddleware(&RequestResolution{AppID: "app-123", Blocked: true, BlockGroupID: "group-1", BlockReason: "rpm", Groups: []enforcement.ResolvedGroup{{ID: "group-1"}}}, nil)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat-messages", nil)
	req.Header.Set("Authorization", "Bearer token")
	rec := httptest.NewRecorder()
	called := false

	err := m.ServeHTTP(rec, req, nextHandler(func(w http.ResponseWriter, r *http.Request) error {
		called = true
		return nil
	}))
	if err != nil {
		t.Fatalf("ServeHTTP() error = %v", err)
	}
	if called {
		t.Fatal("next handler called for blocked request")
	}
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusTooManyRequests)
	}
	if got := rec.Header().Get("X-RateLimit-Group"); got != "group-1" {
		t.Fatalf("X-RateLimit-Group = %q, want %q", got, "group-1")
	}
	if got := rec.Header().Get("X-RateLimit-Reason"); got != "rpm_exceeded" {
		t.Fatalf("X-RateLimit-Reason = %q, want %q", got, "rpm_exceeded")
	}
	if client.releaseCalls != 0 {
		t.Fatalf("ReleaseAdmission() calls = %d, want 0 for blocked request", client.releaseCalls)
	}
}

func TestMiddlewareServeHTTPAllowsRequestWhenEnterpriseAdmits(t *testing.T) {
	admission := &enforcement.RequestAdmission{Marker: "marker-1", ConcurrencyGroupIDs: []string{"group-1"}}
	m, client := newTestMiddleware(&RequestResolution{AppID: "app-123", Admission: admission, Groups: []enforcement.ResolvedGroup{{ID: "group-1"}}}, nil)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat-messages", nil)
	req.Header.Set("Authorization", "Bearer token")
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
		t.Fatal("next handler not called for admitted request")
	}
	if client.releaseCalls != 1 {
		t.Fatalf("ReleaseAdmission() calls = %d, want 1", client.releaseCalls)
	}
	if client.released == nil || client.released.Marker != "marker-1" {
		t.Fatalf("ReleaseAdmission() admission = %#v, want marker-1", client.released)
	}
}

func TestMiddlewareServeHTTPLogsReleaseFailureAndContinues(t *testing.T) {
	m, client := newTestMiddleware(&RequestResolution{AppID: "app-123", Admission: &enforcement.RequestAdmission{Marker: "marker-1", ConcurrencyGroupIDs: []string{"group-1"}}}, nil)
	client.releaseErr = errors.New("release failed")
	req := httptest.NewRequest(http.MethodPost, "/v1/chat-messages", nil)
	req.Header.Set("Authorization", "Bearer token")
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
		t.Fatal("next handler not called when release fails")
	}
	if client.releaseCalls != 1 {
		t.Fatalf("ReleaseAdmission() calls = %d, want 1", client.releaseCalls)
	}
}

func TestMiddlewareServeHTTPBlocksOnReachedTokenQuota(t *testing.T) {
	m := &Middleware{
		resolver: stubRequestResolver{resolved: &RequestResolution{AppID: "app-123", Blocked: true, BlockGroupID: "group-1", BlockReason: "token", Groups: []enforcement.ResolvedGroup{{ID: "group-1"}}}},
		logger:   slogDiscard(),
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/chat-messages", nil)
	req.Header.Set("Authorization", "Bearer token")
	rec := httptest.NewRecorder()
	called := false

	err := m.ServeHTTP(rec, req, nextHandler(func(w http.ResponseWriter, r *http.Request) error {
		called = true
		return nil
	}))
	if err != nil {
		t.Fatalf("ServeHTTP() error = %v", err)
	}
	if called {
		t.Fatal("next handler called for blocked token quota request")
	}
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusTooManyRequests)
	}
	if got := rec.Header().Get("X-RateLimit-Group"); got != "group-1" {
		t.Fatalf("X-RateLimit-Group = %q, want %q", got, "group-1")
	}
	if got := rec.Header().Get("X-RateLimit-Reason"); got != "token_exceeded" {
		t.Fatalf("X-RateLimit-Reason = %q, want %q", got, "token_exceeded")
	}
}
