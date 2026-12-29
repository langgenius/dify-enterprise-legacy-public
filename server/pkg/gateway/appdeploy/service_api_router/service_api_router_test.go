package service_api_router

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig"
	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	_ "github.com/caddyserver/caddy/v2/modules/standard"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/singleflight"
	"google.golang.org/protobuf/encoding/protojson"

	appdeployv1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/gateway/appdeploy/runtimeproxy"
	"github.com/langgenius/dify-enterprise/pkg/gateway/appdeploy/taskroute"
	_ "github.com/langgenius/dify-enterprise/pkg/gateway/appdeploy/webapp_router"
	_ "github.com/langgenius/dify-enterprise/pkg/gateway/audit"
	_ "github.com/langgenius/dify-enterprise/pkg/gateway/credential_patch"
	_ "github.com/langgenius/dify-enterprise/pkg/gateway/deletion_guard"
	_ "github.com/langgenius/dify-enterprise/pkg/gateway/resource_group"
	_ "github.com/langgenius/dify-enterprise/pkg/gateway/workflow_deployment_patch"
)

const (
	testInnerSecret = "test-secret"
	testToken       = "opaque-bound-token"
)

func servingReply(route apprunnerroute.CachedRoute) apprunnerroute.APITokenResolution {
	return apprunnerroute.APITokenResolution{Decision: apprunnerroute.APITokenAvailable, Route: &route}
}

func unknownTokenReply() apprunnerroute.APITokenResolution {
	return apprunnerroute.APITokenResolution{Decision: apprunnerroute.APITokenUnknown}
}

func writeResolveReply(w http.ResponseWriter, resolution apprunnerroute.APITokenResolution) {
	raw, err := protojson.Marshal(resolution.ToResolveResponse())
	if err != nil {
		panic(err)
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}

const testFileAPIUpstream = "dify-upstream:5001"

func newTestMiddleware(t *testing.T, enterpriseURL string) *Middleware {
	t.Helper()
	mini := miniredisStart(t)
	m := &Middleware{
		EnterpriseURL: enterpriseURL,
		InnerSecret:   testInnerSecret,
	}
	m.httpClient = &http.Client{Timeout: enterpriseTimeout}
	m.l2Group = &singleflight.Group{}
	m.lookupURL = enterpriseURL + "/inner/api/app-deploy/api-token-route"
	m.fileGrantURL = enterpriseURL + "/inner/api/app-deploy/service-api-file-grant"
	m.fileAPIUpstream = testFileAPIUpstream
	redisCli := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	proxy, err := runtimeproxy.New(m.InnerSecret, redisCli)
	require.NoError(t, err)
	m.proxy = proxy
	m.redisCli = redisCli
	t.Cleanup(func() { _ = redisCli.Close() })
	return m
}

type testNextHandler struct {
	called       atomic.Bool
	lastUpstream string
	lastHeaders  http.Header
	lastBody     []byte
}

type blockingNextHandler struct {
	testNextHandler
	started chan struct{}
	release chan struct{}
}

func (h *blockingNextHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) error {
	h.called.Store(true)
	if v := caddyhttp.GetVar(r.Context(), runtimeproxy.UpstreamVar); v != nil {
		h.lastUpstream, _ = v.(string)
	}
	h.lastHeaders = r.Header.Clone()
	close(h.started)
	<-h.release
	w.WriteHeader(http.StatusOK)
	return nil
}

func (h *testNextHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) error {
	h.called.Store(true)
	if v := caddyhttp.GetVar(r.Context(), runtimeproxy.UpstreamVar); v != nil {
		if s, ok := v.(string); ok {
			h.lastUpstream = s
		}
	}
	h.lastHeaders = r.Header.Clone()
	h.lastBody, _ = io.ReadAll(r.Body)
	w.WriteHeader(http.StatusOK)
	return nil
}

func newRequestWithCaddyVars(method, path, bearer string) *http.Request {
	r := httptest.NewRequest(method, path, nil)
	if bearer != "" {
		r.Header.Set("Authorization", "Bearer "+bearer)
	}
	ctx := context.WithValue(r.Context(), caddyhttp.VarsCtxKey, map[string]any{})
	return r.WithContext(ctx)
}

func newRequestWithRawAuthorization(method, path, authorization string) *http.Request {
	r := httptest.NewRequest(method, path, nil)
	if authorization != "" {
		r.Header.Set("Authorization", authorization)
	}
	ctx := context.WithValue(r.Context(), caddyhttp.VarsCtxKey, map[string]any{})
	return r.WithContext(ctx)
}

func enterpriseServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method,
			"plugin must POST to the inner RPC; GET leaks token into logs")
		assert.Equal(t, testInnerSecret, r.Header.Get(enterpriseSecretKeyHeader),
			"plugin must send Enterprise-Api-Secret-Key header")
		assert.Empty(t, r.URL.Query().Get("token"),
			"token must NOT appear in the query string")
		handler(w, r)
	}))
}

func decodeToken(t *testing.T, r *http.Request) string {
	t.Helper()
	var body struct {
		Token string `json:"token"`
	}
	raw, err := io.ReadAll(r.Body)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &body))
	return body.Token
}

func poisonContextHeaders(r *http.Request) {
	for _, header := range contextHeaders {
		r.Header.Set(header, "spoofed")
	}
}

func assertContextHeadersStripped(t *testing.T, headers http.Header) {
	t.Helper()
	for _, h := range contextHeaders {
		assert.Empty(t, headers.Get(h), "%s must be stripped", h)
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

func assertNoUpstream(t *testing.T, r *http.Request) {
	t.Helper()
	assert.Nil(t, caddyhttp.GetVar(r.Context(), runtimeproxy.UpstreamVar))
}

func TestServeHTTP_UnreadableCredentials_Return401(t *testing.T) {
	var calls atomic.Int32
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
	})
	defer srv.Close()

	cases := []struct {
		name          string
		authorization string
	}{
		{"no bearer", ""},
		{"malformed bearer", "Bearer token trailing"},
		{"wrong scheme", "Basic dXNlcjpwYXNz"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestMiddleware(t, srv.URL)
			next := &testNextHandler{}

			r := newRequestWithRawAuthorization("POST", "/v1/chat-messages", tc.authorization)
			poisonContextHeaders(r)
			w := httptest.NewRecorder()

			require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
			assert.Equal(t, http.StatusUnauthorized, w.Code)
			assert.False(t, next.called.Load())
			assertNoUpstream(t, r)
			assertContextHeadersStripped(t, r.Header)
		})
	}
	assert.Equal(t, int32(0), calls.Load(), "an unreadable credential must not call Enterprise")
}

