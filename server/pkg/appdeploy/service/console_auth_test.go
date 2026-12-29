package service

import (
	"context"
	"testing"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/transport"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/langgenius/dify-enterprise/pkg/account"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/consoleauth"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/auth/jwtctx"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
)

type recordingPermissionChecker struct {
	requests []rbacclient.CheckPermissionRequest
	response *rbacclient.CheckPermissionResponse
	err      error
}

type consoleTransport struct {
	transport.Transporter
	operation string
}

func (t consoleTransport) Kind() transport.Kind { return transport.KindHTTP }
func (t consoleTransport) Operation() string    { return t.operation }

func withConsoleOperation(ctx context.Context, operation string) context.Context {
	return transport.NewServerContext(ctx, consoleTransport{operation: operation})
}

func (c *recordingPermissionChecker) CheckPermission(_ context.Context, req rbacclient.CheckPermissionRequest) (*rbacclient.CheckPermissionResponse, error) {
	c.requests = append(c.requests, req)
	return c.response, c.err
}

func newConsoleContext(t *testing.T, db *consoleTestDB, principal consolePrincipalFixture, appID string) context.Context {
	t.Helper()

	middleware, err := consoleauth.NewMiddleware(
		db.accounts,
		db.workspaces,
		db.apps,
		&recordingPermissionChecker{response: &rbacclient.CheckPermissionResponse{Allowed: true}},
	)
	require.NoError(t, err)
	claims := jwtctx.NewContext(context.Background(), &auth.DifyClaims{
		UserID:           principal.accountID.String(),
		RegisteredClaims: jwt.RegisteredClaims{},
	})
	claims = withConsoleOperation(claims, v1.OperationConsoleDeploymentServiceListAppEnvironments)
	var authorized context.Context
	handler := middleware.AsMiddleware()(func(ctx context.Context, _ any) (any, error) {
		authorized = ctx
		return nil, nil
	})
	_, err = handler(claims, &v1.ListAppEnvironmentsRequest{AppId: appID})
	require.NoError(t, err)
	return authorized
}

func requireConsoleError(t *testing.T, err error, code int, reason string) {
	t.Helper()
	require.Error(t, err)
	require.Equal(t, code, kratoserrors.Code(err))
	require.Equal(t, reason, kratoserrors.Reason(err))
}

func TestConsoleAuthCrossTenantAppMatchesMissingApp(t *testing.T) {
	db := newConsoleTestDB(t)
	caller := db.seedPrincipal(t, account.MemberStatusActive.String(), workspace.WorkspaceStatusNormal.String())
	foreign := db.seedPrincipal(t, account.MemberStatusActive.String(), workspace.WorkspaceStatusNormal.String())
	foreignAppID := db.seedApp(t, foreign.tenantID)
	checker := &recordingPermissionChecker{response: &rbacclient.CheckPermissionResponse{Allowed: true}}
	middleware, err := consoleauth.NewMiddleware(db.accounts, db.workspaces, db.apps, checker)
	require.NoError(t, err)
	claims := jwtctx.NewContext(context.Background(), &auth.DifyClaims{UserID: caller.accountID.String()})
	claims = withConsoleOperation(claims, v1.OperationConsoleDeploymentServiceListAppEnvironments)

	handlerCalls := 0
	handler := middleware.AsMiddleware()(func(context.Context, any) (any, error) {
		handlerCalls++
		return nil, nil
	})
	missingAppID := uuid.New()
	_, missingErr := handler(claims, &v1.ListAppEnvironmentsRequest{AppId: missingAppID.String()})
	_, foreignErr := handler(claims, &v1.ListAppEnvironmentsRequest{AppId: foreignAppID.String()})

	requireConsoleError(t, missingErr, 404, v1.ErrorReason_APPDEPLOY_APP_NOT_FOUND.String())
	requireConsoleError(t, foreignErr, 404, v1.ErrorReason_APPDEPLOY_APP_NOT_FOUND.String())
	require.Equal(t, kratoserrors.Code(missingErr), kratoserrors.Code(foreignErr))
	require.Equal(t, kratoserrors.Reason(missingErr), kratoserrors.Reason(foreignErr))
	require.Empty(t, checker.requests)
	require.Zero(t, handlerCalls)
}

func TestConsoleHandlersRequireMatchingPrincipal(t *testing.T) {
	db := newConsoleTestDB(t)
	caller := db.seedPrincipal(t, account.MemberStatusActive.String(), workspace.WorkspaceStatusNormal.String())
	ownedAppID := db.seedApp(t, caller.tenantID)
	mismatchedAppID := uuid.New()
	authorized := newConsoleContext(t, db, caller, ownedAppID.String())

	services := []struct {
		desc *grpc.ServiceDesc
		impl any
	}{
		{desc: &v1.ConsoleDeploymentService_ServiceDesc, impl: &ConsoleDeploymentService{}},
		{desc: &v1.ConsoleAccessService_ServiceDesc, impl: &ConsoleAccessService{}},
	}
	methods := 0
	for _, service := range services {
		methods += len(service.desc.Methods)
	}
	require.Equal(t, 19, methods)

	for _, scenario := range []struct {
		name   string
		ctx    context.Context
		appID  uuid.UUID
		code   int
		reason string
	}{
		{
			name: "missing principal", ctx: context.Background(), appID: ownedAppID,
			code: 401, reason: v1.ErrorReason_APPDEPLOY_UNAUTHORIZED.String(),
		},
		{
			name: "mismatched app", ctx: authorized, appID: mismatchedAppID,
			code: 403, reason: v1.ErrorReason_APPDEPLOY_FORBIDDEN.String(),
		},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			for _, service := range services {
				for _, method := range service.desc.Methods {
					request := consoleRPCRequest(t, *service.desc, method, scenario.appID.String())
					err := invokeConsoleMethod(service.impl, method, scenario.ctx, request)
					requireConsoleError(t, err, scenario.code, scenario.reason)
				}
			}
		})
	}
}

func consoleRPCRequest(t *testing.T, desc grpc.ServiceDesc, method grpc.MethodDesc, appID string) proto.Message {
	t.Helper()
	serviceDescriptor, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(desc.ServiceName))
	require.NoError(t, err)
	service, ok := serviceDescriptor.(protoreflect.ServiceDescriptor)
	require.True(t, ok)
	methodDescriptor := service.Methods().ByName(protoreflect.Name(method.MethodName))
	require.NotNil(t, methodDescriptor)
	messageType, err := protoregistry.GlobalTypes.FindMessageByName(methodDescriptor.Input().FullName())
	require.NoError(t, err)
	request := messageType.New().Interface()
	field := request.ProtoReflect().Descriptor().Fields().ByName("app_id")
	require.NotNil(t, field)
	request.ProtoReflect().Set(field, protoreflect.ValueOfString(appID))
	return request
}

func invokeConsoleMethod(impl any, method grpc.MethodDesc, ctx context.Context, request proto.Message) error {
	_, err := method.Handler(impl, ctx, func(in any) error {
		proto.Merge(in.(proto.Message), request)
		return nil
	}, nil)
	return err
}
