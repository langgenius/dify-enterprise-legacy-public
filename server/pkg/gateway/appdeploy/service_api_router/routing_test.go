package service_api_router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClassifyRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		path string
		want requestTarget
	}{
		{name: "run workflow", path: "/v1/workflows/run", want: requestTargetAppRunner},
		{name: "send chat message", path: "/v1/chat-messages", want: requestTargetAppRunner},
		{name: "stop workflow", path: "/v1/workflows/tasks/11111111-1111-1111-1111-111111111111/stop", want: requestTargetAppRunner},
		{name: "stop chat message", path: "/v1/chat-messages/11111111-1111-1111-1111-111111111111/stop", want: requestTargetAppRunner},
		{name: "upload file", path: "/v1/files/upload", want: requestTargetAppRunner},
		{name: "list conversations", path: "/v1/conversations", want: requestTargetEnterprise},
		{name: "delete conversation", path: "/v1/conversations/conversation-id", want: requestTargetEnterprise},
		{name: "rename conversation", path: "/v1/conversations/conversation-id/name", want: requestTargetEnterprise},
		{name: "list messages", path: "/v1/messages", want: requestTargetEnterprise},
		{name: "list variables", path: "/v1/conversations/conversation-id/variables", want: requestTargetEnterprise},
		{name: "update variable", path: "/v1/conversations/conversation-id/variables/variable-id", want: requestTargetEnterprise},
		{name: "preview file", path: "/v1/files/file-id/preview", want: requestTargetEnterprise},
		{name: "unsupported parameters", path: "/v1/parameters", want: requestTargetUnsupported},
		{name: "nested conversation id", path: "/v1/conversations/a/b", want: requestTargetUnsupported},
		{name: "missing file id", path: "/v1/files//preview", want: requestTargetUnsupported},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, test.want, classifyRequest(test.path))
		})
	}
}

func TestServeHTTP_KnownEndpointWithWrongMethodRoutesToOwner(t *testing.T) {
	m := newTestMiddleware(t, "http://enterprise.internal:8082")
	m.enterpriseAPIUpstream = "enterprise.internal:8082"
	next := &testNextHandler{}
	r := newRequestWithCaddyVars(http.MethodPost, "/v1/messages?user=alice", testToken)

	require.NoError(t, m.ServeHTTP(httptest.NewRecorder(), r, caddyhttp.HandlerFunc(next.ServeHTTP)))

	require.True(t, next.called.Load())
	assert.Equal(t, "enterprise.internal:8082", next.lastUpstream)
}

func TestServeHTTP_EnterpriseEndpointPreservesAuthorization(t *testing.T) {
	m := newTestMiddleware(t, "http://enterprise.internal:8082")
	m.enterpriseAPIUpstream = "enterprise.internal:8082"
	next := &testNextHandler{}
	r := newRequestWithCaddyVars(http.MethodGet, "/v1/conversations?user=alice", testToken)
	r.Header.Set("Cookie", "session=browser-secret")
	r.Header.Set("X-CSRF-Token", "csrf-secret")
	poisonContextHeaders(r)

	require.NoError(t, m.ServeHTTP(httptest.NewRecorder(), r, caddyhttp.HandlerFunc(next.ServeHTTP)))

	require.True(t, next.called.Load())
	assert.Equal(t, "enterprise.internal:8082", next.lastUpstream)
	assert.Equal(t, "Bearer "+testToken, next.lastHeaders.Get("Authorization"))
	assertContextHeadersStripped(t, next.lastHeaders)
}

func TestServeHTTP_UnsupportedEndpointFailsClosed(t *testing.T) {
	m := newTestMiddleware(t, "http://enterprise.internal:8082")
	next := &testNextHandler{}
	r := newRequestWithCaddyVars(http.MethodGet, "/v1/parameters", testToken)
	w := httptest.NewRecorder()

	require.NoError(t, m.ServeHTTP(w, r, caddyhttp.HandlerFunc(next.ServeHTTP)))

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.False(t, next.called.Load())
	assertNoUpstream(t, r)
	assert.JSONEq(t, `{"code":"not_found","message":"unsupported appdeploy service api endpoint","status":404}`, w.Body.String())
}
