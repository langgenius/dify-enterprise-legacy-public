package server

import (
	"context"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	kmiddleware "github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/transport"
	kgrpc "github.com/go-kratos/kratos/v3/transport/grpc"
	khttp "github.com/go-kratos/kratos/v3/transport/http"

	appdeployv1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/consoleauth"
	appdeployserver "github.com/langgenius/dify-enterprise/pkg/appdeploy/server"
)

// Which policies protect an appdeploy endpoint depends on how it was
// registered, not on any declaration. These tests make the dependency explicit:
// every externally reachable endpoint declares a policy profile, and each
// profile is checked against the assembly in NewHTTPServer/NewGRPCServer and
// Registrar. A new RPC with no row here fails TestAppDeployEndpointInventory.

const (
	transportProtoHTTP  = "proto-http"
	transportProtoGRPC  = "proto-grpc"
	transportGRPCStream = "grpc-stream"
	transportRawPrefix  = "raw-prefix"
)

const (
	realmConsole      = "console (Dify JWT)"
	realmDashboard    = "dashboard (enterprise JWT)"
	realmInnerSecret  = "inner-router secret"
	realmControlToken = "app-runner control token"
	realmJoinToken    = "join token (verified in handler)"
	realmPublic       = "no edge auth (handler authenticated)"
)

type appDeployPolicy struct {
	transports []string
	realm      string
	// unaryMiddleware is whether kratos runs its middleware.Middleware chain for
	// this endpoint. Raw mux handlers and streaming RPCs never do, so every
	// selector-matched policy silently drops for them.
	unaryMiddleware bool
	noStore         bool
	licenseGated    bool
}

var appDeployPolicyProfiles = map[string]appDeployPolicy{
	"console": {
		transports: []string{transportProtoHTTP, transportProtoGRPC}, realm: realmConsole,
		unaryMiddleware: true, licenseGated: true,
	},
	"console-secret": {
		transports: []string{transportProtoHTTP, transportProtoGRPC}, realm: realmConsole,
		unaryMiddleware: true, noStore: true, licenseGated: true,
	},
	"dashboard": {
		transports: []string{transportProtoHTTP}, realm: realmDashboard,
		unaryMiddleware: true, licenseGated: true,
	},
	"dashboard-secret": {
		transports: []string{transportProtoHTTP}, realm: realmDashboard,
		unaryMiddleware: true, noStore: true, licenseGated: true,
	},
	"inner": {
		transports: []string{transportProtoHTTP}, realm: realmInnerSecret,
		unaryMiddleware: true, licenseGated: true,
	},
	"public": {
		transports: []string{transportProtoHTTP}, realm: realmPublic,
		unaryMiddleware: true, licenseGated: true,
	},
	"public-secret": {
		transports: []string{transportProtoHTTP}, realm: realmPublic,
		unaryMiddleware: true, noStore: true, licenseGated: true,
	},
	"control-token": {
		transports: []string{transportProtoGRPC}, realm: realmControlToken,
		unaryMiddleware: true,
	},
	"control-token-secret": {
		transports: []string{transportProtoGRPC}, realm: realmControlToken,
		unaryMiddleware: true, noStore: true,
	},
	// Server-streaming: the gRPC middleware chain is unary-only, so this RPC is
	// covered by nothing but the raw stream interceptor.
	"control-token-stream": {
		transports: []string{transportGRPCStream}, realm: realmControlToken,
	},
	"join-token-secret": {
		transports: []string{transportProtoGRPC}, realm: realmJoinToken,
		unaryMiddleware: true, noStore: true,
	},
}

