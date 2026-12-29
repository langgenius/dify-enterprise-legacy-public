package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	_ "github.com/go-kratos/kratos/contrib/encoding/json/v3"
	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/stretchr/testify/require"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/app-runner-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	apprunner "github.com/langgenius/dify-enterprise/pkg/apprunner"
	"github.com/langgenius/dify-enterprise/pkg/difyapi"
)

type workflowHTTPTestHarness struct {
	server   *kratoshttp.Server
	identity runtimeidentity.Identity
}

func newWorkflowHTTPTestHarness(t *testing.T) *workflowHTTPTestHarness {
	t.Helper()
	runner := newTestRunner(t)
	srv := kratoshttp.NewServer()
	route := srv.Route("/")
	route.POST("/v1/workflows/run", runWorkflowHandler(runner, apprunner.ResponseModeBlocking))
	route.POST("/v1/workflows/tasks/{task_id}/stop", stopWorkflowHandler(runner))

	identity := runtimeidentity.Identity{
		AppID:         "app-1",
		TenantID:      "tenant-1",
		EnvironmentID: "env-1",
		DeploymentID:  "deployment-1",
		RevisionID:    "revision-1",
		TaskID:        "11111111-1111-1111-1111-111111111111",
		Generation:    1,
		InvokeFrom:    runtimeidentity.InvokeFromServiceAPI,
		ExpiresAt:     time.Now().Add(runtimeidentity.RequestIdentityLifetime).Unix(),
	}
	return &workflowHTTPTestHarness{server: srv, identity: identity}
}

func (h *workflowHTTPTestHarness) newRequest(method, path string, body []byte) *http.Request {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req.WithContext(runtimeidentity.ContextWithIdentity(req.Context(), h.identity))
}

func TestCapRequestBody(t *testing.T) {
	cases := []struct {
		name         string
		size         int
		wantTooLarge bool
	}{
		{"under cap succeeds", requestBodyMaxBytes - 1, false},
		{"exactly at cap succeeds", requestBodyMaxBytes, false},
		{"over cap rejected", requestBodyMaxBytes + 1, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := bytes.Repeat([]byte("a"), tc.size)
			req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
			rec := httptest.NewRecorder()

			err := capRequestBody(rec, req)

			var tooLarge *http.MaxBytesError
			require.Equal(t, tc.wantTooLarge, errors.As(err, &tooLarge))
			if tc.wantTooLarge {
				return
			}
			require.NoError(t, err)
			got, readErr := io.ReadAll(req.Body)
			require.NoError(t, readErr)
			require.Len(t, got, tc.size)
		})
	}
}

func TestRunWorkflowHandlerRequestBodyCap(t *testing.T) {
	harness := newWorkflowHTTPTestHarness(t)
	newRequest := func(body []byte) *http.Request {
		return harness.newRequest(http.MethodPost, "/v1/workflows/run", body)
	}

	t.Run("oversized body rejected with 413", func(t *testing.T) {
		oversized := bytes.Repeat([]byte("a"), requestBodyMaxBytes+1)
		rec := httptest.NewRecorder()
		harness.server.ServeHTTP(rec, newRequest(oversized))

		require.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
		var got difyapi.Error
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
		require.Equal(t, "request_too_large", got.Code)
		require.Equal(t, requestTooLargeMessage, got.Message)
	})

	t.Run("malformed body returns stable message", func(t *testing.T) {
		rec := httptest.NewRecorder()
		harness.server.ServeHTTP(rec, newRequest([]byte(`{"response_mode":`)))

		require.Equal(t, http.StatusBadRequest, rec.Code)
		var got difyapi.Error
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
		require.Equal(t, "invalid_request", got.Code)
		require.Equal(t, invalidRequestMessage, got.Message)
	})

	t.Run("normal body reaches runner logic unaffected", func(t *testing.T) {
		rec := httptest.NewRecorder()
		harness.server.ServeHTTP(rec, newRequest([]byte(`{"response_mode":"blocking","user":"end-user-1","inputs":{}}`)))

		require.Equal(t, http.StatusServiceUnavailable, rec.Code)
		var got difyapi.Error
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
		require.Equal(t, "service_not_ready", got.Code)
	})

	t.Run("missing user rejected with 400", func(t *testing.T) {
		rec := httptest.NewRecorder()
		harness.server.ServeHTTP(rec, newRequest([]byte(`{"response_mode":"blocking","inputs":{}}`)))

		require.Equal(t, http.StatusBadRequest, rec.Code)
		var got difyapi.Error
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
		require.Equal(t, "invalid_param", got.Code)
		require.Equal(t, "user is required", got.Message)
	})
}