func TestServeHTTP_FailuresLeaveUpstreamUnset(t *testing.T) {
	cases := []struct {
		name          string
		authorization string
		status        int
		resolution    *apprunnerroute.APITokenResolution
		wantStatus    int
	}{
		{
			name:          "enterprise forbidden",
			authorization: "Bearer " + testToken,
			status:        http.StatusForbidden,
			wantStatus:    http.StatusServiceUnavailable,
		},
		{
			name:          "revoked route",
			authorization: "Bearer " + testToken,
			resolution:    &apprunnerroute.APITokenResolution{Decision: apprunnerroute.APITokenRevoked},
			wantStatus:    http.StatusUnauthorized,
		},
		{
			name:          "unavailable deployment",
			authorization: "Bearer " + testToken,
			resolution: &apprunnerroute.APITokenResolution{
				Decision: apprunnerroute.APITokenServiceUnavailable,
			},
			wantStatus: http.StatusServiceUnavailable,
		},
		{
			name:          "invalid target",
			authorization: "Bearer " + testToken,
			resolution: ptr(servingReply(apprunnerroute.CachedRoute{
				EnvironmentID: "env", TargetKind: apprunnerroute.TargetKindDirect,
				DirectUpstream: "http://127.0.0.1:18080",
			})),
			wantStatus: http.StatusServiceUnavailable,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
				if tc.resolution != nil {
					writeResolveReply(w, *tc.resolution)
					return
				}
				w.WriteHeader(tc.status)
			})
			defer srv.Close()

			m := newTestMiddleware(t, srv.URL)
			next := &testNextHandler{}
			r := newRequestWithRawAuthorization("POST", "/v1/chat-messages", tc.authorization)
			poisonContextHeaders(r)
			w := httptest.NewRecorder()

			require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
			assert.Equal(t, tc.wantStatus, w.Code)
			assert.False(t, next.called.Load())
			assertNoUpstream(t, r)
			assertContextHeadersStripped(t, r.Header)
		})
	}
}

func TestServeHTTP_OpaqueToken_CallsEnterprise(t *testing.T) {
	var calls atomic.Int32
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, "any-token", decodeToken(t, r))
		writeResolveReply(w, servingReply(apprunnerroute.CachedRoute{
			TargetKind:        apprunnerroute.TargetKindK8sService,
			ServiceName:       "apprunner-x",
			Namespace:         "ns",
			ServicePort:       5001,
			AppID:             "app",
			TenantID:          "tenant",
			EnvironmentID:     "env",
			DeploymentID:      "deployment",
			ServingRevisionID: "revision", AssignmentGeneration: 1,
		}))
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	next := &testNextHandler{}
	r := newRequestWithCaddyVars("POST", "/v1/chat-messages", "any-token")
	require.NoError(t, m.ServeHTTP(httptest.NewRecorder(), r, caddyhttp.HandlerFunc(next.ServeHTTP)))
	assert.True(t, next.called.Load())
	assert.Equal(t, int32(1), calls.Load(), "routing must not depend on token prefix")
	assert.Contains(t, next.lastUpstream, "apprunner-x.ns.svc.cluster.local")
}

func TestServeHTTP_DirectTarget_RoutesToBareUpstream(t *testing.T) {
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, testToken, decodeToken(t, r))
		writeResolveReply(w, servingReply(apprunnerroute.CachedRoute{
			EnvironmentID:     "env",
			TargetKind:        apprunnerroute.TargetKindDirect,
			DirectUpstream:    "127.0.0.1:18080",
			AppID:             "app",
			TenantID:          "tenant",
			DeploymentID:      "deployment",
			ServingRevisionID: "revision", AssignmentGeneration: 1,
		}))
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	next := &testNextHandler{}
	r := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
	require.NoError(t, m.ServeHTTP(httptest.NewRecorder(), r, caddyhttp.HandlerFunc(next.ServeHTTP)))
	assert.True(t, next.called.Load())
	assert.Equal(t, "127.0.0.1:18080", next.lastUpstream)
}

func TestServeHTTP_StopUsesSignedOldRouteWithoutEnterpriseLookup(t *testing.T) {
	var calls atomic.Int32
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		writeResolveReply(w, servingReply(apprunnerroute.CachedRoute{
			EnvironmentID:        "environment-1",
			TargetKind:           apprunnerroute.TargetKindK8sService,
			Namespace:            "runner-system",
			ServiceName:          "apprunner-environment-1-old-revision",
			ServicePort:          5001,
			AppID:                "app-1",
			TenantID:             "tenant-1",
			DeploymentID:         "deployment-1",
			AssignmentGeneration: 7,
			ServingRevisionID:    "old-revision",
		}))
	})
	defer srv.Close()

	runGateway := newTestMiddleware(t, srv.URL)
	runNext := &blockingNextHandler{started: make(chan struct{}), release: make(chan struct{})}
	runRequest := newRequestWithCaddyVars(http.MethodPost, "/v1/workflows/run", testToken)
	poisonContextHeaders(runRequest)
	runRequest.Header.Set("Cookie", "session=browser-secret")
	runRequest.Header.Set("X-CSRF-Token", "csrf-secret")
	runErr := make(chan error, 1)
	go func() {
		runErr <- runGateway.ServeHTTP(httptest.NewRecorder(), runRequest, caddyhttp.HandlerFunc(runNext.ServeHTTP))
	}()
	<-runNext.started
	runIdentity := verifyRuntimeIdentity(t, runNext.lastHeaders)
	taskID := runIdentity.TaskID
	require.NotEmpty(t, taskID)
	require.NotEqual(t, "spoofed", taskID)
	require.Equal(t, runtimeidentity.Scope{
		TenantID:      "tenant-1",
		AppID:         "app-1",
		EnvironmentID: "environment-1",
		DeploymentID:  "deployment-1",
		RevisionID:    "old-revision",
		TaskID:        taskID,
		Generation:    7,
		InvokeFrom:    runtimeidentity.InvokeFromServiceAPI,
	}, runIdentity.Scope())
	require.Empty(t, runNext.lastHeaders.Get("Authorization"))
	require.Empty(t, runNext.lastHeaders.Get("Cookie"))
	require.Empty(t, runNext.lastHeaders.Get("X-CSRF-Token"))
	require.Equal(t, int32(1), calls.Load())

	redisOptions := runGateway.redisCli.(*redis.Client).Options()
	stopRedis := redis.NewClient(&redis.Options{Addr: redisOptions.Addr})
	t.Cleanup(func() { require.NoError(t, stopRedis.Close()) })
	stopProxy, err := runtimeproxy.New(testInnerSecret, stopRedis)
	require.NoError(t, err)
	stopGateway := *runGateway
	stopGateway.redisCli = stopRedis
	stopGateway.proxy = stopProxy
	stopTaskRoutes := taskroute.NewStore(stopRedis)

	// Another credential cannot reach this task: it is answered as the unknown
	// task it is for that caller, and the run is left alone.
	mismatchNext := &testNextHandler{}
	mismatchRequest := newRequestWithCaddyVars(http.MethodPost, "/v1/workflows/tasks/"+taskID+"/stop", testToken+"-other")
	mismatchResponse := httptest.NewRecorder()
	require.NoError(t, stopGateway.ServeHTTP(mismatchResponse, mismatchRequest, caddyhttp.HandlerFunc(mismatchNext.ServeHTTP)))
	require.Equal(t, http.StatusOK, mismatchResponse.Code)
	require.JSONEq(t, `{"result":"success"}`, mismatchResponse.Body.String())
	require.False(t, mismatchNext.called.Load())
	require.Equal(t, int32(2), calls.Load())

	stopNext := &testNextHandler{}
	stopRequest := newRequestWithCaddyVars(http.MethodPost, "/v1/workflows/tasks/"+taskID+"/stop", testToken)
	poisonContextHeaders(stopRequest)
	require.NoError(t, stopGateway.ServeHTTP(httptest.NewRecorder(), stopRequest, caddyhttp.HandlerFunc(stopNext.ServeHTTP)))
	require.True(t, stopNext.called.Load())
	require.Empty(t, stopNext.lastHeaders.Get("Authorization"))
	require.Equal(t, int32(2), calls.Load(), "a routed stop must not re-resolve revoked, disabled, or undeployed access")
	require.Equal(t, "apprunner-environment-1-old-revision.runner-system.svc.cluster.local:5001", stopNext.lastUpstream)
	stopIdentity := verifyRuntimeIdentity(t, stopNext.lastHeaders)
	require.Equal(t, runIdentity.Scope(), stopIdentity.Scope())

	close(runNext.release)
	require.NoError(t, <-runErr)
	_, err = stopTaskRoutes.Load(t.Context(), taskID)
	require.ErrorIs(t, err, taskroute.ErrNotFound)
}

