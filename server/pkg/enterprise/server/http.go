package server

import (
	"context"
	"fmt"
	"log/slog"
	nethttp "net/http"
	"strings"

	"github.com/go-kratos/kratos/v3/middleware/recovery"
	"github.com/go-kratos/kratos/v3/middleware/selector"
	"github.com/go-kratos/kratos/v3/middleware/validate"
	"github.com/go-kratos/kratos/v3/transport/http"
	adminapi "github.com/langgenius/dify-enterprise/pkg/apis/adminapi/v1"
	appdeployv1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/consoleauth"
	appdeployserver "github.com/langgenius/dify-enterprise/pkg/appdeploy/server"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/humaninput"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/middleware"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/service"
	"github.com/langgenius/dify-enterprise/pkg/observability/metrics"
	obstrace "github.com/langgenius/dify-enterprise/pkg/observability/trace"
	"github.com/langgenius/dify-enterprise/pkg/oss"
	logmw "github.com/langgenius/dify-enterprise/pkg/util/log"
)

func NewWhiteListMatcher() selector.MatchFunc {
	whiteList := make(map[string]struct{})
	whiteList[v1.OperationEnterpriseSSOInfo] = struct{}{}
	whiteList[v1.OperationEnterpriseSSOWorkspaceInfo] = struct{}{}
	whiteList[v1.OperationEnterpriseSSOSSOSettings] = struct{}{}
	whiteList[v1.OperationEnterpriseTelemetryHealthz] = struct{}{}
	whiteList[v1.OperationEnterpriseSSOInnerGetAppSSOLastUpdateTime] = struct{}{}
	whiteList[v1.OperationEnterpriseSSOInnerGetWorkspaceSSOLastUpdateTime] = struct{}{}

	// webapp api
	for _, v := range webAppEnterpriseWhiteList {
		whiteList[v] = struct{}{}
	}
	for _, v := range webAppInnerWhiteList {
		whiteList[v] = struct{}{}
	}

	// workspace api
	for _, v := range workspaceInnerWhiteList {
		whiteList[v] = struct{}{}
	}

	prefixes := []string{
		"/" + v1.ConsoleSSO_ServiceDesc.ServiceName,
		"/dify.enterprise.api.adminapi",
		"/" + v1.WebSSO_ServiceDesc.ServiceName,
		"/" + v1.DashboardSSOLogin_ServiceDesc.ServiceName,
		"/" + v1.EnterpriseSystem_ServiceDesc.ServiceName,
		"/oss",
	}
	// appdeploy console and inner realms authenticate at their own edge (Dify
	// console JWT, inner-router secret), while public services require no
	// authentication. All skip the enterprise dashboard JWT. The dashboard-authed
	// appdeploy services (DashboardEnvironment, AppRunnerLog) are deliberately
	// absent and fall through to the enterprise JWT below. RunnerControlService
	// is absent for a different reason -- it is gRPC-only, so it never reaches an
	// HTTP prefix list; registering it over HTTP would land it in that same
	// fall-through.
	prefixes = append(prefixes, appDeployEdgeRealmPrefixes()...)
	prefixes = append(prefixes, resourceGroupInnerServicePrefix())
	return func(ctx context.Context, operation string) bool {
		if _, ok := whiteList[operation]; ok {
			return false
		}
		for _, v := range prefixes {
			if strings.HasPrefix(operation, v) {
				return false
			}
		}
		return true
	}
}

// appDeployConsoleServicePrefixes are the appdeploy services gated by the Dify
// console JWT.
func appDeployConsoleServicePrefixes() []string {
	return []string{
		"/" + appdeployv1.ConsoleDeploymentService_ServiceDesc.ServiceName,
		"/" + appdeployv1.ConsoleAccessService_ServiceDesc.ServiceName,
	}
}

// appDeployPublicServicePrefixes are the appdeploy services that authenticate
// themselves in their handlers instead of using an edge JWT.
func appDeployPublicServicePrefixes() []string {
	return []string{
		"/" + appdeployv1.ServiceAPIService_ServiceDesc.ServiceName,
		"/" + appdeployv1.WebAppPublicService_ServiceDesc.ServiceName,
	}
}

