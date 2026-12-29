package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/biz"
	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/sandboxpod"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway-conf/v1"
)

const testSecretKey = "test-secret-key"

// mockDiscoverer is a test double for sandboxpod.Resolver.
type mockDiscoverer struct {
	ip        string
	err       error
	ids       []string
	keepAlive func(ctx context.Context, maxInterval time.Duration) func()
}

func (m *mockDiscoverer) EnsureAwake(_ context.Context, sandboxID string) (sandboxpod.ResolvedPod, error) {
	m.ids = append(m.ids, sandboxID)
	if m.err != nil {
		return sandboxpod.ResolvedPod{}, m.err
	}
	return sandboxpod.ResolvedPod{Host: m.ip, KeepAlive: m.keepAlive}, nil
}

func newTestProxy(d sandboxpod.Resolver) *ProxyRouter {
	return &ProxyRouter{
		discoverer: d,
		secretKey:  testSecretKey,
		logger:     slog.Default(),
	}
}

func TestProxyServeHTTP_AuthValidation(t *testing.T) {
	p := newTestProxy(&mockDiscoverer{ip: "1.2.3.4"})

	tests := []struct {
		name   string
		apiKey string
		code   int
	}{
		{"missing key", "", http.StatusUnauthorized},
		{"wrong key", "bad-key", http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/proxy/healthz", nil)
			if tt.apiKey != "" {
				req.Header.Set(proxyHeaderInnerAPIKey, tt.apiKey)
			}
			req.Header.Set(headerSandboxID, "sb-1")
			w := httptest.NewRecorder()
			p.ServeHTTP(w, req)
			if w.Code != tt.code {
				t.Errorf("got status %d, want %d", w.Code, tt.code)
			}
			if ct := w.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", ct)
			}
		})
	}
}

func TestProxyServeHTTP_HeaderValidation(t *testing.T) {
	p := newTestProxy(&mockDiscoverer{ip: "1.2.3.4"})

	tests := []struct {
		name      string
		sandboxID string
		port      string
		code      int
	}{
		{"missing sandbox ID", "", "", http.StatusBadRequest},
		{"port zero", "sb-1", "0", http.StatusBadRequest},
		{"port negative", "sb-1", "-1", http.StatusBadRequest},
		{"port too large", "sb-1", "99999", http.StatusBadRequest},
		{"port non-numeric", "sb-1", "abc", http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/proxy/healthz", nil)
			req.Header.Set(proxyHeaderInnerAPIKey, testSecretKey)
			if tt.sandboxID != "" {
				req.Header.Set(headerSandboxID, tt.sandboxID)
			}
			if tt.port != "" {
				req.Header.Set(headerSandboxPort, tt.port)
			}
			w := httptest.NewRecorder()
			p.ServeHTTP(w, req)
			if w.Code != tt.code {
				t.Errorf("got status %d, want %d", w.Code, tt.code)
			}
		})
	}
}

func TestProxyServeHTTP_ResolutionFailure(t *testing.T) {
	type resolutionCase struct {
		name          string
		err           error
		code          int
		wantReason    string
		wantSubReason string
	}
	cases := []resolutionCase{
		{"absent", biz.ErrSandboxNotFound("sb-missing"), http.StatusNotFound, "NOT_FOUND", ""},
		{"generic unavailable", fmt.Errorf("archive storage unavailable"), http.StatusServiceUnavailable, "SANDBOX_UNAVAILABLE", ""},
	}
	for _, sub := range []struct{ name, msg, reason string }{
		{"cold capacity exhausted", "busy", biz.SubReasonColdCapacityExhausted},
		{"lock timeout", "locked", biz.SubReasonLockTimeout},
		{"cold storage error", "io failed", biz.SubReasonColdStorageError},
		{"restore failed", "corrupt", biz.SubReasonRestoreFailed},
	} {
		cases = append(cases, resolutionCase{
			name: sub.name,
			err: kratoserrors.ServiceUnavailable("sandbox_unavailable", sub.msg).WithMetadata(map[string]string{
				"sub_reason": sub.reason,
			}),
			code:          http.StatusServiceUnavailable,
			wantReason:    "SANDBOX_UNAVAILABLE",
			wantSubReason: sub.reason,
		})
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			p := newTestProxy(&mockDiscoverer{err: tt.err})
			req := httptest.NewRequest(http.MethodGet, "/proxy/healthz", nil)
			req.Header.Set(proxyHeaderInnerAPIKey, testSecretKey)
			req.Header.Set(headerSandboxID, "sb-missing")
			w := httptest.NewRecorder()
			p.ServeHTTP(w, req)
			if w.Code != tt.code {
				t.Fatalf("got status %d, want %d", w.Code, tt.code)
			}
			if ct := w.Header().Get("Content-Type"); ct != "application/json" {
				t.Fatalf("Content-Type = %q, want application/json", ct)
			}
			var body proxyErrorResponse
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("unmarshal proxy error body %q: %v", w.Body.String(), err)
			}
			if body.Reason != tt.wantReason {
				t.Errorf("reason = %q, want %q", body.Reason, tt.wantReason)
			}
			if body.SubReason != tt.wantSubReason {
				t.Errorf("sub_reason = %q, want %q", body.SubReason, tt.wantSubReason)
			}
			var raw map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
				t.Fatalf("unmarshal raw JSON %q: %v", w.Body.String(), err)
			}
			gotRawSub, hasSubKey := raw["sub_reason"]
			if tt.wantSubReason == "" {
				if hasSubKey {
					t.Errorf("expected sub_reason key to be omitted on wire, got %v", gotRawSub)
				}
			} else if !hasSubKey || gotRawSub != tt.wantSubReason {
				t.Errorf("wire sub_reason = %v (present=%v), want %q", gotRawSub, hasSubKey, tt.wantSubReason)
			}
		})
	}
}

