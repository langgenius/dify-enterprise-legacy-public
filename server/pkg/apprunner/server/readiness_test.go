package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/stretchr/testify/require"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/app-runner-conf/v1"
	apprunner "github.com/langgenius/dify-enterprise/pkg/apprunner"
)

func TestReadinessStatusCode(t *testing.T) {
	require.Equal(t, http.StatusOK, readinessStatusCode(apprunner.RunnerStatusOK))
	require.Equal(t, http.StatusOK, readinessStatusCode(apprunner.RunnerStatusDegraded))
	require.Equal(t, http.StatusServiceUnavailable, readinessStatusCode(apprunner.RunnerStatusNotReady))
	require.Panics(t, func() {
		readinessStatusCode("unknown")
	})
}

func TestReadyzHandlerReturnsObservedReadiness(t *testing.T) {
	debugRunner, err := apprunner.NewDebugRunner(&conf.Server{
		Advanced: &conf.Server_Advanced{},
	}, discardLogger())
	require.NoError(t, err)

	srv := kratoshttp.NewServer()
	srv.Route("/").GET("/readyz", readyzHandler(debugRunner.Runner))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	var response apprunner.ReadyResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
	require.Equal(t, apprunner.RunnerStatusNotReady, response.Status)
}
