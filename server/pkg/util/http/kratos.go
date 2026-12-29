package http

import (
	"context"
	stdhttp "net/http"

	"github.com/go-kratos/kratos/v3/transport/http"
)

type Handler func(ctx context.Context, r *http.Request, w http.ResponseWriter) error

/**
 * @Description: BuildHttpMiddlewareCompatibleWrapper is a helper function to convert a universal http handler function
 * to an http.HandlerFunc defined in go-kratos with full support of its middleware chain. Good for apis with download/upload
 * or other complex logics.
 *
 * Please refer to https://github.com/go-kratos/examples/blob/main/http/middlewares/handlers.go
 */
func BuildHttpMiddlewareCompatibleWrapper(handler Handler) http.HandlerFunc {
	return func(ctx http.Context) error {
		h := ctx.Middleware(func(cc context.Context, req any) (any, error) {
			return nil, handler(cc, ctx.Request(), ctx.Response())
		})
		_, err := h(ctx, nil)
		if err != nil {
			return err
		}
		return nil
	}
}

// BuildStdHTTPMiddlewareCompatibleWrapper converts a standard net/http handler
// into a Kratos handler so it can participate in the server middleware chain.
func BuildStdHTTPMiddlewareCompatibleWrapper(handler stdhttp.Handler) http.HandlerFunc {
	return func(ctx http.Context) error {
		_, err := ctx.Middleware(func(inner context.Context, _ any) (any, error) {
			req := ctx.Request().WithContext(inner)
			handler.ServeHTTP(ctx.Response(), req)
			return nil, nil
		})(ctx, nil)
		return err
	}
}
