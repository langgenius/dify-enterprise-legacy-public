package controltoken

import "errors"

var (
	ErrControlTokenNotConfigured = errors.New("app-runner control token signing key not configured")

	ErrGenerateTokenFailed = errors.New("failed to generate app-runner control token")

	ErrMissingBearerToken = errors.New("app-runner control bearer token is missing")

	ErrInvalidControlToken = errors.New("invalid app-runner control token")

	ErrInvalidControlTokenScope = errors.New("app-runner control token scope is invalid")

	ErrAuthorizationHeaderMissing = errors.New("authorization header is missing")

	ErrAuthorizationHeaderInvalid = errors.New("authorization header is invalid")
)
