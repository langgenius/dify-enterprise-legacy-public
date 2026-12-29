package errors

import (
	"fmt"

	"github.com/go-kratos/kratos/v3/errors"
	pb "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
)

// Error codes definition
var (
	ErrorDefault         = errors.BadRequest("error", "just hold")
	ErrorUnknown         = errors.NotFound(pb.ErrorReason_UNKNOWN.String(), "unknown error")
	ErrorInternal        = errors.InternalServer(pb.ErrorReason_INTERNAL.String(), "internal error")
	ErrorDatabase        = errors.InternalServer(pb.ErrorReason_DATABASE.String(), "database error")
	ErrorInvalidArgument = errors.BadRequest(pb.ErrorReason_INVALID_ARGUMENT.String(), "invalid argument")

	ErrorInvalidToken                 = errors.BadRequest(pb.ErrorReason_INVALID_TOKEN.String(), "invalid token")
	ErrorGenerateTokenFailed          = errors.InternalServer(pb.ErrorReason_GENERATE_TOKEN_FAILED.String(), "failed to generate token")
	ErrorIncorrectPassword            = errors.BadRequest(pb.ErrorReason_PASSWORD_INCORRECT.String(), "incorrect password")
	ErrorPasswordConfirmationMismatch = errors.BadRequest(pb.ErrorReason_PASSWORD_CONFIRMATION_MISMATCH.String(), "password confirmation mismatch")
	ErrorLoginFailed                  = errors.Unauthorized(pb.ErrorReason_LOGIN_FAILED.String(), "login failed")
	ErrorRegisterFailed               = errors.BadRequest(pb.ErrorReason_REGISTER_FAILED.String(), "don't allow register")
	ErrorPasswordTooWeak              = errors.BadRequest(pb.ErrorReason_PASSWORD_TOO_WEAK.String(), "password too weak, must be at least 8 characters long and contain letters and numbers")
	ErrorPasswordPolicyViolation      = errors.BadRequest(pb.ErrorReason_PASSWORD_POLICY_VIOLATION.String(), "password does not meet policy requirements")
	ErrorSysUserRateLimitExceeded     = errors.BadRequest(pb.ErrorReason_USER_RATE_LIMIT_EXCEEDED.String(), "rate limit exceeded for failed email password login attempts")

	ErrorDecodeFailed = errors.BadRequest(pb.ErrorReason_DECODE_FAILED.String(), "decode failed")
	ErrorEncodeFailed = errors.InternalServer(pb.ErrorReason_ENCODE_FAILED.String(), "encode failed")

	ErrorInvalidRequestParameter  = errors.BadRequest(pb.ErrorReason_INVALID_REQUEST_PARAMETER.String(), "invalid request parameter")
	ErrorMissingRequiredParameter = errors.BadRequest(pb.ErrorReason_MISSING_REQUIRED_PARAMETER.String(), "missing required parameter")
	ErrorInvalidID                = errors.BadRequest(pb.ErrorReason_INVALID_UUID.String(), "invalid id")

	ErrorSSOUserTokenNotFound       = errors.NotFound("SSO_USER_TOKEN_NOT_FOUND", "no stored SSO refresh token for this user")
	ErrorWebAppSSOUserTokenNotFound = errors.NotFound("WEBAPP_SSO_USER_TOKEN_NOT_FOUND", "no stored SSO refresh token for this webapp user")
	ErrorUserNotFound               = errors.NotFound(pb.ErrorReason_USER_NOT_FOUND.String(), "user not found")
	ErrorUserEmailNotFound          = errors.NotFound(pb.ErrorReason_USER_EMAIL_NOT_FOUND.String(), "user email not found")
	ErrorUserBanned                 = errors.Unauthorized(pb.ErrorReason_USER_BANNED.String(), "user is banned")
	ErrorUserExists                 = errors.Conflict(pb.ErrorReason_USER_EXISTS.String(), "user exists")
	ErrorCreateUserFailed           = errors.InternalServer(pb.ErrorReason_CREATE_USER_FAILED.String(), "failed to create user")
	ErrorUserUnauthenticated        = errors.Unauthorized(pb.ErrorReason_USER_UNAUTHENTICATED.String(), "user unauthenticated")
	ErrorEmailOrPasswordIncorrect   = errors.Unauthorized(pb.ErrorReason_EMAIL_OR_PASSWORD_INCORRECT.String(), "User email or password is incorrect")
	ErrorEmailPasswordLoginDisabled = errors.Forbidden(pb.ErrorReason_EMAIL_PASSWORD_LOGIN_DISABLED.String(), "email password login is disabled by administrator")

	ErrorInvalidWorkspaceStatus           = errors.BadRequest(pb.ErrorReason_INVALID_WORKSPACE_STATUS.String(), "invalid workspace status")
	ErrorWorkspaceNotFound                = errors.NotFound(pb.ErrorReason_WORKSPACE_NOT_FOUND.String(), "workspace not found")
	ErrorWorkspaceAlreadyExists           = errors.Conflict(pb.ErrorReason_WORKSPACE_ALREADY_EXISTS.String(), "workspace already exists")
	ErrorCannotModifyDefaultWorkspace     = errors.BadRequest(pb.ErrorReason_CANNOT_MODIFY_DEFAULT_WORKSPACE.String(), "cannot archive or delete the default workspace")
	ErrorCannotSetArchivedAsDefault       = errors.BadRequest(pb.ErrorReason_CANNOT_SET_ARCHIVED_AS_DEFAULT.String(), "cannot set an archived workspace as default")
	ErrorWorkspaceHasActiveAppDeployments = errors.Conflict("WORKSPACE_HAS_ACTIVE_APP_DEPLOYMENTS", "workspace has active application deployments")
	ErrorWorkspaceMemberNotFound          = errors.NotFound(pb.ErrorReason_WORKSPACE_MEMBER_NOT_FOUND.String(), "workspaceid or memberid not found")
	ErrorWorkspaceMemberAlreadyExists     = errors.Conflict("WORKSPACE_MEMBER_ALREADY_EXISTS", "workspace member already exists")

	ErrorMemberNotFound                 = errors.NotFound(pb.ErrorReason_MEMBER_NOT_FOUND.String(), "member not found")
	ErrorMemberAlreadyExists            = errors.Conflict(pb.ErrorReason_MEMBER_ALREADY_EXISTS.String(), "member already exists")
	ErrorEmailNotExists                 = errors.NotFound(pb.ErrorReason_EMAIL_NOT_EXISTS.String(), "email not exists")
	ErrorEmailAlreadyExists             = errors.Conflict(pb.ErrorReason_EMAIL_ALREADY_EXISTS.String(), "email already exists")
	ErrorInvalidPassword                = errors.BadRequest(pb.ErrorReason_INVALID_PASSWORD.String(), "invalid password")
	ErrorInvalidMemberStatus            = errors.BadRequest(pb.ErrorReason_INVALID_MEMBER_STATUS.String(), "invalid member status")
	ErrorInvalidWorkspaceMemberRole     = errors.BadRequest(pb.ErrorReason_INVALID_WORKSPACE_MEMBER_ROLE.String(), "invalid workspace member role")
	ErrorWorkspaceRoleSelector          = errors.BadRequest("INVALID_WORKSPACE_ROLE_SELECTOR", "specify exactly one of workspace_role and rbac_role_name")
	ErrorWorkspaceRBACDisabled          = errors.Conflict("WORKSPACE_RBAC_DISABLED", "custom role assignment requires workspace RBAC")
	ErrorWorkspaceCustomRoleNotFound    = errors.NotFound("WORKSPACE_CUSTOM_ROLE_NOT_FOUND", "custom role not found in the target workspace")
	ErrorWorkspaceCustomRoleAmbiguous   = errors.Conflict("WORKSPACE_CUSTOM_ROLE_AMBIGUOUS", "multiple custom roles match the requested name")
	ErrorWorkspaceMemberRoleConflict    = errors.Conflict("WORKSPACE_MEMBER_ROLE_CONFLICT", "workspace member already has a different role")
	ErrorWorkspaceMemberBindingPending  = errors.ServiceUnavailable("WORKSPACE_MEMBER_BINDING_PENDING", "workspace role assignment could not be confirmed. Retry the same request")
	ErrorMemberBanned                   = errors.BadRequest(pb.ErrorReason_MEMBER_BANNED.String(), "member status is banned")
	ErrorMemberAlreadyJoined            = errors.BadRequest(pb.ErrorReason_MEMBER_ALREADY_EXISTS.String(), "member already joind")
	ErrorMemberIsOwner                  = errors.BadRequest(pb.ErrorReason_MEMBER_IS_OWNER.String(), "Cannot delete: This member owns workspace(s)")
	ErrorWorkspaceAlreadyHasOwner       = errors.BadRequest(pb.ErrorReason_WORKSPACE_ALREADY_HAS_OWNER.String(), "Workspace already has an owner")
	ErrorCannotDeleteWorkspaceOwner     = errors.BadRequest(pb.ErrorReason_CANNOT_DELETE_WORKSPACE_OWNER.String(), "Cannot remove workspace owner from workspace")
	ErrorWorkspaceOwnerTransferRequired = errors.BadRequest(
		pb.ErrorReason_WORKSPACE_OWNER_TRANSFER_REQUIRED.String(),
		"owner role changes must use transfer ownership api",
	)
	ErrorWorkspaceOwnerTransferInvalid = errors.BadRequest(
		pb.ErrorReason_WORKSPACE_OWNER_TRANSFER_INVALID.String(),
		"invalid workspace ownership transfer request",
	)
	ErrorWorkspaceOwnerTransferSameMember = errors.BadRequest(
		pb.ErrorReason_WORKSPACE_OWNER_TRANSFER_SAME_MEMBER.String(),
		"from_member_id and to_member_id cannot be the same",
	)
	ErrorWorkspaceOwnerTransferFromNotOwner = errors.BadRequest(
		pb.ErrorReason_WORKSPACE_OWNER_TRANSFER_FROM_NOT_OWNER.String(),
		"from_member_id is not the current workspace owner",
	)
	ErrorWorkspaceOwnerTransferTargetNotFound = errors.NotFound(
		pb.ErrorReason_WORKSPACE_OWNER_TRANSFER_TARGET_NOT_FOUND.String(),
		"target member is not in the workspace",
	)
	ErrorWorkspaceOwnerTransferTargetInactive = errors.BadRequest(
		pb.ErrorReason_WORKSPACE_OWNER_TRANSFER_TARGET_INACTIVE.String(),
		"target member is not active",
	)
	ErrorCannotJoinAsOwner = errors.BadRequest(
		pb.ErrorReason_CANNOT_JOIN_AS_OWNER.String(),
		"cannot add a member with the owner role; use transfer ownership instead",
	)
	ErrorWorkspaceNoCurrentOwner = errors.BadRequest(
		pb.ErrorReason_WORKSPACE_NO_CURRENT_OWNER.String(),
		"workspace has no current owner",
	)

	ErrorLicenseModeNotOffline   = errors.BadRequest(pb.ErrorReason_LICENSE_MODE_NOT_OFFLINE.String(), "license mode is not offline")
	ErrorLicenseModeNotOnline    = errors.BadRequest(pb.ErrorReason_LICENSE_MODE_NOT_ONLINE.String(), "license mode is not online")
	ErrorLicenseClusterIdChanged = errors.BadRequest(pb.ErrorReason_LICENSE_CLUSTER_ID_CHANGED.String(), "license cluster id changed")
	ErrorLicenseNotFound         = errors.NotFound(pb.ErrorReason_LICENSE_NOT_FOUND.String(), "license not found")
	ErrorLicenseServerLost       = errors.BadRequest("NetworkError", "can't connect to license server")

	ErrorSecretKeyNotFound         = errors.NotFound(pb.ErrorReason_SECRET_KEY_NOT_FOUND.String(), "secret key not found")
	ErrorSecretKeyAlreadyExists    = errors.Conflict(pb.ErrorReason_SECRET_KEY_ALREADY_EXISTS.String(), "secret key already exists")
	ErrorSecretKeyNameEmpty        = errors.BadRequest(pb.ErrorReason_SECRET_KEY_NAME_EMPTY.String(), "secret key name cannot be empty")
	ErrorSecretKeyGenerationFailed = errors.InternalServer(pb.ErrorReason_SECRET_KEY_GENERATION_FAILED.String(), "failed to generate secret key")
	ErrorSecretKeyCreationFailed   = errors.InternalServer(pb.ErrorReason_SECRET_KEY_CREATION_FAILED.String(), "failed to create secret key")
	ErrorSecretKeyDeleteFailed     = errors.InternalServer(pb.ErrorReason_SECRET_KEY_DELETE_FAILED.String(), "failed to delete secret key")

	ErrorBuiltinToolProviderNotFound = errors.NotFound("BUILTIN_TOOL_PROVIDER_NOT_FOUND", "builtin tool provider not found")

	ErrorInvalidInterfaceLanguage = errors.BadRequest(pb.ErrorReason_INVALID_INTERFACE_LANGUAGE.String(), "invalid interface language")
	ErrorInvalidTimezone          = errors.BadRequest(pb.ErrorReason_INVALID_TIMEZONE.String(), "invalid timezone")
)