func TestServeHTTP_ChatMessagesMintAndResolveTaskRoutes(t *testing.T) {
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeResolveReply(w, servingReply(apprunnerroute.CachedRoute{
			TargetKind:           apprunnerroute.TargetKindDirect,
			DirectUpstream:       "runner.internal:5001",
			AppID:                "app-1",
			TenantID:             "tenant-1",
			EnvironmentID:        "environment-1",
			DeploymentID:         "deployment-1",
			AssignmentGeneration: 3,
			ServingRevisionID:    "revision-1",
		}))
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	runNext := &blockingNextHandler{started: make(chan struct{}), release: make(chan struct{})}
	runRequest := newRequestWithCaddyVars(http.MethodPost, "/v1/chat-messages", testToken)
	runErr := make(chan error, 1)
	go func() {
		runErr <- m.ServeHTTP(httptest.NewRecorder(), runRequest, caddyhttp.HandlerFunc(runNext.ServeHTTP))
	}()
	<-runNext.started
	taskID := verifyRuntimeIdentity(t, runNext.lastHeaders).TaskID
	require.NotEmpty(t, taskID)

	stopNext := &testNextHandler{}
	stopRequest := newRequestWithCaddyVars(http.MethodPost, "/v1/chat-messages/"+taskID+"/stop", testToken)
	require.NoError(t, m.ServeHTTP(httptest.NewRecorder(), stopRequest, caddyhttp.HandlerFunc(stopNext.ServeHTTP)))
	require.True(t, stopNext.called.Load())
	require.Equal(t, "runner.internal:5001", stopNext.lastUpstream)

	close(runNext.release)
	require.NoError(t, <-runErr)
}

func TestServeHTTP_StopUsesSignedDirectRoute(t *testing.T) {
	var calls atomic.Int32
	srv := enterpriseServer(t, func(http.ResponseWriter, *http.Request) { calls.Add(1) })
	defer srv.Close()
	m := newTestMiddleware(t, srv.URL)
	credentialDigest := m.hashToken(testToken)
	taskRoutes := taskroute.NewStore(m.redisCli)
	route := taskroute.Route{
		TaskID: "11111111-1111-1111-1111-111111111111", Target: apprunnerroute.RouteTarget{
			Kind: apprunnerroute.TargetKindDirect, DirectUpstream: "runner.internal:5001",
		},
		TenantID: "tenant-1", AppID: "app-1", EnvironmentID: "environment-1",
		DeploymentID: "deployment-1", RevisionID: "revision-1", Generation: 3,
		InvokeFrom: runtimeidentity.InvokeFromServiceAPI, CredentialDigest: credentialDigest,
	}
	require.NoError(t, taskRoutes.Save(t.Context(), route))

	next := &testNextHandler{}
	request := newRequestWithCaddyVars(http.MethodPost, "/v1/workflows/tasks/"+route.TaskID+"/stop", testToken)
	require.NoError(t, m.ServeHTTP(httptest.NewRecorder(), request, caddyhttp.HandlerFunc(next.ServeHTTP)))
	require.True(t, next.called.Load())
	require.Equal(t, "runner.internal:5001", next.lastUpstream)
	require.Zero(t, calls.Load())
}

func TestServeHTTP_DirectTargetRejectsScheme(t *testing.T) {
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, testToken, decodeToken(t, r))
		writeResolveReply(w, servingReply(apprunnerroute.CachedRoute{
			EnvironmentID:  "env",
			TargetKind:     apprunnerroute.TargetKindDirect,
			DirectUpstream: "http://127.0.0.1:18080",
			AppID:          "app",
			TenantID:       "tenant",
		}))
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	next := &testNextHandler{}
	rec := httptest.NewRecorder()
	r := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
	require.NoError(t, m.ServeHTTP(rec, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.False(t, next.called.Load())
}

func TestServeHTTP_BearerSchemeCaseInsensitive(t *testing.T) {
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, testToken, decodeToken(t, r))
		writeResolveReply(w, servingReply(apprunnerroute.CachedRoute{
			TargetKind:  apprunnerroute.TargetKindK8sService,
			ServiceName: "apprunner-x", Namespace: "ns",
			ServicePort: 5001,
			AppID:       "app-1", TenantID: "tenant-1", EnvironmentID: "env-1",
			DeploymentID: "deployment", ServingRevisionID: "revision", AssignmentGeneration: 1,
		}))
	})
	defer srv.Close()

	for _, scheme := range []string{"Bearer", "bearer", "BEARER", "bEaReR"} {
		t.Run(scheme, func(t *testing.T) {
			m := newTestMiddleware(t, srv.URL)
			next := &testNextHandler{}
			r := httptest.NewRequest("POST", "/v1/chat-messages", nil)
			r.Header.Set("Authorization", scheme+" "+testToken)
			ctx := context.WithValue(r.Context(), caddyhttp.VarsCtxKey, map[string]any{})
			r = r.WithContext(ctx)
			require.NoError(t, m.ServeHTTP(httptest.NewRecorder(), r, caddyhttp.HandlerFunc(next.ServeHTTP)))
			assert.Contains(t, next.lastUpstream, "apprunner-x.ns.svc.cluster.local",
				"scheme %q must be recognised", scheme)
		})
	}
}

