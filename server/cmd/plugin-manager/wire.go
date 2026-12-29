//go:build wireinject

// The build tag makes sure the stub is not built in the final build.

package main

import (
	"log/slog"

	"github.com/go-kratos/kratos/v3"
	"github.com/google/wire"
	common "github.com/langgenius/dify-enterprise/pkg/apis/common"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/kube"
	"github.com/langgenius/dify-enterprise/pkg/lock"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	plugincredential "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/handler"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/biz"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/client"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/data"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/metrics"
	middleware "github.com/langgenius/dify-enterprise/pkg/plugin-manager/middleware"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/redis"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/server"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/service"
	"github.com/langgenius/dify-enterprise/pkg/plugin/dr"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd"
	"github.com/langgenius/dify-enterprise/pkg/pluginsync"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
)

// wireApp init kratos application.
func wireApp(bootstrap.ServiceInfo, *conf.Server, *conf.Data, *common.Environment, *slog.Logger) (*kratos.App, func(), error) {
	panic(wire.Build(
		redis.ProviderSet,
		server.ProviderSet,
		data.ProviderSet,
		biz.ProviderSet,
		service.ProviderSet,
		client.ProviderSet,
		middleware.ProviderSet,
		plugincrd.ProviderSet,
		kube.ProviderSet,
		metrics.ProviderSet,
		plugin.ProviderSet,
		app.ProviderSet,
		plugincredential.HelperProviderSet,
		plugincredential.CommonProviderSet,
		handler.ProviderSet,
		lock.RedisProviderSet,
		workflow.ProviderSet,
		workspace.ProviderSet,
		sysconf.ProviderSet,
		pluginsync.ProviderSet,
		dr.ProviderSet,
		dr.ProvideDREnabled,
		dr.ProvidePluginEntClient,
		wire.Bind(new(pluginsync.PluginCleanupHandler), new(plugin.PluginInstallUsecase)),
		newApp))
}
