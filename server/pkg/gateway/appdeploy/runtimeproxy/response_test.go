package runtimeproxy

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
)

func TestDenyAPIToken(t *testing.T) {
	tests := []struct {
		decision apprunnerroute.APITokenDecision
		denied   bool
		status   int
		code     string
	}{
		{apprunnerroute.APITokenAvailable, false, 0, ""},
		{apprunnerroute.APITokenRevoked, true, http.StatusUnauthorized, CodeUnauthorized},
		{apprunnerroute.APITokenDeveloperAPIDisabled, true, http.StatusForbidden, CodeForbidden},
		{apprunnerroute.APITokenEnvironmentDeleting, true, http.StatusServiceUnavailable, CodeAppRunnerNotDeployed},
		{apprunnerroute.APITokenServiceUnavailable, true, http.StatusServiceUnavailable, CodeAppRunnerNotDeployed},
		{apprunnerroute.APITokenDeploymentUndeployed, true, http.StatusServiceUnavailable, CodeDeploymentUndeployed},
		{apprunnerroute.APITokenDeploymentDeploying, true, http.StatusServiceUnavailable, CodeDeploymentNotReady},
		{apprunnerroute.APITokenDeploymentPending, true, http.StatusServiceUnavailable, CodeDeploymentNotReady},
		{apprunnerroute.APITokenDecision("from-a-newer-enterprise"), true, http.StatusServiceUnavailable, CodeDeploymentNotReady},
		{"", true, http.StatusServiceUnavailable, CodeDeploymentNotReady},
	}
	for _, tt := range tests {
		t.Run(string(tt.decision), func(t *testing.T) {
			denial, denied := DenyAPIToken(tt.decision)
			assert.Equal(t, tt.denied, denied)
			assert.Equal(t, tt.status, denial.Status)
			assert.Equal(t, tt.code, denial.Code)
		})
	}
}

func TestDenyWebApp(t *testing.T) {
	tests := []struct {
		decision apprunnerroute.WebAppDecision
		denied   bool
		status   int
		code     string
	}{
		{apprunnerroute.WebAppAllow, false, 0, ""},
		{apprunnerroute.WebAppNotFound, true, http.StatusNotFound, CodeWebAppNotFound},
		{apprunnerroute.WebAppDisabled, true, http.StatusForbidden, CodeWebAppDisabled},
		{apprunnerroute.WebAppPassportInvalid, true, http.StatusUnauthorized, CodeUnauthorized},
		{apprunnerroute.WebAppAccessDenied, true, http.StatusForbidden, CodeWebAppAccessDenied},
		{apprunnerroute.WebAppNotDeployed, true, http.StatusServiceUnavailable, CodeAppRunnerNotDeployed},
		{apprunnerroute.WebAppUndeployed, true, http.StatusServiceUnavailable, CodeAppRunnerNotDeployed},
		{apprunnerroute.WebAppNotReady, true, http.StatusServiceUnavailable, CodeDeploymentNotReady},
		{apprunnerroute.WebAppEnvironmentUnavailable, true, http.StatusServiceUnavailable, CodeEnvironmentUnavailable},
		{apprunnerroute.WebAppDecision("from-a-newer-enterprise"), true, http.StatusServiceUnavailable, CodeEnterpriseUnavailable},
		{"", true, http.StatusServiceUnavailable, CodeEnterpriseUnavailable},
	}
	for _, tt := range tests {
		t.Run(string(tt.decision), func(t *testing.T) {
			denial, denied := DenyWebApp(tt.decision)
			assert.Equal(t, tt.denied, denied)
			assert.Equal(t, tt.status, denial.Status)
			assert.Equal(t, tt.code, denial.Code)
		})
	}
}

// Every decision either forwards or names a response. A decision with neither
// would reach the writer as a zero status and become a 200 with an error body.
func TestEveryDecisionResolvesToAForwardOrAResponse(t *testing.T) {
	for _, decision := range []apprunnerroute.APITokenDecision{
		apprunnerroute.APITokenAvailable,
		apprunnerroute.APITokenRevoked,
		apprunnerroute.APITokenDeveloperAPIDisabled,
		apprunnerroute.APITokenEnvironmentDeleting,
		apprunnerroute.APITokenServiceUnavailable,
		apprunnerroute.APITokenDeploymentUndeployed,
		apprunnerroute.APITokenDeploymentDeploying,
		apprunnerroute.APITokenDeploymentPending,
	} {
		denial, denied := DenyAPIToken(decision)
		if denied {
			assert.NotZero(t, denial.Status, "decision %q", decision)
			assert.NotEmpty(t, denial.Code, "decision %q", decision)
			assert.NotEmpty(t, denial.Message, "decision %q", decision)
		}
	}
	for _, decision := range []apprunnerroute.WebAppDecision{
		apprunnerroute.WebAppAllow,
		apprunnerroute.WebAppNotFound,
		apprunnerroute.WebAppDisabled,
		apprunnerroute.WebAppPassportInvalid,
		apprunnerroute.WebAppAccessDenied,
		apprunnerroute.WebAppNotDeployed,
		apprunnerroute.WebAppNotReady,
		apprunnerroute.WebAppUndeployed,
		apprunnerroute.WebAppEnvironmentUnavailable,
	} {
		denial, denied := DenyWebApp(decision)
		if denied {
			assert.NotZero(t, denial.Status, "decision %q", decision)
			assert.NotEmpty(t, denial.Code, "decision %q", decision)
			assert.NotEmpty(t, denial.Message, "decision %q", decision)
		}
	}
}

func TestWriteError(t *testing.T) {
	recorder := httptest.NewRecorder()
	require.NoError(t, WriteError(recorder, Response{
		Status:  http.StatusServiceUnavailable,
		Code:    CodeDeploymentNotReady,
		Message: "deployment is in progress",
	}))

	assert.Equal(t, http.StatusServiceUnavailable, recorder.Code)
	assert.Equal(t, "application/json; charset=utf-8", recorder.Header().Get("Content-Type"))
	assert.JSONEq(t,
		`{"code":"deployment_not_ready","message":"deployment is in progress","status":503}`,
		recorder.Body.String())
}
