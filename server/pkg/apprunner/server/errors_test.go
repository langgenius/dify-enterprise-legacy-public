package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/stretchr/testify/require"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/app-runner-conf/v1"
	apprunner "github.com/langgenius/dify-enterprise/pkg/apprunner"
	"github.com/langgenius/dify-enterprise/pkg/difyapi"
)

func TestStatusForRunFailure(t *testing.T) {
	tests := map[apprunner.RunFailureCode]int{
		apprunner.RunFailureInvalidRequest:  http.StatusBadRequest,
		apprunner.RunFailureInvalidParam:    http.StatusBadRequest,
		apprunner.RunFailureServiceNotReady: http.StatusServiceUnavailable,
		apprunner.RunFailureQueueFull:       http.StatusTooManyRequests,
		apprunner.RunFailureRequestTimeout:  http.StatusGatewayTimeout,
		apprunner.RunFailureRequestCanceled: http.StatusConflict,
		apprunner.RunFailureExecutionFailed: http.StatusInternalServerError,
		apprunner.RunFailureInternalError:   http.StatusInternalServerError,
		apprunner.RunFailureCode("unknown"): http.StatusInternalServerError,
	}
	for code, want := range tests {
		t.Run(string(code), func(t *testing.T) {
			require.Equal(t, want, statusForRunFailure(code))
		})
	}
}

func TestWriteRunErrorMapsRunFailure(t *testing.T) {
	tests := map[string]struct {
		code    apprunner.RunFailureCode
		message string
	}{
		"revision is not assigned": {
			code:    apprunner.RunFailureServiceNotReady,
			message: "revision is not assigned to this runner",
		},
		"revision load failed": {
			code:    apprunner.RunFailureServiceNotReady,
			message: "revision failed to load",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cause := errors.New("control plane connection refused")
			runnerErr := &apprunner.RunError{
				Failure:      apprunner.RunFailure{Code: tt.code, Message: tt.message},
				Stage:        apprunner.FailureStageReconcile,
				DeploymentID: "deployment-1",
				RevisionID:   "revision-1",
				RunnerID:     "runner-1",
				Cause:        cause,
			}
			logs := captureServerLogs(t)
			rec := recordErrorResponse(t, func(ctx kratoshttp.Context) error {
				return writeRunError(ctx, fmt.Errorf("run workflow: %w", runnerErr))
			})

			require.Equal(t, http.StatusServiceUnavailable, rec.Code)
			var body difyapi.Error
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			require.Equal(t, string(tt.code), body.Code)
			require.Equal(t, tt.message, body.Message)
			require.Equal(t, http.StatusServiceUnavailable, body.Status)
			for _, internal := range []string{"deployment-1", "revision-1", "reconcile", "runner-1"} {
				require.NotContains(t, rec.Body.String(), internal)
			}
			require.NotContains(t, rec.Body.String(), cause.Error())

			logRecord := requireSingleServerLog(t, logs)
			require.Equal(t, "app-runner request failed", logRecord["msg"])
			require.Equal(t, string(tt.code), logRecord["code"])
			require.Equal(t, float64(http.StatusServiceUnavailable), logRecord["status"])
			require.Equal(t, "deployment-1", logRecord["deployment_id"])
			require.Equal(t, "revision-1", logRecord["revision_id"])
			require.Equal(t, "reconcile", logRecord["failure_stage"])
			require.Equal(t, "runner-1", logRecord["runner_id"])
			require.Equal(t, cause.Error(), logRecord["error"])
		})
	}
}

func TestWriteRunErrorHidesUnknownErrorAndLogsCause(t *testing.T) {
	cause := errors.New("database connection refused")
	logs := captureServerLogs(t)
	rec := recordErrorResponse(t, func(ctx kratoshttp.Context) error {
		return writeRunError(ctx, cause)
	})

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.JSONEq(t, `{
		"code":"internal_error",
		"message":"internal error",
		"status":500
	}`, rec.Body.String())
	require.NotContains(t, rec.Body.String(), cause.Error())

	logRecord := requireSingleServerLog(t, logs)
	require.Equal(t, "app-runner request failed", logRecord["msg"])
	require.Equal(t, "internal_error", logRecord["code"])
	require.Equal(t, float64(http.StatusInternalServerError), logRecord["status"])
	require.Equal(t, cause.Error(), logRecord["error"])
}

// An upload slow enough to outlive its identity is the caller's problem, and a
// 503 would tell a well-behaved client to retry a request that cannot succeed.
func TestWriteRunErrorAnswersExpiredRequestIdentityWith401(t *testing.T) {
	runnerErr := &apprunner.RunError{
		Failure: apprunner.RunFailure{
			Code:    apprunner.RunFailureServiceNotReady,
			Message: "revision is not serving",
		},
		Cause: apprunner.ErrRequestIdentityExpired,
	}

	rec := recordErrorResponse(t, func(ctx kratoshttp.Context) error {
		return writeRunError(ctx, fmt.Errorf("run workflow: %w", runnerErr))
	})

	require.Equal(t, http.StatusUnauthorized, rec.Code)
	var body difyapi.Error
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, "runtime_identity_invalid", body.Code)
}

func TestDebugHandlersHideBindErrors(t *testing.T) {
	debugRunner, err := apprunner.NewDebugRunner(&conf.Server{}, discardLogger())
	require.NoError(t, err)
	tests := map[string]kratoshttp.HandlerFunc{
		"load":   loadRevisionHandler(debugRunner),
		"unload": unloadRevisionHandler(debugRunner),
	}
	for name, handler := range tests {
		t.Run(name, func(t *testing.T) {
			srv := kratoshttp.NewServer()
			srv.Route("/").POST("/debug", handler)
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/debug", bytes.NewBufferString("{")))

			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.JSONEq(t, `{
				"code":"invalid_request",
				"message":"invalid request body",
				"status":400
			}`, rec.Body.String())
		})
	}
}

func recordErrorResponse(t *testing.T, handler kratoshttp.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	srv := kratoshttp.NewServer()
	srv.Route("/").GET("/error", handler)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/error", nil))
	return rec
}

func captureServerLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logs
}

func requireSingleServerLog(t *testing.T, logs *bytes.Buffer) map[string]any {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(logs.Bytes()))
	var record map[string]any
	require.NoError(t, decoder.Decode(&record))
	var extra any
	require.ErrorIs(t, decoder.Decode(&extra), io.EOF)
	return record
}
