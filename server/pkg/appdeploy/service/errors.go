package service

import (
	stderrors "errors"
	"log/slog"
	"net/http"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/controltoken"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
)

func failedPrecondition(reason, message string) error {
	return errors.New(422, reason, message)
}

func mapError(err error) error {
	if err == nil {
		return nil
	}
	if failure, ok := biz.AsDeploymentFailure(err); ok {
		return mapDeploymentFailure(failure.Code())
	}
	switch {
	case stderrors.Is(err, biz.ErrDeploymentNotFound):
		return errors.NotFound(v1.ErrorReason_APPDEPLOY_DEPLOYMENT_NOT_FOUND.String(), "deployment not found")
	case stderrors.Is(err, biz.ErrRevisionNotFound):
		return errors.NotFound(v1.ErrorReason_APPDEPLOY_REVISION_NOT_FOUND.String(), "deployment revision not found")
	case stderrors.Is(err, biz.ErrSourceVersionNotFound):
		return errors.NotFound(v1.ErrorReason_APPDEPLOY_SOURCE_VERSION_NOT_FOUND.String(), "source version not found")
	case stderrors.Is(err, biz.ErrEnvironmentNotFound):
		return errors.NotFound(v1.ErrorReason_APPDEPLOY_ENVIRONMENT_NOT_FOUND.String(), "environment not found")
	case stderrors.Is(err, biz.ErrRunFileNotFound):
		return errors.NotFound(v1.ErrorReason_APPDEPLOY_RUN_FILE_NOT_FOUND.String(), "file not found")
	case stderrors.Is(err, biz.ErrChatMessageFileNotFound):
		return errors.NotFound(v1.ErrorReason_APPDEPLOY_RUN_FILE_NOT_FOUND.String(), "file not found")
	case stderrors.Is(err, biz.ErrConversationNotFound):
		return errors.NotFound(v1.ErrorReason_APPDEPLOY_CONVERSATION_NOT_FOUND.String(), "conversation not found")
	case stderrors.Is(err, biz.ErrChatMessageNotFound):
		return errors.NotFound(v1.ErrorReason_APPDEPLOY_CHAT_MESSAGE_NOT_FOUND.String(), "chat message not found")
	case stderrors.Is(err, biz.ErrRunnerNotFound):
		return errors.NotFound(v1.ErrorReason_APPDEPLOY_APP_RUNNER_NOT_FOUND.String(), "app-runner not found")
	case stderrors.Is(err, biz.ErrEnvironmentWebAppSettingNotFound):
		return errors.NotFound(v1.ErrorReason_APPDEPLOY_ENVIRONMENT_WEB_APP_SETTING_NOT_FOUND.String(), "environment web app setting not found")
	case stderrors.Is(err, biz.ErrSubjectNotFound):
		return errors.NotFound(v1.ErrorReason_APPDEPLOY_ACCESS_SUBJECT_NOT_FOUND.String(), "access subject not found")
	case stderrors.Is(err, biz.ErrAPIKeyNotFound):
		return errors.NotFound(v1.ErrorReason_APPDEPLOY_API_KEY_NOT_FOUND.String(), "api key not found")
	case stderrors.Is(err, app.ErrAppNotFound),
		stderrors.Is(err, biz.ErrAppNotFound),
		stderrors.Is(err, biz.ErrAppSiteNotFound):
		return errors.NotFound(v1.ErrorReason_APPDEPLOY_APP_NOT_FOUND.String(), "app not found")

	case stderrors.Is(err, biz.ErrDeploymentConflict):
		return errors.Conflict(v1.ErrorReason_APPDEPLOY_CONFLICT.String(), "conflicting concurrent update")
	case stderrors.Is(err, biz.ErrRevisionInProgress):
		return errors.Conflict(v1.ErrorReason_APPDEPLOY_DEPLOYMENT_IN_PROGRESS.String(), "a deployment is already in progress")
	case stderrors.Is(err, biz.ErrAlreadyUndeployed):
		return errors.Conflict(v1.ErrorReason_APPDEPLOY_ALREADY_UNDEPLOYED.String(), "already undeployed")
	case stderrors.Is(err, biz.ErrRevisionAlreadyTerminal):
		return errors.Conflict(v1.ErrorReason_APPDEPLOY_REVISION_ALREADY_TERMINAL.String(), "deployment revision already terminal")
	case stderrors.Is(err, biz.ErrAppHasActiveDeployments):
		return errors.Conflict(v1.ErrorReason_APPDEPLOY_APP_HAS_ACTIVE_DEPLOYMENTS.String(), "app has active deployments")
	case stderrors.Is(err, biz.ErrSourceVersionInUse):
		return errors.Conflict(v1.ErrorReason_APPDEPLOY_SOURCE_VERSION_IN_USE.String(), "source version is in use by an active deployment")
	case stderrors.Is(err, biz.ErrEnvVarKeyConflict):
		return errors.Conflict(v1.ErrorReason_APPDEPLOY_ENV_VAR_KEY_CONFLICT.String(), "deployment env var key conflict")
	case stderrors.Is(err, biz.ErrEnvironmentHasActiveDeployments):
		return errors.Conflict(v1.ErrorReason_APPDEPLOY_ENVIRONMENT_HAS_ACTIVE_DEPLOYMENTS.String(),
			"environment has active deployments")
	case stderrors.Is(err, biz.ErrEnvironmentConflict):
		return errors.Conflict(v1.ErrorReason_APPDEPLOY_ENVIRONMENT_CONFLICT.String(), "environment version conflict")
	case stderrors.Is(err, biz.ErrChatTurnAlreadyOpen):
		return errors.Conflict(v1.ErrorReason_APPDEPLOY_CONFLICT.String(), "task id already opened another chat turn")
	case stderrors.Is(err, biz.ErrChatMessageAlreadyCommitted):
		return errors.Conflict(v1.ErrorReason_APPDEPLOY_CONFLICT.String(), "task id already answered its chat turn")

	case stderrors.Is(err, biz.ErrDeploymentCPUNotApplicable):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_RESOURCE_NOT_APPLICABLE_FOR_MODE.String(), "deployment CPU is only allocatable in isolated environments")
	case stderrors.Is(err, biz.ErrCredentialGone):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_CREDENTIAL_GONE.String(), "credential no longer exists")
	case stderrors.Is(err, biz.ErrCredentialDeniedByPolicy):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_CREDENTIAL_DENIED_BY_POLICY.String(), "custom credentials are disabled by your administrator")
	case stderrors.Is(err, biz.ErrSourceVersionNotDeployable):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_SOURCE_VERSION_NOT_DEPLOYABLE.String(), "source version is not deployable")
	case stderrors.Is(err, biz.ErrUnsupportedNodeType):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_UNSUPPORTED_NODE_TYPE.String(), "workflow contains unsupported nodes")
	case stderrors.Is(err, biz.ErrUnsupportedToolProviderType):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_UNSUPPORTED_TOOL_PROVIDER_TYPE.String(), "unsupported tool provider type")
	case stderrors.Is(err, biz.ErrSlotUnsatisfied):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_SLOT_UNSATISFIED.String(), "required slot unsatisfied")
	case stderrors.Is(err, biz.ErrWorkflowToolProviderNotFound):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_WORKFLOW_NOT_DEPLOYABLE.String(), "workflow tool provider not found")
	case stderrors.Is(err, biz.ErrWorkflowToolVersionNotFound):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_WORKFLOW_NOT_DEPLOYABLE.String(), "workflow tool bound version not found")
	case stderrors.Is(err, biz.ErrWorkflowToolNotAWorkflow):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_WORKFLOW_NOT_DEPLOYABLE.String(), "workflow tool is not backed by a workflow app")
	case stderrors.Is(err, biz.ErrWorkflowToolParametersOutOfSync):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_WORKFLOW_NOT_DEPLOYABLE.String(), "workflow tool parameters are out of sync with its workflow")
	case stderrors.Is(err, biz.ErrWorkflowToolFileParameter):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_WORKFLOW_NOT_DEPLOYABLE.String(), "workflow tool file parameters are not supported")
	case stderrors.Is(err, biz.ErrWorkflowToolCycle):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_WORKFLOW_NOT_DEPLOYABLE.String(), "workflow tool dependencies form a cycle")
	case stderrors.Is(err, biz.ErrWorkflowToolDepthExceeded):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_WORKFLOW_NOT_DEPLOYABLE.String(), "workflow tool call depth exceeded")
	case stderrors.Is(err, biz.ErrWorkflowToolBudgetExceeded):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_WORKFLOW_NOT_DEPLOYABLE.String(), "workflow tool dependencies exceed artifact limits")
	case stderrors.Is(err, biz.ErrEnvironmentNotReady):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_ENVIRONMENT_NOT_READY.String(), "environment not ready")
	case stderrors.Is(err, biz.ErrEnvironmentNotFailed):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_ENVIRONMENT_NOT_FAILED.String(), "environment is not failed")
	case stderrors.Is(err, biz.ErrEnvironmentBackendUnavailable):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BACKEND_UNAVAILABLE.String(), "environment backend unavailable")
	case stderrors.Is(err, biz.ErrAppRunnerEnvCPULimitExceeded):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_APP_RUNNER_ENV_CPU_LIMIT_EXCEEDED.String(), "app-runner environment CPU limit exceeded")
	case stderrors.Is(err, biz.ErrEnvironmentCPUPoolExhausted):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_ENVIRONMENT_CPU_POOL_EXHAUSTED.String(),
			"the environment CPU pool has no room for this share")
	case stderrors.Is(err, biz.ErrEnvironmentCPUPoolBelowAllocated):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_ENVIRONMENT_CPU_POOL_BELOW_ALLOCATED.String(),
			"the environment CPU pool cannot be smaller than the share its apps hold")
	case stderrors.Is(err, biz.ErrEnvironmentMemoryNotApplicable):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_RESOURCE_NOT_APPLICABLE_FOR_MODE.String(), "environment memory is only settable in shared environments")
	case stderrors.Is(err, biz.ErrChatContextTooLarge):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_CHAT_CONTEXT_TOO_LARGE.String(),
			"the conversation carries more state than a run can be handed")
	case stderrors.Is(err, biz.ErrRevisionRetired):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_REVISION_RETIRED.String(),
			"deployment revision retired; retry against the current deployment")
	case stderrors.Is(err, biz.ErrAssignmentRevisionAhead):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_CONFLICT.String(), "applied assignment revision is ahead of server")
	case stderrors.Is(err, biz.ErrRunnerRegistrationNotAllowed):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_APP_RUNNER_REGISTRATION_NOT_ALLOWED.String(), "app-runner registration is not allowed for this environment")
	case stderrors.Is(err, biz.ErrAPIKeyLimitExceeded):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_API_KEY_LIMIT_EXCEEDED.String(), "api key limit exceeded")

	case stderrors.Is(err, biz.ErrAppModeUnsupported):
		return errors.BadRequest(v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(), "app mode unsupported")
	case stderrors.Is(err, biz.ErrSourceTypeMismatch):
		return errors.BadRequest(v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(), "app mode and source type mismatch")
	case stderrors.Is(err, biz.ErrToolProviderTypeInvalid):
		return errors.BadRequest(v1.ErrorReason_APPDEPLOY_TOOL_PROVIDER_TYPE_INVALID.String(), "tool provider type is invalid")
	case stderrors.Is(err, biz.ErrToolDeclarationNotFound):
		return errors.BadRequest(v1.ErrorReason_APPDEPLOY_TOOL_PROVIDER_NOT_INSTALLED.String(), "tool provider is not installed")
	case stderrors.Is(err, biz.ErrModelDeclarationNotFound):
		return errors.BadRequest(v1.ErrorReason_APPDEPLOY_MODEL_PROVIDER_NOT_INSTALLED.String(), "model provider is not installed")
	case stderrors.Is(err, biz.ErrModelTypeUnsupported):
		return errors.BadRequest(v1.ErrorReason_APPDEPLOY_MODEL_TYPE_UNSUPPORTED.String(), "model type is not supported by the provider")
	case stderrors.Is(err, biz.ErrInvalidCredentialSelection):
		return errors.BadRequest(v1.ErrorReason_APPDEPLOY_INVALID_CREDENTIAL_SELECTION.String(), "selected credential is not available")
	case stderrors.Is(err, biz.ErrRunnerJoinTokenRequired):
		return errors.BadRequest(v1.ErrorReason_APPDEPLOY_APP_RUNNER_JOIN_TOKEN_REQUIRED.String(), "app-runner join token is required")
	case stderrors.Is(err, biz.ErrInvalidEnvironmentNamespace):
		return errors.BadRequest(v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(), "invalid Kubernetes namespace")
	case stderrors.Is(err, biz.ErrInvalidArgument):
		return errors.BadRequest(v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(), "invalid argument")

	case stderrors.Is(err, biz.ErrInvalidRunnerJoinToken):
		return errors.Unauthorized(v1.ErrorReason_APPDEPLOY_APP_RUNNER_INVALID_JOIN_TOKEN.String(), "invalid app-runner join token")
	case stderrors.Is(err, controltoken.ErrMissingBearerToken),
		stderrors.Is(err, controltoken.ErrAuthorizationHeaderMissing),
		stderrors.Is(err, controltoken.ErrAuthorizationHeaderInvalid):
		return errors.Unauthorized(v1.ErrorReason_APPDEPLOY_APP_RUNNER_AUTH_REQUIRED.String(), "app-runner control bearer token is required")
	case stderrors.Is(err, controltoken.ErrInvalidControlToken):
		return errors.Unauthorized(v1.ErrorReason_APPDEPLOY_APP_RUNNER_INVALID_CONTROL_TOKEN.String(), "invalid app-runner control token")

	case stderrors.Is(err, biz.ErrRunnerConflict),
		stderrors.Is(err, controltoken.ErrInvalidControlTokenScope):
		return errors.Forbidden(v1.ErrorReason_APPDEPLOY_FORBIDDEN.String(), "app-runner control scope is not allowed")

	case stderrors.Is(err, biz.ErrArtifactCorrupted):
		return errors.InternalServer(v1.ErrorReason_APPDEPLOY_INTERNAL.String(), "deployment artifact corrupted")
	case stderrors.Is(err, controltoken.ErrControlTokenNotConfigured),
		stderrors.Is(err, controltoken.ErrGenerateTokenFailed),
		stderrors.Is(err, biz.ErrRunnerControlNotConfigured):
		return errors.InternalServer(v1.ErrorReason_APPDEPLOY_APP_RUNNER_CONTROL_NOT_CONFIGURED.String(), "app-runner control channel not configured")

	case stderrors.Is(err, biz.ErrFileGrantUnavailable):
		return errors.ServiceUnavailable(v1.ErrorReason_APPDEPLOY_FILE_GRANT_UNAVAILABLE.String(), "file service unavailable")
	default:
		return genericInternalError(err)
	}
}

