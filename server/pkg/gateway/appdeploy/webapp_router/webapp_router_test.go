package webapp_router

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/gateway/appdeploy/runtimeproxy"
	"github.com/langgenius/dify-enterprise/pkg/gateway/appdeploy/taskroute"
)

const (
	testInnerSecret  = "test-secret"
	testAppCode      = "webapp-code"
	testPassport     = "webapp-passport"
	testDifyUpstream = "dify-upstream:5001"
)

type testNextHandler struct {
	called       atomic.Bool
	lastUpstream string
	lastHeaders  http.Header
}

func (h *testNextHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) error {
	h.called.Store(true)
	if value := caddyhttp.GetVar(r.Context(), runtimeproxy.UpstreamVar); value != nil {
		h.lastUpstream, _ = value.(string)
	}
	h.lastHeaders = r.Header.Clone()
	w.WriteHeader(http.StatusOK)
	return nil
}

type resolveRequest struct {
	AppCode  string `json:"app_code"`
	Passport string `json:"passport"`
}

func newTestMiddleware(t *testing.T, serverURL string) *Middleware {
	t.Helper()
	endpoint, err := url.Parse(serverURL)
	if err != nil {
		panic(err)
	}
	middleware := &Middleware{
		EnterpriseURL:      serverURL,
		InnerSecret:        testInnerSecret,
		httpClient:         &http.Client{Timeout: enterpriseTimeout},
		lookupURL:          serverURL + "/inner/api/app-deploy/web-app-route",
		enterpriseUpstream: endpoint.Host,
		difyUpstream:       testDifyUpstream,
	}
	mini := miniredis.RunT(t)
	redisCli := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { require.NoError(t, redisCli.Close()) })
	proxy, err := runtimeproxy.New(testInnerSecret, redisCli)
	require.NoError(t, err)
	middleware.proxy = proxy
	middleware.redisCli = redisCli
	return middleware
}

func TestServeHTTP_EnvironmentEnterpriseEndpointsRouteWithoutResolver(t *testing.T) {
	for _, endpoint := range []string{
		"webapp/access-mode",
		"webapp/permission",
		"passport",
		"login/status",
		"site",
		"parameters",
		"meta",
		"conversations",
		"conversations/11111111-1111-1111-1111-111111111111",
		"conversations/11111111-1111-1111-1111-111111111111/name",
		"conversations/11111111-1111-1111-1111-111111111111/pin",
		"conversations/11111111-1111-1111-1111-111111111111/unpin",
		"messages",
		"messages/11111111-1111-1111-1111-111111111111/files/22222222-2222-2222-2222-222222222222",
	} {
		t.Run(endpoint, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				calls.Add(1)
			}))
			defer server.Close()

			middleware := newTestMiddleware(t, server.URL)
			next := &testNextHandler{}
			r := newRequest("/api/environment/webapp-code/" + endpoint)
			r.Header.Del(headerAppPassport)
			recorder := httptest.NewRecorder()

			require.NoError(t, middleware.ServeHTTP(recorder, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
			require.True(t, next.called.Load())
			assert.Equal(t, int32(0), calls.Load())
			assert.Equal(t, middleware.enterpriseUpstream, next.lastUpstream)
		})
	}
}

