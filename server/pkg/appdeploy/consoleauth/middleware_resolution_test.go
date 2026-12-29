package consoleauth

import (
	"context"
	stderrors "errors"
	"testing"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/transport"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/account"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
)

type memberRepoStub struct {
	account.MemberRepo
	member *account.Account
	err    error
	trace  *[]string
}

func (r *memberRepoStub) FindByID(context.Context, string) (*account.Account, error) {
	*r.trace = append(*r.trace, "member")
	return r.member, r.err
}

type workspaceRepoStub struct {
	workspace.WorkspaceRepo
	current *workspace.Workspace
	err     error
	trace   *[]string
}

func (r *workspaceRepoStub) GetCurrentWorkspace(context.Context, string) (*workspace.Workspace, error) {
	*r.trace = append(*r.trace, "workspace")
	return r.current, r.err
}

type appLookup struct {
	tenantID uuid.UUID
	appID    uuid.UUID
}

type appRepoStub struct {
	app.DifyAppRepo
	app     *app.DifyApp
	err     error
	lookups []appLookup
	trace   *[]string
}

func (r *appRepoStub) Get(_ context.Context, tenantID, appID uuid.UUID) (*app.DifyApp, error) {
	*r.trace = append(*r.trace, "app")
	r.lookups = append(r.lookups, appLookup{tenantID: tenantID, appID: appID})
	return r.app, r.err
}

type permissionCheckerStub struct {
	response *rbacclient.CheckPermissionResponse
	err      error
	requests []rbacclient.CheckPermissionRequest
	trace    *[]string
}

func (c *permissionCheckerStub) CheckPermission(_ context.Context, request rbacclient.CheckPermissionRequest) (*rbacclient.CheckPermissionResponse, error) {
	*c.trace = append(*c.trace, "rbac")
	c.requests = append(c.requests, request)
	return c.response, c.err
}

type authorizationDeps struct {
	accountID  uuid.UUID
	tenantID   uuid.UUID
	appID      uuid.UUID
	accounts   *memberRepoStub
	workspaces *workspaceRepoStub
	apps       *appRepoStub
	checker    *permissionCheckerStub
	trace      []string
}

func newAuthorizationDeps() *authorizationDeps {
	deps := &authorizationDeps{
		accountID: uuid.New(),
		tenantID:  uuid.New(),
		appID:     uuid.New(),
	}
	deps.accounts = &memberRepoStub{
		member: &account.Account{ID: deps.accountID.String(), Name: "Alice", Status: account.MemberStatusActive.String()},
		trace:  &deps.trace,
	}
	deps.workspaces = &workspaceRepoStub{
		current: &workspace.Workspace{ID: deps.tenantID.String(), Name: "Workspace", Status: workspace.WorkspaceStatusNormal.String()},
		trace:   &deps.trace,
	}
	deps.apps = &appRepoStub{app: &app.DifyApp{Name: "App"}, trace: &deps.trace}
	deps.checker = &permissionCheckerStub{
		response: &rbacclient.CheckPermissionResponse{Allowed: true},
		trace:    &deps.trace,
	}
	return deps
}

func newMiddleware(t *testing.T, deps *authorizationDeps) *Middleware {
	t.Helper()
	middleware, err := NewMiddleware(deps.accounts, deps.workspaces, deps.apps, deps.checker)
	require.NoError(t, err)
	return middleware
}

type operationTransport struct {
	transport.Transporter
	operation string
}

func (t operationTransport) Kind() transport.Kind { return transport.KindHTTP }
func (t operationTransport) Operation() string    { return t.operation }

func runMiddleware(middleware *Middleware, ctx context.Context, operation string, req any) (Principal, int, error) {
	var principal Principal
	calls := 0
	ctx = transport.NewServerContext(ctx, operationTransport{operation: operation})
	_, err := middleware.AsMiddleware()(func(ctx context.Context, _ any) (any, error) {
		calls++
		principal, _ = PrincipalFromContext(ctx)
		return nil, nil
	})(ctx, req)
	return principal, calls, err
}

