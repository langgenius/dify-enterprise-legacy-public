package biz

import (
	"fmt"

	"github.com/go-kratos/kratos/v3/errors"
	pb "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
)

var (
	ErrorInvalidID                    = errors.BadRequest(pb.ErrorReason_INVALID_UUID.String(), "invalid id")
	ErrorCredentialNotFound           = errors.NotFound(pb.ErrorReason_CREDENTIAL_NOT_FOUND.String(), "credential not found")
	ErrorCredentialTenantJoinNotFound = errors.NotFound(pb.ErrorReason_CREDENTIAL_TENANT_JOIN_NOT_FOUND.String(), "credential tenant join not found")
	ErrorBadCredential                = errors.BadRequest(pb.ErrorReason_BAD_CREDENTIAL.String(), "bad credentials")
	ErrorCredentialNameExist          = errors.Conflict(pb.ErrorReason_DIALOG_ERROR.String(), "credential name already exists")
	ErrorCredentialModelNameExist     = errors.Conflict(pb.ErrorReason_CUSTOMER_MODEL_NAME_EXISTS.String(), "customer model name already exists")
	ErrorSystemSettingsNotFound       = errors.NotFound("SYSTEM_SETTINGS_NOT_FOUND", "system settings not found")

	ErrorPluginInstanceNotFound = errors.NotFound(pb.ErrorReason_PLUGIN_INSTANCE_NOT_FOUND.String(), "plugin instance not found")
	ErrorLogUnavailable         = func(name string, status string) *errors.Error {
		return errors.BadRequest(
			pb.ErrorReason_INSTANCE_LOG_UNAVAILABLE.String(),
			fmt.Sprintf("Log unavailable. The instance %s has status %s", name, status),
		)
	}

	ErrorLockNotAcquired                 = errors.Conflict(pb.ErrorReason_LOCK_NOT_ACQUIRED.String(), "lock not acquired, please try again later")
	ErrorInstanceIsActive                = errors.BadRequest(pb.ErrorReason_INSTANCE_IS_ACTIVE.String(), "instance is active, please stop it first")
	ErrorResourceRequestGreaterThanLimit = errors.BadRequest(pb.ErrorReason_RESOURCE_REQUEST_GREATER_THAN_LIMIT.String(), "resource request is greater than limit")
	ErrorPluginNotFound                  = errors.NotFound(pb.ErrorReason_PLUGIN_NOT_FOUND.String(), "plugin not found")

	ErrorBadPluginUniqueIdentifier = func(err error) *errors.Error {
		return errors.BadRequest(pb.ErrorReason_BAD_PLUGIN_UNIQUE_IDENTIFIER.String(), err.Error())
	}
)
