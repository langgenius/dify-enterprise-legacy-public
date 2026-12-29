package deletion_guard

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"

	"github.com/langgenius/dify-enterprise/pkg/difyapi"
)

type nextHandler func(http.ResponseWriter, *http.Request) error

func (h nextHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) error {
	return h(w, r)
}

func TestMatchDelete(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		want   target
		match  bool
	}{
		{name: "app", method: http.MethodDelete, path: "/console/api/apps/app-1", want: target{appID: "app-1"}, match: true},
		{name: "workflow version", method: http.MethodDelete, path: "/console/api/apps/app-1/workflows/workflow-1", want: target{appID: "app-1", sourceVersionID: "workflow-1"}, match: true},
		{name: "query is allowed", method: http.MethodDelete, path: "/console/api/apps/app-1?force=1", want: target{appID: "app-1"}, match: true},
		{name: "wrong method", method: http.MethodGet, path: "/console/api/apps/app-1", match: false},
		{name: "unstar is not a delete target", method: http.MethodDelete, path: "/console/api/apps/app-1/star", match: false},
		{name: "workflow list", method: http.MethodDelete, path: "/console/api/apps/app-1/workflows", match: false},
		{name: "trailing slash", method: http.MethodDelete, path: "/console/api/apps/app-1/", match: false},
		{name: "missing app id", method: http.MethodDelete, path: "/console/api/apps/", match: false},
		{name: "deeper path", method: http.MethodDelete, path: "/console/api/apps/app-1/workflows/workflow-1/nodes", match: false},
		{name: "other resource", method: http.MethodDelete, path: "/console/api/datasets/dataset-1", match: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(test.method, test.path, nil)
			got, matched := matchDelete(request)
			if matched != test.match || got != test.want {
				t.Fatalf("matchDelete() = (%+v, %t), want (%+v, %t)", got, matched, test.want, test.match)
			}
		})
	}
}

func TestMiddlewareAllowsDeletableTarget(t *testing.T) {
	var gotPath string
	var gotRequest checkRequest
	var gotSecret string
	middleware := testMiddleware(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotSecret = r.Header.Get(enterpriseSecretKeyHeader)
		if err := json.NewDecoder(r.Body).Decode(&gotRequest); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		_, _ = w.Write([]byte(`{"deletable":true}`))
	}))

	recorder := httptest.NewRecorder()
	proxied := false
	err := middleware.ServeHTTP(recorder, httptest.NewRequest(http.MethodDelete, "/console/api/apps/app-1/workflows/workflow-1", nil), nextHandler(func(http.ResponseWriter, *http.Request) error {
		proxied = true
		return nil
	}))

	if err != nil {
		t.Fatalf("ServeHTTP() error = %v", err)
	}
	if !proxied {
		t.Fatal("request was not proxied to Dify")
	}
	if gotPath != sourceVersionDeletablePath {
		t.Fatalf("path = %q, want %q", gotPath, sourceVersionDeletablePath)
	}
	if gotSecret != "inner-secret" {
		t.Fatalf("secret header = %q", gotSecret)
	}
	if gotRequest.AppID != "app-1" || gotRequest.SourceVersionID != "workflow-1" {
		t.Fatalf("request = %+v", gotRequest)
	}
}

