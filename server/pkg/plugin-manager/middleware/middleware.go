package middleware

import (
	"context"

	km "github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/transport"
	"github.com/google/wire"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
)

var ProviderSet = wire.NewSet(
	NewInnerSecretKeyAuthMiddleware,
)

type InnerSecretKeyAuthMiddleware struct {
}

func NewInnerSecretKeyAuthMiddleware() *InnerSecretKeyAuthMiddleware {
	return &InnerSecretKeyAuthMiddleware{}
}

func (m *InnerSecretKeyAuthMiddleware) InnerApiAuth(secretKey string) km.Middleware {
	return func(handler km.Handler) km.Handler {
		return func(ctx context.Context, req any) (any, error) {
			if header, ok := transport.FromServerContext(ctx); ok {
				apiKey := header.RequestHeader().Get(v1.InnerAPISecretHeader)
				if apiKey != secretKey {
					return nil, ErrorInnerApiTokenInvalid
				}
			}
			return handler(ctx, req)
		}
	}
}