// SSO errors
var (
	ErrorSSOAccessDenied       = errors.Forbidden(pb.ErrorReason_SSO_ACCESS_DENIED.String(), "sso access denied")
	ErrorSSOUpdateFailed       = errors.InternalServer(pb.ErrorReason_SSO_UPDATE_FAILED.String(), "failed to update sso configuration")
	ErrorSSOConfigurationError = errors.BadRequest(pb.ErrorReason_SSO_CONFIGURATION_ERROR.String(), "invalid sso configuration")
	ErrorSSOLoginFailed        = errors.Unauthorized(pb.ErrorReason_SSO_LOGIN_FAILED.String(), "sso login failed")
	ErrorSSOUpdateForbidden    = errors.Forbidden(pb.ErrorReason_SSO_CONFIGURATION_ERROR.String(), "no permission to update")
)

// Branding errors
var (
	ErrorBrandingImageSizeExceeded = errors.BadRequest(pb.ErrorReason_BRANDING_IMAGE_SIZE_EXCEED.String(), "image size exceeded")
	ErrorBrandingTitleTooLong      = errors.BadRequest(pb.ErrorReason_BRANDING_TITLE_TOO_LONG.String(), "title too long, max 50 characters")
	ErrorFullBrandingInfoRequired  = errors.BadRequest(pb.ErrorReason_BRANDING_FULL_BRANDING_INFO_REQUIRED.String(), "some part of branding info is missing")
)

