package workflow_deployment_patch

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
)

type nextHandler func(http.ResponseWriter, *http.Request) error

func (h nextHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) error {
	return h(w, r)
}

func TestMatchWorkflowList(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		appID  string
		match  bool
	}{
		{name: "workflow list", method: http.MethodGet, path: "/console/api/apps/app-1/workflows", appID: "app-1", match: true},
		{name: "query is allowed", method: http.MethodGet, path: "/console/api/apps/app-1/workflows?page=1", appID: "app-1", match: true},
		{name: "wrong method", method: http.MethodPost, path: "/console/api/apps/app-1/workflows", match: false},
		{name: "trailing slash", method: http.MethodGet, path: "/console/api/apps/app-1/workflows/", match: false},
		{name: "child path", method: http.MethodGet, path: "/console/api/apps/app-1/workflows/workflow-1", match: false},
		{name: "wrong resource", method: http.MethodGet, path: "/console/api/apps/app-1/datasets", match: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest(test.method, test.path, nil)
			appID, matched := matchWorkflowList(req)
			if matched != test.match || appID != test.appID {
				t.Fatalf("matchWorkflowList() = (%q, %t), want (%q, %t)", appID, matched, test.appID, test.match)
			}
		})
	}
}

func TestMiddlewarePatchesWorkflowList(t *testing.T) {
	var gotRequest batchGetRequest
	var gotHeaders http.Header
	middleware := testMiddleware(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s, want POST", r.Method)
		}
		if r.URL.Path != "/inner/api/app-deploy/apps/app-1/workflows/source-version-deployments:batchGet" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		gotHeaders = r.Header.Clone()
		if err := json.NewDecoder(r.Body).Decode(&gotRequest); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		_, _ = io.WriteString(w, `{"items":[{"sourceVersionId":"workflow-1","environments":[{"id":"env-1","name":"Production"}]},{"sourceVersionId":"workflow-2","environments":[]}]}`)
	}))

	req := httptest.NewRequest(http.MethodGet, "/console/api/apps/app-1/workflows?page=1", nil)
	req.Header.Set("Authorization", "Bearer user-token")
	req.Header.Set("Cookie", "access_token=user-token")
	req.Header.Set("X-CSRF-Token", "csrf-token")
	req.Header.Set("If-Modified-Since", "Mon, 20 Jul 2026 00:00:00 GMT")
	req.Header.Set("If-None-Match", `"workflow-list"`)
	rec := httptest.NewRecorder()
	err := middleware.ServeHTTP(rec, req, nextHandler(func(w http.ResponseWriter, r *http.Request) error {
		if r.Header.Get("If-Modified-Since") != "" || r.Header.Get("If-None-Match") != "" {
			t.Fatal("conditional request headers reached Dify")
		}
		w.Header().Set("Content-Type", "application/json")
		_, err := io.WriteString(w, `{"items":[{"id":"workflow-1","name":"first","unknown":{"preserved":true}},{"id":"workflow-2","name":"second"}],"page":1,"has_more":false,"unknown_top":"preserved"}`)
		return err
	}))
	if err != nil {
		t.Fatalf("ServeHTTP() error = %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if gotHeaders.Get(enterpriseSecretKeyHeader) != "inner-secret" {
		t.Fatalf("inner secret = %q", gotHeaders.Get(enterpriseSecretKeyHeader))
	}
	if gotHeaders.Get("Content-Type") != "application/json" {
		t.Fatalf("content type = %q", gotHeaders.Get("Content-Type"))
	}
	for _, header := range []string{"Authorization", "Cookie", "X-CSRF-Token"} {
		if gotHeaders.Get(header) != "" {
			t.Fatalf("Enterprise request leaked %s", header)
		}
	}
	if got := strings.Join(gotRequest.SourceVersionIDs, ","); got != "workflow-1,workflow-2" {
		t.Fatalf("source version ids = %q", got)
	}

	var response map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if string(response["unknown_top"]) != `"preserved"` || string(response["has_more"]) != "false" {
		t.Fatalf("unknown top-level fields were not preserved: %s", rec.Body.String())
	}
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(response["items"], &items); err != nil {
		t.Fatalf("decode items: %v", err)
	}
	if string(items[0]["unknown"]) != `{"preserved":true}` {
		t.Fatalf("unknown item field was not preserved: %s", items[0]["unknown"])
	}
	if string(items[0]["environments"]) != `[{"id":"env-1","name":"Production"}]` {
		t.Fatalf("first environments = %s", items[0]["environments"])
	}
	if string(items[1]["environments"]) != "[]" {
		t.Fatalf("second environments = %s", items[1]["environments"])
	}
}

