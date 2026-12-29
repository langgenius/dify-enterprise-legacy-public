package biz

import (
	"errors"
	"fmt"

	"github.com/google/uuid"
)

var (
	ErrInvalidArgument               = errors.New("invalid argument")
	ErrAppNotFound                   = errors.New("app not found")
	ErrAppSiteNotFound               = errors.New("app site not found")
	ErrAppModeUnsupported            = errors.New("app mode unsupported")
	ErrNotChatApp                    = errors.New("not a chat app")
	ErrSourceTypeMismatch            = errors.New("app mode and source type mismatch")
	ErrEnvironmentNotFound           = errors.New("environment not found")
	ErrInvalidEnvironmentNamespace   = fmt.Errorf("invalid Kubernetes namespace: %w", ErrInvalidArgument)
	ErrEnvironmentConflict           = errors.New("environment version conflict")
	ErrEnvironmentNotReady           = errors.New("environment not ready")
	ErrEnvironmentNotFailed          = errors.New("environment is not failed")
	ErrEnvironmentBackendUnavailable = errors.New("environment backend unavailable")
	ErrAppRunnerEnvCPULimitExceeded  = errors.New("app-runner environment cpu limit exceeded")
	// ErrEnvironmentCPUPoolExhausted is the second-level quota: the environment
	// itself fits the license, but its deployments would no longer fit it.
	ErrEnvironmentCPUPoolExhausted = errors.New("environment cpu pool exhausted")
	// ErrEnvironmentCPUPoolBelowAllocated is the same bound seen from the other
	// side: the pool is being shrunk under the share its apps already hold. The
	// remedy differs -- undeploy an app or lower a share, rather than raise the
	// pool -- so it is a distinct error.
	ErrEnvironmentCPUPoolBelowAllocated = errors.New("environment cpu pool below allocated")
	// ErrDeploymentCPUNotApplicable rejects allocating CPU per deployment in an
	// environment whose deployments all share one runner.
	ErrDeploymentCPUNotApplicable = errors.New("deployment cpu is only allocatable in isolated environments")
	// ErrEnvironmentMemoryNotApplicable is its mirror image: an isolated
	// environment owns no runner to size, so memory belongs to each app instead.
	ErrEnvironmentMemoryNotApplicable = errors.New("environment memory is only settable in shared environments")
	ErrK8sUnauthorized                = errors.New("kubernetes unauthorized")
	ErrK8sForbidden                   = errors.New("kubernetes forbidden")
	ErrDeploymentNotFound             = errors.New("deployment not found")
	ErrRunnerNotFound                 = errors.New("app-runner not found")
	ErrRunnerConflict                 = errors.New("app-runner owner conflict")
	ErrAssignmentRevisionAhead        = errors.New("applied assignment revision is ahead of server")
	// ErrReceiptRetryLater marks a reconcile whose receipt batch hit at least one
	// transient failure: every other item was consumed, and the runner re-sends
	// the whole batch for idempotent classification to absorb.
	ErrReceiptRetryLater                = errors.New("receipt batch hit a transient failure")
	ErrDeploymentConflict               = errors.New("deployment state conflict")
	ErrRevisionNotFound                 = errors.New("deployment revision not found")
	ErrRevisionRetired                  = errors.New("deployment revision retired")
	ErrArtifactCorrupted                = errors.New("deployment artifact corrupted")
	ErrRevisionAlreadyTerminal          = errors.New("deployment revision already terminal")
	ErrRevisionInProgress               = errors.New("deployment revision in progress")
	ErrStagingOutcomeUnknown            = errors.New("deployment staging outcome unknown")
	ErrAlreadyUndeployed                = errors.New("already undeployed")
	ErrSourceVersionNotFound            = errors.New("source version not found")
	ErrSourceVersionNotDeployable       = errors.New("source version is not deployable")
	ErrSourceVersionInUse               = errors.New("source version is in use by an active deployment")
	ErrAppHasActiveDeployments          = errors.New("app has active deployments")
	ErrWorkspaceHasActiveDeployments    = errors.New("workspace has active deployments")
	ErrEnvironmentHasActiveDeployments  = errors.New("environment has active deployments")
	ErrSlotUnsatisfied                  = errors.New("required slot unsatisfied")
	ErrEnvVarKeyConflict                = errors.New("revision env value key conflict")
	ErrInvalidCredentialSelection       = errors.New("credential selection is invalid for the slot")
	ErrCredentialDeniedByPolicy         = errors.New("credential is denied by the credential policy")
	ErrCredentialGone                   = errors.New("credential no longer exists")
	ErrToolDeclarationNotFound          = errors.New("tool declaration not found")
	ErrModelDeclarationNotFound         = errors.New("model declaration not found")
	ErrModelTypeUnsupported             = errors.New("model type unsupported")
	ErrUnsupportedNodeType              = errors.New("unsupported workflow node type")
	ErrUnsupportedToolProviderType      = errors.New("unsupported tool provider type")
	ErrToolProviderTypeInvalid          = errors.New("tool provider type invalid")
	ErrWorkflowToolProviderNotFound     = errors.New("workflow tool provider not found")
	ErrWorkflowToolVersionNotFound      = errors.New("workflow tool bound version not found")
	ErrWorkflowToolNotAWorkflow         = errors.New("workflow tool is not backed by a workflow app")
	ErrWorkflowToolParametersOutOfSync  = errors.New("workflow tool parameters are out of sync with its workflow")
	ErrWorkflowToolFileParameter        = errors.New("workflow tool passes a file, which the deployment runtime cannot")
	ErrWorkflowToolCycle                = errors.New("workflow tool dependencies form a cycle")
	ErrWorkflowToolDepthExceeded        = errors.New("workflow tool call depth exceeded")
	ErrWorkflowToolBudgetExceeded       = errors.New("workflow tool dependencies exceed the artifact budget")
	ErrEnvironmentWebAppSettingNotFound = errors.New("environment web app setting not found")
	ErrEnvironmentAPISettingNotFound    = errors.New("environment api setting not found")
	ErrSubjectNotFound                  = errors.New("access subject not found")
	ErrAPIKeyNotFound                   = errors.New("api key not found")
	ErrAPIKeyScopeMismatch              = fmt.Errorf("api key scope mismatch: %w", ErrAPIKeyNotFound)
	ErrRunFileNotFound                  = errors.New("run file not found")
	// ErrChatContextTooLarge is a conversation whose own state no longer fits a
	// BeginRun response even once every replayed turn has been dropped.
	ErrChatContextTooLarge           = errors.New("chat turn context is too large to deliver")
	ErrFileGrantUnavailable          = errors.New("file grant service unavailable")
	ErrAPIKeyLimitExceeded           = errors.New("api key limit exceeded")
	ErrInvalidRunnerJoinToken        = errors.New("invalid app-runner join token")
	ErrRunnerJoinTokenRequired       = errors.New("app-runner join token is required")
	ErrRunnerRegistrationNotAllowed  = errors.New("app-runner registration is not allowed for this environment")
	ErrRunnerControlNotConfigured    = errors.New("app-runner control endpoint is not configured")
	ErrRuntimeMaterializationInvalid = errors.New("runtime materialization invalid")
	ErrAppRunnerLogNotFound          = errors.New("app-runner log entry not found")
	ErrLeaseProviderRequired         = errors.New("lease provider is required")
	ErrLeaseLost                     = errors.New("lease lost")
)