// SCIM errors
var (
	ErrorSCIMTokenAlreadyExists = errors.Conflict(pb.ErrorReason_SCIM_TOKEN_ALREADY_EXISTS.String(), "scim token already exists")
	ErrorSCIMTokenNotFound      = errors.NotFound(pb.ErrorReason_SCIM_TOKEN_NOT_FOUND.String(), "scim token not found")
)

// MFA errors
var (
	ErrorMFAInvalidCode     = errors.BadRequest(pb.ErrorReason_MFA_INVALID_CODE.String(), "invalid mfa code")
	ErrorMFAInvalidCodeType = errors.BadRequest(pb.ErrorReason_MFA_INVALID_CODE_TYPE.String(), "invalid mfa code type")
	ErrorMFAAlreadySetup    = errors.BadRequest(pb.ErrorReason_MFA_ALREADY_SETUP.String(), "mfa already setup")
	ErrorNoBackupCodes      = errors.BadRequest(pb.ErrorReason_MFA_NO_BACKUP_CODE.String(), "no backup codes")
)

// Mail errors
var (
	ErrorMailSendFailed   = errors.InternalServer(pb.ErrorReason_MAIL_SEND_FAILED.String(), "failed to send mail")
	ErrorTemplateNotFound = errors.NotFound(pb.ErrorReason_MAIL_TEMPLATE_NOT_FOUND.String(), "template not found")
)

