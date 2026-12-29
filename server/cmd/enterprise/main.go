package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"runtime/debug"

	_ "github.com/go-kratos/kratos/contrib/encoding/json/v3"
	"github.com/go-kratos/kratos/v3"
	"github.com/go-kratos/kratos/v3/transport/grpc"
	"github.com/go-kratos/kratos/v3/transport/http"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	appdeployworker "github.com/langgenius/dify-enterprise/pkg/appdeploy/worker"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/server"
	"github.com/langgenius/dify-enterprise/pkg/observability"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
	utilLog "github.com/langgenius/dify-enterprise/pkg/util/log"
)

// go build -ldflags "-X main.Name=x -X main.Version=x.y.z"
var (
	Name     = "enterprise"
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
	ss *server.SyncServer,
	appDeployWorkers *appdeployworker.Server,
	us *biz.UserUsecase,
	luc *biz.LicenseUsecase,
	afsc *biz.AccountFilterStagingCleanupUsecase,
	c *conf.Server,
	obs *observability.Observability,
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
			ss,
			appDeployWorkers,
		),
		kratos.AfterStop(obs.Shutdown),
		kratos.BeforeStart(func(ctx context.Context) error {
			users, _, err := us.List(ctx, biz.NewListOption(
				pagination.PageOption{},
				nil,
			))
			if err != nil {
				return err
			}
			if len(users.Items) == 0 {
				// Validate default password length (8-64 characters)
				pwdLen := len([]rune(c.Enterprise.DashboardDefaultPassword))
				if pwdLen < 8 || pwdLen > 64 {
					slog.Error("DASHBOARD_DEFAULT_PASSWORD must be 8-64 characters. Please update the configuration")
					os.Exit(1)
				}
				return us.CreateUserWithPassword(ctx, c.Enterprise.DashboardDefaultEmail, c.Enterprise.DashboardDefaultPassword)
			}
			return nil
		}),
		// license
		kratos.BeforeStart(func(ctx context.Context) error {
			go luc.Run(ctx, c.Enterprise.EnterpriseLicenseMode)
			return nil
		}),
		// account filter staging cleanup
		kratos.BeforeStart(func(ctx context.Context) error {
			go func() {
				if err := afsc.Run(ctx); err != nil {
					slog.Error("failed to start account filter staging cleanup scheduler", "error", err)
				}
			}()
			return nil
		}),
	)
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		if err := runMigrate(os.Args[2:]); err != nil {
			slog.Error("Enterprise migration command failed", "error", err)
			os.Exit(1)
		}
		return
	}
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

	var obs observability.Observability
	if err := obs.Setup(Name, Version); err != nil {
		slog.Warn("otel SDK initialization failed, traces and metrics will be no-op", "error", err)
	}

	app, cleanup, err := wireApp(info, bc.Server, bc.Data, logger, &obs)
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