// appDeployInnerServicePrefixes are the appdeploy services gated by the
// inner-router secret.
func appDeployInnerServicePrefixes() []string {
	return []string{
		"/" + appdeployv1.ApiTokenRouteService_ServiceDesc.ServiceName,
		"/" + appdeployv1.WebAppRouteService_ServiceDesc.ServiceName,
		"/" + appdeployv1.InnerLifecycleService_ServiceDesc.ServiceName,
		"/" + appdeployv1.InnerSourceVersionDeploymentService_ServiceDesc.ServiceName,
	}
}

// appDeployEdgeRealmPrefixes are every appdeploy service that skips the
// enterprise dashboard JWT: the console realm, public services, and the
// inner-secret realm.
func appDeployEdgeRealmPrefixes() []string {
	prefixes := append([]string{}, appDeployConsoleServicePrefixes()...)
	prefixes = append(prefixes, appDeployPublicServicePrefixes()...)
	prefixes = append(prefixes, appDeployInnerServicePrefixes()...)
	return prefixes
}

func resourceGroupInnerServicePrefix() string {
	return "/" + v1.ResourceGroupInner_ServiceDesc.ServiceName
}

func NewInnerRouterList() selector.MatchFunc {
	prefix := "/dify.enterprise.api.enterprise.Inner"
	appDeployInnerPrefixes := appDeployInnerServicePrefixes()
	resourceGroupInnerPrefix := resourceGroupInnerServicePrefix()
	includeEndpoints := map[string]bool{
		v1.OperationEnterpriseSSOInfo:                               true,
		v1.OperationEnterpriseSSOWorkspaceInfo:                      true,
		v1.OperationEnterpriseSSOSSOSettings:                        true,
		v1.OperationEnterpriseSSOInnerGetAppSSOLastUpdateTime:       true,
		v1.OperationEnterpriseSSOInnerGetWorkspaceSSOLastUpdateTime: true,
	}

	// webapp api
	for _, v := range webAppInnerWhiteList {
		includeEndpoints[v] = true
	}

	// workspace api
	for _, v := range workspaceInnerWhiteList {
		includeEndpoints[v] = true
	}

	return func(ctx context.Context, operation string) bool {
		if strings.HasPrefix(operation, prefix) ||
			strings.HasPrefix(operation, resourceGroupInnerPrefix) ||
			includeEndpoints[operation] {
			return true
		}
		for _, p := range appDeployInnerPrefixes {
			if strings.HasPrefix(operation, p) {
				return true
			}
		}
		return false
	}
}

func NewLicenseRouterList() selector.MatchFunc {
	prefix := "/" + v1.License_ServiceDesc.ServiceName
	skipEndpoints := map[string]bool{
		v1.OperationEnterpriseUserCurrentUser:                      true,
		v1.OperationEnterpriseTelemetryHealthz:                     true,
		v1.OperationEnterpriseSSOInfo:                              true,
		v1.OperationEnterpriseSSOWorkspaceInfo:                     true,
		v1.OperationEnterpriseSSOSSOSettings:                       true,
		v1.OperationEnterpriseBrandingGetBrandingInfo:              true,
		v1.OperationEnterpriseMFAGetMFAInfo:                        true,
		v1.OperationEnterpriseMFAGetMFAEnrollInfo:                  true,
		v1.OperationEnterpriseMFAMFAEnroll:                         true,
		v1.OperationEnterpriseSystemGetEnterpriseSystemUserSetting: true,
		v1.OperationEnterpriseUserCheckPasswordStatus:              true,
		v1.OperationEnterpriseWorkspaceGetDefaultWorkspace:         true,
		v1.OperationEnterpriseWorkspaceSetDefaultWorkspace:         true,
		v1.OperationEnterpriseWorkspaceClearDefaultWorkspace:       true,
		v1.OperationEnterpriseWorkspaceListWorkSpaces:              true,
		v1.OperationDashboardSSOLoginSAMLLogin:                     true,
		v1.OperationDashboardSSOLoginOIDCLogin:                     true,
		v1.OperationDashboardSSOLoginOAuth2Login:                   true,
	}

	return func(ctx context.Context, operation string) bool {
		if strings.HasPrefix(operation, prefix) ||
			skipEndpoints[operation] {
			return false
		}
		return true
	}
}