// WebApp errors
var (
	ErrorInvalidAccessMode  = errors.BadRequest(pb.ErrorReason_ErrInvalidAccessMode.String(), "invalid access mode")
	ErrorInvalidSubjectType = errors.BadRequest(pb.ErrorReason_ErrInvalidSubjectType.String(), "invalid subject type")
	ErrorAppNotFound        = errors.NotFound("APP_NOT_FOUND", "app not found")
)

// NewInternalError creates an internal error for unexpected system issues
// This is the only helper function we maintain for truly unexpected errors that don't fit into predefined categories
func NewInternalError(format string, args ...any) error {
	return errors.InternalServer(pb.ErrorReason_INTERNAL.String(), fmt.Sprintf(format, args...))
}

// NewInvalidRequestParameter creates a bad-request error with a custom message
// for invalid request parameters (e.g. malformed or unsafe names/emails).
func NewInvalidRequestParameter(format string, args ...any) error {
	return errors.BadRequest(pb.ErrorReason_INVALID_REQUEST_PARAMETER.String(), fmt.Sprintf(format, args...))
}

// Priced-limit errors
var (
	ErrorWorkspaceMemberCreationLimitExceeded = errors.BadRequest("limit_exceeded", "Unable to add member because the maximum workspace's member limit was exceeded")
	ErrorWorkspaceCreationLimitExceeded       = errors.BadRequest("limit_exceeded", "Unable to create workspace because the maximum workspace limit was exceeded")
	ErrorLicensedSeatLimitExceeded            = errors.BadRequest("limit_exceeded", "Unable to add member because the licensed seats limit was exceeded")
	ErrorCurrentWorkspaceNotFound             = errors.InternalServer("error", "current workspace not found")
	ErrorTenantIdNotFound                     = errors.NotFound("tenant_id not found", "tenant id not found")
)