func TestProxyServeHTTP_ReservesRuntimeStateEndpoints(t *testing.T) {
	resolver := &mockDiscoverer{}
	p := newTestProxy(resolver)
	for _, endpoint := range []string{"/proxy/v1/state/save", "/proxy/v1/state/restore"} {
		t.Run(endpoint, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, endpoint, nil)
			req.Header.Set(proxyHeaderInnerAPIKey, testSecretKey)
			req.Header.Set(headerSandboxID, "sbx-0123456789abcdef")
			w := httptest.NewRecorder()
			p.ServeHTTP(w, req)
			if w.Code != http.StatusForbidden {
				t.Fatalf("got status %d, want 403", w.Code)
			}
		})
	}
	if len(resolver.ids) != 0 {
		t.Fatalf("state routes attempted to resolve a Pod: %v", resolver.ids)
	}
}

func TestProxyServeHTTP_ForwardRequest(t *testing.T) {
	// Start a fake upstream that echoes request details back.
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Upstream-Path", r.URL.Path)
		w.Header().Set("X-Upstream-Query", r.URL.RawQuery)
		// Verify gateway headers are stripped.
		if r.Header.Get(headerSandboxID) != "" {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, "X-Sandbox-ID should be stripped")
			return
		}
		if r.Header.Get(proxyHeaderInnerAPIKey) != "" {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, "X-Inner-Api-Key should be stripped")
			return
		}
		if r.Header.Get(headerSandboxPort) != "" {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, "X-Sandbox-Port should be stripped")
			return
		}
		body, _ := io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
		w.Write(body)
	}))
	defer upstream.Close()

	// Extract host and port from the test server URL.
	host, port, err := net.SplitHostPort(strings.TrimPrefix(upstream.URL, "http://"))
	if err != nil {
		t.Fatalf("failed to parse upstream URL %q: %v", upstream.URL, err)
	}

	const sandboxID = "sbx-0123456789abcdef"
	var keepAliveStarted, keepAliveStopped int
	resolver := &mockDiscoverer{
		ip: host,
		keepAlive: func(context.Context, time.Duration) func() {
			keepAliveStarted++
			return func() { keepAliveStopped++ }
		},
	}
	p := newTestProxy(resolver)

	tests := []struct {
		name      string
		method    string
		path      string
		query     string
		body      string
		wantPath  string
		wantQuery string
	}{
		{
			name:     "GET with path stripping",
			method:   http.MethodGet,
			path:     "/proxy/healthz",
			wantPath: "/healthz",
		},
		{
			name:      "GET with query string",
			method:    http.MethodGet,
			path:      "/proxy/download/data.csv",
			query:     "format=raw",
			wantPath:  "/download/data.csv",
			wantQuery: "format=raw",
		},
		{
			name:     "POST body forwarded",
			method:   http.MethodPost,
			path:     "/proxy/upload",
			body:     "file-content-here",
			wantPath: "/upload",
		},
		{
			name:     "nested path",
			method:   http.MethodGet,
			path:     "/proxy/list/workspace/subdir",
			wantPath: "/list/workspace/subdir",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := tt.path
			if tt.query != "" {
				target += "?" + tt.query
			}
			var bodyReader io.Reader
			if tt.body != "" {
				bodyReader = strings.NewReader(tt.body)
			}
			req := httptest.NewRequest(tt.method, target, bodyReader)
			req.Header.Set(proxyHeaderInnerAPIKey, testSecretKey)
			req.Header.Set(headerSandboxID, sandboxID)
			req.Header.Set(headerSandboxPort, port)
			w := httptest.NewRecorder()
			p.ServeHTTP(w, req)

			if w.Code != http.StatusOK {
				t.Fatalf("got status %d, want 200; body: %s", w.Code, w.Body.String())
			}
			if got := w.Header().Get("X-Upstream-Path"); got != tt.wantPath {
				t.Errorf("upstream path = %q, want %q", got, tt.wantPath)
			}
			if tt.wantQuery != "" {
				if got := w.Header().Get("X-Upstream-Query"); got != tt.wantQuery {
					t.Errorf("upstream query = %q, want %q", got, tt.wantQuery)
				}
			}
			if tt.body != "" {
				if got := w.Body.String(); got != tt.body {
					t.Errorf("response body = %q, want %q", got, tt.body)
				}
			}
		})
	}
	if len(resolver.ids) != len(tests) {
		t.Fatalf("resolved IDs = %v, want one per request", resolver.ids)
	}
	if keepAliveStarted != len(tests) || keepAliveStopped != len(tests) {
		t.Fatalf("keepAlive started=%d stopped=%d, want %d/%d", keepAliveStarted, keepAliveStopped, len(tests), len(tests))
	}
	for _, id := range resolver.ids {
		if id != sandboxID {
			t.Fatalf("resolved ID = %q, want %q", id, sandboxID)
		}
	}
}