func TestServeHTTP_MalformedEnvironmentPathDoesNotFallback(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls.Add(1)
	}))
	defer server.Close()

	middleware := newTestMiddleware(t, server.URL)
	next := &testNextHandler{}
	r := newRequest("/api/environment/not-a-webapp")
	recorder := httptest.NewRecorder()

	require.NoError(t, middleware.ServeHTTP(recorder, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
	assert.Equal(t, http.StatusNotFound, recorder.Code)
	assert.False(t, next.called.Load())
	assert.Equal(t, int32(0), calls.Load())
}

func TestServeHTTP_EnvironmentUnsupportedPathDoesNotFallback(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()

	middleware := newTestMiddleware(t, server.URL)
	next := &testNextHandler{}
	r := newRequest("/api/environment/webapp-code/unknown")
	recorder := httptest.NewRecorder()

	require.NoError(t, middleware.ServeHTTP(recorder, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
	assert.Equal(t, http.StatusNotFound, recorder.Code)
	assert.False(t, next.called.Load())
}

// A stop path whose task id is not a canonical UUID used to be admitted by the
// routing switch and then, failing the id check made after the rewrite, served
// as a run: the enterprise resolve was called and a fresh route was allocated
// for a request that was asking to cancel one.
func TestServeHTTP_EnvironmentStopPathRejectsNonCanonicalTaskID(t *testing.T) {
	var resolves atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		resolves.Add(1)
	}))
	defer server.Close()

	cases := []struct {
		name   string
		taskID string
	}{
		{name: "not a uuid", taskID: "not-a-uuid"},
		{name: "truncated uuid", taskID: "11111111-1111-1111-1111-11111111111"},
		// The next two parse as UUIDs but are not the form the runtime issues,
		// so they would key the task route differently from the running task.
		{name: "uuid without hyphens", taskID: "11111111111111111111111111111111"},
		{name: "uppercase uuid", taskID: "AAAAAAAA-1111-1111-1111-111111111111"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			middleware := newTestMiddleware(t, server.URL)
			next := &testNextHandler{}
			r := newRequest("/api/environment/" + testAppCode + "/workflows/tasks/" + tc.taskID + "/stop")
			recorder := httptest.NewRecorder()

			require.NoError(t, middleware.ServeHTTP(recorder, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
			assert.Equal(t, http.StatusNotFound, recorder.Code)
			assert.False(t, next.called.Load())
		})
	}
	assert.Equal(t, int32(0), resolves.Load())
}

func TestServeHTTP_EnvironmentRunRewritesToAppRunnerPath(t *testing.T) {
	for _, endpoint := range []string{"workflows/run", "chat-messages"} {
		t.Run(endpoint, func(t *testing.T) {
			requireRunRewrite(t, endpoint)
		})
	}
}

func requireRunRewrite(t *testing.T, endpoint string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, resolveRequest{AppCode: testAppCode, Passport: testPassport}, decodeResolveRequest(t, r))
		writeReply(t, w, &v1.ResolveWebAppRouteResponse{
			Decision:             string(apprunnerroute.WebAppAllow),
			TargetKind:           v1.RouteTargetKind_ROUTE_TARGET_KIND_DIRECT_UPSTREAM,
			DirectUpstream:       "app-runner:5001",
			AppId:                "app-id",
			TenantId:             "tenant-id",
			EnvironmentId:        "environment-id",
			DeploymentId:         "deployment-id",
			AssignmentGeneration: 1,
			ServingRevisionId:    "revision-id",
			UserId:               "subject-id",
			UserFrom:             string(runtimeidentity.UserFromEndUser),
			UserAuthType:         string(runtimeidentity.UserAuthTypePublic),
		})
	}))
	defer server.Close()

	middleware := newTestMiddleware(t, server.URL)
	next := &testNextHandler{}
	r := newRequest("/api/environment/webapp-code/" + endpoint)
	poisonContextHeaders(r)
	r.Header.Set("Authorization", "Bearer browser-secret")
	r.Header.Set("Cookie", "session=browser-secret")
	r.Header.Set("X-CSRF-Token", "csrf-secret")
	recorder := httptest.NewRecorder()

	require.NoError(t, middleware.ServeHTTP(recorder, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
	require.True(t, next.called.Load())
	assert.Empty(t, next.lastHeaders.Get(headerAppPassport))
	assert.Empty(t, next.lastHeaders.Get("Authorization"))
	assert.Empty(t, next.lastHeaders.Get("Cookie"))
	assert.Empty(t, next.lastHeaders.Get("X-CSRF-Token"))
	assert.Equal(t, "/v1/"+endpoint, r.URL.Path)
	identity := verifyRuntimeIdentity(t, next.lastHeaders)
	assert.NotEmpty(t, identity.TaskID)
	assert.Equal(t, int64(1), identity.Generation)
	assert.Equal(t, runtimeidentity.Scope{
		TenantID:      "tenant-id",
		AppID:         "app-id",
		EnvironmentID: "environment-id",
		DeploymentID:  "deployment-id",
		RevisionID:    "revision-id",
		TaskID:        identity.TaskID,
		Generation:    1,
		InvokeFrom:    runtimeidentity.InvokeFromWebApp,
		UserID:        "subject-id",
		UserFrom:      runtimeidentity.UserFromEndUser,
		UserAuthType:  runtimeidentity.UserAuthTypePublic,
	}, identity.Scope())
}

func newRequest(path string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, path, nil)
	r.Header.Set(headerAppPassport, testPassport)
	ctx := context.WithValue(r.Context(), caddyhttp.VarsCtxKey, map[string]any{})
	return r.WithContext(ctx)
}

