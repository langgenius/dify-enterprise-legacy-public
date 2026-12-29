package middleware

import "github.com/go-kratos/kratos/v3/errors"

var (
	ErrorInnerApiTokenInvalid = errors.Unauthorized("INNER_API_TOKEN_INVALID", "inner api token invalid")
)