func TestProxyServeHTTP_RuntimeAuth(t *testing.T) {
	// Upstream echoes the Authorization header it received.
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Upstream-Authorization", r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	host, portStr, err := net.SplitHostPort(strings.TrimPrefix(upstream.URL, "http://"))
	if err != nil {
		t.Fatalf("failed to parse upstream URL %q: %v", upstream.URL, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("failed to parse upstream port %q: %v", portStr, err)
	}
	otherPort := 5004
	if otherPort == port {
		otherPort = 5005
	}

	tests := []struct {
		name        string
		runtimePort int
		token       string
		portHeader  string
		clientAuth  string
		connection  string
		wantAuth    string
	}{
		{"configured runtime port by default", port, "runtime-token", "", "", "", "Bearer runtime-token"},
		{"configured runtime port explicitly", port, "runtime-token", strconv.Itoa(port), "Bearer caller-token", "", "Bearer runtime-token"},
		{"hop-by-hop header cannot remove runtime token", port, "runtime-token", "", "Bearer caller-token", "Authorization", "Bearer runtime-token"},
		{"other port preserves caller auth", otherPort, "runtime-token", strconv.Itoa(port), "Bearer caller-token", "", "Bearer caller-token"},
		{"other port receives no injected credential", otherPort, "runtime-token", strconv.Itoa(port), "", "", ""},
		{"unset token does not inject auth", port, "", "", "", "", ""},
		{"unset token preserves caller auth", port, "", "", "Bearer caller-token", "", "Bearer caller-token"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := NewProxyRouter(nil, &conf.Server{
				SandboxGateway: &conf.Server_SandboxGateway{
					InnerApiSecretKey: testSecretKey,
					Runtime: &conf.Server_Runtime{
						Port:      int32(tt.runtimePort),
						AuthToken: tt.token,
					},
				},
			}, slog.Default())
			p.discoverer = &mockDiscoverer{ip: host}

			req := httptest.NewRequest(http.MethodGet, "/proxy/v1/jobs", nil)
			req.Header.Set(proxyHeaderInnerAPIKey, testSecretKey)
			req.Header.Set(headerSandboxID, "sb-1")
			if tt.portHeader != "" {
				req.Header.Set(headerSandboxPort, tt.portHeader)
			}
			if tt.clientAuth != "" {
				req.Header.Set("Authorization", tt.clientAuth)
			}
			if tt.connection != "" {
				req.Header.Set("Connection", tt.connection)
			}
			w := httptest.NewRecorder()
			p.ServeHTTP(w, req)

			if w.Code != http.StatusOK {
				t.Fatalf("got status %d, want 200; body: %s", w.Code, w.Body.String())
			}
			if got := w.Header().Get("X-Upstream-Authorization"); got != tt.wantAuth {
				t.Errorf("upstream Authorization = %q, want %q", got, tt.wantAuth)
			}
		})
	}
}

func TestProxyServeHTTP_UpstreamError(t *testing.T) {
	// Point the proxy at a listener that immediately closes connections.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to create listener: %v", err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	ln.Close() // close immediately so connections are refused

	p := newTestProxy(&mockDiscoverer{ip: "127.0.0.1"})

	req := httptest.NewRequest(http.MethodGet, "/proxy/healthz", nil)
	req.Header.Set(proxyHeaderInnerAPIKey, testSecretKey)
	req.Header.Set(headerSandboxID, "sb-1")
	req.Header.Set(headerSandboxPort, port)
	w := httptest.NewRecorder()
	p.ServeHTTP(w, req)

	if w.Code != http.StatusBadGateway {
		t.Errorf("got status %d, want %d", w.Code, http.StatusBadGateway)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if !strings.Contains(w.Body.String(), "BAD_GATEWAY") {
		t.Errorf("body should contain BAD_GATEWAY, got: %s", w.Body.String())
	}
}