func poisonContextHeaders(r *http.Request) {
	for _, header := range contextHeaders {
		r.Header.Set(header, "spoofed")
	}
}

func writeReply(t *testing.T, w http.ResponseWriter, reply *v1.ResolveWebAppRouteResponse) {
	t.Helper()
	raw, err := protojson.Marshal(reply)
	require.NoError(t, err)
	w.Header().Set("Content-Type", "application/json")
	_, err = w.Write(raw)
	require.NoError(t, err)
}

func decodeResolveRequest(t *testing.T, r *http.Request) resolveRequest {
	t.Helper()
	raw, err := io.ReadAll(r.Body)
	require.NoError(t, err)
	var body resolveRequest
	require.NoError(t, json.Unmarshal(raw, &body))
	return body
}

func assertContextHeadersStripped(t *testing.T, headers http.Header) {
	t.Helper()
	for _, header := range contextHeaders {
		assert.Empty(t, headers.Get(header), "%s must be stripped", header)
	}
}

func verifyRuntimeIdentity(t *testing.T, headers http.Header) runtimeidentity.Identity {
	t.Helper()
	verifier, err := runtimeidentity.NewVerifier(testInnerSecret)
	require.NoError(t, err)
	identity, err := verifier.Verify(headers.Get(runtimeidentity.Header))
	require.NoError(t, err)
	return identity
}

func TestProvision_RejectsBlankInnerSecret(t *testing.T) {
	middleware := &Middleware{
		EnterpriseURL: "http://enterprise:8082",
		InnerSecret:   " \t ",
		RedisDSN:      "redis://127.0.0.1:1",
	}

	err := middleware.Provision(caddy.Context{Context: t.Context()})

	require.ErrorContains(t, err, "inner_secret is required")
}

func TestServeHTTP_RejectsMissingPassportAfterStrippingTrustedHeaders(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls.Add(1)
	}))
	defer server.Close()

	tests := []struct {
		name     string
		passport string
	}{
		{name: "missing passport"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			middleware := newTestMiddleware(t, server.URL)
			next := &testNextHandler{}
			r := newRequest("/api/environment/" + testAppCode + "/workflows/run")
			r.Header.Set(headerAppPassport, tt.passport)
			poisonContextHeaders(r)
			recorder := httptest.NewRecorder()

			require.NoError(t, middleware.ServeHTTP(recorder, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
			assert.Equal(t, http.StatusUnauthorized, recorder.Code)
			assert.False(t, next.called.Load())
			assertContextHeadersStripped(t, r.Header)
			assert.Nil(t, caddyhttp.GetVar(r.Context(), runtimeproxy.UpstreamVar))
		})
	}
	assert.Equal(t, int32(0), calls.Load())
}