func mapWorkflowDeploymentError(err error) error {
	if failure, ok := biz.AsDeploymentFailure(err); ok {
		return mapDeploymentFailure(failure.Code())
	}
	switch {
	case stderrors.Is(err, biz.ErrSourceVersionNotFound):
		return errors.NotFound(v1.ErrorReason_APPDEPLOY_WORKFLOW_NOT_FOUND.String(), "workflow not found")
	case stderrors.Is(err, biz.ErrSourceVersionNotDeployable):
		return failedPrecondition(v1.ErrorReason_APPDEPLOY_WORKFLOW_NOT_DEPLOYABLE.String(), "workflow is not deployable")
	case stderrors.Is(err, dsl.ErrInvalidDSL),
		stderrors.Is(err, dsl.ErrProviderIDInvalid):
		return errors.New(
			http.StatusUnprocessableEntity,
			v1.ErrorReason_APPDEPLOY_WORKFLOW_NOT_DEPLOYABLE.String(),
			"workflow DSL is not deployable",
		).WithCause(err)
	default:
		return mapError(err)
	}
}

func mapRunnerControlError(err error) error {
	if stderrors.Is(err, biz.ErrReceiptRetryLater) {
		return errors.New(
			http.StatusServiceUnavailable,
			v1.ErrorReason_APPDEPLOY_RECEIPT_RETRY.String(),
			"receipt batch hit a transient failure; re-send the batch",
		).WithCause(err)
	}
	mapped := errors.FromError(mapError(err))
	if mapped.Code != 422 {
		return mapped
	}
	return errors.New(
		http.StatusPreconditionFailed,
		mapped.Reason,
		mapped.Message,
	).WithMetadata(mapped.Metadata).WithCause(err)
}

