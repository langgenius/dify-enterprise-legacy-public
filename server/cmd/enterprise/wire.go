//go:build wireinject

// The build tag makes sure the stub is not built in the final build.

package main

import (
	"log/slog"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/app"
	appdeploybiz "github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeployconsoleauth "github.com/langgenius/dify-enterprise/pkg/appdeploy/consoleauth"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	appdeployk8s "github.com/langgenius/dify-enterprise/pkg/appdeploy/k8s"
	appdeployserver "github.com/langgenius/dify-enterprise/pkg/appdeploy/server"
	appdeployservice "github.com/langgenius/dify-enterprise/pkg/appdeploy/service"
	appdeployworker "github.com/langgenius/dify-enterprise/pkg/appdeploy/worker"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/data"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/middleware"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/redis"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/server"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/service"
	"github.com/langgenius/dify-enterprise/pkg/kms"
	"github.com/langgenius/dify-enterprise/pkg/oauthtoken"
	"github.com/langgenius/dify-enterprise/pkg/observability"
	"github.com/langgenius/dify-enterprise/pkg/oss"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	rg_group "github.com/langgenius/dify-enterprise/pkg/resource-group/group"
	rg_invalidation "github.com/langgenius/dify-enterprise/pkg/resource-group/invalidation"
	rg_membership "github.com/langgenius/dify-enterprise/pkg/resource-group/membership"
	rg_quota "github.com/langgenius/dify-enterprise/pkg/resource-group/quota"
	rg_runtime "github.com/langgenius/dify-enterprise/pkg/resource-group/runtime"
	rg_stats "github.com/langgenius/dify-enterprise/pkg/resource-group/stats"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
	"github.com/langgenius/dify-enterprise/pkg/util/secretkey"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
	"github.com/langgenius/dify-enterprise/pkg/workspace"

	"github.com/go-kratos/kratos/v3"
	"github.com/google/wire"
	"github.com/langgenius/dify-enterprise/pkg/account"
)

// wireApp init kratos application.
func wireApp(bootstrap.ServiceInfo, *conf.Server, *conf.Data, *slog.Logger, *observability.Observability) (*kratos.App, func(), error) {
	panic(wire.Build(
		redis.ProviderSet,
		server.ProviderSet,
		data.ProviderSet,
		biz.ProviderSet,
		service.ProviderSet,
		middleware.ProviderSet,
		secretkey.ProviderSet,
		rbacclient.ProviderSet,
		sysconf.ProviderSet,
		oss.ProviderSet,
		rg_group.SubProviderSet,
		rg_membership.SubProviderSet,
		rg_quota.NewRepo,
		rg_invalidation.ProviderSet,
		rg_runtime.ProviderSet,
		rg_stats.ProviderSet,
		workspace.ProviderSet,
		account.ProviderSet,
		app.ProviderSet,
		oauthtoken.ProviderSet,
		wire.Bind(new(service.AuthInnerCache), new(*oauthtoken.Cache)),
		wire.Bind(new(rg_stats.Tracker), new(*rg_runtime.Tracker)),
		wire.Bind(new(rg_membership.QuotaUsageRepo), new(rg_quota.Repo)),

		// appdeploy control plane + its Dify/DSL/workflow kernels.
		workflow.ProviderSet,
		dsl.ProviderSet,
		appdeployserver.ProviderSet,
		appdeployconsoleauth.ProviderSet,
		appdeployservice.ProviderSet,
		appdeploybiz.ProviderSet,
		appdeploydata.ProviderSet,
		appdeployk8s.SubProviderSet,
		appdeployworker.ProviderSet,
		provideAppRunnerControlSigningKey,
		provideWebAppPassportSigningKey,
		provideDifyWebAppLoginSigningKey,
		provideAppRunnerLogRetention,
		provideWebAppPassportTTL,
		provideWebAppUploadLimits,
		provideAppRunnerControlEndpoint,
		provideAppDeployRuntimePolicy,
		provideAppDeployInstanceStateThresholds,
		provideAppDeployEnvironmentPlacement,
		provideDockerComposeRuntimeSettings,
		provideAppDeployEnvironmentProvisioners,
		provideAppDeployIsolatedRunnerProvisioners,
		provideDifyServiceAPIURL,
		provideDifyWebAppURL,
		provideDifyPublicFileURLSettings,
		kms.NewGlobalTenantKeySource,
		kms.NewRSAKeyProvider,
		wire.Bind(new(kms.RSAKeySource), new(*kms.GlobalTenantKeySource)),
		wire.Bind(new(kms.KeyProvider), new(*kms.RSAKeyProvider)),
		wire.Bind(new(appdeploybiz.DSLExporter), new(*dsl.Exporter)),
		wire.Bind(new(appdeploybiz.AppRunnerEnvCPULimiter), new(*biz.LicenseUsecase)),
		wire.Bind(new(biz.AppDeployWorkspaceLifecycle), new(*appdeploybiz.DeletionCleanupUsecase)),

		newApp))
}