func TestServeHTTP_MapsResolverDecisions(t *testing.T) {
	tests := []struct {
		name       string
		decision   string
		wantStatus int
		wantCode   string
	}{
		{name: "webapp not found", decision: string(apprunnerroute.WebAppNotFound), wantStatus: http.StatusNotFound, wantCode: runtimeproxy.CodeWebAppNotFound},
		{name: "webapp disabled", decision: string(apprunnerroute.WebAppDisabled), wantStatus: http.StatusForbidden, wantCode: runtimeproxy.CodeWebAppDisabled},
		{name: "invalid passport", decision: string(apprunnerroute.WebAppPassportInvalid), wantStatus: http.StatusUnauthorized, wantCode: runtimeproxy.CodeUnauthorized},
		{name: "access denied", decision: string(apprunnerroute.WebAppAccessDenied), wantStatus: http.StatusForbidden, wantCode: runtimeproxy.CodeWebAppAccessDenied},
		{name: "not deployed", decision: string(apprunnerroute.WebAppNotDeployed), wantStatus: http.StatusServiceUnavailable, wantCode: runtimeproxy.CodeAppRunnerNotDeployed},
		{name: "undeployed", decision: string(apprunnerroute.WebAppUndeployed), wantStatus: http.StatusServiceUnavailable, wantCode: runtimeproxy.CodeAppRunnerNotDeployed},
		{name: "not ready", decision: string(apprunnerroute.WebAppNotReady), wantStatus: http.StatusServiceUnavailable, wantCode: runtimeproxy.CodeDeploymentNotReady},
		{name: "environment unavailable", decision: string(apprunnerroute.WebAppEnvironmentUnavailable), wantStatus: http.StatusServiceUnavailable, wantCode: runtimeproxy.CodeEnvironmentUnavailable},
		{name: "unknown decision", decision: "unexpected", wantStatus: http.StatusServiceUnavailable, wantCode: runtimeproxy.CodeEnterpriseUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, testInnerSecret, r.Header.Get(enterpriseSecretKeyHeader))
				assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
				body := decodeResolveRequest(t, r)
				assert.Equal(t, resolveRequest{AppCode: testAppCode, Passport: testPassport}, body)
				writeReply(t, w, &v1.ResolveWebAppRouteResponse{Decision: tt.decision})
			}))
			defer server.Close()

			middleware := newTestMiddleware(t, server.URL)
			next := &testNextHandler{}
			r := newRequest("/api/environment/" + testAppCode + "/workflows/run")
			poisonContextHeaders(r)
			recorder := httptest.NewRecorder()

			require.NoError(t, middleware.ServeHTTP(recorder, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
			assert.Equal(t, tt.wantStatus, recorder.Code)
			assert.False(t, next.called.Load())
			assert.Equal(t, int32(1), calls.Load())
			assert.Nil(t, caddyhttp.GetVar(r.Context(), runtimeproxy.UpstreamVar))
			assertContextHeadersStripped(t, r.Header)
			var body map[string]any
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
			assert.Equal(t, tt.wantCode, body["code"])
			// Dify's error skeleton: {code, message, status}, challenging every 401.
			assert.NotEmpty(t, body["message"])
			assert.Equal(t, float64(tt.wantStatus), body["status"])
			if tt.wantStatus == http.StatusUnauthorized {
				assert.Equal(t, `Bearer realm="api"`, recorder.Header().Get("WWW-Authenticate"))
			}
		})
	}
}

func TestServeHTTP_CallsEnterpriseForEveryRequest(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		writeReply(t, w, &v1.ResolveWebAppRouteResponse{Decision: string(apprunnerroute.WebAppNotFound)})
	}))
	defer server.Close()

	middleware := newTestMiddleware(t, server.URL)
	for range 2 {
		r := newRequest("/api/environment/" + testAppCode + "/workflows/run")
		recorder := httptest.NewRecorder()

		require.NoError(t, middleware.ServeHTTP(
			recorder,
			r,
			caddyhttp.HandlerFunc((&testNextHandler{}).ServeHTTP),
		))
		assert.Equal(t, http.StatusNotFound, recorder.Code)
	}
	assert.Equal(t, int32(2), calls.Load())
}