type deploymentFailureResponse struct {
	reason  v1.ErrorReason
	status  int
	message string
}

const deploymentNotStartedMessage = "deployment could not be started"

var deploymentFailureResponses = map[biz.DeploymentOperationFailureCode]deploymentFailureResponse{
	biz.DeploymentOperationFailureCodeDeploymentInProgress: {
		v1.ErrorReason_APPDEPLOY_DEPLOYMENT_IN_PROGRESS, 409, "a deployment is already in progress"},
	biz.DeploymentOperationFailureCodeNothingToUndeploy: {
		v1.ErrorReason_APPDEPLOY_NOTHING_TO_UNDEPLOY, 409, "nothing to undeploy"},
	biz.DeploymentOperationFailureCodeDeploymentStateChanged: {
		v1.ErrorReason_APPDEPLOY_DEPLOYMENT_STATE_CHANGED, 409, "deployment state changed"},
	biz.DeploymentOperationFailureCodeApplicationUnavailable: {
		v1.ErrorReason_APPDEPLOY_APPLICATION_UNAVAILABLE, 404, "application unavailable"},
	biz.DeploymentOperationFailureCodeTargetEnvironmentUnavailable: {
		v1.ErrorReason_APPDEPLOY_TARGET_ENVIRONMENT_UNAVAILABLE, 422, deploymentNotStartedMessage},
	biz.DeploymentOperationFailureCodeTargetEnvironmentRemoved: {
		v1.ErrorReason_APPDEPLOY_TARGET_ENVIRONMENT_REMOVED, 404, "target environment removed"},
	biz.DeploymentOperationFailureCodeTargetEnvironmentInvalid: {
		v1.ErrorReason_APPDEPLOY_TARGET_ENVIRONMENT_INVALID, 422, deploymentNotStartedMessage},
	biz.DeploymentOperationFailureCodeTargetEnvironmentAccessDenied: {
		v1.ErrorReason_APPDEPLOY_TARGET_ENVIRONMENT_ACCESS_DENIED, 422, deploymentNotStartedMessage},
	biz.DeploymentOperationFailureCodeVersionUnavailable: {
		v1.ErrorReason_APPDEPLOY_VERSION_UNAVAILABLE, 404, "version unavailable"},
	biz.DeploymentOperationFailureCodeVersionNotDeployable: {
		v1.ErrorReason_APPDEPLOY_VERSION_NOT_DEPLOYABLE, 422, deploymentNotStartedMessage},
	biz.DeploymentOperationFailureCodeRequiredConfigurationMissing: {
		v1.ErrorReason_APPDEPLOY_REQUIRED_CONFIGURATION_MISSING, 422, deploymentNotStartedMessage},
	biz.DeploymentOperationFailureCodeDeploymentConfigurationInvalid: {
		v1.ErrorReason_APPDEPLOY_DEPLOYMENT_CONFIGURATION_INVALID, 422, deploymentNotStartedMessage},
	biz.DeploymentOperationFailureCodeCredentialUnavailable: {
		v1.ErrorReason_APPDEPLOY_CREDENTIAL_UNAVAILABLE, 422, deploymentNotStartedMessage},
	biz.DeploymentOperationFailureCodeRuntimeUnavailable: {
		v1.ErrorReason_APPDEPLOY_RUNTIME_UNAVAILABLE, 422, deploymentNotStartedMessage},
	biz.DeploymentOperationFailureCodeDeploymentTimeout: {
		v1.ErrorReason_APPDEPLOY_DEPLOYMENT_TIMEOUT, 422, deploymentNotStartedMessage},
	biz.DeploymentOperationFailureCodeDeploymentInterrupted: {
		v1.ErrorReason_APPDEPLOY_DEPLOYMENT_INTERRUPTED, 422, deploymentNotStartedMessage},
	biz.DeploymentOperationFailureCodeInternalError: {
		v1.ErrorReason_APPDEPLOY_INTERNAL_ERROR, 500, "deployment failed"},
	biz.DeploymentOperationFailureCodeEnvironmentCPUPoolExhausted: {
		v1.ErrorReason_APPDEPLOY_ENVIRONMENT_CPU_POOL_EXHAUSTED, 422, "environment CPU pool exhausted"},
	biz.DeploymentOperationFailureCodeAppRunnerEnvCPULimitExceeded: {
		v1.ErrorReason_APPDEPLOY_APP_RUNNER_ENV_CPU_LIMIT_EXCEEDED, 422, "the environment pools exceed the licensed CPU"},
}

func mapDeploymentFailure(code biz.DeploymentOperationFailureCode) error {
	response, ok := deploymentFailureResponses[code]
	if !ok {
		panic("unrecognized deployment failure code: " + string(code))
	}
	return errors.New(response.status, response.reason.String(), response.message)
}

func genericInternalError(err error) error {
	var ke *errors.Error
	if stderrors.As(err, &ke) {
		return err
	}
	slog.Default().Error("unmapped internal error", "err", err)
	return errors.InternalServer(v1.ErrorReason_APPDEPLOY_INTERNAL.String(), "internal error")
}

func parseUUID(raw, reason string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, errors.BadRequest(reason, "invalid id")
	}
	return id, nil
}
