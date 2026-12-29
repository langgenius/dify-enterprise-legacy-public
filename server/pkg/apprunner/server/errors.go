package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"

	apprunner "github.com/langgenius/dify-enterprise/pkg/apprunner"
	"github.com/langgenius/dify-enterprise/pkg/difyapi"
)

type workflowErrorEvent struct {
	Event         string `json:"event"`
	WorkflowRunID string `json:"workflow_run_id"`
	Code          string `json:"code"`
	Status        int    `json:"status"`
	Message       string `json:"message"`
}

// chatErrorEvent repeats the conversation identity every frame of a chat turn
// carries; a chat client reads the turn it failed off the envelope, not off a
// workflow run id it was never told.
type chatErrorEvent struct {
	Event          string `json:"event"`
	ConversationID string `json:"conversation_id"`
	MessageID      string `json:"message_id"`
	CreatedAt      int64  `json:"created_at"`
	Code           string `json:"code"`
	Status         int    `json:"status"`
	Message        string `json:"message"`
}

const (
	internalErrorMessage    = "internal error"
	difyInternalErrorCode   = "internal_server_error"
	invalidRequestMessage   = "invalid request body"
	requestTooLargeMessage  = "request payload is too large"
	notFoundMessage         = "The requested URL was not found on the server."
	methodNotAllowedMessage = "The method is not allowed for the requested URL."
)

func runFailureFrame(terminal apprunner.RunTerminal) ([]byte, error) {
	failure := terminal.Failure
	if chat := terminal.Chat; chat != nil {
		return json.Marshal(chatErrorEvent{
			Event:          "error",
			ConversationID: chat.ConversationID,
			MessageID:      chat.MessageID,
			CreatedAt:      chat.CreatedAt,
			Code:           string(failure.Code),
			Status:         statusForRunFailure(failure.Code),
			Message:        failure.Message,
		})
	}
	return json.Marshal(workflowErrorEvent{
		Event:         "error",
		WorkflowRunID: terminal.WorkflowRunID,
		Code:          string(failure.Code),
		Status:        statusForRunFailure(failure.Code),
		Message:       failure.Message,
	})
}

func errorHandler(status int, code, message string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = difyapi.WriteError(w, status, code, message)
	})
}

// A run rejected by a cancellation that arrived before it is answered 409 and
// not 500: the client that submitted it is still reading, and a well-behaved one
// retries a 5xx. The tombstone is consumed by the attempt it rejected, so that
// retry would find nothing in its way and the cancelled run would execute.
func statusForRunFailure(code apprunner.RunFailureCode) int {
	switch code {
	case apprunner.RunFailureNotFound:
		return http.StatusNotFound
	case apprunner.RunFailureInvalidRequest, apprunner.RunFailureInvalidParam:
		return http.StatusBadRequest
	case apprunner.RunFailureServiceNotReady:
		return http.StatusServiceUnavailable
	case apprunner.RunFailureQueueFull:
		return http.StatusTooManyRequests
	case apprunner.RunFailureRequestCanceled:
		return http.StatusConflict
	case apprunner.RunFailureRequestTimeout:
		return http.StatusGatewayTimeout
	case apprunner.RunFailureChatTurnNotPersisted:
		return http.StatusInternalServerError
	default:
		return http.StatusInternalServerError
	}
}

func writeRunError(ctx kratoshttp.Context, err error) error {
	// An identity that ran out while the request was still uploading is answered
	// where it was minted, not as a runner that is out of service.
	if errors.Is(err, apprunner.ErrRequestIdentityExpired) {
		return writeRuntimeIdentityInvalid(ctx)
	}
	var runErr *apprunner.RunError
	if errors.As(err, &runErr) {
		status := statusForRunFailure(runErr.Failure.Code)
		logRunFailure(status, runErr.Failure.Code,
			"deployment_id", runErr.DeploymentID,
			"revision_id", runErr.RevisionID,
			"failure_stage", runErr.Stage,
			"runner_id", runErr.RunnerID,
			"error", runErr.Cause,
		)
		return writeWorkflowError(ctx, status, string(runErr.Failure.Code), runErr.Failure.Message)
	}
	logRunFailure(http.StatusInternalServerError, apprunner.RunFailureInternalError, "error", err)
	return writeWorkflowError(ctx, http.StatusInternalServerError,
		string(apprunner.RunFailureInternalError), internalErrorMessage)
}

func writeWorkflowError(ctx kratoshttp.Context, status int, code, message string) error {
	return difyapi.WriteError(ctx.Response(), status, code, message)
}

func writeRuntimeIdentityMissing(ctx kratoshttp.Context) error {
	return writeWorkflowError(ctx, http.StatusUnauthorized,
		"runtime_identity_missing", "runtime identity is missing")
}

func writeRuntimeIdentityInvalid(ctx kratoshttp.Context) error {
	return writeWorkflowError(ctx, http.StatusUnauthorized,
		"runtime_identity_invalid", "runtime identity is invalid")
}

func writeInvalidParam(ctx kratoshttp.Context, message string) error {
	return writeWorkflowError(ctx, http.StatusBadRequest, "invalid_param", message)
}

// The stage, the revision and the cause stay on this side of the wire: the client
// is told a code and a message, the operator is told why.
func logRunFailure(status int, code apprunner.RunFailureCode, attrs ...any) {
	slog.Warn("app-runner request failed", append([]any{
		"code", string(code),
		"status", status,
	}, attrs...)...)
}
