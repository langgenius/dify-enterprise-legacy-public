package apprunner

import (
	"errors"

	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
)

type RunFailureCode string

const (
	RunFailureInvalidRequest  RunFailureCode = "invalid_request"
	RunFailureInvalidParam    RunFailureCode = "invalid_param"
	RunFailureNotFound        RunFailureCode = "not_found"
	RunFailureServiceNotReady RunFailureCode = "service_not_ready"
	RunFailureQueueFull       RunFailureCode = "queue_full"
	RunFailureRequestTimeout  RunFailureCode = "request_timeout"
	RunFailureRequestCanceled RunFailureCode = "request_canceled"
	RunFailureExecutionFailed RunFailureCode = "execution_failed"
	RunFailureInternalError   RunFailureCode = "internal_error"
	// RunFailureChatTurnNotPersisted carries Dify's own code for a turn whose
	// message row was never saved, so a client sees the failure it already knows.
	RunFailureChatTurnNotPersisted RunFailureCode = "internal_server_error"
)

// DifyInternalErrorMessage is the message text Dify pairs with that code.
const DifyInternalErrorMessage = "Internal Server Error, please contact support."

type RunFailure struct {
	Code    RunFailureCode `json:"code"`
	Message string         `json:"message"`
}

// Only Failure crosses the wire; the rest is what the runner's own log needs.
type RunError struct {
	Failure      RunFailure
	Stage        FailureStage
	DeploymentID string
	RevisionID   string
	RunnerID     string
	Cause        error
}

func (e *RunError) Error() string {
	return e.Failure.Message
}

func (e *RunError) Unwrap() error {
	return e.Cause
}

func newRunError(code RunFailureCode, message string, cause error) error {
	return &RunError{Failure: RunFailure{Code: code, Message: message}, Cause: cause}
}

func (r *Runner) runtimeFailure(
	code RunFailureCode,
	message string,
	target WorkflowTarget,
	stage FailureStage,
	cause error,
) error {
	return &RunError{
		Failure:      RunFailure{Code: code, Message: message},
		Stage:        stage,
		DeploymentID: target.DeploymentID,
		RevisionID:   target.RevisionID,
		RunnerID:     r.RunnerID(),
		Cause:        cause,
	}
}

// result_too_large is the worker's own result overflowing the frame cap, a
// server-side condition rather than an oversized client payload.
func runFailureCode(code string) RunFailureCode {
	switch code {
	case "revision_not_loaded", "worker_not_running", "worker_manager_stopped", "worker_busy":
		return RunFailureServiceNotReady
	case "request_timeout":
		return RunFailureRequestTimeout
	case "request_canceled":
		return RunFailureRequestCanceled
	case "request_too_large":
		return RunFailureInvalidRequest
	case "workflow_execute_failed", "workflow_request_error":
		return RunFailureExecutionFailed
	default:
		return RunFailureInternalError
	}
}

type controlPlaneError struct {
	cause error
}

func (e *controlPlaneError) Error() string {
	return e.cause.Error()
}

func (e *controlPlaneError) Unwrap() error {
	return e.cause
}

func newControlPlaneError(cause error) error {
	return &controlPlaneError{cause: cause}
}

func isTransientControlPlaneError(err error) bool {
	var controlPlaneErr *controlPlaneError
	if !errors.As(err, &controlPlaneErr) {
		return false
	}
	return enterpriseclient.IsTransient(err)
}

type runtimeReconcileError struct {
	cause error
}

func (e *runtimeReconcileError) Error() string {
	return e.cause.Error()
}

func (e *runtimeReconcileError) Unwrap() error {
	return e.cause
}

func isRuntimeReconcileError(err error) bool {
	var reconcileErr *runtimeReconcileError
	return errors.As(err, &reconcileErr)
}
