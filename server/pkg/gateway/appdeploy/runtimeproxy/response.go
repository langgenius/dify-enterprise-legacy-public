package runtimeproxy

import (
	"io"
	"net/http"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/difyapi"
)

const (
	CodeTokenInvalid           = "token_invalid"
	CodeUnauthorized           = "unauthorized"
	CodeForbidden              = "forbidden"
	CodeNotFound               = "not_found"
	CodeAppRunnerNotDeployed   = "apprunner_not_deployed"
	CodeDeploymentUndeployed   = "deployment_undeployed"
	CodeDeploymentNotReady     = "deployment_not_ready"
	CodeWebAppNotFound         = "web_app_not_found"
	CodeWebAppDisabled         = "web_app_disabled"
	CodeWebAppAccessDenied     = "web_app_access_denied"
	CodeEnvironmentUnavailable = "environment_unavailable"
	CodeEnterpriseUnavailable  = "enterprise_unavailable"
)

type Response struct {
	Status  int
	Code    string
	Message string
}

// Unroutable reports a request nothing here can answer -- a stop for a task
// this proxy holds no route for. Channels that answer such a request
// themselves test this; every other denial is a verdict on the caller.
func (r Response) Unroutable() bool {
	return r.Status == http.StatusUnauthorized && r.Code == CodeTokenInvalid
}

func WriteError(w http.ResponseWriter, response Response) error {
	return difyapi.WriteBearerError(w, response.Status, response.Code, response.Message)
}

func WriteTaskStopped(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, `{"result":"success"}`)
	return nil
}

var apiTokenDenials = map[apprunnerroute.APITokenDecision]Response{
	apprunnerroute.APITokenRevoked: {
		http.StatusUnauthorized, CodeUnauthorized, "Access token is invalid",
	},
	apprunnerroute.APITokenDeveloperAPIDisabled: {
		http.StatusForbidden, CodeForbidden, "The app's API service has been disabled.",
	},
	apprunnerroute.APITokenEnvironmentDeleting: {
		http.StatusServiceUnavailable, CodeAppRunnerNotDeployed, "environment is being deleted",
	},
	apprunnerroute.APITokenServiceUnavailable: {
		http.StatusServiceUnavailable, CodeAppRunnerNotDeployed, "apprunner not deployed for this environment",
	},
	apprunnerroute.APITokenDeploymentUndeployed: {
		http.StatusServiceUnavailable, CodeDeploymentUndeployed, "deployment is not deployed",
	},
	apprunnerroute.APITokenDeploymentDeploying: {
		http.StatusServiceUnavailable, CodeDeploymentNotReady, "deployment is in progress",
	},
	apprunnerroute.APITokenDeploymentPending: {
		http.StatusServiceUnavailable, CodeDeploymentNotReady, "deployment is in progress",
	},
}

var webAppDenials = map[apprunnerroute.WebAppDecision]Response{
	apprunnerroute.WebAppNotFound: {
		http.StatusNotFound, CodeWebAppNotFound, "webapp not found",
	},
	apprunnerroute.WebAppDisabled: {
		http.StatusForbidden, CodeWebAppDisabled, "webapp is disabled",
	},
	apprunnerroute.WebAppPassportInvalid: {
		http.StatusUnauthorized, CodeUnauthorized, "unauthorized",
	},
	apprunnerroute.WebAppAccessDenied: {
		http.StatusForbidden, CodeWebAppAccessDenied, "webapp access denied",
	},
	apprunnerroute.WebAppNotDeployed: {
		http.StatusServiceUnavailable, CodeAppRunnerNotDeployed, "app-runner is not deployed",
	},
	apprunnerroute.WebAppUndeployed: {
		http.StatusServiceUnavailable, CodeAppRunnerNotDeployed, "app-runner is not deployed",
	},
	apprunnerroute.WebAppNotReady: {
		http.StatusServiceUnavailable, CodeDeploymentNotReady, "deployment is not ready",
	},
	apprunnerroute.WebAppEnvironmentUnavailable: {
		http.StatusServiceUnavailable, CodeEnvironmentUnavailable, "environment is unavailable",
	},
}

// DenyAPIToken answers what to send back for a decision and false when the
// decision forwards. A decision this build does not know is a deny: the
// gateway holds no judgment of its own to fall back on.
func DenyAPIToken(decision apprunnerroute.APITokenDecision) (Response, bool) {
	if decision == apprunnerroute.APITokenAvailable {
		return Response{}, false
	}
	if denial, ok := apiTokenDenials[decision]; ok {
		return denial, true
	}
	return apiTokenDenials[apprunnerroute.APITokenDeploymentPending], true
}

func DenyWebApp(decision apprunnerroute.WebAppDecision) (Response, bool) {
	if decision == apprunnerroute.WebAppAllow {
		return Response{}, false
	}
	if denial, ok := webAppDenials[decision]; ok {
		return denial, true
	}
	return EnterpriseUnavailable(), true
}

func EnterpriseUnavailable() Response {
	return Response{
		Status:  http.StatusServiceUnavailable,
		Code:    CodeEnterpriseUnavailable,
		Message: "enterprise routing service unavailable",
	}
}

func routeTargetUnavailable() *Response {
	return &Response{
		Status:  http.StatusServiceUnavailable,
		Code:    CodeAppRunnerNotDeployed,
		Message: "app-runner route target unavailable",
	}
}

func identityUnavailable() *Response {
	return &Response{
		Status:  http.StatusServiceUnavailable,
		Code:    CodeEnterpriseUnavailable,
		Message: "runtime identity signing unavailable",
	}
}

func taskRoutingUnavailable() *Response {
	return &Response{
		Status:  http.StatusServiceUnavailable,
		Code:    CodeEnterpriseUnavailable,
		Message: "task routing unavailable",
	}
}

func invalidTaskCredentials() *Response {
	return &Response{
		Status:  http.StatusUnauthorized,
		Code:    CodeTokenInvalid,
		Message: "invalid task credentials",
	}
}