func TestRunWorkflowHandlerValidatesTraceSessionBody(t *testing.T) {
	harness := newWorkflowHTTPTestHarness(t)

	for name, test := range map[string]struct {
		raw     string
		message string
	}{
		"null": {
			raw:     `null`,
			message: "trace_session_id must be a string",
		},
		"number": {
			raw:     `42`,
			message: "trace_session_id must be a string",
		},
		"object": {
			raw:     `{}`,
			message: "trace_session_id must be a string",
		},
		"boolean": {
			raw:     `true`,
			message: "trace_session_id must be a string",
		},
		"empty": {
			raw:     `""`,
			message: "trace_session_id must be 1 to 200 characters after trimming",
		},
		"blank": {
			raw:     `"   "`,
			message: "trace_session_id must be 1 to 200 characters after trimming",
		},
		"too long": {
			raw:     `"` + strings.Repeat("a", 201) + `"`,
			message: "trace_session_id must be 1 to 200 characters after trimming",
		},
	} {
		t.Run(name, func(t *testing.T) {
			req := harness.newRequest(http.MethodPost, "/v1/workflows/run", []byte(
				`{"user":"user-1","inputs":{},"trace_session_id":`+test.raw+`}`,
			))
			rec := httptest.NewRecorder()

			harness.server.ServeHTTP(rec, req)

			require.Equal(t, http.StatusBadRequest, rec.Code)
			var got difyapi.Error
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
			require.Equal(t, "invalid_param", got.Code)
			require.Equal(t, test.message, got.Message)
		})
	}
}

func TestRunWorkflowHandlerIgnoresInvalidLowerPriorityTraceSessionBody(t *testing.T) {
	harness := newWorkflowHTTPTestHarness(t)
	req := harness.newRequest(
		http.MethodPost,
		"/v1/workflows/run?trace_session_id=query-session",
		[]byte(`{"user":"user-1","inputs":{},"trace_session_id":null}`),
	)
	rec := httptest.NewRecorder()

	harness.server.ServeHTTP(rec, req)

	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
}

func TestUnassignedRevisionReturnsServiceUnavailable(t *testing.T) {
	harness := newWorkflowHTTPTestHarness(t)
	tests := map[string]struct {
		path string
		body []byte
	}{
		"run": {
			path: "/v1/workflows/run",
			body: []byte(`{"response_mode":"blocking","user":"end-user-1","inputs":{}}`),
		},
		"cancel": {
			path: "/v1/workflows/tasks/" + harness.identity.TaskID + "/stop",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			harness.server.ServeHTTP(rec, harness.newRequest(http.MethodPost, tt.path, tt.body))

			require.Equal(t, http.StatusServiceUnavailable, rec.Code)
			var got difyapi.Error
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
			require.Equal(t, "service_not_ready", got.Code)
			require.Equal(t, http.StatusServiceUnavailable, got.Status)
		})
	}
}