func TestMiddlewareRelaysDifyNonOKWithoutEnterpriseCall(t *testing.T) {
	enterpriseCalls := 0
	middleware := testMiddleware(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		enterpriseCalls++
	}))
	rec := httptest.NewRecorder()
	err := middleware.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/console/api/apps/app-1/workflows", nil), nextHandler(func(w http.ResponseWriter, _ *http.Request) error {
		w.Header().Set("X-Dify-Header", "kept")
		w.WriteHeader(http.StatusForbidden)
		_, err := io.WriteString(w, `{"code":"forbidden"}`)
		return err
	}))
	if err != nil {
		t.Fatalf("ServeHTTP() error = %v", err)
	}
	if enterpriseCalls != 0 {
		t.Fatalf("Enterprise calls = %d, want 0", enterpriseCalls)
	}
	if rec.Code != http.StatusForbidden || rec.Body.String() != `{"code":"forbidden"}` || rec.Header().Get("X-Dify-Header") != "kept" {
		t.Fatalf("Dify response was not relayed: status=%d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
}

func TestMiddlewareDoesNotQueryEnterpriseForEmptyWorkflowList(t *testing.T) {
	enterpriseCalls := 0
	middleware := testMiddleware(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		enterpriseCalls++
	}))
	rec := httptest.NewRecorder()
	err := middleware.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/console/api/apps/app-1/workflows", nil), nextHandler(func(w http.ResponseWriter, _ *http.Request) error {
		_, err := io.WriteString(w, `{"items":[],"page":1,"limit":10,"has_more":false}`)
		return err
	}))
	if err != nil {
		t.Fatalf("ServeHTTP() error = %v", err)
	}
	if enterpriseCalls != 0 {
		t.Fatalf("Enterprise calls = %d, want 0", enterpriseCalls)
	}
	if rec.Body.String() != `{"items":[],"page":1,"limit":10,"has_more":false}` {
		t.Fatalf("response = %s", rec.Body.String())
	}
}

func TestMiddlewareNormalizesMissingEnvironments(t *testing.T) {
	middleware := testMiddleware(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"items":[{"sourceVersionId":"workflow-1"}]}`)
	}))
	rec := httptest.NewRecorder()
	err := middleware.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/console/api/apps/app-1/workflows", nil), workflowListNext())
	if err != nil {
		t.Fatalf("ServeHTTP() error = %v", err)
	}
	var response struct {
		Items []struct {
			Environments json.RawMessage `json:"environments"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response.Items) != 1 || string(response.Items[0].Environments) != "[]" {
		t.Fatalf("environments = %s, want []", response.Items[0].Environments)
	}
}