func TestServeHTTP_StopUsesSignedRouteWithoutEnterpriseLookup(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, testInnerSecret, r.Header.Get(enterpriseSecretKeyHeader))
		assert.Equal(t, testAppCode, decodeResolveRequest(t, r).AppCode)
		writeReply(t, w, &v1.ResolveWebAppRouteResponse{
			Decision:             string(apprunnerroute.WebAppAllow),
			TargetKind:           v1.RouteTargetKind_ROUTE_TARGET_KIND_K8S_SERVICE,
			Namespace:            "runner-system",
			ServiceName:          "app-runner",
			ServicePort:          5001,
			AppId:                "app-id",
			TenantId:             "tenant-id",
			EnvironmentId:        "environment-id",
			DeploymentId:         "deployment-id",
			AssignmentGeneration: 1,
			ServingRevisionId:    "revision-id",
			UserId:               "subject-id",
			UserFrom:             string(runtimeidentity.UserFromEndUser),
			UserAuthType:         string(runtimeidentity.UserAuthTypePublic),
		})
	}))
	defer server.Close()

	middleware := newTestMiddleware(t, server.URL)
	next := &testNextHandler{}
	route := taskroute.Route{
		TaskID:   "11111111-1111-1111-1111-111111111111",
		TenantID: "tenant-id", AppID: "app-id", EnvironmentID: "environment-id",
		DeploymentID: "deployment-id", RevisionID: "revision-id", Generation: 1,
		InvokeFrom: runtimeidentity.InvokeFromWebApp, UserID: "subject-id", UserFrom: runtimeidentity.UserFromEndUser,
		UserAuthType:     runtimeidentity.UserAuthTypePublic,
		CredentialDigest: apprunnerroute.RouteDigest(testInnerSecret, testAppCode+"\x00"+testPassport),
		Target: apprunnerroute.RouteTarget{
			Kind:        apprunnerroute.TargetKindK8sService,
			Namespace:   "runner-system",
			ServiceName: "app-runner",
			ServicePort: 5001,
		},
	}
	require.NoError(t, taskroute.NewStore(middleware.redisCli).Save(t.Context(), route))
	chatStop := newRequest("/api/environment/" + testAppCode + "/chat-messages/" + route.TaskID + "/stop")
	chatNext := &testNextHandler{}
	require.NoError(t, middleware.ServeHTTP(httptest.NewRecorder(), chatStop, caddyhttp.HandlerFunc(chatNext.ServeHTTP)))
	require.True(t, chatNext.called.Load())
	assert.Equal(t, "/v1/chat-messages/"+route.TaskID+"/stop", chatStop.URL.Path)
	assert.Equal(t, "app-runner.runner-system.svc.cluster.local:5001", chatNext.lastUpstream)

	r := newRequest("/api/environment/" + testAppCode + "/workflows/tasks/" + route.TaskID + "/stop")
	poisonContextHeaders(r)
	recorder := httptest.NewRecorder()

	require.NoError(t, middleware.ServeHTTP(recorder, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
	require.True(t, next.called.Load())
	assert.Equal(t, int32(0), calls.Load())
	assert.Equal(t, "app-runner.runner-system.svc.cluster.local:5001", next.lastUpstream)
	assert.Empty(t, next.lastHeaders.Get(apprunnerroute.HeaderClientUpstream))
	identity := verifyRuntimeIdentity(t, next.lastHeaders)
	assert.Equal(t, runtimeidentity.Scope{
		TenantID:      "tenant-id",
		AppID:         "app-id",
		EnvironmentID: "environment-id",
		DeploymentID:  "deployment-id",
		RevisionID:    "revision-id",
		TaskID:        route.TaskID,
		Generation:    1,
		InvokeFrom:    runtimeidentity.InvokeFromWebApp,
		UserID:        "subject-id",
		UserFrom:      runtimeidentity.UserFromEndUser,
		UserAuthType:  runtimeidentity.UserAuthTypePublic,
	}, identity.Scope())

	// Another passport cannot reach this task: it is answered as an unknown task
	// for that end user, and the turn is left alone.
	mismatch := newRequest("/api/environment/" + testAppCode + "/workflows/tasks/" + route.TaskID + "/stop")
	mismatch.Header.Set(headerAppPassport, testPassport+"-other")
	mismatchResponse := httptest.NewRecorder()
	mismatchNext := &testNextHandler{}
	require.NoError(t, middleware.ServeHTTP(mismatchResponse, mismatch, caddyhttp.HandlerFunc(mismatchNext.ServeHTTP)))
	assert.Equal(t, http.StatusOK, mismatchResponse.Code)
	assert.JSONEq(t, `{"result":"success"}`, mismatchResponse.Body.String())
	assert.False(t, mismatchNext.called.Load())
	assert.Equal(t, int32(1), calls.Load())
}

// Dify reports a stop for a task it no longer knows as a success
// (service_api/app/completion.py), so a stop that lost the race with the turn
// finishing must not read back as a credential failure. The passport is still
// checked.
func TestServeHTTP_StopForUnknownTask(t *testing.T) {
	tests := []struct {
		name       string
		decision   string
		wantStatus int
		wantBody   string
	}{
		{name: "allowed end user", decision: "allow", wantStatus: http.StatusOK, wantBody: `{"result":"success"}`},
		{name: "invalid passport", decision: "passport_invalid", wantStatus: http.StatusUnauthorized},
		{name: "access denied", decision: "access_denied", wantStatus: http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeReply(t, w, &v1.ResolveWebAppRouteResponse{Decision: tt.decision})
			}))
			defer server.Close()

			middleware := newTestMiddleware(t, server.URL)
			next := &testNextHandler{}
			taskID := "11111111-1111-4111-8111-111111111111"
			r := newRequest("/api/environment/" + testAppCode + "/chat-messages/" + taskID + "/stop")
			recorder := httptest.NewRecorder()

			require.NoError(t, middleware.ServeHTTP(recorder, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
			assert.Equal(t, tt.wantStatus, recorder.Code)
			assert.False(t, next.called.Load())
			if tt.wantBody != "" {
				assert.JSONEq(t, tt.wantBody, recorder.Body.String())
			}
		})
	}
}