func TestServeHTTP_UnsupportedEndpointDoesNotResolveOrForward(t *testing.T) {
	m := newTestMiddleware(t, "http://enterprise.invalid")
	next := &testNextHandler{}
	r := newRequestWithCaddyVars("POST", "/v1/parameters", testToken)
	r.Header.Set(headerClientUpstream, "http://attacker.example")
	r.Header.Set(runtimeidentity.Header, "forged-identity")
	w := httptest.NewRecorder()

	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.False(t, next.called.Load())
	assertNoUpstream(t, r)
	assertContextHeadersStripped(t, r.Header)
}

func TestServeHTTP_Enterprise404_Returns401(t *testing.T) {
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	r := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
	w := httptest.NewRecorder()
	next := &testNextHandler{}
	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.False(t, next.called.Load())
	assertNoUpstream(t, r)
}

func TestServeHTTP_UnknownTokenReturns401AndIsCachedNegatively(t *testing.T) {
	var calls atomic.Int32
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		writeResolveReply(w, unknownTokenReply())
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	mini := miniredisStart(t)
	redisCli := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { _ = redisCli.Close() })
	m.redisCli = redisCli
	raw, err := json.Marshal(unknownTokenReply())
	require.NoError(t, err)

	next := &testNextHandler{}
	r := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
	w := httptest.NewRecorder()
	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.False(t, next.called.Load())
	assertNoUpstream(t, r)
	assert.Equal(t, int32(1), calls.Load())

	require.NoError(t, mini.Set(apprunnerroute.RouteCacheKey(m.hashToken(testToken)), string(raw)))
	cachedNext := &testNextHandler{}
	cached := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
	cachedWriter := httptest.NewRecorder()
	require.NoError(t, m.ServeHTTP(cachedWriter, cached, caddyhttp.HandlerFunc(cachedNext.ServeHTTP)))
	assert.Equal(t, http.StatusUnauthorized, cachedWriter.Code)
	assert.False(t, cachedNext.called.Load())
	assertNoUpstream(t, cached)
	assert.Equal(t, int32(1), calls.Load(), "a cached unknown-token verdict must not re-ask Enterprise")
}

func TestServeHTTP_NotReadyEnv_Returns503(t *testing.T) {
	replyBody := apprunnerroute.APITokenResolution{
		Decision: apprunnerroute.APITokenServiceUnavailable,
		Route: &apprunnerroute.CachedRoute{
			EnvironmentID: "env",
			Namespace:     "ns",
			ServicePort:   5001,
			AppID:         "app", TenantID: "tenant",
			DeploymentID: "deployment", ServingRevisionID: "revision", AssignmentGeneration: 1,
		},
	}
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeResolveReply(w, replyBody)
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)

	r1 := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
	w1 := httptest.NewRecorder()
	require.NoError(t, m.ServeHTTP(w1, r1, caddyhttp.HandlerFunc((&testNextHandler{}).ServeHTTP)))
	assert.Equal(t, http.StatusServiceUnavailable, w1.Code)

	replyBody.Route.ServiceName = "apprunner-abc12345"
	replyBody.Route.TargetKind = apprunnerroute.TargetKindK8sService
	replyBody.Decision = apprunnerroute.APITokenAvailable
	r2 := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
	w2 := httptest.NewRecorder()
	next2 := &testNextHandler{}
	require.NoError(t, m.ServeHTTP(w2, r2, caddyhttp.HandlerFunc(next2.ServeHTTP)))
	assert.Equal(t, http.StatusOK, w2.Code)
	assert.Contains(t, next2.lastUpstream, "apprunner-abc12345.ns.svc.cluster.local")
}

func TestServeHTTP_DeletingEnv_Returns503(t *testing.T) {
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeResolveReply(w, apprunnerroute.APITokenResolution{
			Decision: apprunnerroute.APITokenEnvironmentDeleting,
			Route: &apprunnerroute.CachedRoute{
				TargetKind:  apprunnerroute.TargetKindK8sService,
				ServiceName: "apprunner-deadbeef",
				Namespace:   "ns",
				ServicePort: 5001,
				AppID:       "app", TenantID: "tenant",
			},
		})
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	next := &testNextHandler{}
	r := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
	w := httptest.NewRecorder()
	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.False(t, next.called.Load())
}

func TestServeHTTP_InstanceUndeployed_Returns503(t *testing.T) {
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeResolveReply(w, apprunnerroute.APITokenResolution{
			Decision: apprunnerroute.APITokenDeploymentUndeployed,
			Route: &apprunnerroute.CachedRoute{
				EnvironmentID: "env",
				TargetKind:    apprunnerroute.TargetKindK8sService,
				Namespace:     "ns",
				ServiceName:   "apprunner-abc12345",
				ServicePort:   5001,
				AppID:         "app", TenantID: "tenant",
				DeploymentID: "deployment",
			},
		})
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	next := &testNextHandler{}
	r := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
	w := httptest.NewRecorder()
	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.False(t, next.called.Load())
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, runtimeproxy.CodeDeploymentUndeployed, body["code"])
}

func TestServeHTTP_InstanceDeploying_Returns503(t *testing.T) {
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeResolveReply(w, apprunnerroute.APITokenResolution{
			Decision: apprunnerroute.APITokenDeploymentDeploying,
			Route: &apprunnerroute.CachedRoute{
				EnvironmentID: "env",
				TargetKind:    apprunnerroute.TargetKindK8sService,
				Namespace:     "ns",
				ServiceName:   "apprunner-abc12345",
				ServicePort:   5001,
				AppID:         "app", TenantID: "tenant",
				DeploymentID: "deployment",
			},
		})
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	next := &testNextHandler{}
	r := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
	w := httptest.NewRecorder()
	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.False(t, next.called.Load())
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, runtimeproxy.CodeDeploymentNotReady, body["code"])
}

func TestServeHTTP_MissingDecisionFailsClosed(t *testing.T) {
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeResolveReply(w, apprunnerroute.APITokenResolution{
			Route: &apprunnerroute.CachedRoute{
				EnvironmentID: "env",
				TargetKind:    apprunnerroute.TargetKindK8sService,
				Namespace:     "ns",
				ServiceName:   "apprunner-legacy",
				ServicePort:   5001,
				AppID:         "app", TenantID: "tenant",
			},
		})
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	next := &testNextHandler{}
	r := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
	w := httptest.NewRecorder()
	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.False(t, next.called.Load())
}

func TestServeHTTP_Enterprise500_FailsClosed(t *testing.T) {
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	next := &testNextHandler{}
	r := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
	w := httptest.NewRecorder()
	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.False(t, next.called.Load())
	assertNoUpstream(t, r)
}

func TestServeHTTP_Enterprise5xx_NotCached(t *testing.T) {
	var calls atomic.Int32
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	for range 3 {
		r := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
		_ = m.ServeHTTP(httptest.NewRecorder(), r, caddyhttp.HandlerFunc((&testNextHandler{}).ServeHTTP))
	}
	assert.Equal(t, int32(3), calls.Load(), "5xx must never cache (no positive or negative)")
}

