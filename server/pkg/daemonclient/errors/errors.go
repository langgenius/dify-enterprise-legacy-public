package errors

import (
	stderrors "errors"

	"github.com/go-kratos/kratos/v3/errors"
)

var ErrModelCredentialUnauthorized = stderrors.New("model provider rejected the credential")

// NewNotFound returns a new error which indicates that the resource could not be found.
func NewNotFound(message string) *errors.Error {
	return errors.NotFound("DIALOG_ERROR", message)
}

// NewInvalid returns a new error which indicates that the request is invalid.
func NewInvalid(message string) *errors.Error {
	return errors.BadRequest("DIALOG_ERROR", message)
}

// NewUnauthorized returns a new error which indicates that the client is not authorized.
func NewUnauthorized(message string) *errors.Error {
	return errors.Unauthorized("DIALOG_ERROR", message)
}

// NewInternalError returns an error indicating an internal server error.
func NewInternalError(err error) *errors.Error {
	return errors.InternalServer("DIALOG_ERROR", err.Error())
}

func IsNotFound(err error) bool {
	return errors.IsNotFound(err)
}

func IsInvalid(err error) bool {
	return errors.IsBadRequest(err)
}

func IsUnauthorized(err error) bool {
	return errors.IsUnauthorized(err)
}

func IsInternalError(err error) bool {
	return errors.IsInternalServer(err)
}

func IsTimeout(err error) bool {
	return errors.IsGatewayTimeout(err)
}

func IsServiceUnavailable(err error) bool {
	return errors.IsServiceUnavailable(err)
}
