package consoleauth

import (
	stderrors "errors"
	"testing"

	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
)

func TestMiddlewareInjectsAuthorizedPrincipal(t *testing.T) {
	deps := newAuthorizationDeps()
	principal, calls, err := runMiddleware(
		newMiddleware(t, deps),
		difyContext(deps.accountID.String()),
		v1.OperationConsoleDeploymentServiceListAppEnvironments,
		&v1.ListAppEnvironmentsRequest{AppId: deps.appID.String()},
	)

	require.NoError(t, err)
	require.Equal(t, 1, calls)
	require.Equal(t, Principal{
		TenantID: deps.tenantID, TenantName: "Workspace",
		AccountID: deps.accountID, AccountName: "Alice",
		AppID: deps.appID, AppName: "App",
	}, principal)
	require.Equal(t, []string{"workspace", "member", "app", "rbac"}, deps.trace)
	require.Equal(t, []appLookup{{tenantID: deps.tenantID, appID: deps.appID}}, deps.apps.lookups)
	require.Equal(t, []rbacclient.CheckPermissionRequest{{
		AccountID: deps.accountID.String(), TenantID: deps.tenantID.String(),
		Scene: appViewLayoutPermissionScene, ResourceType: "app", ResourceID: deps.appID.String(),
	}}, deps.checker.requests)
}

func TestMiddlewareUsesPermissionSceneForOperation(t *testing.T) {
	tests := map[string]struct {
		operation string
		request   func(string) any
		want      string
	}{
		"environment list": {
			operation: v1.OperationConsoleDeploymentServiceListAppEnvironments,
			request:   func(appID string) any { return &v1.ListAppEnvironmentsRequest{AppId: appID} },
			want:      appViewLayoutPermissionScene,
		},
		"deployment": {
			operation: v1.OperationConsoleDeploymentServiceListEnvironmentDeployments,
			request:   func(appID string) any { return &v1.ListEnvironmentDeploymentsRequest{AppId: appID} },
			want:      appDeployPermissionScene,
		},
		"access point": {
			operation: v1.OperationConsoleAccessServiceGetEnvironmentSite,
			request:   func(appID string) any { return &v1.GetEnvironmentSiteRequest{AppId: appID} },
			want:      accessPointViewPermissionScene,
		},
		"access point management": {
			operation: v1.OperationConsoleAccessServiceUpdateEnvironmentSite,
			request:   func(appID string) any { return &v1.UpdateEnvironmentSiteRequest{AppId: appID} },
			want:      accessPointManagePermissionScene,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			deps := newAuthorizationDeps()
			_, calls, err := runMiddleware(
				newMiddleware(t, deps),
				difyContext(deps.accountID.String()),
				tt.operation,
				tt.request(deps.appID.String()),
			)

			require.NoError(t, err)
			require.Equal(t, 1, calls)
			require.Len(t, deps.checker.requests, 1)
			require.Equal(t, tt.want, deps.checker.requests[0].Scene)
		})
	}
}

func TestMiddlewareRejectsUnclassifiedOperation(t *testing.T) {
	deps := newAuthorizationDeps()
	_, calls, err := runMiddleware(
		newMiddleware(t, deps),
		difyContext(deps.accountID.String()),
		"/unknown.Service/Method",
		&v1.ListAppEnvironmentsRequest{AppId: deps.appID.String()},
	)

	requireError(t, err, 500, v1.ErrorReason_APPDEPLOY_INTERNAL.String())
	require.Zero(t, calls)
	require.Empty(t, deps.trace)
	require.ErrorContains(t, err, "has no permission scene")
}

func TestMiddlewareRejectsRBACFailures(t *testing.T) {
	checkerErr := stderrors.New("rbac unavailable")
	tests := map[string]struct {
		response *rbacclient.CheckPermissionResponse
		err      error
		code     int
		reason   string
		cause    error
	}{
		"permission denied": {
			response: &rbacclient.CheckPermissionResponse{}, code: 403, reason: v1.ErrorReason_APPDEPLOY_FORBIDDEN.String(),
		},
		"permission check error": {
			err: checkerErr, code: 500, reason: v1.ErrorReason_APPDEPLOY_INTERNAL.String(), cause: checkerErr,
		},
		"permission check returns no response": {
			code: 500, reason: v1.ErrorReason_APPDEPLOY_INTERNAL.String(),
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			deps := newAuthorizationDeps()
			deps.checker.response = tt.response
			deps.checker.err = tt.err
			_, calls, err := runMiddleware(newMiddleware(t, deps), difyContext(deps.accountID.String()), v1.OperationConsoleDeploymentServiceListAppEnvironments, &v1.ListAppEnvironmentsRequest{AppId: deps.appID.String()})

			requireError(t, err, tt.code, tt.reason)
			require.Zero(t, calls)
			require.Equal(t, []string{"workspace", "member", "app", "rbac"}, deps.trace)
			require.Equal(t, []rbacclient.CheckPermissionRequest{{
				AccountID: deps.accountID.String(), TenantID: deps.tenantID.String(),
				Scene: appViewLayoutPermissionScene, ResourceType: "app", ResourceID: deps.appID.String(),
			}}, deps.checker.requests)
			if tt.cause != nil {
				require.ErrorIs(t, err, tt.cause)
				require.ErrorContains(t, err, "check app permission")
			}
		})
	}
}