func TestServeHTTP_EnterpriseUnreachable_FailsClosed(t *testing.T) {
	u, _ := url.Parse("http://127.0.0.1:1")
	m := newTestMiddleware(t, u.String())
	next := &testNextHandler{}
	r := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
	w := httptest.NewRecorder()
	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.False(t, next.called.Load())
	assertNoUpstream(t, r)
}

// Dify answers errors as {code, message, status} and challenges every 401
// (libs/external_api.py); a client that switched over parses ours the same way.
func TestRespondError_MirrorsDifyErrorSkeleton(t *testing.T) {
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeResolveReply(w, apprunnerroute.APITokenResolution{Decision: apprunnerroute.APITokenRevoked})
	})
	defer srv.Close()
	m := newTestMiddleware(t, srv.URL)
	r := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
	w := httptest.NewRecorder()
	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc((&testNextHandler{}).ServeHTTP)))

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Equal(t, `Bearer realm="api"`, w.Header().Get("WWW-Authenticate"))
	var body struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Status  int    `json:"status"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, runtimeproxy.CodeUnauthorized, body.Code)
	assert.Equal(t, "Access token is invalid", body.Message)
	assert.Equal(t, http.StatusUnauthorized, body.Status)
}

// Dify answers a stop for a task it no longer knows with success
// (service_api/app/workflow.py), so a stop that lost the race with the run
// finishing must not read back as a credential failure.
func TestServeHTTP_StopAfterRunFinished_ReturnsSuccess(t *testing.T) {
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeResolveReply(w, fileUploadTestRoute())
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	next := &testNextHandler{}
	taskID := "11111111-1111-4111-8111-111111111111"
	r := newRequestWithCaddyVars("POST", "/v1/workflows/tasks/"+taskID+"/stop", testToken)
	w := httptest.NewRecorder()
	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))

	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"result":"success"}`, w.Body.String())
	assert.False(t, next.called.Load())
}

func TestServeHTTP_StopWithUnknownToken_Returns401(t *testing.T) {
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeResolveReply(w, unknownTokenReply())
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	next := &testNextHandler{}
	taskID := "11111111-1111-4111-8111-111111111111"
	r := newRequestWithCaddyVars("POST", "/v1/chat-messages/"+taskID+"/stop", testToken)
	w := httptest.NewRecorder()
	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.False(t, next.called.Load())
	assertNoUpstream(t, r)
	assert.Equal(t, "/v1/chat-messages/"+taskID+"/stop", r.URL.Path)
}

func TestExtractBearer(t *testing.T) {
	cases := []struct {
		name, auth, want string
	}{
		{"empty", "", ""},
		{"missing prefix", testToken, ""},
		{"canonical", "Bearer " + testToken, testToken},
		{"lowercase scheme", "bearer " + testToken, testToken},
		{"uppercase scheme", "BEARER " + testToken, testToken},
		{"mixed case scheme", "BeArEr " + testToken, testToken},
		{"multiple spaces", "Bearer  " + testToken, testToken},
		{"basic auth ignored", "Basic dXNlcjpwYXNz", ""},
		{"three fields rejected", "Bearer " + testToken + " trailing", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			if tc.auth != "" {
				r.Header.Set("Authorization", tc.auth)
			}
			assert.Equal(t, tc.want, extractBearer(r))
		})
	}
}

func TestHashToken_Deterministic(t *testing.T) {
	m := newTestMiddleware(t, "http://x")
	a := m.hashToken(testToken)
	b := m.hashToken(testToken)
	c := m.hashToken(testToken + "different")
	assert.NotEmpty(t, a)
	assert.Equal(t, a, b)
	assert.NotEqual(t, a, c)
	assert.NotContains(t, a, testToken, "plaintext must not leak through digest")
}

// The gateway digest MUST equal what Enterprise computes for the same token and
// secret, or a primed/invalidated L2 entry can never be matched across the two
// services. Both sides funnel through apprunnerroute.RouteDigest; pin the
// gateway side to that shared function so a hand-rolled variant that drifts the
// algorithm is caught here.
func TestHashToken_MatchesSharedRouteDigest(t *testing.T) {
	m := newTestMiddleware(t, "http://x")
	assert.Equal(t, apprunnerroute.RouteDigest(m.InnerSecret, testToken), m.hashToken(testToken))
}

func TestGatewayCaddyfileSeparatesServiceAPIV1AndV2(t *testing.T) {
	raw, err := os.ReadFile("../../../../hack/configs/gateway/Caddyfile")
	require.NoError(t, err)

	adapter := caddyconfig.GetAdapter("caddyfile")
	require.NotNil(t, adapter)
	_, _, err = adapter.Adapt(raw, nil)
	require.NoError(t, err, "gateway Caddyfile must adapt")

	cfg := string(raw)
	apiStart := strings.Index(cfg, "api.dify.local {")
	require.NotEqual(t, -1, apiStart, "gateway Caddyfile must define api.dify.local")
	apiSite := cfg[apiStart:]

	v2Block := caddyfileHandleBlock(t, apiSite, "handle /v2/*")
	assert.Contains(t, v2Block, "dify_appdeploy_service_api_router")
	assert.Contains(t, v2Block, "file_api_url http://api:5001")
	assert.Contains(t, v2Block, "uri replace /v2/ /v1/")
	assert.Contains(t, v2Block, "reverse_proxy {vars.dify_upstream}")

	v1Block := caddyfileHandleBlock(t, apiSite, "handle /v1/*")
	assert.NotContains(t, v1Block, "dify_appdeploy_service_api_router")
	assert.Contains(t, v1Block, "reverse_proxy http://api:5001")
}

func caddyfileHandleBlock(t *testing.T, cfg, marker string) string {
	t.Helper()
	start := strings.Index(cfg, marker)
	require.NotEqual(t, -1, start, "missing %s block", marker)

	open := strings.Index(cfg[start:], "{")
	require.NotEqual(t, -1, open, "missing opening brace for %s", marker)
	open += start

	depth := 0
	for i := open; i < len(cfg); i++ {
		switch cfg[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return cfg[start : i+1]
			}
		}
	}
	t.Fatalf("missing closing brace for %s", marker)
	return ""
}

func TestUnmarshalCaddyfile_Minimal(t *testing.T) {
	m := &Middleware{}
	d := caddyfile.NewTestDispenser(`dify_appdeploy_service_api_router {
		enterprise_url http://enterprise:8082
		inner_secret   secret
	}`)
	require.NoError(t, m.UnmarshalCaddyfile(d))
	assert.Equal(t, "http://enterprise:8082", m.EnterpriseURL)
	assert.Equal(t, "secret", m.InnerSecret)
	assert.Empty(t, m.RedisDSN)
}

