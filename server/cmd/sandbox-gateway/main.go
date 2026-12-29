package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"runtime/debug"

	_ "github.com/go-kratos/kratos/contrib/encoding/json/v3"
	"github.com/go-kratos/kratos/v3"
	"github.com/go-kratos/kratos/v3/transport/http"
	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/biz"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/observability"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
	utilLog "github.com/langgenius/dify-enterprise/pkg/util/log"
)

// go build -ldflags "-X main.Name=x -X main.Version=x.y.z"
var (
	Name     = "sandbox-gateway"
	Version  = "dev"
	flagconf string
)

func init() {
	flag.StringVar(&flagconf, "conf", "./configs", "config path, eg: -conf config.yaml")
}

func newApp(
	info bootstrap.ServiceInfo,
	logger *slog.Logger,
	hs *http.Server,
	tracker *biz.InactivityTracker,
	sandboxUsecase *biz.SandboxUsecase,
	confServer *conf.Server,
) *kratos.App {
	var reaperCancel context.CancelFunc

	opts := []kratos.Option{
		kratos.ID(info.ID),
		kratos.Name(info.Name),
		kratos.Version(info.Version),
		kratos.Metadata(map[string]string{}),
		kratos.Logger(logger),
		kratos.Server(
			hs,
		),
	}

	interval := confServer.SandboxGateway.ReapInterval.AsDuration()
	reaper := biz.NewReaper(tracker, sandboxUsecase, interval, logger)
	opts = append(opts,
		kratos.AfterStart(func(_ context.Context) error {
			var ctx context.Context
			ctx, reaperCancel = context.WithCancel(context.Background())
			go reaper.Run(ctx)
			return nil
		}),
		kratos.BeforeStop(func(_ context.Context) error {
			if reaperCancel != nil {
				reaperCancel()
			}
			return nil
		}),
	)

	return kratos.New(opts...)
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

	var obs observability.Observability
	if err := obs.Setup(Name, Version); err != nil {
		slog.Warn("otel SDK initialization failed, traces and metrics will be no-op", "error", err)
	}
	defer obs.Shutdown(context.Background())

	bc, configCleanup := bootstrap.MustLoadConfig[conf.Bootstrap](flagconf, bootstrap.WithEnvSource(), bootstrap.WithLogger(logger))
	defer configCleanup()

	if err := initAndValidateConfig(bc, logger); err != nil {
		slog.Error("invalid sandbox-gateway configuration", "error", err)
		os.Exit(1)
	}

	app, cleanup, err := wireApp(info, bc.Server, logger)
	if err != nil {
		slog.Error("failed to initialize app", "error", err)
		os.Exit(1)
	}
	defer cleanup()

	logger.Info("server listening on",
		"http_port", bc.Server.GetHttp().GetPort(),
	)

	if err := app.Run(); err != nil {
		slog.Error("app run failed", "error", err)
		os.Exit(1)
	}
}