var appDeployEndpoints = map[string]string{
	appdeployv1.OperationConsoleDeploymentServiceListAppEnvironments:          "console",
	appdeployv1.OperationConsoleDeploymentServiceListEnvironmentDeployments:   "console",
	appdeployv1.OperationConsoleDeploymentServiceGetEnvironmentDeployment:     "console",
	appdeployv1.OperationConsoleDeploymentServicePrecheckWorkflowDeployment:   "console",
	appdeployv1.OperationConsoleDeploymentServiceGetWorkflowDeploymentOptions: "console",
	appdeployv1.OperationConsoleDeploymentServiceDeployWorkflow:               "console",
	appdeployv1.OperationConsoleDeploymentServiceUndeployWorkflow:             "console",

	appdeployv1.OperationConsoleAccessServiceGetEnvironmentSite:                "console",
	appdeployv1.OperationConsoleAccessServiceUpdateEnvironmentSite:             "console",
	appdeployv1.OperationConsoleAccessServiceResetEnvironmentSiteAccessToken:   "console",
	appdeployv1.OperationConsoleAccessServiceUpdateEnvironmentWebAppAccessMode: "console",
	appdeployv1.OperationConsoleAccessServiceGetEnvironmentWebAppSubjects:      "console",
	appdeployv1.OperationConsoleAccessServiceGetEnvironmentAPI:                 "console",
	appdeployv1.OperationConsoleAccessServiceUpdateEnvironmentAPI:              "console",
	appdeployv1.OperationConsoleAccessServiceListEnvironmentApiKeys:            "console-secret",
	appdeployv1.OperationConsoleAccessServiceCreateEnvironmentApiKey:           "console-secret",
	appdeployv1.OperationConsoleAccessServiceDeleteEnvironmentApiKey:           "console",
	appdeployv1.OperationConsoleAccessServiceGetEnvironmentMCPServer:           "console",
	appdeployv1.OperationConsoleAccessServiceListEnvironmentTriggers:           "console",

	appdeployv1.OperationDashboardEnvironmentServiceGetEnvironmentCapabilities:            "dashboard",
	appdeployv1.OperationDashboardEnvironmentServiceGetEnvironmentActivity:                "dashboard",
	appdeployv1.OperationDashboardEnvironmentServiceListEnvironments:                      "dashboard",
	appdeployv1.OperationDashboardEnvironmentServiceCreateEnvironment:                     "dashboard",
	appdeployv1.OperationDashboardEnvironmentServiceGetEnvironment:                        "dashboard",
	appdeployv1.OperationDashboardEnvironmentServiceUpdateEnvironment:                     "dashboard",
	appdeployv1.OperationDashboardEnvironmentServiceDeleteEnvironment:                     "dashboard",
	appdeployv1.OperationDashboardEnvironmentServiceRetryEnvironmentBootstrap:             "dashboard",
	appdeployv1.OperationDashboardEnvironmentServiceTestConnection:                        "dashboard",
	appdeployv1.OperationDashboardEnvironmentServiceCreateDockerComposeBundle:             "dashboard-secret",
	appdeployv1.OperationDashboardEnvironmentServiceListEnvironmentDeployedApps:           "dashboard",
	appdeployv1.OperationDashboardEnvironmentServiceUndeployEnvironmentApp:                "dashboard",
	appdeployv1.OperationDashboardEnvironmentServiceUpdateEnvironmentDeployedAppResources: "dashboard",

	appdeployv1.OperationDashboardAppServiceListApps:       "dashboard",
	appdeployv1.OperationDashboardAppServiceGetApp:         "dashboard",
	appdeployv1.OperationDashboardAppServiceGetAppActivity: "dashboard",

	appdeployv1.OperationDashboardDeploymentOperationServiceListDeploymentOperations: "dashboard",
	appdeployv1.OperationDashboardDeploymentOperationServiceListOperationApps:        "dashboard",

	appdeployv1.OperationDashboardAppRunnerLogServiceListAppRunnerLogApps:   "dashboard",
	appdeployv1.OperationDashboardAppRunnerLogServiceListAppRunnerLogs:      "dashboard-secret",
	appdeployv1.OperationDashboardAppRunnerLogServiceGetAppRunnerLogSummary: "dashboard",

	appdeployv1.OperationApiTokenRouteServiceResolveApiTokenRoute:                            "inner",
	appdeployv1.OperationApiTokenRouteServiceMintServiceApiFileGrant:                         "inner",
	appdeployv1.OperationWebAppRouteServiceResolveWebAppRoute:                                "inner",
	appdeployv1.OperationInnerLifecycleServiceCheckAppDeletable:                              "inner",
	appdeployv1.OperationInnerLifecycleServiceCheckSourceVersionDeletable:                    "inner",
	appdeployv1.OperationInnerLifecycleServicePrepareAppDeletion:                             "inner",
	appdeployv1.OperationInnerSourceVersionDeploymentServiceBatchGetSourceVersionDeployments: "inner",

	appdeployv1.OperationWebAppPublicServiceGetWebAppAccessMode:  "public",
	appdeployv1.OperationWebAppPublicServiceGetWebAppLoginStatus: "public",
	appdeployv1.OperationWebAppPublicServiceGetWebAppPermission:  "public",
	appdeployv1.OperationWebAppPublicServiceCreateWebAppPassport: "public-secret",
	appdeployv1.OperationWebAppPublicServiceGetWebAppSite:        "public",
	appdeployv1.OperationWebAppPublicServiceGetWebAppParameters:  "public",
	appdeployv1.OperationWebAppPublicServiceGetWebAppMeta:        "public",

	appdeployv1.OperationWebAppPublicServiceListWebAppConversations:  "public",
	appdeployv1.OperationWebAppPublicServiceDeleteWebAppConversation: "public",
	appdeployv1.OperationWebAppPublicServiceRenameWebAppConversation: "public",
	appdeployv1.OperationWebAppPublicServicePinWebAppConversation:    "public",
	appdeployv1.OperationWebAppPublicServiceUnpinWebAppConversation:  "public",
	appdeployv1.OperationWebAppPublicServiceListWebAppMessages:       "public",
	appdeployv1.OperationWebAppPublicServiceGetWebAppMessageFile:     "public-secret",

	appdeployv1.OperationServiceAPIServiceListServiceAPIConversations:          "public",
	appdeployv1.OperationServiceAPIServiceDeleteServiceAPIConversation:         "public",
	appdeployv1.OperationServiceAPIServiceRenameServiceAPIConversation:         "public",
	appdeployv1.OperationServiceAPIServiceListServiceAPIMessages:               "public",
	appdeployv1.OperationServiceAPIServiceListServiceAPIConversationVariables:  "public",
	appdeployv1.OperationServiceAPIServiceUpdateServiceAPIConversationVariable: "public",

	appdeployv1.RunnerControlService_ExchangeToken_FullMethodName:          "join-token-secret",
	appdeployv1.RunnerControlService_Reconcile_FullMethodName:              "control-token",
	appdeployv1.RunnerControlService_ResolveRevisionSecrets_FullMethodName: "control-token-secret",
	appdeployv1.RunnerControlService_BeginRun_FullMethodName:               "control-token",
	appdeployv1.RunnerControlService_CommitChatTurn_FullMethodName:         "control-token",
	appdeployv1.RunnerControlService_FetchRevisionBundle_FullMethodName:    "control-token-stream",
}