// NewOverLimitRouterList matches the console routes that are locked while the
// license is over its limit. An over-limit admin keeps only member management,
// workspace management, the license page, and the console shell essentials;
// admin-api stays open (machine-to-machine), and SCIM is a raw handler that
// never reaches this selector.
func NewOverLimitRouterList() selector.MatchFunc {
	memberPrefix := "/" + v1.EnterpriseMember_ServiceDesc.ServiceName
	workspacePrefix := "/" + v1.EnterpriseWorkspace_ServiceDesc.ServiceName
	licensePrefix := "/" + v1.License_ServiceDesc.ServiceName
	adminAPIPrefix := "/dify.enterprise.api.adminapi"
	allowEndpoints := map[string]bool{
		v1.OperationEnterpriseUserCurrentUser:                      true,
		v1.OperationEnterpriseTelemetryHealthz:                     true,
		v1.OperationEnterpriseSSOInfo:                              true,
		v1.OperationEnterpriseSSOWorkspaceInfo:                     true,
		v1.OperationEnterpriseSSOSSOSettings:                       true,
		v1.OperationEnterpriseBrandingGetBrandingInfo:              true,
		v1.OperationEnterpriseMFAGetMFAInfo:                        true,
		v1.OperationEnterpriseMFAGetMFAEnrollInfo:                  true,
		v1.OperationEnterpriseMFAMFAEnroll:                         true,
		v1.OperationEnterpriseSystemGetEnterpriseSystemUserSetting: true,
		v1.OperationEnterpriseUserCheckPasswordStatus:              true,
		v1.OperationDashboardSSOLoginSAMLLogin:                     true,
		v1.OperationDashboardSSOLoginOIDCLogin:                     true,
		v1.OperationDashboardSSOLoginOAuth2Login:                   true,
	}

	return func(ctx context.Context, operation string) bool {
		if strings.HasPrefix(operation, memberPrefix) ||
			strings.HasPrefix(operation, workspacePrefix) ||
			strings.HasPrefix(operation, licensePrefix) ||
			strings.HasPrefix(operation, adminAPIPrefix) ||
			allowEndpoints[operation] {
			return false
		}
		return true
	}
}

func NewAdminApiRouterList() selector.MatchFunc {
	prefix := "/dify.enterprise.api.adminapi"
	return func(ctx context.Context, operation string) bool {
		return strings.HasPrefix(operation, prefix)
	}
}

func NewDifyUserRouterList() selector.MatchFunc {
	whiteList := make(map[string]struct{})

	// webapp api
	for _, v := range webAppEnterpriseWhiteList {
		whiteList[v] = struct{}{}
	}

	// appdeploy console realm (deploy + access) is gated by the Dify console JWT.
	consolePrefixes := appDeployConsoleServicePrefixes()

	return func(ctx context.Context, operation string) bool {
		if _, ok := whiteList[operation]; ok {
			return true
		}
		for _, p := range consolePrefixes {
			if strings.HasPrefix(operation, p) {
				return true
			}
		}
		return false
	}
}

func NewMFACompletedAuthRouterList() selector.MatchFunc {
	// specify endpoints that should SKIP MFA verification after jwt verification
	skipList := make(map[string]struct{})
	skipList[v1.OperationEnterpriseMFAGetMFAEnrollInfo] = struct{}{}
	skipList[v1.OperationEnterpriseMFAMFAEnroll] = struct{}{}
	skipList[v1.OperationEnterpriseMFAGetMFAInfo] = struct{}{}
	skipList[v1.OperationEnterpriseSSOInnerGetAppSSOLastUpdateTime] = struct{}{}
	skipList[v1.OperationEnterpriseSSOInnerGetWorkspaceSSOLastUpdateTime] = struct{}{}
	skipList[v1.OperationEnterpriseBrandingGetBrandingInfo] = struct{}{}

	return func(ctx context.Context, operation string) bool {
		if _, ok := skipList[operation]; ok {
			return false
		}
		return true
	}
}

