package pcerrors

import (
	"github.com/go-kratos/kratos/v3/errors"
	pb "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
)

// Common validation errors
var (
	ErrInvalidID                 = errors.BadRequest(pb.ErrorReason_INVALID_UUID.String(), "invalid id")
	ErrInvalidCredentials        = errors.BadRequest("INVALID_CREDENTIALS", "credential validation failed")
	ErrUnsupportedCredentialType = errors.BadRequest("UNSUPPORTED_CREDENTIAL_TYPE", "unsupported credential type")
	ErrInvalidModelType          = errors.BadRequest(pb.ErrorReason_INVALID_REQUEST_PARAMETER.String(), "invalid model type")
)

// Enterprise DB errors
var (
	ErrCredentialNotFound           = errors.NotFound(pb.ErrorReason_CREDENTIAL_NOT_FOUND.String(), "credential not found")
	ErrCredentialTenantJoinNotFound = errors.NotFound(pb.ErrorReason_CREDENTIAL_TENANT_JOIN_NOT_FOUND.String(), "credential tenant join not found")
)

// Dify DB errors - Tool credentials
var (
	ErrBuiltinToolProviderNotFound = errors.NotFound("BUILTIN_TOOL_PROVIDER_NOT_FOUND", "builtin tool provider not found")
)

// Dify DB errors - Model credentials
var (
	ErrDifyProviderCredentialNotFound = errors.NotFound("DIFY_PROVIDER_CREDENTIAL_NOT_FOUND", "provider credential not found")
)

// Dify DB errors - Providers
var (
	ErrDifyProviderNotFound = errors.NotFound("DIFY_PROVIDER_NOT_FOUND", "provider not found")
)

// Dify DB errors - Customer model credentials
var (
	ErrProviderModelCredentialNotFound = errors.NotFound("PROVIDER_MODEL_CREDENTIAL_NOT_FOUND", "provider model credential not found")
)

// Dify DB errors - Provider models
var (
	ErrProviderModelNotFound = errors.NotFound("PROVIDER_MODEL_NOT_FOUND", "provider model not found")
)

// Dify DB errors - Apps
var (
	ErrDifyAppNotFound = errors.NotFound("DIFY_APP_NOT_FOUND", "app not found")
)

// Dify DB errors - App model configs
var (
	ErrDifyAppModelConfigNotFound = errors.NotFound("DIFY_APP_MODEL_CONFIG_NOT_FOUND", "app model config not found")
)