const appDeployOperationPrefix = "/dify.enterprise.api.appdeploy.v1."

func appDeployEndpointNames() []string {
	names := make([]string, 0, len(appDeployEndpoints))
	for name := range appDeployEndpoints {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func appDeployPolicyFor(t *testing.T, endpoint string) appDeployPolicy {
	t.Helper()
	policy, ok := appDeployPolicyProfiles[appDeployEndpoints[endpoint]]
	require.Truef(t, ok, "endpoint %s names an unknown policy profile %q", endpoint, appDeployEndpoints[endpoint])
	return policy
}

func hasTransport(policy appDeployPolicy, transport string) bool {
	for _, t := range policy.transports {
		if t == transport {
			return true
		}
	}
	return false
}

func newAppDeployRegistrar() *appdeployserver.Registrar {
	// Policy is decided before any service is called, so nil services suffice.
	return appdeployserver.NewRegistrar(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
}

func TestAppDeployEndpointInventoryCoversEveryProtoMethod(t *testing.T) {
	declared := map[string]bool{}
	for _, name := range appDeployEndpointNames() {
		if strings.HasPrefix(name, appDeployOperationPrefix) {
			declared[name] = true
		}
	}

	real := map[string]bool{}
	protoregistry.GlobalFiles.RangeFilesByPackage(
		protoreflect.FullName("dify.enterprise.api.appdeploy.v1"),
		func(fd protoreflect.FileDescriptor) bool {
			services := fd.Services()
			for i := 0; i < services.Len(); i++ {
				service := services.Get(i)
				methods := service.Methods()
				for j := 0; j < methods.Len(); j++ {
					real["/"+string(service.FullName())+"/"+string(methods.Get(j).Name())] = true
				}
			}
			return true
		},
	)
	require.NotEmpty(t, real, "no appdeploy operations in the proto registry")

	for operation := range real {
		require.Truef(t, declared[operation],
			"appdeploy RPC %s has no row in appDeployEndpoints; declare the policy profile that protects it",
			operation)
	}
	for operation := range declared {
		require.Truef(t, real[operation],
			"appDeployEndpoints row %s does not name a real appdeploy RPC", operation)
	}
}

func TestAppDeployEndpointRealmMatchesEdgeAssembly(t *testing.T) {
	ctx := context.Background()
	console := appDeployConsoleServicePrefixes()
	inner := appDeployInnerServicePrefixes()
	public := appDeployPublicServicePrefixes()
	consoleAuthorization := consoleauth.Matcher()
	controlToken := appdeployserver.RunnerControlAuthMatcher()
	runnerControlPrefix := "/" + appdeployv1.RunnerControlService_ServiceDesc.ServiceName + "/"

	for _, endpoint := range appDeployEndpointNames() {
		policy := appDeployPolicyFor(t, endpoint)
		if !strings.HasPrefix(endpoint, appDeployOperationPrefix) {
			continue
		}

		var realm string
		switch {
		case hasAnyPrefix(endpoint, console):
			realm = realmConsole
		case hasAnyPrefix(endpoint, inner):
			realm = realmInnerSecret
		case hasAnyPrefix(endpoint, public):
			realm = realmPublic
		case controlToken(ctx, endpoint):
			realm = realmControlToken
		case strings.HasPrefix(endpoint, runnerControlPrefix):
			realm = realmJoinToken
		default:
			realm = realmDashboard
		}
		require.Equalf(t, realm, policy.realm, "declared realm for %s disagrees with the edge prefixes", endpoint)
		require.Equalf(t, policy.realm == realmConsole, consoleAuthorization(ctx, endpoint),
			"console authorization selector coverage for %s disagrees with its declared realm", endpoint)

		// The realm also decides which enterprise HTTP selector claims the
		// operation; disagreement here means an endpoint is authenticated twice
		// or not at all.
		enterpriseJWT := NewWhiteListMatcher()(ctx, endpoint)
		difyJWT := NewDifyUserRouterList()(ctx, endpoint)
		innerSecret := NewInnerRouterList()(ctx, endpoint)
		switch policy.realm {
		case realmDashboard:
			require.Truef(t, enterpriseJWT, "%s must fall through to the enterprise dashboard JWT", endpoint)
			require.Falsef(t, difyJWT, "%s must not also take the Dify console JWT", endpoint)
			require.Falsef(t, innerSecret, "%s must not also take the inner-router secret", endpoint)
		case realmConsole:
			require.Falsef(t, enterpriseJWT, "%s must skip the enterprise dashboard JWT", endpoint)
			require.Truef(t, difyJWT, "%s must be gated by the Dify console JWT", endpoint)
			require.Falsef(t, innerSecret, "%s must not also take the inner-router secret", endpoint)
		case realmInnerSecret:
			require.Falsef(t, enterpriseJWT, "%s must skip the enterprise dashboard JWT", endpoint)
			require.Falsef(t, difyJWT, "%s must not also take the Dify console JWT", endpoint)
			require.Truef(t, innerSecret, "%s must be gated by the inner-router secret", endpoint)
		case realmPublic:
			require.Falsef(t, enterpriseJWT, "%s must skip the enterprise dashboard JWT", endpoint)
			require.Falsef(t, difyJWT, "%s must skip the Dify console JWT", endpoint)
			require.Falsef(t, innerSecret, "%s must skip the inner-router secret", endpoint)
		}
	}
}

func TestAppDeployEndpointNoStoreMatchesPolicy(t *testing.T) {
	ctx := context.Background()
	noStore := appdeployserver.NoStoreMatcher()

	for _, endpoint := range appDeployEndpointNames() {
		if !strings.HasPrefix(endpoint, appDeployOperationPrefix) {
			continue
		}
		policy := appDeployPolicyFor(t, endpoint)
		require.Equalf(t, policy.noStore, noStore(ctx, endpoint),
			"declared no-store for %s disagrees with noStoreOperations", endpoint)
	}
}

func TestAppDeployEndpointGRPCRegistrationMatchesRegistrar(t *testing.T) {
	srv := kgrpc.NewServer()
	newAppDeployRegistrar().RegisterGRPC(srv)

	registered := map[string]bool{}
	streaming := map[string]bool{}
	for name, info := range srv.GetServiceInfo() {
		if !strings.HasPrefix("/"+name+"/", appDeployOperationPrefix) {
			continue
		}
		for _, method := range info.Methods {
			operation := "/" + name + "/" + method.Name
			registered[operation] = true
			streaming[operation] = method.IsServerStream || method.IsClientStream
		}
	}
	require.NotEmpty(t, registered, "RegisterGRPC exposed no appdeploy services")

	for _, endpoint := range appDeployEndpointNames() {
		if !strings.HasPrefix(endpoint, appDeployOperationPrefix) {
			continue
		}
		policy := appDeployPolicyFor(t, endpoint)
		onGRPC := hasTransport(policy, transportProtoGRPC) || hasTransport(policy, transportGRPCStream)
		require.Equalf(t, onGRPC, registered[endpoint],
			"declared gRPC registration for %s disagrees with Registrar.RegisterGRPC", endpoint)
		if onGRPC {
			require.Equalf(t, hasTransport(policy, transportGRPCStream), streaming[endpoint],
				"declared streaming for %s disagrees with its ServiceDesc", endpoint)
		}
	}
}

// The registrar's HTTP routes are walked and driven with real requests: an
// operation only shows up here if a generated wrapper built a transport context
// and called ctx.Middleware, which is exactly what "protected by the unary
// chain" means.
func TestAppDeployEndpointHTTPRegistrationRunsUnaryMiddleware(t *testing.T) {
	srv, observed := newAppDeployProbeServer(t)

	var routes []khttp.RouteInfo
	require.NoError(t, srv.WalkRoute(func(route khttp.RouteInfo) error {
		routes = append(routes, route)
		return nil
	}))
	require.NotEmpty(t, routes, "RegisterHTTP registered no routes")

	pathVar := regexp.MustCompile(`\{[^}]*\}`)
	for _, route := range routes {
		request := httptest.NewRequest(route.Method, pathVar.ReplaceAllString(route.Path, "1"), strings.NewReader("{}"))
		request.Header.Set("Content-Type", "application/json")
		srv.ServeHTTP(httptest.NewRecorder(), request)
	}

	for _, endpoint := range appDeployEndpointNames() {
		if !strings.HasPrefix(endpoint, appDeployOperationPrefix) {
			continue
		}
		policy := appDeployPolicyFor(t, endpoint)
		want := hasTransport(policy, transportProtoHTTP)
		require.Equalf(t, want, observed[endpoint],
			"declared proto-HTTP registration for %s disagrees with Registrar.RegisterHTTP", endpoint)
		require.Equalf(t, policy.unaryMiddleware, observed[endpoint] || hasTransport(policy, transportProtoGRPC),
			"declared unary-middleware coverage for %s disagrees with how it is registered", endpoint)
	}
}

func TestAppDeployEndpointsOutsideUnaryMiddlewareDeclareNoGates(t *testing.T) {
	for _, endpoint := range appDeployEndpointNames() {
		policy := appDeployPolicyFor(t, endpoint)
		if policy.unaryMiddleware {
			continue
		}
		require.Truef(t, hasTransport(policy, transportRawPrefix) || hasTransport(policy, transportGRPCStream),
			"%s claims to skip the unary middleware chain but is registered as a plain unary endpoint", endpoint)
		require.Falsef(t, policy.noStore,
			"%s cannot get no-store: the middleware that stamps it never runs", endpoint)
		require.Falsef(t, policy.licenseGated,
			"%s cannot be license-gated: the middleware that enforces it never runs", endpoint)
	}
}

func TestAppDeployEndpointLicenseGatingMatchesSelectors(t *testing.T) {
	ctx := context.Background()
	license := NewLicenseRouterList()
	overLimit := NewOverLimitRouterList()

	for _, endpoint := range appDeployEndpointNames() {
		if !strings.HasPrefix(endpoint, appDeployOperationPrefix) {
			continue
		}
		policy := appDeployPolicyFor(t, endpoint)
		require.Equalf(t, license(ctx, endpoint), overLimit(ctx, endpoint),
			"license and over-limit selectors disagree on %s", endpoint)

		// Both gates live on the HTTP chain only, so a gRPC-only endpoint has
		// neither however the selectors answer.
		want := hasTransport(policy, transportProtoHTTP) && policy.unaryMiddleware && license(ctx, endpoint)
		require.Equalf(t, want, policy.licenseGated,
			"declared license gating for %s disagrees with the selectors and its transport", endpoint)
	}
}

func newAppDeployProbeServer(t *testing.T) (*khttp.Server, map[string]bool) {
	t.Helper()
	observed := map[string]bool{}
	probe := func(kmiddleware.Handler) kmiddleware.Handler {
		return func(ctx context.Context, _ any) (any, error) {
			tr, ok := transport.FromServerContext(ctx)
			require.True(t, ok, "middleware ran without a transport context")
			observed[tr.Operation()] = true
			return nil, context.Canceled
		}
	}
	srv := khttp.NewServer(khttp.Middleware(probe))
	newAppDeployRegistrar().RegisterHTTP(srv)
	return srv, observed
}

func hasAnyPrefix(operation string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(operation, prefix) {
			return true
		}
	}
	return false
}