// admin-group errors
var (
	ErrorAdminGroupAlreadyExists   = errors.Conflict("admin_group_already_exists", "group already exists")
	ErrorAdminGroupNotFound        = errors.NotFound("admin_group_not_found", "group not found")
	ErrorAdminGroupMemberDuplicate = errors.Conflict("admin_group_member_duplicate", "member already exists in this group")
)

// member-group errors
func ErrorMemberGroupAlreadyExists(name string) *errors.Error {
	return errors.Conflict("MEMBER_GROUP_ALREADY_EXISTS", fmt.Sprintf("group %s already exists", name))
}

// admin-app errors
var (
	ErrorCreatorNotWorkspaceMember = errors.BadRequest("CREATOR_NOT_WORKSPACE_MEMBER", "the specified creator email is not a member of this workspace")
)

// password-policy errors
var (
	ErrorPasswordTooShort        = errors.BadRequest(pb.ErrorReason_PASSWORD_VALIDATION_TOO_SHORT.String(), "password is too short")
	ErrorPasswordMissingDigit    = errors.BadRequest(pb.ErrorReason_PASSWORD_VALIDATION_MISSING_DIGIT.String(), "password must contain at least one digit")
	ErrorPasswordMissingLower    = errors.BadRequest(pb.ErrorReason_PASSWORD_VALIDATION_MISSING_LOWER.String(), "password must contain at least one lowercase letter")
	ErrorPasswordMissingUpper    = errors.BadRequest(pb.ErrorReason_PASSWORD_VALIDATION_MISSING_UPPER.String(), "password must contain at least one uppercase letter")
	ErrorPasswordMissingSpecial  = errors.BadRequest(pb.ErrorReason_PASSWORD_VALIDATION_MISSING_SPECIAL.String(), "password must contain at least one special character")
	ErrorPasswordTooManyRepeated = errors.BadRequest(pb.ErrorReason_PASSWORD_VALIDATION_TOO_MANY_REPEATED.String(), "password contains too many repeated characters")
	ErrorPasswordSequential      = errors.BadRequest(pb.ErrorReason_PASSWORD_VALIDATION_SEQUENTIAL.String(), "password contains sequential characters")
	ErrorPasswordSameAsLast      = errors.BadRequest(pb.ErrorReason_PASSWORD_VALIDATION_SAME_AS_LAST.String(), "password must differ from current password")
	ErrorPasswordWeakStrength    = errors.BadRequest(pb.ErrorReason_PASSWORD_VALIDATION_WEAK_STRENGTH.String(), "Unable to pass weak password verification. Please change to a stronger password.")
)

var (
	ErrorInvalidEndpoint = func(message string) error {
		return errors.BadRequest(pb.ErrorReason_ErrBadOtlpEndpoint.String(), message)
	}
)
