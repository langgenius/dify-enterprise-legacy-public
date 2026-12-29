package middleware

import (
	"context"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/transport"
)

const headerInnerAPIKey = "X-Inner-Api-Key"

// InnerAPIKeyAuth validates requests using a shared secret key.
func InnerAPIKeyAuth(secretKey string) middleware.Middleware {
	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req interface{}) (interface{}, error) {
			if tr, ok := transport.FromServerContext(ctx); ok {
				key := tr.RequestHeader().Get(headerInnerAPIKey)
				if key == "" {
					return nil, errors.Unauthorized("UNAUTHORIZED", "missing inner api key")
				}
				if key != secretKey {
					return nil, errors.Unauthorized("UNAUTHORIZED", "invalid inner api key")
				}
			} else {
				return nil, errors.Unauthorized("UNAUTHORIZED", "missing transport context")
			}
			return handler(ctx, req)
		}
	}
}
