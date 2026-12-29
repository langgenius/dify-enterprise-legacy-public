package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/transport"
	khttp "github.com/go-kratos/kratos/v3/transport/http"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
)

const appdeployV1Package = "dify.enterprise.api.appdeploy.v1"

var consoleRealmServicesForTest = []grpc.ServiceDesc{
	v1.ConsoleDeploymentService_ServiceDesc,
	v1.ConsoleAccessService_ServiceDesc,
}

func TestAppDeployEveryServiceClassified(t *testing.T) {
	classified := map[string]string{}
	for _, d := range consoleRealmServicesForTest {
		classified[d.ServiceName] = "console"
	}
	classified[controlTokenRealmService.ServiceName] = "control-token"

	for _, name := range []string{
		v1.DashboardEnvironmentService_ServiceDesc.ServiceName,
		v1.DashboardDeploymentOperationService_ServiceDesc.ServiceName,
		v1.DashboardAppRunnerLogService_ServiceDesc.ServiceName,
		v1.DashboardAppService_ServiceDesc.ServiceName,
		v1.ApiTokenRouteService_ServiceDesc.ServiceName,
		v1.ServiceAPIService_ServiceDesc.ServiceName,
		v1.WebAppPublicService_ServiceDesc.ServiceName,
		v1.WebAppRouteService_ServiceDesc.ServiceName,
		v1.InnerLifecycleService_ServiceDesc.ServiceName,
		v1.InnerSourceVersionDeploymentService_ServiceDesc.ServiceName,
	} {
		classified[name] = "exempt"
	}

	seen := 0
	protoregistry.GlobalFiles.RangeFilesByPackage(
		protoreflect.FullName(appdeployV1Package),
		func(fd protoreflect.FileDescriptor) bool {
			svcs := fd.Services()
			for i := 0; i < svcs.Len(); i++ {
				name := string(svcs.Get(i).FullName())
				seen++
				if _, ok := classified[name]; !ok {
					t.Errorf(
						"appdeploy service %s is not classified into any edge realm; add it to "+
							"consoleRealmServicesForTest, controlTokenRealmService, or the exempt list in this test",
						name,
					)
				}
			}
			return true
		},
	)
	if seen == 0 {
		t.Fatalf("no appdeploy services found in proto registry for package %q "+
			"(is the generated package imported?)", appdeployV1Package)
	}
}

// The enterprise gRPC middleware chain enforces only the Dify-console realm
// and the control-token realm; dashboard- and inner-secret-realm auth exists
// only on the HTTP router. A service registered on gRPC outside those two
// realms would be reachable without its authentication.
func TestAppDeployGRPCExposureMatchesEnforcedRealms(t *testing.T) {
	enforced := map[string]bool{controlTokenRealmService.ServiceName: true}
	for _, d := range consoleRealmServicesForTest {
		enforced[d.ServiceName] = true
	}
	var r Registrar
	services := r.grpcServices()
	if len(services) == 0 {
		t.Fatal("no appdeploy services exposed on gRPC; RegisterGRPC would be a no-op")
	}
	for _, s := range services {
		if !enforced[s.desc.ServiceName] {
			t.Errorf(
				"service %s is exposed on gRPC but its realm is not enforced by the gRPC middleware chain; "+
					"serve it over HTTP only, or add its realm middleware to the gRPC server first",
				s.desc.ServiceName,
			)
		}
	}
}

func TestAppDeployControlTokenCompleteness(t *testing.T) {
	gated := map[string]bool{}
	for _, op := range controlTokenOperations() {
		gated[op] = true
	}
	for _, op := range operationsForServices(controlTokenRealmService) {
		exempt := op == v1.RunnerControlService_ExchangeToken_FullMethodName
		switch {
		case exempt && gated[op]:
			t.Errorf("%s must be excluded from the control-token realm", op)
		case !exempt && !gated[op]:
			t.Errorf("%s must be gated by the control-token realm", op)
		}
	}
}

func TestAppDeployRealmsDisjoint(t *testing.T) {
	console := map[string]bool{}
	for _, op := range operationsForServices(consoleRealmServicesForTest...) {
		console[op] = true
	}
	for _, op := range controlTokenOperations() {
		if console[op] {
			t.Errorf("operation %s is in both the console and control-token realms", op)
		}
	}
}

func TestAppDeployNoStoreOperationsExist(t *testing.T) {
	real := map[string]bool{}
	protoregistry.GlobalFiles.RangeFilesByPackage(
		protoreflect.FullName(appdeployV1Package),
		func(fd protoreflect.FileDescriptor) bool {
			svcs := fd.Services()
			for i := 0; i < svcs.Len(); i++ {
				svc := svcs.Get(i)
				methods := svc.Methods()
				for j := 0; j < methods.Len(); j++ {
					real["/"+string(svc.FullName())+"/"+string(methods.Get(j).Name())] = true
				}
			}
			return true
		},
	)
	if len(real) == 0 {
		t.Fatalf("no appdeploy operations found in proto registry for package %q", appdeployV1Package)
	}
	for op := range noStoreOperations {
		if !real[op] {
			t.Errorf("no-store operation %s does not name a real appdeploy RPC", op)
		}
	}
}

func TestSecretBearingOperationsUseNoStore(t *testing.T) {
	want := []string{
		v1.OperationConsoleAccessServiceListEnvironmentApiKeys,
		v1.OperationConsoleAccessServiceCreateEnvironmentApiKey,
		v1.OperationWebAppPublicServiceCreateWebAppPassport,
		v1.OperationWebAppPublicServiceGetWebAppMessageFile,
		v1.OperationDashboardAppRunnerLogServiceListAppRunnerLogs,
		v1.RunnerControlService_ExchangeToken_FullMethodName,
		v1.RunnerControlService_ResolveRevisionSecrets_FullMethodName,
		v1.OperationDashboardEnvironmentServiceCreateDockerComposeBundle,
	}
	for _, operation := range want {
		if !noStoreOperations[operation] {
			t.Errorf("secret-bearing operation %s is missing no-store policy", operation)
		}
	}
}

// The literal deployment-operations/apps route wins over
// deployment-operations/{operation_id} only because the router matches in
// registration order, which follows the order the RPCs appear in the proto.
// Declaring GetDeploymentOperation first would silently turn the app filter
// into an invalid-operation-id error.
func TestAppDeployOperationAppsRouteIsNotShadowed(t *testing.T) {
	var matched string
	srv := khttp.NewServer(khttp.Middleware(func(middleware.Handler) middleware.Handler {
		return func(ctx context.Context, _ any) (any, error) {
			if tr, ok := transport.FromServerContext(ctx); ok {
				matched = tr.Operation()
			}
			return nil, errors.New("service must not be reached")
		}
	}))
	NewRegistrar(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).RegisterHTTP(srv)

	srv.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(
		http.MethodGet, "/v1/dashboard/api/app-deploy/deployment-operations/apps", nil))

	if matched != v1.OperationDashboardDeploymentOperationServiceListOperationApps {
		t.Fatalf("deployment-operations/apps routed to %q, want %q",
			matched, v1.OperationDashboardDeploymentOperationServiceListOperationApps)
	}
}
