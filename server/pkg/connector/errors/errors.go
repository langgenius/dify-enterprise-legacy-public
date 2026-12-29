package errors

import (
	"github.com/go-kratos/kratos/v3/errors"
)

var (
	ErrInvalidContext         = errors.BadRequest("Invalid context", "")
	ErrContextSizeExceedLimit = errors.BadRequest("Context size exceeds maximum limit", "")
	ErrInvalidIdentity        = errors.BadRequest("Invalid identity", "")

	ErrBuilderNotFound                 = errors.BadRequest("Builder not found", "")
	ErrBuilderInitFailed               = errors.BadRequest("Builder init failed", "")
	ErrBuilderBuildFailed              = errors.BadRequest("Builder build failed", "")
	ErrBuilderDockerfileGenerateFailed = errors.BadRequest("Plugin dockerfile generate failed", "")

	ErrBuilderConfigCheckFailed = errors.BadRequest("Builder config valid check failed", "")

	ErrBuilderInternalServer = errors.InternalServer("builder internal error", "")

	ErrTransferStorageCheckFailed = errors.BadRequest("Transfer storage check failed", "")

	ErrRunnerNotFound   = errors.BadRequest("Runner not found", "")
	ErrRunnerInitFailed = errors.BadRequest("Runner init failed", "")

	ErrLambdaInternalServer = errors.InternalServer("runner lambda internal error", "")

	ErrIamCleanupFailed             = errors.InternalServer("iam cleanup failed", "")
	ErrIamAttachRoleFailed          = errors.InternalServer("iam attach role failed", "")
	ErrLambdaInvalidOutput          = errors.InternalServer("invalid lambda function creation output ", "")
	ErrLambdaURLInvalidOutput       = errors.InternalServer("invalid lambda function URL creation output ", "")
	ErrRunnerInstacneNotFound       = errors.NotFound("runner instance not found", "")
	ErrRunnerCreateFailed           = errors.InternalServer("runner create failed", "")
	ErrRunnerInstanceInternalServer = errors.InternalServer("runner instance internal error", "")

	ErrLaunchFailed = errors.InternalServer("launch failed", "")
	ErrCtxCanceled  = errors.InternalServer("context canceled", "")
)
