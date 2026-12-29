package consoleauth

import (
	"context"
	stderrors "errors"
	"fmt"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/transport"
	"github.com/google/uuid"
	"google.golang.org/grpc"

	"github.com/langgenius/dify-enterprise/pkg/account"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/auth/jwtctx"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
)

const (
	appDeployPermissionScene         = "app_deploy"
	accessPointViewPermissionScene   = "access_point_view"
	accessPointManagePermissionScene = "access_point_manage"
	appViewLayoutPermissionScene     = "app_view_layout"
)

var permissionSceneByOperation = map[string]string{
	v1.OperationConsoleDeploymentServiceListAppEnvironments:           appViewLayoutPermissionScene,
	v1.OperationConsoleDeploymentServiceListEnvironmentDeployments:    appDeployPermissionScene,
	v1.OperationConsoleDeploymentServiceGetEnvironmentDeployment:      appDeployPermissionScene,
	v1.OperationConsoleDeploymentServicePrecheckWorkflowDeployment:    appDeployPermissionScene,
	v1.OperationConsoleDeploymentServiceGetWorkflowDeploymentOptions:  appDeployPermissionScene,
	v1.OperationConsoleDeploymentServiceDeployWorkflow:                appDeployPermissionScene,
	v1.OperationConsoleDeploymentServiceUndeployWorkflow:              appDeployPermissionScene,
	v1.OperationConsoleAccessServiceGetEnvironmentSite:                accessPointViewPermissionScene,
	v1.OperationConsoleAccessServiceUpdateEnvironmentSite:             accessPointManagePermissionScene,
	v1.OperationConsoleAccessServiceResetEnvironmentSiteAccessToken:   accessPointManagePermissionScene,
	v1.OperationConsoleAccessServiceUpdateEnvironmentWebAppAccessMode: accessPointManagePermissionScene,
	v1.OperationConsoleAccessServiceGetEnvironmentWebAppSubjects:      accessPointViewPermissionScene,
	v1.OperationConsoleAccessServiceGetEnvironmentAPI:                 accessPointViewPermissionScene,
	v1.OperationConsoleAccessServiceUpdateEnvironmentAPI:              accessPointManagePermissionScene,
	v1.OperationConsoleAccessServiceListEnvironmentApiKeys:            accessPointViewPermissionScene,
	v1.OperationConsoleAccessServiceCreateEnvironmentApiKey:           accessPointManagePermissionScene,
	v1.OperationConsoleAccessServiceDeleteEnvironmentApiKey:           accessPointManagePermissionScene,
	v1.OperationConsoleAccessServiceGetEnvironmentMCPServer:           accessPointViewPermissionScene,
	v1.OperationConsoleAccessServiceListEnvironmentTriggers:           accessPointViewPermissionScene,
}

type appScopedRequest interface {
	GetAppId() string
}

// Principal is the authorized console caller and application scope.
type Principal struct {
	TenantID    uuid.UUID
	TenantName  string
	AccountID   uuid.UUID
	AccountName string
	AppID       uuid.UUID
	AppName     string
}

type principalContextKey struct{}

// Middleware authorizes Console API calls before their transport handlers run.
type Middleware struct {
	accounts   account.MemberRepo
	workspaces workspace.WorkspaceRepo
	apps       app.DifyAppRepo
	checker    rbacclient.PermissionChecker
}

// NewMiddleware constructs the Console authorization middleware.
func NewMiddleware(
	accounts account.MemberRepo,
	workspaces workspace.WorkspaceRepo,
	apps app.DifyAppRepo,
	checker rbacclient.PermissionChecker,
) (*Middleware, error) {
	return newMiddlewareWithServices(consoleServiceDescriptors(), accounts, workspaces, apps, checker)
}

func newMiddlewareWithServices(
	descs []grpc.ServiceDesc,
	accounts account.MemberRepo,
	workspaces workspace.WorkspaceRepo,
	apps app.DifyAppRepo,
	checker rbacclient.PermissionChecker,
) (*Middleware, error) {
	if err := validateUnaryServices(descs); err != nil {
		return nil, err
	}
	if err := validatePermissionScenes(descs); err != nil {
		return nil, err
	}
	return &Middleware{accounts: accounts, workspaces: workspaces, apps: apps, checker: checker}, nil
}

// AsMiddleware returns the Kratos middleware implementation.
func (m *Middleware) AsMiddleware() middleware.Middleware {
	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req any) (any, error) {
			principal, err := m.authorize(ctx, req)
			if err != nil {
				return nil, err
			}
			return handler(context.WithValue(ctx, principalContextKey{}, principal), req)
		}
	}
}

// PrincipalFromContext returns the authorized console principal, if present.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	principal, ok := ctx.Value(principalContextKey{}).(Principal)
	return principal, ok
}

// RequirePrincipal returns the principal the middleware authorized for the app
// the request names. The middleware authorizes the app id it reads off the
// request itself, so a handler reaching for the principal under a different id
// is refused rather than served the wrong app.
func RequirePrincipal(ctx context.Context, rawAppID string) (Principal, error) {
	principal, ok := PrincipalFromContext(ctx)
	if !ok {
		return Principal{}, unauthorizedError()
	}
	appID, err := parseAppID(rawAppID)
	if err != nil {
		return Principal{}, err
	}
	if principal.AppID != appID {
		return Principal{}, kratoserrors.Forbidden(v1.ErrorReason_APPDEPLOY_FORBIDDEN.String(), "console app scope mismatch")
	}
	return principal, nil
}