func TestUnmarshalCaddyfile_AllFields(t *testing.T) {
	m := &Middleware{}
	d := caddyfile.NewTestDispenser(`dify_appdeploy_service_api_router {
		enterprise_url    http://e:8082
		inner_secret      s
		redis_dsn         redis://r:6379
		file_api_url      http://dify:5001
	}`)
	require.NoError(t, m.UnmarshalCaddyfile(d))
	assert.Equal(t, "http://e:8082", m.EnterpriseURL)
	assert.Equal(t, "s", m.InnerSecret)
	assert.Equal(t, "redis://r:6379", m.RedisDSN)
	assert.Equal(t, "http://dify:5001", m.FileAPIURL)
}

func TestUnmarshalCaddyfile_RejectsInlineArgs(t *testing.T) {
	m := &Middleware{}
	d := caddyfile.NewTestDispenser("dify_appdeploy_service_api_router http://e:8082 secret")
	require.Error(t, m.UnmarshalCaddyfile(d))
}

func TestUnmarshalCaddyfile_UnknownSubdirective(t *testing.T) {
	m := &Middleware{}
	d := caddyfile.NewTestDispenser(`dify_appdeploy_service_api_router {
		enterprise_url http://e:8082
		inner_secret   s
		mystery_field  42
	}`)
	err := m.UnmarshalCaddyfile(d)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "mystery_field")
}

func TestUnmarshalCaddyfile_RejectsFallbackUpstream(t *testing.T) {
	m := &Middleware{}
	d := caddyfile.NewTestDispenser(`dify_appdeploy_service_api_router {
		fallback_upstream api:5001
	}`)
	require.Error(t, m.UnmarshalCaddyfile(d))
}

func TestProvision_ExpandsEnvPlaceholders(t *testing.T) {
	mini := miniredisStart(t)
	t.Setenv("TEST_INNER_SECRET", "expanded-secret")
	t.Setenv("TEST_REDIS_DSN", "redis://"+mini.Addr())

	m := &Middleware{
		EnterpriseURL: "http://enterprise:8082",
		InnerSecret:   "{env.TEST_INNER_SECRET}",
		RedisDSN:      "{env.TEST_REDIS_DSN}",
		FileAPIURL:    "http://dify:5001",
	}
	require.NoError(t, m.Provision(caddy.Context{Context: t.Context()}))
	t.Cleanup(func() { _ = m.Cleanup() })

	assert.Equal(t, "expanded-secret", m.InnerSecret)
	assert.Equal(t, "redis://"+mini.Addr(), m.RedisDSN)
}

func TestProvision_RejectsUnsetRedisDSN(t *testing.T) {
	m := &Middleware{
		EnterpriseURL: "http://enterprise:8082",
		InnerSecret:   "local-secret",
		RedisDSN:      "{env.TOTALLY_UNSET_TEST_VAR}",
	}
	err := m.Provision(caddy.Context{Context: t.Context()})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "redis_dsn is required")
}

func TestProvision_RejectsInvalidConfiguration(t *testing.T) {
	cases := []struct {
		name string
		m    Middleware
		want string
	}{
		{
			name: "relative enterprise URL",
			m: Middleware{
				EnterpriseURL: "enterprise:8082", InnerSecret: "secret",
				RedisDSN: "redis://redis:6379/0", FileAPIURL: "http://dify:5001",
			},
			want: "enterprise_url must use http or https",
		},
		{
			name: "enterprise URL without host",
			m: Middleware{
				EnterpriseURL: "http:", InnerSecret: "secret",
				RedisDSN: "redis://redis:6379/0", FileAPIURL: "http://dify:5001",
			},
			want: "enterprise_url host is required",
		},
		{
			name: "blank inner secret",
			m: Middleware{
				EnterpriseURL: "http://enterprise:8082", InnerSecret: " \t ",
				RedisDSN: "redis://redis:6379/0", FileAPIURL: "http://dify:5001",
			},
			want: "inner_secret is required",
		},
		{
			name: "redis URL without host",
			m: Middleware{
				EnterpriseURL: "http://enterprise:8082", InnerSecret: "secret",
				RedisDSN: "redis:///0", FileAPIURL: "http://dify:5001",
			},
			want: "redis_dsn host is required",
		},
		{
			name: "unsupported redis URL scheme",
			m: Middleware{
				EnterpriseURL: "http://enterprise:8082", InnerSecret: "secret",
				RedisDSN: "http://redis:6379/0", FileAPIURL: "http://dify:5001",
			},
			want: "parse redis_dsn",
		},
		{
			name: "blank file API URL",
			m: Middleware{
				EnterpriseURL: "http://enterprise:8082", InnerSecret: "secret",
				RedisDSN: "redis://redis:6379/0", FileAPIURL: " \t ",
			},
			want: "file_api_url is required",
		},
		{
			name: "relative file API URL",
			m: Middleware{
				EnterpriseURL: "http://enterprise:8082", InnerSecret: "secret",
				RedisDSN: "redis://redis:6379/0", FileAPIURL: "dify:5001",
			},
			want: "file_api_url must use http or https",
		},
		{
			name: "file API URL without host",
			m: Middleware{
				EnterpriseURL: "http://enterprise:8082", InnerSecret: "secret",
				RedisDSN: "redis://redis:6379/0", FileAPIURL: "http:",
			},
			want: "file_api_url host is required",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.m.Provision(caddy.Context{Context: t.Context()})
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestProvision_RejectsUnusableRedisDSN(t *testing.T) {
	m := &Middleware{
		EnterpriseURL: "http://enterprise:8082",
		InnerSecret:   "secret",
		RedisDSN:      "redis://redis:6379/not-a-number",
		FileAPIURL:    "http://dify:5001",
	}
	err := m.Provision(caddy.Context{Context: t.Context()})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "connect to redis")
	assert.Nil(t, m.redisCli)
}

func TestServeHTTP_RedisL2_Hit_SkipsRPC(t *testing.T) {
	var rpcCalls atomic.Int32
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		rpcCalls.Add(1)
	})
	defer srv.Close()

	mini := miniredisStart(t)
	m := newTestMiddleware(t, srv.URL)
	m.redisCli = redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { _ = m.redisCli.Close() })

	resolution := servingReply(apprunnerroute.CachedRoute{
		EnvironmentID:     "env-uuid",
		TargetKind:        apprunnerroute.TargetKindK8sService,
		Namespace:         "ns",
		ServiceName:       "apprunner-abc12345",
		ServicePort:       5001,
		AppID:             "app-uuid",
		TenantID:          "tenant-uuid",
		DeploymentID:      "deployment",
		ServingRevisionID: "revision", AssignmentGeneration: 1,
	})
	payload, err := json.Marshal(resolution)
	require.NoError(t, err)
	key := apprunnerroute.RouteCacheKey(m.hashToken(testToken))
	require.NoError(t, mini.Set(key, string(payload)))

	next := &testNextHandler{}
	r := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
	require.NoError(t, m.ServeHTTP(httptest.NewRecorder(), r, caddyhttp.HandlerFunc(next.ServeHTTP)))

	assert.True(t, next.called.Load())
	assert.Contains(t, next.lastUpstream, "apprunner-abc12345.ns.svc.cluster.local")
	assert.Equal(t, int32(0), rpcCalls.Load(),
		"L2 hit must skip the inner RPC entirely")
}

