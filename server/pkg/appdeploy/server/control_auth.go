package server

import (
	"context"
	"strings"

	"google.golang.org/grpc"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/transport"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/controltoken"
)

type ControlAuthMiddleware struct {
	verifier *controltoken.Verifier
}

func NewControlAuthMiddleware(signingKey biz.AppRunnerControlSigningKey) *ControlAuthMiddleware {
	return &ControlAuthMiddleware{
		verifier: controltoken.NewVerifier(controltoken.NewKeySet(controltoken.SigningKey(signingKey))),
	}
}

func (m *ControlAuthMiddleware) ControlTokenAuth() middleware.Middleware {
	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req any) (any, error) {
			authenticated, err := m.authenticate(ctx)
			if err != nil {
				return nil, err
			}
			return handler(authenticated, req)
		}
	}
}

func (m *ControlAuthMiddleware) ControlTokenStreamAuth() grpc.StreamServerInterceptor {
	return func(srv any, stream grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		if !isRunnerControlStreamOperation(info.FullMethod) {
			return handler(srv, stream)
		}
		authenticated, err := m.authenticate(stream.Context())
		if err != nil {
			return err
		}
		return handler(srv, &authenticatedServerStream{ServerStream: stream, ctx: authenticated})
	}
}

func (m *ControlAuthMiddleware) authenticate(ctx context.Context) (context.Context, error) {
	tr, ok := transport.FromServerContext(ctx)
	if !ok {
		return nil, errors.Unauthorized(v1.ErrorReason_APPDEPLOY_APP_RUNNER_AUTH_REQUIRED.String(), "request transport context is missing")
	}
	token, err := bearerToken(tr.RequestHeader().Get("Authorization"))
	if err != nil {
		return nil, errors.Unauthorized(v1.ErrorReason_APPDEPLOY_APP_RUNNER_AUTH_REQUIRED.String(), "app-runner control bearer token is required")
	}
	scope, err := m.verifier.Verify(token)
	if err != nil {
		return nil, errors.Unauthorized(v1.ErrorReason_APPDEPLOY_APP_RUNNER_INVALID_CONTROL_TOKEN.String(), "invalid app-runner control token")
	}
	return controltoken.ContextWithRunnerScope(ctx, scope), nil
}

func isRunnerControlStreamOperation(operation string) bool {
	for _, stream := range controlTokenRealmService.Streams {
		if operation == "/"+controlTokenRealmService.ServiceName+"/"+stream.StreamName {
			return true
		}
	}
	return false
}

type authenticatedServerStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *authenticatedServerStream) Context() context.Context {
	return s.ctx
}

func bearerToken(header string) (string, error) {
	if header == "" {
		return "", controltoken.ErrAuthorizationHeaderMissing
	}
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", controltoken.ErrAuthorizationHeaderInvalid
	}
	token := strings.TrimSpace(header[len(prefix):])
	if token == "" {
		return "", controltoken.ErrAuthorizationHeaderInvalid
	}
	return token, nil
}
