package server

import (
	"context"

	"google.golang.org/grpc"

	"github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/middleware/selector"
	"github.com/go-kratos/kratos/v3/transport"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
)

var controlTokenRealmService = v1.RunnerControlService_ServiceDesc

var controlTokenExcluded = map[string]bool{
	v1.RunnerControlService_ExchangeToken_FullMethodName: true,
}

// Secret-bearing responses are explicit and must never be cached.
var noStoreOperations = map[string]bool{
	v1.OperationConsoleAccessServiceListEnvironmentApiKeys:           true,
	v1.OperationConsoleAccessServiceCreateEnvironmentApiKey:          true,
	v1.OperationWebAppPublicServiceCreateWebAppPassport:              true,
	v1.OperationWebAppPublicServiceGetWebAppMessageFile:              true,
	v1.OperationDashboardAppRunnerLogServiceListAppRunnerLogs:        true,
	v1.OperationDashboardEnvironmentServiceCreateDockerComposeBundle: true,
	v1.RunnerControlService_ExchangeToken_FullMethodName:             true,
	v1.RunnerControlService_ResolveRevisionSecrets_FullMethodName:    true,
}

func operationsForServices(descs ...grpc.ServiceDesc) []string {
	var ops []string
	for _, d := range descs {
		for _, m := range d.Methods {
			ops = append(ops, "/"+d.ServiceName+"/"+m.MethodName)
		}
		for _, stream := range d.Streams {
			ops = append(ops, "/"+d.ServiceName+"/"+stream.StreamName)
		}
	}
	return ops
}

func controlTokenOperations() []string {
	all := operationsForServices(controlTokenRealmService)
	ops := make([]string, 0, len(all))
	for _, op := range all {
		if !controlTokenExcluded[op] {
			ops = append(ops, op)
		}
	}
	return ops
}

func RunnerControlAuthMatcher() selector.MatchFunc {
	endpoints := make(map[string]bool)
	for _, op := range controlTokenOperations() {
		endpoints[op] = true
	}
	return func(_ context.Context, operation string) bool { return endpoints[operation] }
}

func NoStoreMatcher() selector.MatchFunc {
	endpoints := make(map[string]bool, len(noStoreOperations))
	for op := range noStoreOperations {
		endpoints[op] = true
	}
	return func(_ context.Context, operation string) bool { return endpoints[operation] }
}

func NoStoreMiddleware() middleware.Middleware {
	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req any) (any, error) {
			response, err := handler(ctx, req)
			if tr, ok := transport.FromServerContext(ctx); ok {
				tr.ReplyHeader().Set("Cache-Control", "no-store, no-cache, must-revalidate")
				tr.ReplyHeader().Set("Pragma", "no-cache")
			}
			return response, err
		}
	}
}