func NewSCIMBlockRouterList() selector.MatchFunc {
	blocked := []string{
		// Enterprise dashbpard API
		v1.OperationEnterpriseMemberCreateMember,
		v1.OperationEnterpriseMemberUpdateMember,
		v1.OperationEnterpriseMemberDeleteMember,
		v1.OperationWebAppAuthCreateNewGroups,
		v1.OperationWebAppAuthUpdateGroups,
		v1.OperationWebAppAuthDeleteGroups,
		v1.OperationWebAppAuthUpdateJoinedGroups,
		// adminapi
		adminapi.OperationMemberServiceCreateMember,
		adminapi.OperationMemberServiceUpdateMember,
		adminapi.OperationMemberServiceDeleteMember,
		adminapi.OperationGroupServiceCreateGroup,
		adminapi.OperationGroupServiceUpdateGroup,
		adminapi.OperationGroupServiceDeleteGroup,
		adminapi.OperationGroupMemberServiceAddGroupMember,
		adminapi.OperationGroupMemberServiceDeleteGroupMember,
	}

	return func(ctx context.Context, operation string) bool {
		for _, blk := range blocked {
			if operation == blk {
				return true
			}
			// or use prefix matching
			if strings.HasPrefix(operation, blk) {
				return true
			}
		}
		return false
	}
}

