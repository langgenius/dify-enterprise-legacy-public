package biz

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
)

const deploymentOperationTerminalTimeout = 5 * time.Second

// DeploymentOperationFailure is what a failed operation records: the code the
// dashboard filters on, and the failure's own message.
type DeploymentOperationFailure struct {
	Code    DeploymentOperationFailureCode
	Message string
}

func (f DeploymentOperationFailure) Valid() bool {
	return f.Code.Valid()
}

// operationFailure files a failure under code. An empty message is ordinary:
// guards and reaper verdicts add nothing to the code, and
// DeploymentOperation.FailureText renders the code's default text.
func operationFailure(code DeploymentOperationFailureCode, message string) DeploymentOperationFailure {
	return DeploymentOperationFailure{
		Code:    code,
		Message: appdeploy.TruncateFailureMessage(strings.TrimSpace(message)),
	}
}

// defaultFailureMessage is what a code says when the failure said nothing. The
// dashboard renders it verbatim and holds no wording of its own, so a code that
// reaches the default below leaves an operator with nothing to act on;
// TestDefaultFailureMessage_CoversEveryCode keeps the switch complete.
func defaultFailureMessage(code DeploymentOperationFailureCode) string {
	switch code {
	case DeploymentOperationFailureCodeDeploymentInProgress:
		return "another deployment is already in progress for this app in this environment"
	case DeploymentOperationFailureCodeNothingToUndeploy:
		return "this app has nothing deployed in this environment"
	case DeploymentOperationFailureCodeDeploymentStateChanged:
		return "the deployment changed while this operation was being prepared"
	case DeploymentOperationFailureCodeApplicationUnavailable:
		return "the app is no longer available"
	case DeploymentOperationFailureCodeTargetEnvironmentUnavailable:
		return "the target environment cannot accept deployments right now"
	case DeploymentOperationFailureCodeTargetEnvironmentRemoved:
		return "the target environment was removed"
	case DeploymentOperationFailureCodeTargetEnvironmentInvalid:
		return "the target environment is misconfigured"
	case DeploymentOperationFailureCodeTargetEnvironmentAccessDenied:
		return "access to the target environment's cluster was denied"
	case DeploymentOperationFailureCodeVersionUnavailable:
		return "the requested version no longer exists"
	case DeploymentOperationFailureCodeVersionNotDeployable:
		return "the requested version cannot be deployed"
	case DeploymentOperationFailureCodeRequiredConfigurationMissing:
		return "the deployment is missing required configuration"
	case DeploymentOperationFailureCodeDeploymentConfigurationInvalid:
		return "the deployment configuration is invalid"
	case DeploymentOperationFailureCodeCredentialUnavailable:
		return "a credential this deployment needs is unavailable"
	case DeploymentOperationFailureCodeRuntimeUnavailable:
		return "the runtime could not be reached"
	case DeploymentOperationFailureCodeDeploymentTimeout:
		return "the deployment did not finish in time"
	case DeploymentOperationFailureCodeDeploymentInterrupted:
		return "the deployment was interrupted before it finished"
	case DeploymentOperationFailureCodeInternalError:
		return "the deployment failed for an internal reason"
	case DeploymentOperationFailureCodeEnvironmentCPUPoolExhausted:
		return "the target environment's CPU pool has no room for this deployment"
	case DeploymentOperationFailureCodeAppRunnerEnvCPULimitExceeded:
		return "the environment CPU pools together exceed the licensed CPU"
	default:
		return "the deployment failed"
	}
}

// DeploymentFailure is the product-safe classification of a failed deployment
// command, returned to the tenant that issued it. The original cause remains
// available for logs and tracing through errors.Unwrap, but must not reach that
// tenant: it is written for whoever operates the platform, and reaches them
// through the operation's history entry instead.
type DeploymentFailure struct {
	code  DeploymentOperationFailureCode
	cause error
}

func newDeploymentFailure(
	code DeploymentOperationFailureCode,
	cause error,
) *DeploymentFailure {
	if !code.Valid() {
		panic(fmt.Sprintf("invalid deployment failure code %q", code))
	}
	if cause == nil {
		panic("deployment failure requires a cause")
	}
	return &DeploymentFailure{code: code, cause: cause}
}

func (f *DeploymentFailure) Error() string {
	if f == nil || f.cause == nil {
		return "deployment failed"
	}
	return f.cause.Error()
}

func (f *DeploymentFailure) Unwrap() error {
	if f == nil {
		return nil
	}
	return f.cause
}

func (f *DeploymentFailure) Code() DeploymentOperationFailureCode {
	if f == nil {
		return ""
	}
	return f.code
}

func AsDeploymentFailure(err error) (*DeploymentFailure, bool) {
	var failure *DeploymentFailure
	if errors.As(err, &failure) {
		return failure, true
	}
	return nil, false
}

func (uc *DeploymentCommandUsecase) fail(ctx context.Context, op *processingOperation, cause error) error {
	code := classifyDeploymentCommandFailure(cause)
	return uc.failProcessing(ctx, op, operationFailure(code, cause.Error()), cause)
}

