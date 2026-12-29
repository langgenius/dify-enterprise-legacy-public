package server

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	adminapi "github.com/langgenius/dify-enterprise/pkg/apis/adminapi/v1"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/service"
	"google.golang.org/genproto/googleapis/api/httpbody"

	"github.com/go-kratos/kratos/v3/middleware/recovery"
	"github.com/go-kratos/kratos/v3/middleware/selector"
	"github.com/go-kratos/kratos/v3/middleware/validate"
	"github.com/go-kratos/kratos/v3/transport/http"
	obstrace "github.com/langgenius/dify-enterprise/pkg/observability/trace"
	middleware "github.com/langgenius/dify-enterprise/pkg/plugin-manager/middleware"
	httpUtils "github.com/langgenius/dify-enterprise/pkg/util/http"
	logmw "github.com/langgenius/dify-enterprise/pkg/util/log"
)

var innerApiAuthCheckList = []string{
	adminapi.OperationModelCredentialServiceListModelPlugins,
	adminapi.OperationModelCredentialServiceSubmitModelCredentialJob,
	adminapi.OperationModelCredentialServiceGetModelCredentialJob,
	adminapi.OperationModelCredentialServiceSubmitToolCredentialJob,
	adminapi.OperationModelCredentialServiceGetToolCredentialJob,
	adminapi.OperationModelCredentialServiceListEnterpriseCredentials,
	adminapi.OperationModelCredentialServiceListModelCredentials,
	v1.PluginManagerInner_GetInstalledModelForTenant_FullMethodName,
	v1.PluginManagerInner_GetInstalledToolForTenant_FullMethodName,
	v1.PluginManagerInner_CheckCredentialPolicyCompliance_FullMethodName,
	v1.PluginManagerInner_CheckStaleInstances_FullMethodName,
	v1.PluginManagerInner_PreUninstallPlugin_FullMethodName,
}

func InnerApiAuthMatcher() selector.MatchFunc {
	checkList := innerApiAuthCheckList

	return func(ctx context.Context, operation string) bool {
		return slices.Contains(checkList, operation)
	}
}

func JWTSkipListMatcher() selector.MatchFunc {
	skipList := make(map[string]struct{})
	skipPrefixes := []string{
		v1.OperationPluginManagerTelemetryHealthz,
	}
	skipPrefixes = append(skipPrefixes, innerApiAuthCheckList...)

	// Add apis that should be skipped from JWT authentication

	return func(ctx context.Context, operation string) bool {
		if _, ok := skipList[operation]; ok {
			return false
		}
		for _, v := range skipPrefixes {
			if strings.HasPrefix(operation, v) {
				return false
			}
		}
		return true
	}
}

func ImageIconResponseEncoder(w http.ResponseWriter, r *http.Request, v any) error {
	if body, ok := v.(*httpbody.HttpBody); ok {
		if strings.Contains(r.URL.Path, "/v1/plugin-manager/installed-plugins/icon/") {
			w.Header().Set("Content-Type", body.ContentType)
			w.Header().Set("Cache-Control", "public, max-age=3600")
			_, err := w.Write(body.Data)
			return err
		}
	}
	return http.DefaultResponseEncoder(w, r, v)
}

// NewHTTPServer new an HTTP server.
func NewHTTPServer(
	c *conf.Server,
	iskm *middleware.InnerSecretKeyAuthMiddleware,
	innerService *service.InnerService,
	credentialService *service.CredentialService,
	modelCredentials *service.ModelCredentialService,
	telemetryService *service.TelemetryService,
	credentialTenantJoinService *service.CredentialTenantJoinService,
	credentialPolicyService *service.CredentialPolicyService,
	installedPluignService *service.InstalledPluginService,
	logger *slog.Logger,
	metricsService v1.PluginManagerMetricsServer,
	pluginService service.PluginService,
	pluginInstanceService service.PluginInstanceService,
	installTaskService service.TaskLogsService,
	featuresService *service.FeaturesService,
) *http.Server {
	var opts = []http.ServerOption{
		http.RequestDecoder(adminapi.DecodeRequestWithCredentialJobLimit),
		http.ResponseEncoder(ImageIconResponseEncoder),
		http.Middleware(
			recovery.Recovery(),
			obstrace.Middleware(),
			validate.Validator(),
			logmw.Server(logger),
			// JWT Middleware
			selector.Server(
				auth.FromCookieOrHeader().WithKey(c.PluginManager.EnterpriseJwtToken).WithVerifier(auth.ValidateDynamic).WithValidateCsrf(true).AsMiddleware(),
			).Match(JWTSkipListMatcher()).Build(),
			selector.Server(iskm.InnerApiAuth(c.PluginManager.InnerApiSecretKey)).Match(InnerApiAuthMatcher()).Build(),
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
	srv := http.NewServer(opts...)
	v1.RegisterPluginManagerCredentialHTTPServer(srv, credentialService)
	adminapi.RegisterModelCredentialServiceHTTPServer(srv, modelCredentials)
	v1.RegisterPluginManagerTelemetryHTTPServer(srv, telemetryService)
	v1.RegisterPluginManagerCredentialTenantJoinHTTPServer(srv, credentialTenantJoinService)
	v1.RegisterPluginManagerCredentialPolicyHTTPServer(srv, credentialPolicyService)
	v1.RegisterInstalledPluginHTTPServer(srv, installedPluignService)
	v1.RegisterPluginManagerInnerHTTPServer(srv, innerService)
	r := srv.Route("/v1/plugin-manager")
	r.POST("/credential-policy/download-check", httpUtils.BuildHttpMiddlewareCompatibleWrapper(credentialPolicyService.DownloadCheckCredentialPolicy))
	r.POST("/plugins/download-check", httpUtils.BuildHttpMiddlewareCompatibleWrapper(pluginService.DownloadCheckDeletion))
	r.POST("/plugins/upload-package", httpUtils.BuildHttpMiddlewareCompatibleWrapper(pluginService.UploadPluginPackage))
	v1.RegisterPluginInstanceHTTPServer(srv, pluginInstanceService)
	v1.RegisterPluginManagerPluginHTTPServer(srv, pluginService)
	v1.RegisterPluginInstallTaskHTTPServer(srv, installTaskService)
	v1.RegisterPluginManagerMetricsHTTPServer(srv, metricsService)
	v1.RegisterFeaturesHTTPServer(srv, featuresService)

	return srv
}