// NewHTTPServer new an HTTP server.
func NewHTTPServer(c *conf.Server,
	logger *slog.Logger,
	webapp *service.WebAppService,
	mfa *service.MFAService,
	mfam *middleware.MFAVerificationMiddleware,
	clientIP *middleware.ClientIPMiddleware,
	sessionm *middleware.SessionValidationMiddleware,
	telemetry *service.TelemetryService,
	user *service.UserService,
	workspace *service.WorkspaceService,
	member *service.MemberService,
	sso *service.SSOService,
	license *service.LicenseService,
	consoleSSO *service.ConsoleSSOService,
	dashboardSSOLoginService *service.DashboardSSOLoginService,
	webSSO *service.WebSSOService,
	secretKey *service.SecretKeyService,
	branding *service.BrandingService,
	adminMember *service.AdminMemberService,
	adminWorkspace *service.AdminWorkspaceService,
	adminWorkspaceMember *service.AdminWorkspaceMemberService,
	modelCredentials *service.AdminModelCredentialService,
	adminGroup *service.AdminGroupService,
	adminGroupMember *service.AdminGroupMemberService,
	adminApp *service.AdminAppService,
	md *middleware.SecretKeyAuthMiddleWare,
	scim *service.SCIMService,
	plugin *service.PluginService,
	enterpriseSystem *service.EnterpriseSystemService,
	licenseUc *biz.LicenseUsecase,
	passwordPolicy *service.PasswordPolicyService,
	scimUc *biz.SCIMUsecase,
	objectRepo oss.ObjectRepo,
	exporter *service.OtelExporterService,
	deviceFlowInitiate *service.DeviceFlowInitiateService,
	authInner *service.AuthInnerService,
	resourceGroupInner *service.ResourceGroupInnerService,
	resourceGroup *service.ResourceGroupService,
	mcpToken *service.MCPTokenService,
	appDeploy *appdeployserver.Registrar,
	appDeployConsoleAuth *consoleauth.Middleware,
	humanInput *service.HumanInputService,
	humanInputMiddleware *humaninput.Middleware,
) *http.Server {
	var opts = []http.ServerOption{
		http.ResponseEncoder(enterpriseResponseEncoder),
		http.Middleware(
			recovery.Recovery(),
			obstrace.Middleware(),
			metrics.REDMetrics(),
			validate.Validator(),
			logmw.Server(logger),
			selector.Server(auth.FromCookieOrHeader().WithKey(c.Enterprise.JwtToken).WithVerifier(auth.ValidateDynamic).WithValidateCsrf(true).AsMiddleware()).Match(NewWhiteListMatcher()).Build(),
			selector.Server(sessionm.SessionAuth()).Match(NewWhiteListMatcher()).Build(), // session validation must be after jwt middleware
			selector.Server(mfam.MFACompletedAuth()).Match(NewMFACompletedAuthRouterList()).Build(),
			selector.Server(middleware.InnerRouterAuth(c.Enterprise.ApiSecretKey)).Match(NewInnerRouterList()).Build(),
			// appdeploy no-store: stamps uncacheable directives on plaintext-bearing
			// responses such as API keys.
			selector.Server(appdeployserver.NoStoreMiddleware()).Match(appdeployserver.NoStoreMatcher()).Build(),
			selector.Server(middleware.LicenseAuth(licenseUc)).Match(NewLicenseRouterList()).Build(),
			selector.Server(middleware.OverLimitAuth(licenseUc)).Match(NewOverLimitRouterList()).Build(),
			selector.Server(md.AdminApiAuth()).Match(NewAdminApiRouterList()).Build(),
			selector.Server(auth.FromCookieOrHeader().WithKey(c.Dify.SecretKey).WithVerifier(auth.ValidateDifyToken).WithValidateCsrf(true).AsMiddleware()).Match(NewDifyUserRouterList()).Build(),
			selector.Server(appDeployConsoleAuth.AsMiddleware()).Match(consoleauth.Matcher()).Build(),
			selector.Server(middleware.BlockWhenScimEnabled(scimUc)).Match(NewSCIMBlockRouterList()).Build(),
			selector.Server(humanInputMiddleware.Wrap()).Match(humaninput.Matcher).Build(),
		),
	}
	if c.Http.Network != "" {
		opts = append(opts, http.Network(c.Http.Network))
	}
	if c.Http.Addr != "" {
		addr := fmt.Sprintf("%s:%d", c.Http.Addr, c.Http.Port)
		opts = append(opts, http.Address(addr))
	}
	if c.Http.Timeout != nil {
		opts = append(opts, http.Timeout(c.Http.Timeout.AsDuration()))
	}
	// s3 error
	opts = append(opts, http.ErrorEncoder(oss.S3ErrorEncoder(appdeployserver.ServiceAPIErrorEncoder(http.DefaultErrorEncoder))))
	opts = append(opts, http.RequestDecoder(adminapi.DecodeRequestWithCredentialJobLimit))
	srv := http.NewServer(opts...)
	RegisterHumanInputHTTP(srv, humanInput)
	v1.RegisterEnterpriseTelemetryHTTPServer(srv, telemetry)
	v1.RegisterEnterpriseUserHTTPServer(srv, user)
	v1.RegisterEnterpriseWorkspaceHTTPServer(srv, workspace)
	v1.RegisterEnterpriseMemberHTTPServer(srv, member)
	v1.RegisterEnterpriseSSOHTTPServer(srv, sso)
	v1.RegisterLicenseHTTPServer(srv, license)
	v1.RegisterConsoleSSOHTTPServer(srv, consoleSSO)
	v1.RegisterDashboardSSOLoginHTTPServer(srv, dashboardSSOLoginService)
	v1.RegisterWebSSOHTTPServer(srv, webSSO)
	v1.RegisterAdminSecretKeyHTTPServer(srv, secretKey)
	v1.RegisterEnterpriseBrandingHTTPServer(srv, branding)
	v1.RegisterEnterpriseMFAHTTPServer(srv, mfa)
	v1.RegisterWebAppAuthHTTPServer(srv, webapp)
	v1.RegisterPluginHTTPServer(srv, plugin)
	v1.RegisterEnterpriseSystemHTTPServer(srv, enterpriseSystem)
	v1.RegisterEnterprisePasswordPolicyHTTPServer(srv, passwordPolicy)
	v1.RegisterOtelExporterServiceHTTPServer(srv, exporter)
	if c.Enterprise.ResourceGroupEnabled {
		v1.RegisterResourceGroupInnerHTTPServer(srv, resourceGroupInner)
	}

	// MCP token issuance (raw route; in-handler auth check — see mcp_token.go
	// for why we don't use the selector-based InnerRouterAuth middleware here).
	srv.Handle("/inner/api/mcp/issue-token", mcpToken.Issue())
	srv.Handle("/inner/api/mcp/verify-token", mcpToken.Verify())

	srv.Handle("/console/api/enterprise/sso/oidc/callback", consoleSSO.OIDCCallback())
	srv.Handle("/console/api/enterprise/sso/saml/acs", consoleSSO.SAMLAcs())
	srv.Handle("/console/api/enterprise/sso/oauth2/callback", consoleSSO.OAuth2Callback())

	srv.Handle("/v1/dashboard/sso/oidc/callback", dashboardSSOLoginService.OIDCCallback())
	srv.Handle("/v1/dashboard/sso/saml/acs", dashboardSSOLoginService.SAMLAcs())
	srv.Handle("/v1/dashboard/sso/oauth2/callback", dashboardSSOLoginService.OAuth2Callback())

	// Add login with cookie endpoint
	srv.Handle("/v1/dashboard/api/login", user.Login())
	srv.Handle("/v1/dashboard/api/logout", user.Logout())
	srv.Handle("/v1/dashboard/api/mfa/verify", mfa.MFAVerify())

	srv.Handle("/api/enterprise/sso/saml/acs", webSSO.WebSAMLExternalAcs())
	srv.Handle("/api/enterprise/sso/oidc/callback", webSSO.WebOIDCExternalCallback())
	srv.Handle("/api/enterprise/sso/oauth2/callback", webSSO.WebOauth2ExternalCallback())
	srv.Handle("/api/enterprise/sso/members/saml/acs", webSSO.WebSAMLAcs())
	srv.Handle("/api/enterprise/sso/members/oidc/callback", webSSO.WebOIDCCallback())
	srv.Handle("/api/enterprise/sso/members/oauth2/callback", webSSO.WebOauth2Callback())

	srv.Handle("/inner/api/device-flow/sso-initiate", deviceFlowInitiate.HTTPHandler())
	srv.Handle("/inner/api/auth/check-access-oauth", authInner.HTTPHandler())

	adminapi.RegisterMemberServiceHTTPServer(srv, adminMember)
	adminapi.RegisterWorkspaceServiceHTTPServer(srv, adminWorkspace)
	adminapi.RegisterWorkspaceMemberServiceHTTPServer(srv, adminWorkspaceMember)
	adminapi.RegisterModelCredentialServiceHTTPServer(srv, modelCredentials)
	adminapi.RegisterGroupServiceHTTPServer(srv, adminGroup)
	adminapi.RegisterGroupMemberServiceHTTPServer(srv, adminGroupMember)
	if c.Enterprise.ResourceGroupEnabled {
		v1.RegisterResourceGroupServiceHTTPServer(srv, resourceGroup)
	}

	r := srv.Route("/")

	r.GET("/admin-api/v1/apps/{app_id}/dsl", adminApp.HandleExportDSL())
	r.POST("/admin-api/v1/workspaces/{workspace_id}/dsl/import", adminApp.HandleImportDSL())

	v1.RegisterSCIMProvisioningHTTPServer(srv, scim)
	scim.RegisterSCIM(srv, logger)

	ossHandler := oss.NewHandler(
		objectRepo,
		c.Enterprise.ApiSecretKey,
		int(c.Enterprise.OssMaxObjectSizeMb),
		int(c.Enterprise.OssMaxConcurrentRequests),
		logger,
	)
	// Register OSS (S3-compatible) endpoints
	ossHandler.RegisterRoutes(srv)

	// appdeploy services mount last; the console-deployment collection verbs must
	// resolve before any plainer route can shadow them (see Registrar.RegisterHTTP).
	appDeploy.RegisterHTTP(srv)

	return srv
}

// RegisterHumanInputHTTP mounts only the generated Dashboard HTTP contracts.
func RegisterHumanInputHTTP(srv *http.Server, service *service.HumanInputService) {
	v1.RegisterEnterpriseIMChannelHTTPServer(srv, service)
	v1.RegisterEnterpriseContactHTTPServer(srv, service)
	v1.RegisterEnterpriseIMSyncHTTPServer(srv, service)
}

func enterpriseResponseEncoder(w nethttp.ResponseWriter, r *nethttp.Request, response any) error {
	if _, ok := response.(*adminapi.SubmitModelCredentialJobReply); ok {
		w.WriteHeader(nethttp.StatusAccepted)
	}
	return appdeployserver.ResponseEncoder(w, r, response)
}