func TestMiddlewareRejectsWorkspaceAndMemberResolutionFailures(t *testing.T) {
	workspaceErr := stderrors.New("workspace unavailable")
	memberErr := stderrors.New("member unavailable")
	memberNotFoundErr := kratoserrors.NotFound("MEMBER_NOT_FOUND", "member not found")
	tests := map[string]struct {
		prepare   func(*authorizationDeps)
		code      int
		reason    string
		trace     []string
		causeText string
		cause     error
	}{
		"workspace repository error": {
			prepare: func(deps *authorizationDeps) { deps.workspaces.err = workspaceErr },
			code:    500, reason: v1.ErrorReason_APPDEPLOY_INTERNAL.String(), trace: []string{"workspace"}, causeText: "get current workspace", cause: workspaceErr,
		},
		"current workspace missing": {
			prepare: func(deps *authorizationDeps) { deps.workspaces.current = nil },
			code:    500, reason: v1.ErrorReason_APPDEPLOY_INTERNAL.String(), trace: []string{"workspace"}, causeText: "get current workspace",
		},
		"member repository error": {
			prepare: func(deps *authorizationDeps) { deps.accounts.err = memberErr },
			code:    500, reason: v1.ErrorReason_APPDEPLOY_INTERNAL.String(), trace: []string{"workspace", "member"}, causeText: "find account", cause: memberErr,
		},
		"member repository returns not found": {
			prepare: func(deps *authorizationDeps) { deps.accounts.err = memberNotFoundErr },
			code:    403, reason: v1.ErrorReason_APPDEPLOY_FORBIDDEN.String(), trace: []string{"workspace", "member"},
		},
		"member missing": {
			prepare: func(deps *authorizationDeps) { deps.accounts.member = nil },
			code:    403, reason: v1.ErrorReason_APPDEPLOY_FORBIDDEN.String(), trace: []string{"workspace", "member"},
		},
		"member inactive": {
			prepare: func(deps *authorizationDeps) { deps.accounts.member.Status = account.MemberStatusBanned.String() },
			code:    403, reason: v1.ErrorReason_APPDEPLOY_FORBIDDEN.String(), trace: []string{"workspace", "member"},
		},
		"workspace inactive": {
			prepare: func(deps *authorizationDeps) {
				deps.workspaces.current.Status = workspace.WorkspaceStatusArchive.String()
			},
			code: 404, reason: v1.ErrorReason_APPDEPLOY_WORKSPACE_NOT_FOUND.String(), trace: []string{"workspace", "member"},
		},
		"workspace ID malformed": {
			prepare: func(deps *authorizationDeps) { deps.workspaces.current.ID = "invalid" },
			code:    500, reason: v1.ErrorReason_APPDEPLOY_INTERNAL.String(), trace: []string{"workspace", "member"}, causeText: "parse persisted workspace id",
		},
		"workspace ID zero": {
			prepare: func(deps *authorizationDeps) { deps.workspaces.current.ID = uuid.Nil.String() },
			code:    500, reason: v1.ErrorReason_APPDEPLOY_INTERNAL.String(), trace: []string{"workspace", "member"}, causeText: "parse persisted workspace id",
		},
		"member ID malformed": {
			prepare: func(deps *authorizationDeps) { deps.accounts.member.ID = "invalid" },
			code:    500, reason: v1.ErrorReason_APPDEPLOY_INTERNAL.String(), trace: []string{"workspace", "member"}, causeText: "parse persisted account id",
		},
		"member ID zero": {
			prepare: func(deps *authorizationDeps) { deps.accounts.member.ID = uuid.Nil.String() },
			code:    500, reason: v1.ErrorReason_APPDEPLOY_INTERNAL.String(), trace: []string{"workspace", "member"}, causeText: "parse persisted account id",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			deps := newAuthorizationDeps()
			tt.prepare(deps)
			_, calls, err := runMiddleware(newMiddleware(t, deps), difyContext(deps.accountID.String()), v1.OperationConsoleDeploymentServiceListAppEnvironments, &v1.ListAppEnvironmentsRequest{AppId: deps.appID.String()})

			requireError(t, err, tt.code, tt.reason)
			require.Zero(t, calls)
			require.Equal(t, tt.trace, deps.trace)
			require.Empty(t, deps.apps.lookups)
			require.Empty(t, deps.checker.requests)
			if tt.cause != nil {
				require.ErrorIs(t, err, tt.cause)
			}
			if tt.causeText != "" {
				require.ErrorContains(t, err, tt.causeText)
			}
		})
	}
}

func TestMiddlewareResolvesAppBeforeRBAC(t *testing.T) {
	appErr := stderrors.New("app unavailable")
	tests := map[string]struct {
		app    *app.DifyApp
		err    error
		code   int
		reason string
		cause  error
	}{
		"app missing": {
			err: app.ErrAppNotFound, code: 404, reason: v1.ErrorReason_APPDEPLOY_APP_NOT_FOUND.String(),
		},
		"app repository error": {
			err: appErr, code: 500, reason: v1.ErrorReason_APPDEPLOY_INTERNAL.String(), cause: appErr,
		},
		"app repository returns no app": {
			code: 500, reason: v1.ErrorReason_APPDEPLOY_INTERNAL.String(),
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			deps := newAuthorizationDeps()
			deps.apps.app = tt.app
			deps.apps.err = tt.err
			_, calls, err := runMiddleware(newMiddleware(t, deps), difyContext(deps.accountID.String()), v1.OperationConsoleDeploymentServiceListAppEnvironments, &v1.ListAppEnvironmentsRequest{AppId: deps.appID.String()})

			requireError(t, err, tt.code, tt.reason)
			require.Zero(t, calls)
			require.Equal(t, []string{"workspace", "member", "app"}, deps.trace)
			require.Equal(t, []appLookup{{tenantID: deps.tenantID, appID: deps.appID}}, deps.apps.lookups)
			require.Empty(t, deps.checker.requests)
			if tt.cause != nil {
				require.ErrorIs(t, err, tt.cause)
			}
		})
	}
}
