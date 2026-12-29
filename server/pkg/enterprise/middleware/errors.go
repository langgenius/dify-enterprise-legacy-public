package middleware

import (
	"github.com/go-kratos/kratos/v3/errors"
)

const (
	reason    string = "UNAUTHORIZED"
	forbidden string = "FORBIDDEN"
)

var (
	ErrTokenInvalid     = errors.Unauthorized(reason, "Token is invalid")
	ErrLicenseInvalid   = errors.Forbidden(forbidden, "License is invalid")
	ErrLicenseOverLimit = errors.Forbidden("LICENSE_OVER_LIMIT", "License usage is over the limit; only member and workspace management are available")
)
