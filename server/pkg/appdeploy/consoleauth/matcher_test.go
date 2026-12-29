package consoleauth

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
)

func TestMatcherSelectsOnlyCurrentConsoleMethods(t *testing.T) {
	matcher := Matcher()
	descs := consoleServiceDescriptors()
	require.Len(t, descs, 2)
	require.Len(t, descs[0].Methods, 7)
	require.Len(t, descs[1].Methods, 12)

	consoleServices := make(map[string]struct{}, len(descs))
	for _, desc := range descs {
		consoleServices[desc.ServiceName] = struct{}{}
		for _, method := range desc.Methods {
			operation := "/" + desc.ServiceName + "/" + method.MethodName
			require.True(t, matcher(context.Background(), operation))
			_, ok := requestMessage(t, desc, method).(appScopedRequest)
			require.Truef(t, ok, "%s request must implement GetAppId", operation)
		}
	}

	protoregistry.GlobalFiles.RangeFilesByPackage(
		protoreflect.FullName("dify.enterprise.api.appdeploy.v1"),
		func(file protoreflect.FileDescriptor) bool {
			for i := 0; i < file.Services().Len(); i++ {
				service := file.Services().Get(i)
				if _, ok := consoleServices[string(service.FullName())]; ok {
					continue
				}
				for j := 0; j < service.Methods().Len(); j++ {
					operation := "/" + string(service.FullName()) + "/" + string(service.Methods().Get(j).Name())
					require.Falsef(t, matcher(context.Background(), operation), "%s is outside the Console realm", operation)
				}
			}
			return true
		},
	)
}

func TestPermissionSceneCoversEveryConsoleMethod(t *testing.T) {
	want := map[string]string{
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

	seen := 0
	for _, desc := range consoleServiceDescriptors() {
		for _, method := range desc.Methods {
			operation := "/" + desc.ServiceName + "/" + method.MethodName
			scene, ok := permissionSceneByOperation[operation]
			require.Truef(t, ok, "%s has no permission scene", operation)
			require.Equal(t, want[operation], scene, operation)
			seen++
		}
	}
	require.Equal(t, len(want), seen)
	require.NoError(t, validatePermissionScenes(consoleServiceDescriptors()))
}

func TestNewMiddlewareRejectsConsoleStreams(t *testing.T) {
	require.NoError(t, validateUnaryServices(consoleServiceDescriptors()))

	descs := consoleServiceDescriptors()
	descs[0].Streams = append(descs[0].Streams, grpc.StreamDesc{StreamName: "Unexpected"})
	_, err := newMiddlewareWithServices(descs, nil, nil, nil, nil)
	require.Error(t, err)

	_, err = NewMiddleware(nil, nil, nil, nil)
	require.NoError(t, err)
}

func TestNewMiddlewareRejectsUnclassifiedConsoleMethod(t *testing.T) {
	descs := consoleServiceDescriptors()
	descs[0].Methods = append(descs[0].Methods, grpc.MethodDesc{MethodName: "Unexpected"})
	_, err := newMiddlewareWithServices(descs, nil, nil, nil, nil)
	require.ErrorContains(t, err, "has no permission scene")
}

func requestMessage(t *testing.T, desc grpc.ServiceDesc, method grpc.MethodDesc) any {
	t.Helper()
	serviceDescriptor, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(desc.ServiceName))
	require.NoError(t, err)
	service, ok := serviceDescriptor.(protoreflect.ServiceDescriptor)
	require.True(t, ok)
	methodDescriptor := service.Methods().ByName(protoreflect.Name(method.MethodName))
	require.NotNil(t, methodDescriptor)
	messageType, err := protoregistry.GlobalTypes.FindMessageByName(methodDescriptor.Input().FullName())
	require.NoError(t, err)
	return messageType.New().Interface()
}