func TestMiddlewareRejectsEnterpriseFailure(t *testing.T) {
	middleware := testMiddleware(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	rec := httptest.NewRecorder()
	err := middleware.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/console/api/apps/app-1/workflows", nil), workflowListNext())
	if err == nil {
		t.Fatal("ServeHTTP() error = nil, want Enterprise failure")
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("response should not be relayed on Enterprise failure, got %d", rec.Code)
	}
}

func TestMiddlewareRewritesResponseHeadersAfterGzipPatch(t *testing.T) {
	middleware := testMiddleware(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"items":[{"sourceVersionId":"workflow-1","environments":[]}]}`)
	}))
	compressed := gzipBytes(t, []byte(`{"items":[{"id":"workflow-1"}],"page":1}`))
	rec := httptest.NewRecorder()
	err := middleware.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/console/api/apps/app-1/workflows", nil), nextHandler(func(w http.ResponseWriter, _ *http.Request) error {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Length", "123")
		w.Header().Set("Content-MD5", "old-md5")
		w.Header().Set("Digest", "sha-256=old")
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("ETag", `"old"`)
		w.Header().Set("Last-Modified", "Mon, 20 Jul 2026 00:00:00 GMT")
		w.Header().Set("Expires", "Tue, 21 Jul 2026 00:00:00 GMT")
		w.Header().Set("Cache-Control", "public, max-age=300")
		_, err := w.Write(compressed)
		return err
	}))
	if err != nil {
		t.Fatalf("ServeHTTP() error = %v", err)
	}
	for _, header := range []string{"Content-Encoding", "Content-MD5", "Digest", "Accept-Ranges", "ETag", "Last-Modified", "Expires"} {
		if rec.Header().Get(header) != "" {
			t.Fatalf("stale %s header remains: %v", header, rec.Header())
		}
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("stale response headers remain: %v", rec.Header())
	}
	if rec.Header().Get("Content-Length") != strconv.Itoa(rec.Body.Len()) {
		t.Fatalf("content length = %q, body len = %d", rec.Header().Get("Content-Length"), rec.Body.Len())
	}
	if !json.Valid(rec.Body.Bytes()) {
		t.Fatalf("patched body is not JSON: %q", rec.Body.String())
	}
}

func TestProvision(t *testing.T) {
	tests := []struct {
		name string
		m    Middleware
		ok   bool
	}{
		{name: "valid", m: Middleware{EnterpriseURL: "http://enterprise:8082/base", InnerSecret: "secret"}, ok: true},
		{name: "missing url", m: Middleware{InnerSecret: "secret"}},
		{name: "missing secret", m: Middleware{EnterpriseURL: "http://enterprise:8082"}},
		{name: "invalid scheme", m: Middleware{EnterpriseURL: "ftp://enterprise", InnerSecret: "secret"}},
		{name: "query", m: Middleware{EnterpriseURL: "http://enterprise?query=1", InnerSecret: "secret"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.m.Provision(caddy.Context{Context: t.Context()})
			if (err == nil) != test.ok {
				t.Fatalf("Provision() error = %v, want success=%t", err, test.ok)
			}
		})
	}
}

func TestUnmarshalCaddyfile(t *testing.T) {
	dispenser := caddyfile.NewTestDispenser(`dify_workflow_deployment_patcher {
	enterprise_url http://enterprise:8082
	inner_secret secret
}`)
	var middleware Middleware
	if err := middleware.UnmarshalCaddyfile(dispenser); err != nil {
		t.Fatalf("UnmarshalCaddyfile() error = %v", err)
	}
	if middleware.EnterpriseURL != "http://enterprise:8082" || middleware.InnerSecret != "secret" {
		t.Fatalf("middleware = %+v", middleware)
	}
}

func workflowListNext() nextHandler {
	return nextHandler(func(w http.ResponseWriter, _ *http.Request) error {
		_, err := io.WriteString(w, `{"items":[{"id":"workflow-1"}]}`)
		return err
	})
}

func testMiddleware(t *testing.T, enterprise http.Handler) *Middleware {
	t.Helper()
	server := httptest.NewServer(enterprise)
	t.Cleanup(server.Close)
	endpoint, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}
	return &Middleware{
		InnerSecret:       "inner-secret",
		httpClient:        server.Client(),
		enterpriseBaseURL: endpoint,
	}
}

func gzipBytes(t *testing.T, body []byte) []byte {
	t.Helper()
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	if _, err := writer.Write(body); err != nil {
		t.Fatalf("gzip write: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return compressed.Bytes()
}