type BootstrapErrorCode string

const (
	BootstrapErrAuthRejected           BootstrapErrorCode = "auth_rejected"
	BootstrapErrNamespaceMissing       BootstrapErrorCode = "namespace_missing"
	BootstrapErrInsufficientRBAC       BootstrapErrorCode = "insufficient_rbac"
	BootstrapErrDecryptFailed          BootstrapErrorCode = "decrypt_failed"
	BootstrapErrInvalidK8sConfig       BootstrapErrorCode = "invalid_k8s_config"
	BootstrapErrResourceCollision      BootstrapErrorCode = "resource_collision"
	BootstrapErrApplyFailed            BootstrapErrorCode = "apply_failed"
	BootstrapErrSigningKeyMissing      BootstrapErrorCode = "signing_key_missing"
	BootstrapErrControlEndpointInvalid BootstrapErrorCode = "control_endpoint_invalid"
	BootstrapErrK8sUnreachable         BootstrapErrorCode = "k8s_unreachable"
	BootstrapErrSSARUnavailable        BootstrapErrorCode = "ssar_unavailable"
)

func (c BootstrapErrorCode) IsTerminal() bool {
	switch c {
	case BootstrapErrAuthRejected,
		BootstrapErrNamespaceMissing,
		BootstrapErrInsufficientRBAC,
		BootstrapErrDecryptFailed,
		BootstrapErrInvalidK8sConfig,
		BootstrapErrSigningKeyMissing,
		BootstrapErrControlEndpointInvalid:
		return true
	default:
		return false
	}
}

type BootstrapError struct {
	Code    BootstrapErrorCode
	Message string
}

type IsolatedProvisionFailureKind string

const (
	IsolatedProvisionFailureTargetInvalid      IsolatedProvisionFailureKind = "target_invalid"
	IsolatedProvisionFailureTargetAccessDenied IsolatedProvisionFailureKind = "target_access_denied"
	IsolatedProvisionFailureTargetUnavailable  IsolatedProvisionFailureKind = "target_unavailable"
	IsolatedProvisionFailureRuntimeUnavailable IsolatedProvisionFailureKind = "runtime_unavailable"
	IsolatedProvisionFailureInternal           IsolatedProvisionFailureKind = "internal"
)

type IsolatedProvisionError struct {
	DeploymentID uuid.UUID
	Kind         IsolatedProvisionFailureKind
	Cause        error
}

func (e *IsolatedProvisionError) Error() string {
	if e == nil || e.Cause == nil {
		return "isolated app-runner provision failed"
	}
	return e.Cause.Error()
}

func (e *IsolatedProvisionError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func IsolatedProvisionErrors(err error) []*IsolatedProvisionError {
	switch e := err.(type) {
	case nil:
		return nil
	case *IsolatedProvisionError:
		return []*IsolatedProvisionError{e}
	case interface{ Unwrap() []error }:
		var found []*IsolatedProvisionError
		for _, sub := range e.Unwrap() {
			found = append(found, IsolatedProvisionErrors(sub)...)
		}
		return found
	case interface{ Unwrap() error }:
		return IsolatedProvisionErrors(e.Unwrap())
	default:
		return nil
	}
}

func (e *BootstrapError) Error() string {
	if e.Message == "" {
		return string(e.Code)
	}
	return string(e.Code) + ": " + e.Message
}

func AsBootstrapError(err error) (*BootstrapError, bool) {
	var target *BootstrapError
	if errors.As(err, &target) {
		return target, true
	}
	return nil, false
}
