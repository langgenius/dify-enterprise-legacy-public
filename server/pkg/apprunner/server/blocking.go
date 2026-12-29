package server

import (
	"errors"
	"net/http"

	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"

	apprunner "github.com/langgenius/dify-enterprise/pkg/apprunner"
)

func blockRun(ctx kratoshttp.Context, delivery *runDelivery) error {
	terminal, err := delivery.session.Wait(ctx.Request().Context())
	switch {
	case errors.Is(err, apprunner.ErrRunNoTerminal):
		logRunFailure(http.StatusInternalServerError, apprunner.RunFailureInternalError,
			"deployment_id", delivery.target.DeploymentID,
			"revision_id", delivery.target.RevisionID,
			"error", err,
		)
		return delivery.delivered(writeWorkflowError(ctx, http.StatusInternalServerError,
			string(apprunner.RunFailureInternalError), internalErrorMessage))
	case err != nil:
		return delivery.clientGone()
	}

	if failure := terminal.Failure; failure != nil {
		status := statusForRunFailure(failure.Code)
		logRunFailure(status, failure.Code,
			"deployment_id", delivery.target.DeploymentID,
			"revision_id", delivery.target.RevisionID,
		)
		return delivery.delivered(writeWorkflowError(ctx, status, string(failure.Code), failure.Message))
	}
	return delivery.delivered(ctx.Blob(http.StatusOK, "application/json", terminal.Payload))
}