func TestMiddlewareRejectsWorkflowVersionInUse(t *testing.T) {
	middleware := testMiddleware(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"deletable":false,"reason":"source version is in use by an active deployment"}`))
	}))

	recorder := httptest.NewRecorder()
	err := middleware.ServeHTTP(recorder, httptest.NewRequest(http.MethodDelete, "/console/api/apps/app-1/workflows/workflow-1", nil), nextHandler(func(http.ResponseWriter, *http.Request) error {
		t.Fatal("blocked request reached Dify")
		return nil
	}))

	if err != nil {
		t.Fatalf("ServeHTTP() error = %v", err)
	}
	requireErrorBody(t, recorder, http.StatusConflict, workflowInUseCode, workflowInUseMessage)
}

func TestMiddlewareRejectsAppInUse(t *testing.T) {
	var gotPath string
	var gotRequest checkRequest
	middleware := testMiddleware(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&gotRequest); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		_, _ = w.Write([]byte(`{"reason":"app has active deployments"}`))
	}))

	recorder := httptest.NewRecorder()
	err := middleware.ServeHTTP(recorder, httptest.NewRequest(http.MethodDelete, "/console/api/apps/app-1", nil), nextHandler(func(http.ResponseWriter, *http.Request) error {
		t.Fatal("blocked request reached Dify")
		return nil
	}))

	if err != nil {
		t.Fatalf("ServeHTTP() error = %v", err)
	}
	if gotPath != appDeletablePath {
		t.Fatalf("path = %q, want %q", gotPath, appDeletablePath)
	}
	if gotRequest.SourceVersionID != "" {
		t.Fatalf("source version id = %q, want empty", gotRequest.SourceVersionID)
	}
	requireErrorBody(t, recorder, http.StatusConflict, appInUseCode, appInUseMessage)
}

func TestMiddlewareFailsClosedWhenEnterpriseErrors(t *testing.T) {
	middleware := testMiddleware(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))

	recorder := httptest.NewRecorder()
	err := middleware.ServeHTTP(recorder, httptest.NewRequest(http.MethodDelete, "/console/api/apps/app-1", nil), nextHandler(func(http.ResponseWriter, *http.Request) error {
		t.Fatal("unverified delete reached Dify")
		return nil
	}))

	if err != nil {
		t.Fatalf("ServeHTTP() error = %v", err)
	}
	requireErrorBody(t, recorder, http.StatusServiceUnavailable, unavailableCode, unavailableMessage)
}

func TestMiddlewareIgnoresUnguardedRequests(t *testing.T) {
	middleware := testMiddleware(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("Enterprise was queried for an unguarded request")
	}))

	recorder := httptest.NewRecorder()
	proxied := false
	err := middleware.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/console/api/apps/app-1", nil), nextHandler(func(http.ResponseWriter, *http.Request) error {
		proxied = true
		return nil
	}))

	if err != nil {
		t.Fatalf("ServeHTTP() error = %v", err)
	}
	if !proxied {
		t.Fatal("request was not proxied to Dify")
	}
}

func TestUnmarshalCaddyfileRequiresBlockForm(t *testing.T) {
	middleware := new(Middleware)
	dispenser := caddyfile.NewTestDispenser(directiveName + " http://enterprise:8082\n")
	if err := middleware.UnmarshalCaddyfile(dispenser); err == nil {
		t.Fatal("UnmarshalCaddyfile() error = nil, want an error for inline args")
	}
}

func TestUnmarshalCaddyfileReadsBlock(t *testing.T) {
	middleware := new(Middleware)
	dispenser := caddyfile.NewTestDispenser(directiveName + " {\n\tenterprise_url http://enterprise:8082\n\tinner_secret secret\n}\n")
	if err := middleware.UnmarshalCaddyfile(dispenser); err != nil {
		t.Fatalf("UnmarshalCaddyfile() error = %v", err)
	}
	if middleware.EnterpriseURL != "http://enterprise:8082" || middleware.InnerSecret != "secret" {
		t.Fatalf("middleware = %+v", middleware)
	}
}

func requireErrorBody(t *testing.T, recorder *httptest.ResponseRecorder, status int, code, message string) {
	t.Helper()
	if recorder.Code != status {
		t.Fatalf("status = %d, want %d", recorder.Code, status)
	}
	if contentType := recorder.Header().Get("Content-Type"); contentType != "application/json; charset=utf-8" {
		t.Fatalf("content type = %q", contentType)
	}
	var body difyapi.Error
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body %q: %v", recorder.Body.String(), err)
	}
	if body.Code != code || body.Message != message || body.Status != status {
		t.Fatalf("body = %+v", body)
	}
	if strings.TrimSpace(body.Message) == "" {
		t.Fatal("message is empty")
	}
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
