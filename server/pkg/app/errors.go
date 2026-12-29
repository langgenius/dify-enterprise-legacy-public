package app

import (
	stderrors "errors"

	"github.com/go-kratos/kratos/v3/errors"
)

var (
	ErrorInvalidID   = errors.BadRequest("INVALID_UUID", "invalid id")
	ErrorAppNotFound = errors.NotFound("APP_NOT_FOUND", "app not found")
	ErrAppNotFound   = stderrors.New("app: not found")
)
