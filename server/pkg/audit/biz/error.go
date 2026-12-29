package biz

import (
	"fmt"

	"github.com/go-kratos/kratos/v3/errors"
	pb "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
)

// Error codes definition
var (
	ErrorDefault         = errors.BadRequest("error", "just hold")
	ErrorUnknown         = errors.NotFound(pb.ErrorReason_UNKNOWN.String(), "unknown error")
	ErrorInternal        = errors.InternalServer(pb.ErrorReason_INTERNAL.String(), "internal error")
	ErrorDatabase        = errors.InternalServer(pb.ErrorReason_DATABASE.String(), "database error")
	ErrorInvalidArgument = errors.BadRequest(pb.ErrorReason_INVALID_ARGUMENT.String(), "invalid argument")

	ErrorInvalidToken        = errors.BadRequest(pb.ErrorReason_INVALID_TOKEN.String(), "invalid token")
	ErrorGenerateTokenFailed = errors.InternalServer(pb.ErrorReason_GENERATE_TOKEN_FAILED.String(), "failed to generate token")

	ErrorDecodeFailed = errors.BadRequest(pb.ErrorReason_DECODE_FAILED.String(), "decode failed")
	ErrorEncodeFailed = errors.InternalServer(pb.ErrorReason_ENCODE_FAILED.String(), "encode failed")

	ErrorInvalidRequestParameter  = errors.BadRequest(pb.ErrorReason_INVALID_REQUEST_PARAMETER.String(), "invalid request parameter")
	ErrorMissingRequiredParameter = errors.BadRequest(pb.ErrorReason_MISSING_REQUIRED_PARAMETER.String(), "missing required parameter")
	ErrorInvalidID                = errors.BadRequest(pb.ErrorReason_INVALID_UUID.String(), "invalid id")

	ErrorInvalidPassword = errors.BadRequest(pb.ErrorReason_INVALID_PASSWORD.String(), "invalid password")

	ErrorInvalidInterfaceLanguage = errors.BadRequest(pb.ErrorReason_INVALID_INTERFACE_LANGUAGE.String(), "invalid interface language")
	ErrorInvalidTimezone          = errors.BadRequest(pb.ErrorReason_INVALID_TIMEZONE.String(), "invalid timezone")

	// common db query errors
	ErrorNotFound         = errors.NotFound(pb.ErrorReason_NOT_FOUND.String(), "not found")
	ErrorAlreadyExists    = errors.Conflict(pb.ErrorReason_ALREADY_EXISTS.String(), "already exists")
	ErrorPermissionDenied = errors.Forbidden(pb.ErrorReason_CONFLICT.String(), "permission denied")

	// audit log errors
	ErrorUnsupportedSearchRange = errors.BadRequest(pb.ErrorReason_UNSUPPORTED_SEARCH_RANGE.String(), "unsupported search range")
)

// NewInternalError creates an internal error for unexpected system issues
// This is the only helper function we maintain for truly unexpected errors that don't fit into predefined categories
func NewInternalError(format string, args ...any) error {
	return errors.InternalServer(pb.ErrorReason_INTERNAL.String(), fmt.Sprintf(format, args...))
}