func TestServeHTTP_RedisL2_RevokedTombstone_ReturnsUnauthorized(t *testing.T) {
	var rpcCalls atomic.Int32
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		rpcCalls.Add(1)
	})
	defer srv.Close()

	mini := miniredisStart(t)
	m := newTestMiddleware(t, srv.URL)
	m.redisCli = redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { _ = m.redisCli.Close() })

	payload, err := json.Marshal(apprunnerroute.APITokenResolution{Decision: apprunnerroute.APITokenRevoked})
	require.NoError(t, err)
	key := apprunnerroute.RouteCacheKey(m.hashToken(testToken))
	require.NoError(t, mini.Set(key, string(payload)))

	next := &testNextHandler{}
	rec := httptest.NewRecorder()
	r := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
	require.NoError(t, m.ServeHTTP(rec, r, caddyhttp.HandlerFunc(next.ServeHTTP)))

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.False(t, next.called.Load())
	assertNoUpstream(t, r)
	assert.Equal(t, int32(0), rpcCalls.Load())
}

func TestServeHTTP_RedisL2MissQueriesEnterprise(t *testing.T) {
	var rpcCalls atomic.Int32
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		rpcCalls.Add(1)
		writeResolveReply(w, servingReply(apprunnerroute.CachedRoute{
			EnvironmentID: "env", TargetKind: apprunnerroute.TargetKindK8sService, Namespace: "ns",
			ServiceName: "apprunner-x", ServicePort: 5001,
			AppID: "a", TenantID: "t",
			DeploymentID: "deployment", ServingRevisionID: "revision", AssignmentGeneration: 1,
		}))
	})
	defer srv.Close()

	mini := miniredisStart(t)
	m := newTestMiddleware(t, srv.URL)
	m.redisCli = redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { _ = m.redisCli.Close() })

	r := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
	require.NoError(t, m.ServeHTTP(httptest.NewRecorder(), r, caddyhttp.HandlerFunc((&testNextHandler{}).ServeHTTP)))
	assert.Equal(t, int32(1), rpcCalls.Load())
}

func TestServeHTTP_RedisDown_FailsClosedWithoutRPC(t *testing.T) {
	var rpcCalls atomic.Int32
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		rpcCalls.Add(1)
		writeResolveReply(w, servingReply(apprunnerroute.CachedRoute{
			TargetKind:  apprunnerroute.TargetKindK8sService,
			ServiceName: "apprunner-x", Namespace: "ns",
			ServicePort: 5001,
			AppID:       "a", TenantID: "t", EnvironmentID: "e",
		}))
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	m.redisCli = redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 50 * time.Millisecond})
	t.Cleanup(func() { _ = m.redisCli.Close() })

	next := &testNextHandler{}
	r := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
	w := httptest.NewRecorder()
	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.False(t, next.called.Load())
	assertNoUpstream(t, r)
	assert.Equal(t, int32(0), rpcCalls.Load())
}

func TestServeHTTP_RedisL2DecodeFailure_FailsClosedWithoutRPC(t *testing.T) {
	var rpcCalls atomic.Int32
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		rpcCalls.Add(1)
	})
	defer srv.Close()

	mini := miniredisStart(t)
	m := newTestMiddleware(t, srv.URL)
	m.redisCli = redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { _ = m.redisCli.Close() })
	require.NoError(t, mini.Set(apprunnerroute.RouteCacheKey(m.hashToken(testToken)), "not-json"))

	next := &testNextHandler{}
	r := newRequestWithCaddyVars("POST", "/v1/chat-messages", testToken)
	w := httptest.NewRecorder()
	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.False(t, next.called.Load())
	assertNoUpstream(t, r)
	assert.Equal(t, int32(0), rpcCalls.Load())
}