// refuse fails a request a guard refused before anything was done. The guard's
// sentinel only restates the code, so nothing is recorded beyond it.
func (uc *DeploymentCommandUsecase) refuse(
	ctx context.Context,
	op *processingOperation,
	code DeploymentOperationFailureCode,
	cause error,
) error {
	return uc.failProcessing(ctx, op, operationFailure(code, ""), cause)
}

func (uc *DeploymentCommandUsecase) failProcessing(
	ctx context.Context,
	op *processingOperation,
	failure DeploymentOperationFailure,
	cause error,
) error {
	finalizedAt := uc.now()
	code := failure.Code
	cmd := FinalizeDeploymentOperationCmd{
		ID:          op.id,
		Snapshot:    op.snapshot,
		Failure:     &failure,
		FinalizedAt: finalizedAt,
	}
	terminalCtx, cancel := detachedWriteContext(ctx, deploymentOperationTerminalTimeout)
	defer cancel()
	persistenceErr := uc.operations.FailProcessing(terminalCtx, cmd)
	if persistenceErr != nil {
		uc.logger.ErrorContext(
			terminalCtx,
			"persist deployment command failure",
			"operation_id", op.id,
			"failure_code", code,
			"cause", cause,
			"persistence_error", persistenceErr,
		)
		return newDeploymentFailure(
			DeploymentOperationFailureCodeInternalError,
			errors.Join(cause, fmt.Errorf("persist deployment operation terminal state: %w", persistenceErr)),
		)
	}
	uc.logger.WarnContext(
		terminalCtx,
		"deployment command did not start",
		"operation_id", op.id,
		"failure_code", code,
		"cause", cause,
	)
	return newDeploymentFailure(code, cause)
}

func classifyDeploymentCommandFailure(
	err error,
) DeploymentOperationFailureCode {
	switch {
	case errors.Is(err, context.Canceled):
		return DeploymentOperationFailureCodeDeploymentInterrupted
	case errors.Is(err, context.DeadlineExceeded):
		return DeploymentOperationFailureCodeDeploymentTimeout
	case errors.Is(err, ErrRevisionInProgress):
		return DeploymentOperationFailureCodeDeploymentInProgress
	case errors.Is(err, ErrAlreadyUndeployed):
		return DeploymentOperationFailureCodeNothingToUndeploy
	case errors.Is(err, ErrDeploymentConflict), errors.Is(err, ErrEnvironmentConflict):
		return DeploymentOperationFailureCodeDeploymentStateChanged
	case errors.Is(err, ErrAppNotFound), errors.Is(err, app.ErrAppNotFound):
		return DeploymentOperationFailureCodeApplicationUnavailable
	case errors.Is(err, ErrEnvironmentNotFound):
		return DeploymentOperationFailureCodeTargetEnvironmentRemoved
	case errors.Is(err, ErrInvalidEnvironmentNamespace):
		return DeploymentOperationFailureCodeTargetEnvironmentInvalid
	case errors.Is(err, ErrK8sUnauthorized), errors.Is(err, ErrK8sForbidden):
		return DeploymentOperationFailureCodeTargetEnvironmentAccessDenied
	case errors.Is(err, ErrEnvironmentCPUPoolExhausted):
		return DeploymentOperationFailureCodeEnvironmentCPUPoolExhausted
	case errors.Is(err, ErrAppRunnerEnvCPULimitExceeded):
		return DeploymentOperationFailureCodeAppRunnerEnvCPULimitExceeded
	case errors.Is(err, ErrEnvironmentNotReady),
		errors.Is(err, ErrEnvironmentBackendUnavailable):
		return DeploymentOperationFailureCodeTargetEnvironmentUnavailable
	case errors.Is(err, ErrSourceVersionNotFound):
		return DeploymentOperationFailureCodeVersionUnavailable
	case errors.Is(err, ErrSourceVersionNotDeployable),
		errors.Is(err, ErrAppModeUnsupported),
		errors.Is(err, ErrSourceTypeMismatch),
		errors.Is(err, ErrUnsupportedNodeType),
		errors.Is(err, ErrUnsupportedToolProviderType),
		errors.Is(err, ErrToolProviderTypeInvalid),
		errors.Is(err, ErrModelTypeUnsupported),
		errors.Is(err, dsl.ErrInvalidDSL),
		errors.Is(err, dsl.ErrProviderIDInvalid):
		return DeploymentOperationFailureCodeVersionNotDeployable
	case errors.Is(err, ErrSlotUnsatisfied),
		errors.Is(err, ErrToolDeclarationNotFound),
		errors.Is(err, ErrModelDeclarationNotFound):
		return DeploymentOperationFailureCodeRequiredConfigurationMissing
	case errors.Is(err, ErrInvalidCredentialSelection),
		errors.Is(err, ErrCredentialDeniedByPolicy),
		errors.Is(err, ErrCredentialGone):
		return DeploymentOperationFailureCodeCredentialUnavailable
	case errors.Is(err, ErrInvalidArgument), errors.Is(err, ErrEnvVarKeyConflict):
		return DeploymentOperationFailureCodeDeploymentConfigurationInvalid
	default:
		return DeploymentOperationFailureCodeInternalError
	}
}
