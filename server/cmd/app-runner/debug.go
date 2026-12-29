package main

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/go-kratos/kratos/v3"
	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/spf13/cobra"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/app-runner-conf/v1"
	apprunner "github.com/langgenius/dify-enterprise/pkg/apprunner"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/server"
	"github.com/langgenius/dify-enterprise/pkg/observability"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
	utilLog "github.com/langgenius/dify-enterprise/pkg/util/log"
)

func newDebugApp(
	info bootstrap.ServiceInfo,
	logger *slog.Logger,
	runner *apprunner.DebugRunner,
	debugHTTP *kratoshttp.Server,
	obs *observability.Observability,
) *kratos.App {
	return kratos.New(
		kratos.ID(info.ID),
		kratos.Name(info.Name),
		kratos.Version(info.Version),
		kratos.Metadata(map[string]string{"mode": "debug"}),
		kratos.Logger(logger),
		kratos.Server(debugHTTP),
		kratos.AfterStart(runner.StartDebug),
		kratos.AfterStop(func(ctx context.Context) error {
			return runner.Stop(ctx)
		}),
		kratos.AfterStop(func(ctx context.Context) error {
			return obs.Shutdown(ctx)
		}),
	)
}

func newDebugCommand() *cobra.Command {
	debugCmd := &cobra.Command{
		Use:   "debug",
		Short: "Local component debugging",
	}
	debugCmd.AddCommand(newDebugStartCommand())
	return debugCmd
}

func newDebugStartCommand() *cobra.Command {
	var configPath string
	cmd := &cobra.Command{
		Use:   "start",
		Short: "Start the loopback-only debug server",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runDebugServer(configPath)
		},
	}
	cmd.Flags().StringVar(&configPath, "conf", defaultConfigPath, "config path, eg: -conf config.yaml")
	return cmd
}

func runDebugServer(configPath string) error {
	info := appRunnerServiceInfo()
	logger := bootstrap.NewLogger(info)
	slog.SetDefault(logger)
	utilLog.ConfigureGrpcLogger(logger)

	bc, cleanup := bootstrap.MustLoadConfig[conf.Bootstrap](
		configPath,
		bootstrap.WithEnvSource(),
		bootstrap.WithLogger(logger),
	)
	defer cleanup()

	if err := apprunner.AbsolutizeConfigPaths(bc, configPath); err != nil {
		return err
	}
	if err := apprunner.ValidateDebugConfig(bc); err != nil {
		return fmt.Errorf("failed to validate debug config: %w", err)
	}

	var obs observability.Observability
	if obsCfg := bc.Server.GetObservability(); obsCfg.GetEnabled() {
		if err := obs.SetupFromConfig(serviceName, Version, observabilityConfigFrom(obsCfg)); err != nil {
			return fmt.Errorf("observability setup: %w", err)
		}
	}
	runner, err := apprunner.NewDebugRunner(bc.Server, logger)
	if err != nil {
		return fmt.Errorf("create runner: %w", err)
	}
	app := newDebugApp(info, logger, runner, server.NewDebugHTTPServer(bc.Server, runner), &obs)
	if err := app.Run(); err != nil {
		return fmt.Errorf("app run failed: %w", err)
	}
	return nil
}