func TestServeHTTP_FileUploadSetsGrantBearerAndStreamsToDify(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, resolveRequest{AppCode: testAppCode, Passport: testPassport}, decodeResolveRequest(t, r))
		writeReply(t, w, &v1.ResolveWebAppRouteResponse{
			Decision:           "allow",
			FileGrant:          "grant-token",
			FileGrantExpiresAt: 1893456000,
		})
	}))
	defer server.Close()

	middleware := newTestMiddleware(t, server.URL)
	next := &testNextHandler{}
	r := newRequest("/api/environment/" + testAppCode + "/files/upload")
	poisonContextHeaders(r)
	r.Header.Set("Authorization", "Bearer browser-secret")
	r.Header.Set("Cookie", "session=browser-secret")
	r.Header.Set("X-CSRF-Token", "csrf-secret")
	recorder := httptest.NewRecorder()

	require.NoError(t, middleware.ServeHTTP(recorder, r, caddyhttp.HandlerFunc(next.ServeHTTP)))

	require.True(t, next.called.Load())
	assert.Equal(t, "/files/appdeploy/upload", r.URL.Path)
	assert.Equal(t, "Bearer grant-token", next.lastHeaders.Get("Authorization"))
	assert.Empty(t, next.lastHeaders.Get(headerAppPassport))
	assert.Empty(t, next.lastHeaders.Get("Cookie"))
	assert.Empty(t, next.lastHeaders.Get("X-CSRF-Token"))
	assert.Equal(t, testDifyUpstream, next.lastUpstream)
}

func TestServeHTTP_FileRemoteUploadRewritesPathAndStreamsToDify(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeReply(t, w, &v1.ResolveWebAppRouteResponse{Decision: "allow", FileGrant: "grant-token"})
	}))
	defer server.Close()

	middleware := newTestMiddleware(t, server.URL)
	next := &testNextHandler{}
	r := newRequest("/api/environment/" + testAppCode + "/files/remote-upload")
	recorder := httptest.NewRecorder()

	require.NoError(t, middleware.ServeHTTP(recorder, r, caddyhttp.HandlerFunc(next.ServeHTTP)))

	require.True(t, next.called.Load())
	assert.Equal(t, "/files/appdeploy/remote-upload", r.URL.Path)
	assert.Equal(t, "Bearer grant-token", next.lastHeaders.Get("Authorization"))
	assert.Equal(t, testDifyUpstream, next.lastUpstream)
}

// File routes recognize only the two auth decisions; every other outcome --
// including readiness ones the run path cares about -- is decided purely by
// whether the lookup carried a grant, since uploading never depends on
// app-runner being reachable.
func TestServeHTTP_FileUploadDecidesPurelyOnGrantPresence(t *testing.T) {
	tests := []struct {
		name       string
		decision   string
		grant      string
		wantStatus int
		wantCode   string
		wantNext   bool
	}{
		{
			name: "passport invalid", decision: "passport_invalid",
			wantStatus: http.StatusUnauthorized, wantCode: runtimeproxy.CodeUnauthorized,
		},
		{
			name: "access denied", decision: "access_denied",
			wantStatus: http.StatusForbidden, wantCode: runtimeproxy.CodeWebAppAccessDenied,
		},
		{
			name: "not ready still uploads with a grant", decision: "not_ready", grant: "grant-token",
			wantStatus: http.StatusOK, wantNext: true,
		},
		{
			name: "unrecognized decision without a grant is unavailable", decision: "environment_unavailable",
			wantStatus: http.StatusServiceUnavailable, wantCode: codeFileGrantUnavailable,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeReply(t, w, &v1.ResolveWebAppRouteResponse{Decision: tt.decision, FileGrant: tt.grant})
			}))
			defer server.Close()

			middleware := newTestMiddleware(t, server.URL)
			next := &testNextHandler{}
			r := newRequest("/api/environment/" + testAppCode + "/files/upload")
			recorder := httptest.NewRecorder()

			require.NoError(t, middleware.ServeHTTP(recorder, r, caddyhttp.HandlerFunc(next.ServeHTTP)))

			assert.Equal(t, tt.wantStatus, recorder.Code)
			assert.Equal(t, tt.wantNext, next.called.Load())
			if tt.wantCode != "" {
				var body map[string]any
				require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
				assert.Equal(t, tt.wantCode, body["code"])
			}
		})
	}
}
