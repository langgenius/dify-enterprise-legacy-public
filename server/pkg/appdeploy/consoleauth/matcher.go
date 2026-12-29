package consoleauth

import (
	"context"
	"fmt"

	"github.com/go-kratos/kratos/v3/middleware/selector"
	"google.golang.org/grpc"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
)

// Matcher selects every unary Console API operation.
func Matcher() selector.MatchFunc {
	operations := make(map[string]struct{})
	for _, desc := range consoleServiceDescriptors() {
		for _, method := range desc.Methods {
			operations["/"+desc.ServiceName+"/"+method.MethodName] = struct{}{}
		}
	}
	return func(_ context.Context, operation string) bool {
		_, ok := operations[operation]
		return ok
	}
}

func consoleServiceDescriptors() []grpc.ServiceDesc {
	return []grpc.ServiceDesc{
		v1.ConsoleDeploymentService_ServiceDesc,
		v1.ConsoleAccessService_ServiceDesc,
	}
}

func validateUnaryServices(descs []grpc.ServiceDesc) error {
	for _, desc := range descs {
		if len(desc.Streams) != 0 {
			return fmt.Errorf("console service %s has streaming RPCs", desc.ServiceName)
		}
	}
	return nil
}

func validatePermissionScenes(descs []grpc.ServiceDesc) error {
	operations := 0
	for _, desc := range descs {
		for _, method := range desc.Methods {
			operation := "/" + desc.ServiceName + "/" + method.MethodName
			if _, ok := permissionSceneByOperation[operation]; !ok {
				return fmt.Errorf("console operation %s has no permission scene", operation)
			}
			operations++
		}
	}
	if operations != len(permissionSceneByOperation) {
		return fmt.Errorf("console permission scene count is %d, want %d", len(permissionSceneByOperation), operations)
	}
	return nil
}
