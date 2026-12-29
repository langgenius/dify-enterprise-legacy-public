package consoleauth

import (
	"context"
	"testing"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/auth/jwtctx"
)

type requestWithoutAppID struct{}

func TestMiddlewareRejectsInvalidCallerOrAppInput(t *testing.T) {
	appID := uuid.NewString()
	tests := map[string]struct {
		ctx  context.Context
		req  any
		code int
	}{
		"missing claims": {
			ctx: context.Background(), req: &v1.ListAppEnvironmentsRequest{AppId: appID}, code: 401,
		},
		"non-Dify claims": {
			ctx: jwtctx.NewContext(context.Background(), jwt.RegisteredClaims{}), req: &v1.ListAppEnvironmentsRequest{AppId: appID}, code: 401,
		},
		"empty Dify user": {
			ctx: difyContext(""), req: &v1.ListAppEnvironmentsRequest{AppId: appID}, code: 401,
		},
		"request has no app ID": {
			ctx: difyContext(uuid.NewString()), req: requestWithoutAppID{}, code: 400,
		},
		"empty app ID": {
			ctx: difyContext(uuid.NewString()), req: &v1.ListAppEnvironmentsRequest{}, code: 400,
		},
		"malformed app ID": {
			ctx: difyContext(uuid.NewString()), req: &v1.ListAppEnvironmentsRequest{AppId: "invalid"}, code: 400,
		},
		"zero app ID": {
			ctx: difyContext(uuid.NewString()), req: &v1.ListAppEnvironmentsRequest{AppId: uuid.Nil.String()}, code: 400,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			deps := newAuthorizationDeps()
			middleware := newMiddleware(t, deps)
			_, calls, err := runMiddleware(middleware, tt.ctx, v1.OperationConsoleDeploymentServiceListAppEnvironments, tt.req)

			requireError(t, err, tt.code, errorReason(tt.code))
			require.Zero(t, calls)
			require.Empty(t, deps.trace)
		})
	}
}

func difyContext(accountID string) context.Context {
	return jwtctx.NewContext(context.Background(), &auth.DifyClaims{UserID: accountID})
}

func requireError(t *testing.T, err error, code int, reason string) {
	t.Helper()
	require.Error(t, err)
	require.Equal(t, code, kratoserrors.Code(err))
	require.Equal(t, reason, kratoserrors.Reason(err))
}

func errorReason(code int) string {
	if code == 401 {
		return v1.ErrorReason_APPDEPLOY_UNAUTHORIZED.String()
	}
	return v1.ErrorReason_APPDEPLOY_INVALID_APP_ID.String()
}