func newFileUploadRequest(t *testing.T, bearer, user, filename, fileContent string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	require.NoError(t, mw.WriteField("user", user))
	part, err := mw.CreateFormFile("file", filename)
	require.NoError(t, err)
	_, err = part.Write([]byte(fileContent))
	require.NoError(t, err)
	require.NoError(t, mw.Close())

	r := httptest.NewRequest(http.MethodPost, pathFilesUpload, &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	if bearer != "" {
		r.Header.Set("Authorization", "Bearer "+bearer)
	}
	ctx := context.WithValue(r.Context(), caddyhttp.VarsCtxKey, map[string]any{})
	return r.WithContext(ctx)
}

func newFileOnlyUploadRequest(t *testing.T, bearer, filename, fileContent string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", filename)
	require.NoError(t, err)
	_, err = part.Write([]byte(fileContent))
	require.NoError(t, err)
	require.NoError(t, mw.Close())

	r := httptest.NewRequest(http.MethodPost, pathFilesUpload, &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	if bearer != "" {
		r.Header.Set("Authorization", "Bearer "+bearer)
	}
	ctx := context.WithValue(r.Context(), caddyhttp.VarsCtxKey, map[string]any{})
	return r.WithContext(ctx)
}

func newFileFirstUploadRequest(t *testing.T, bearer, user, filename, fileContent string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", filename)
	require.NoError(t, err)
	_, err = io.WriteString(part, fileContent)
	require.NoError(t, err)
	require.NoError(t, mw.WriteField("user", user))
	require.NoError(t, mw.Close())

	r := httptest.NewRequest(http.MethodPost, pathFilesUpload, &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Header.Set("Authorization", "Bearer "+bearer)
	ctx := context.WithValue(r.Context(), caddyhttp.VarsCtxKey, map[string]any{})
	return r.WithContext(ctx)
}

func writeFileGrantReply(t *testing.T, w http.ResponseWriter) {
	t.Helper()
	reply, err := protojson.Marshal(&appdeployv1.MintServiceApiFileGrantResponse{
		Grant: "file-grant-token", ExpiresAt: 1893456000,
	})
	require.NoError(t, err)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(reply)
}

func fileUploadTestRoute() apprunnerroute.APITokenResolution {
	return servingReply(apprunnerroute.CachedRoute{
		TargetKind: apprunnerroute.TargetKindK8sService, ServiceName: "apprunner-x", Namespace: "ns", ServicePort: 5001,
		AppID: "app", TenantID: "tenant", EnvironmentID: "env",
		DeploymentID: "deployment", ServingRevisionID: "revision", AssignmentGeneration: 1,
	})
}

func TestServeHTTP_FileUploadMintsGrantAndStreamsFileToDify(t *testing.T) {
	route := fileUploadTestRoute()
	var grantCalls atomic.Int32
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/inner/api/app-deploy/service-api-file-grant" {
			writeResolveReply(w, route)
			return
		}
		grantCalls.Add(1)
		raw, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		var body struct {
			TenantID      string `json:"tenant_id"`
			AppID         string `json:"app_id"`
			EnvironmentID string `json:"environment_id"`
			User          string `json:"user"`
		}
		require.NoError(t, json.Unmarshal(raw, &body))
		assert.Equal(t, route.Route.TenantID, body.TenantID)
		assert.Equal(t, route.Route.AppID, body.AppID)
		assert.Equal(t, route.Route.EnvironmentID, body.EnvironmentID)
		assert.Equal(t, "alice", body.User)
		reply, err := protojson.Marshal(&appdeployv1.MintServiceApiFileGrantResponse{
			Grant: "file-grant-token", ExpiresAt: 1893456000,
		})
		require.NoError(t, err)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(reply)
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	next := &testNextHandler{}
	r := newFileUploadRequest(t, testToken, "alice", "contract.pdf", "file-bytes-here")
	require.NoError(t, m.ServeHTTP(httptest.NewRecorder(), r, caddyhttp.HandlerFunc(next.ServeHTTP)))

	require.True(t, next.called.Load())
	assert.Equal(t, int32(1), grantCalls.Load())
	assert.Equal(t, "Bearer file-grant-token", next.lastHeaders.Get("Authorization"))
	assert.Equal(t, testFileAPIUpstream, next.lastUpstream)
	assert.Equal(t, pathDifyFilesUpload, r.URL.Path)
	assert.Contains(t, string(next.lastBody), "file-bytes-here")
	assert.Contains(t, next.lastHeaders.Get("Content-Type"), "multipart/form-data")
}

// Dify reads user out of the parsed form, so a client is free to send the file
// first; that ordering is spooled rather than refused.
func TestServeHTTP_FileUploadSpoolsPartsAheadOfUser(t *testing.T) {
	var grantCalls atomic.Int32
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/inner/api/app-deploy/service-api-file-grant" {
			writeResolveReply(w, fileUploadTestRoute())
			return
		}
		grantCalls.Add(1)
		writeFileGrantReply(t, w)
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	next := &testNextHandler{}
	r := newFileFirstUploadRequest(t, testToken, "alice", "contract.pdf", "file-bytes-here")
	require.NoError(t, m.ServeHTTP(httptest.NewRecorder(), r, caddyhttp.HandlerFunc(next.ServeHTTP)))

	require.True(t, next.called.Load())
	assert.Equal(t, int32(1), grantCalls.Load())
	assert.Equal(t, "Bearer file-grant-token", next.lastHeaders.Get("Authorization"))
	assert.Equal(t, testFileAPIUpstream, next.lastUpstream)
	assert.Contains(t, string(next.lastBody), "file-bytes-here")
	assert.Contains(t, string(next.lastBody), "contract.pdf")
	assert.NotContains(t, string(next.lastBody), "alice", "the caller's user is ours to interpret, not dify's")
}

func TestServeHTTP_FileUploadWithoutUserReturns400(t *testing.T) {
	var grantCalls atomic.Int32
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/inner/api/app-deploy/service-api-file-grant" {
			grantCalls.Add(1)
			return
		}
		writeResolveReply(w, fileUploadTestRoute())
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	next := &testNextHandler{}
	r := newFileOnlyUploadRequest(t, testToken, "contract.pdf", "file-bytes-here")
	w := httptest.NewRecorder()
	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.False(t, next.called.Load())
	assert.Equal(t, int32(0), grantCalls.Load())
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, codeInvalidParam, body["code"])
	assert.Equal(t, "user form field is required", body["message"])
}

func TestServeHTTP_FileUploadOverSpoolLimitReturns413(t *testing.T) {
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeResolveReply(w, fileUploadTestRoute())
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	next := &testNextHandler{}
	r := newFileFirstUploadRequest(t, testToken, "alice", "big.bin",
		strings.Repeat("x", maxSpooledUploadBytes+1))
	w := httptest.NewRecorder()
	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))

	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
	assert.False(t, next.called.Load())
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, codeFileTooLarge, body["code"])
}

// A spooled part is unlinked the moment it is created, so no failure path can
// leave one behind to be cleaned up later.
func TestSpoolPartLeavesNoFileOnDisk(t *testing.T) {
	var raw bytes.Buffer
	mw := multipart.NewWriter(&raw)
	part, err := mw.CreateFormFile("file", "a.txt")
	require.NoError(t, err)
	_, err = io.WriteString(part, "body")
	require.NoError(t, err)
	require.NoError(t, mw.Close())

	filePart, err := multipart.NewReader(&raw, mw.Boundary()).NextPart()
	require.NoError(t, err)
	file, read, err := spoolPart(filePart, maxSpooledUploadBytes)
	require.NoError(t, err)
	require.Equal(t, int64(4), read)
	t.Cleanup(func() { _ = file.Close() })

	_, err = os.Stat(file.Name())
	require.ErrorIs(t, err, os.ErrNotExist)
	content, err := io.ReadAll(file)
	require.NoError(t, err)
	require.Equal(t, "body", string(content))
}

func TestServeHTTP_FileUploadGrantRPCBadRequestReturns400(t *testing.T) {
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/inner/api/app-deploy/service-api-file-grant" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		writeResolveReply(w, fileUploadTestRoute())
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	next := &testNextHandler{}
	r := newFileUploadRequest(t, testToken, "", "contract.pdf", "file-bytes-here")
	w := httptest.NewRecorder()
	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.False(t, next.called.Load())
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, codeInvalidParam, body["code"])
}

func TestServeHTTP_FileUploadGrantRPCFailureReturns503(t *testing.T) {
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/inner/api/app-deploy/service-api-file-grant" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		writeResolveReply(w, fileUploadTestRoute())
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	next := &testNextHandler{}
	r := newFileUploadRequest(t, testToken, "alice", "contract.pdf", "file-bytes-here")
	w := httptest.NewRecorder()
	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.False(t, next.called.Load())
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, codeFileGrantUnavailable, body["code"])
}

// File upload reuses the ordinary route decision: a revoked token is rejected
// before the multipart body is ever touched.
func TestServeHTTP_FileUploadWithRevokedTokenReusesRouteDecision(t *testing.T) {
	srv := enterpriseServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeResolveReply(w, apprunnerroute.APITokenResolution{Decision: apprunnerroute.APITokenRevoked})
	})
	defer srv.Close()

	m := newTestMiddleware(t, srv.URL)
	next := &testNextHandler{}
	r := newFileUploadRequest(t, testToken, "alice", "contract.pdf", "file-bytes-here")
	w := httptest.NewRecorder()
	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.False(t, next.called.Load())
}

func miniredisStart(t *testing.T) *miniredis.Miniredis {
	t.Helper()
	srv, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(srv.Close)
	return srv
}

func ptr[T any](value T) *T {
	return &value
}
