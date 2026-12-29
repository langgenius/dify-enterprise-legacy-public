package server

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
)

func TestDifyUserRouterList_MatchesEveryAppDeployConsoleOperation(t *testing.T) {
	match := NewDifyUserRouterList()

	for _, desc := range []grpc.ServiceDesc{
		v1.ConsoleDeploymentService_ServiceDesc,
		v1.ConsoleAccessService_ServiceDesc,
	} {
		for _, method := range desc.Methods {
			operation := "/" + desc.ServiceName + "/" + method.MethodName
			require.True(t, match(context.Background(), operation), operation)
		}
	}
	require.False(t, match(context.Background(), v1.OperationDashboardEnvironmentServiceListEnvironments))
	require.False(t, match(context.Background(), v1.OperationDashboardDeploymentOperationServiceListDeploymentOperations))
	require.False(t, match(context.Background(), v1.OperationDashboardDeploymentOperationServiceListOperationApps))
	require.False(t, match(context.Background(), v1.OperationDashboardAppRunnerLogServiceListAppRunnerLogs))
	require.False(t, match(context.Background(), v1.OperationInnerSourceVersionDeploymentServiceBatchGetSourceVersionDeployments))
}

func TestInnerRouterListMatchesEveryAppDeployInnerOperation(t *testing.T) {
	match := NewInnerRouterList()

	for _, desc := range []grpc.ServiceDesc{
		v1.ApiTokenRouteService_ServiceDesc,
		v1.InnerLifecycleService_ServiceDesc,
		v1.InnerSourceVersionDeploymentService_ServiceDesc,
	} {
		for _, method := range desc.Methods {
			operation := "/" + desc.ServiceName + "/" + method.MethodName
			require.True(t, match(context.Background(), operation), operation)
		}
	}
	require.False(t, match(context.Background(), v1.OperationConsoleDeploymentServiceDeployWorkflow))
}

func TestServiceAPISkipsEdgeJWTAuthentication(t *testing.T) {
	ctx := context.Background()
	servicePrefix := "/" + v1.ServiceAPIService_ServiceDesc.ServiceName + "/"

	for _, method := range v1.ServiceAPIService_ServiceDesc.Methods {
		operation := servicePrefix + method.MethodName
		require.False(t, NewWhiteListMatcher()(ctx, operation), operation)
		require.False(t, NewDifyUserRouterList()(ctx, operation), operation)
		require.False(t, NewInnerRouterList()(ctx, operation), operation)
	}

	previewOperation := servicePrefix + "PreviewServiceAPIFile"
	require.False(t, NewWhiteListMatcher()(ctx, previewOperation), previewOperation)
	require.False(t, NewDifyUserRouterList()(ctx, previewOperation), previewOperation)
	require.False(t, NewInnerRouterList()(ctx, previewOperation), previewOperation)
}