func (m *Middleware) authorize(ctx context.Context, req any) (Principal, error) {
	rawAccountID, err := accountIDFromContext(ctx)
	if err != nil {
		return Principal{}, err
	}
	request, ok := req.(appScopedRequest)
	if !ok {
		return Principal{}, invalidAppIDError()
	}
	appID, err := parseAppID(request.GetAppId())
	if err != nil {
		return Principal{}, err
	}
	permissionScene, err := permissionSceneFromContext(ctx)
	if err != nil {
		return Principal{}, internalError("resolve console permission", err)
	}

	currentWorkspace, err := m.workspaces.GetCurrentWorkspace(ctx, rawAccountID)
	if err != nil {
		return Principal{}, internalError("get current workspace", err)
	}
	if currentWorkspace == nil {
		return Principal{}, internalError("get current workspace", stderrors.New("empty result"))
	}
	member, err := m.accounts.FindByID(ctx, rawAccountID)
	if err != nil {
		if kratoserrors.IsNotFound(err) {
			return Principal{}, inactiveAccountError()
		}
		return Principal{}, internalError("find account", err)
	}
	if member == nil || member.Status != account.MemberStatusActive.String() {
		return Principal{}, inactiveAccountError()
	}
	if !currentWorkspace.IsActive() {
		return Principal{}, kratoserrors.NotFound(v1.ErrorReason_APPDEPLOY_WORKSPACE_NOT_FOUND.String(), "workspace is not active")
	}

	tenantID, err := parsePersistedID("parse persisted workspace id", currentWorkspace.ID)
	if err != nil {
		return Principal{}, err
	}
	accountID, err := parsePersistedID("parse persisted account id", member.ID)
	if err != nil {
		return Principal{}, err
	}
	difyApp, err := m.apps.Get(ctx, tenantID, appID)
	if err != nil {
		if stderrors.Is(err, app.ErrAppNotFound) {
			return Principal{}, kratoserrors.NotFound(v1.ErrorReason_APPDEPLOY_APP_NOT_FOUND.String(), "app not found")
		}
		return Principal{}, internalError("get app", err)
	}
	if difyApp == nil {
		return Principal{}, internalError("get app", stderrors.New("empty result"))
	}
	response, err := m.checker.CheckPermission(ctx, rbacclient.CheckPermissionRequest{
		AccountID:    accountID.String(),
		TenantID:     tenantID.String(),
		Scene:        permissionScene,
		ResourceType: "app",
		ResourceID:   appID.String(),
	})
	if err != nil {
		return Principal{}, internalError("check app permission", err)
	}
	if response == nil {
		return Principal{}, internalError("check app permission", stderrors.New("empty response"))
	}
	if !response.Allowed {
		return Principal{}, kratoserrors.Forbidden(v1.ErrorReason_APPDEPLOY_FORBIDDEN.String(), "app access denied")
	}
	return Principal{
		TenantID:    tenantID,
		TenantName:  currentWorkspace.Name,
		AccountID:   accountID,
		AccountName: member.Name,
		AppID:       appID,
		AppName:     difyApp.Name,
	}, nil
}

func permissionSceneFromContext(ctx context.Context) (string, error) {
	info, ok := transport.FromServerContext(ctx)
	if !ok {
		return "", stderrors.New("server transport is missing")
	}
	operation := info.Operation()
	scene, ok := permissionSceneByOperation[operation]
	if !ok {
		return "", fmt.Errorf("console operation %q has no permission scene", operation)
	}
	return scene, nil
}

func accountIDFromContext(ctx context.Context) (string, error) {
	claims, ok := jwtctx.FromContext(ctx)
	if !ok {
		return "", unauthorizedError()
	}
	difyClaims, ok := claims.(*auth.DifyClaims)
	if !ok || difyClaims.UserID == "" {
		return "", unauthorizedError()
	}
	return difyClaims.UserID, nil
}

func parsePersistedID(operation, raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, internalError(operation, err)
	}
	if id == uuid.Nil {
		return uuid.Nil, internalError(operation, stderrors.New("zero UUID"))
	}
	return id, nil
}

func unauthorizedError() error {
	return kratoserrors.Unauthorized(v1.ErrorReason_APPDEPLOY_UNAUTHORIZED.String(), "unauthenticated console caller")
}

func invalidAppIDError() error {
	return kratoserrors.BadRequest(v1.ErrorReason_APPDEPLOY_INVALID_APP_ID.String(), "invalid id")
}

func parseAppID(raw string) (uuid.UUID, error) {
	appID, err := uuid.Parse(raw)
	if err != nil || appID == uuid.Nil {
		return uuid.Nil, invalidAppIDError()
	}
	return appID, nil
}

func inactiveAccountError() error {
	return kratoserrors.Forbidden(v1.ErrorReason_APPDEPLOY_FORBIDDEN.String(), "inactive account")
}

func internalError(operation string, err error) error {
	return kratoserrors.InternalServer(v1.ErrorReason_APPDEPLOY_INTERNAL.String(), "internal error").WithCause(
		fmt.Errorf("%s: %w", operation, err),
	)
}