func TestWorkflowHandlersRejectInvalidRuntimeTaskIdentity(t *testing.T) {
	for name, test := range map[string]struct {
		path   string
		mutate func(*runtimeidentity.Identity)
	}{
		"run missing task": {
			path: "/v1/workflows/run",
			mutate: func(identity *runtimeidentity.Identity) {
				identity.TaskID = ""
				identity.Generation = 0
			},
		},
		"stop task mismatch": {
			path:   "/v1/workflows/tasks/22222222-2222-2222-2222-222222222222/stop",
			mutate: func(*runtimeidentity.Identity) {},
		},
	} {
		t.Run(name, func(t *testing.T) {
			harness := newWorkflowHTTPTestHarness(t)
			test.mutate(&harness.identity)
			req := harness.newRequest(http.MethodPost, test.path, []byte(`{"user":"end-user-1","inputs":{}}`))
			rec := httptest.NewRecorder()

			harness.server.ServeHTTP(rec, req)

			require.Equal(t, http.StatusUnauthorized, rec.Code)
			var got difyapi.Error
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
			require.Equal(t, "runtime_identity_invalid", got.Code)
		})
	}
}

// Dify's payload models give inputs no default and response_mode a literal
// type, so a body that omits the one or misspells the other is a 400 there and
// must be a 400 here too, on both run routes.
func TestRunRoutesValidateInputsAndResponseMode(t *testing.T) {
	routes := map[string]struct {
		path string
		tail string
	}{
		"workflows run": {path: "/v1/workflows/run"},
		"chat messages": {path: "/v1/chat-messages", tail: `,"query":"hi"`},
	}
	bodies := map[string]string{
		"missing inputs":        `{"user":"u1"`,
		"null inputs":           `{"user":"u1","inputs":null`,
		"invalid response mode": `{"user":"u1","inputs":{},"response_mode":"stream"`,
		"empty response mode":   `{"user":"u1","inputs":{},"response_mode":""`,
	}
	wantMessage := map[string]string{
		"missing inputs":        "inputs is required",
		"null inputs":           "inputs is required",
		"invalid response mode": "response_mode must be blocking or streaming",
		"empty response mode":   "response_mode must be blocking or streaming",
	}

	for routeName, route := range routes {
		harness := newWorkflowHTTPTestHarness(t)
		if route.path == "/v1/chat-messages" {
			harness = newChatHTTPTestHarness(t)
		}
		for bodyName, body := range bodies {
			t.Run(routeName+"/"+bodyName, func(t *testing.T) {
				rec := httptest.NewRecorder()
				harness.server.ServeHTTP(rec, harness.newRequest(
					http.MethodPost, route.path, []byte(body+route.tail+"}")))

				require.Equal(t, http.StatusBadRequest, rec.Code)
				var got difyapi.Error
				require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
				require.Equal(t, "invalid_param", got.Code)
				require.Equal(t, wantMessage[bodyName], got.Message)
			})
		}
	}
}

// Kratos answers an unmatched route out of http.DefaultServeMux, which the debug
// server's net/http/pprof import has registered the profile endpoints on.
func TestRuntimeServerAnswersStrayPathsAsJSONAndHidesPprof(t *testing.T) {
	srv, err := NewRuntimeHTTPServer(
		&conf.Server{ControlPlane: &conf.Server_ControlPlane{InnerSecret: trustTestSecret}},
		newTestRunner(t),
	)
	require.NoError(t, err)

	for name, tt := range map[string]struct {
		method     string
		path       string
		wantStatus int
		wantCode   string
	}{
		"stray path":   {http.MethodGet, "/nope", http.StatusNotFound, "not_found"},
		"pprof index":  {http.MethodGet, "/debug/pprof/", http.StatusNotFound, "not_found"},
		"pprof heap":   {http.MethodGet, "/debug/pprof/heap", http.StatusNotFound, "not_found"},
		"wrong method": {http.MethodGet, "/v1/workflows/run", http.StatusMethodNotAllowed, "method_not_allowed"},
	} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))

			require.Equal(t, tt.wantStatus, rec.Code)
			var got difyapi.Error
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
			require.Equal(t, tt.wantCode, got.Code)
			require.Equal(t, tt.wantStatus, got.Status)
		})
	}
}
