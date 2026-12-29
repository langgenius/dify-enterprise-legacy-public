package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"

	_ "github.com/go-kratos/kratos/contrib/encoding/json/v3"
	"github.com/go-kratos/kratos/v3"
	"github.com/go-kratos/kratos/v3/transport/grpc"
	"github.com/go-kratos/kratos/v3/transport/http"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/kube/informers"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/metrics"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/server"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/service"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
	utilLog "github.com/langgenius/dify-enterprise/pkg/util/log"
	"k8s.io/apimachinery/pkg/api/resource"
)

// go build -ldflags "-X main.Name=x -X main.Version=x.y.z"
var (
	Name     = "plugin-manager"
	Version  = "dev"
	flagconf string
)

func init() {
	flag.StringVar(&flagconf, "conf", "./configs", "config path, eg: -conf config.yaml")
}

func newApp(
	info bootstrap.ServiceInfo,
	logger *slog.Logger,
	gs *grpc.Server,
	hs *http.Server,
	cs *server.CredentialServer,
	informerManager *informers.InformerManager,
	metricsServer *metrics.MetricsServer,
	pluginInstanceService service.PluginInstanceService,
	pluginAggregateUsecase plugin.PluginAggregationUsecase,
) *kratos.App {
	return kratos.New(
		kratos.ID(info.ID),
		kratos.Name(info.Name),
		kratos.Version(info.Version),
		kratos.Metadata(map[string]string{}),
		kratos.Logger(logger),
		kratos.Server(
			gs,
			hs,
			cs,
			informerManager, // stop informers easier
			metricsServer,
			pluginInstanceService,  // cr migration
			pluginAggregateUsecase, // indexing categories
		),
	)
}

func main() {
	flag.Parse()

	info := bootstrap.NewServiceInfo(Name, Version)
	logger := bootstrap.NewLogger(info)
	slog.SetDefault(logger)

	// Configure gRPC global logger
	utilLog.ConfigureGrpcLogger(logger)

	defer func() {
		if r := recover(); r != nil {
			slog.Error("panic recovered", "error", r, "stack_trace", string(debug.Stack()))
			os.Exit(1)
		}
	}()

	bc, configCleanup := bootstrap.MustLoadConfig[conf.Bootstrap](flagconf, bootstrap.WithEnvSource(), bootstrap.WithLogger(logger))
	defer configCleanup()
	if err := validate(bc); err != nil {
		slog.Error("failed to verify config", "error", err)
		os.Exit(1)
	}
	app, cleanup, err := wireApp(info, bc.Server, bc.Data, bc.Environment, logger)
	if err != nil {
		slog.Error("failed to initialize app", "error", err)
		os.Exit(1)
	}
	defer cleanup()

	if err := app.Run(); err != nil {
		slog.Error("app run failed", "error", err)
		os.Exit(1)
	}
}

func validate(bc *conf.Bootstrap) error {
	_, err := resource.ParseQuantity(bc.Server.PluginManager.PluginCpuRequest)
	if err != nil {
		return fmt.Errorf("plugin_cpu_request is invalid: %w", err)
	}
	_, err = resource.ParseQuantity(bc.Server.PluginManager.PluginMemoryRequest)
	if err != nil {
		return fmt.Errorf("plugin_memory_request is invalid: %w", err)
	}
	return nil
}
