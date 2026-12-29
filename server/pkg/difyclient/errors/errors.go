package errors

import (
	"github.com/go-kratos/kratos/v3/errors"
)

var (
	ErrInvalidJWTFormat = errors.BadRequest("Invalid JWT Format", "")
)
