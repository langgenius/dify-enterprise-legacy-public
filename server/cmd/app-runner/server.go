package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"strings"

	_ "github.com/go-kratos/kratos/contrib/encoding/json/v3"
	"github.com/go-kratos/kratos/v3"
	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/google/uuid"
	"github.com/spf13/cobra"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/app-runner-conf/v1"
	apprunner "github.com/langgenius/dify-enterprise/pkg/apprunner"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/server"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
	"github.com/langgenius/dify-enterprise/pkg/observability"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
	utilLog "github.com/langgenius/dify-enterprise/pkg/util/log"
)

const defaultConfigPath = "./configs"

func newApp(
	info bootstrap.ServiceInfo,
	runnerID string,
	logger *slog.Logger,
	runner *apprunner.Runner,
	runtimeHTTP *kratoshttp.Server,
	obs *observability.Observability,
) *kratos.App {
	return kratos.New(
		kratos.ID(runnerID),
		kratos.Name(info.Name),
		kratos.Version(info.Version),
		kratos.Logger(logger),
		kratos.Server(runtimeHTTP),
		kratos.AfterStart(func(ctx context.Context) error {
			return runner.Start(ctx, runnerID)
		}),
		kratos.AfterStop(func(ctx context.Context) error {
			return runner.Stop(ctx)
		}),
		kratos.AfterStop(func(ctx context.Context) error {
			return obs.Shutdown(ctx)
		}),
	)
}

func newServerCommand() *cobra.Command {
	serverCmd := &cobra.Command{
		Use:   "server",
		Short: "Server lifecycle commands",
	}

	serverCmd.AddCommand(newServerStartCommand())
	serverCmd.AddCommand(newServerCheckConfigCommand())
	serverCmd.AddCommand(newServerVersionCommand())
	return serverCmd
}

func newServerStartCommand() *cobra.Command {
	var configPath string
	cmd := &cobra.Command{
		Use:   "start",
		Short: "Start the App Runner server",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runServer(configPath, false)
		},
	}
	cmd.Flags().StringVar(&configPath, "conf", defaultConfigPath, "config path, eg: -conf config.yaml")
	return cmd
}

func newServerCheckConfigCommand() *cobra.Command {
	var configPath string
	cmd := &cobra.Command{
		Use:   "check-config",
		Short: "Validate server config and exit",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runServer(configPath, true)
		},
	}
	cmd.Flags().StringVar(&configPath, "conf", defaultConfigPath, "config path, eg: -conf config.yaml")
	return cmd
}

func newServerVersionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print server version",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.Println(fmt.Sprintf("%s %s", commandName, Version))
			return nil
		},
	}
}

func runServer(configPath string, checkOnly bool) error {
	info := appRunnerServiceInfo()
	logger := bootstrap.NewLogger(info)
	slog.SetDefault(logger)
	utilLog.ConfigureGrpcLogger(logger)

	defer func() {
		if r := recover(); r != nil {
			slog.Error("panic recovered", "error", r, "stack_trace", string(debug.Stack()))
			os.Exit(1)
		}
	}()

	bc, cleanup := bootstrap.MustLoadConfig[conf.Bootstrap](
		configPath,
		bootstrap.WithEnvSource(),
		bootstrap.WithLogger(logger),
	)
	defer cleanup()

	if err := apprunner.AbsolutizeConfigPaths(bc, configPath); err != nil {
		return err
	}
	if err := apprunner.ValidateConfig(bc); err != nil {
		return fmt.Errorf("failed to validate config: %w", err)
	}
	if checkOnly {
		slog.Info("config validation passed", "config", configPath)
		return nil
	}
	runnerID, err := appRunnerIDFromEnv()
	if err != nil {
		return err
	}

	var obs observability.Observability
	if obsCfg := bc.Server.GetObservability(); obsCfg.GetEnabled() {
		cfg := observabilityConfigFrom(obsCfg)
		cfg.ServiceInstanceID = runnerID
		if err := obs.SetupFromConfig(serviceName, Version, cfg); err != nil {
			return fmt.Errorf("observability setup: %w", err)
		}
	}

	clientConfig, err := apprunner.AppDeployClientConfig(bc.Server)
	if err != nil {
		return fmt.Errorf("configure enterprise client: %w", err)
	}
	enterprise, err := enterpriseclient.NewAppDeploy(clientConfig)
	if err != nil {
		return fmt.Errorf("create enterprise client: %w", err)
	}
	defer func() {
		enterprise.Close()
	}()

	runner, err := apprunner.NewRunner(bc.Server, logger, enterprise)
	if err != nil {
		return fmt.Errorf("create runner: %w", err)
	}
	runtimeHTTP, err := server.NewRuntimeHTTPServer(bc.Server, runner)
	if err != nil {
		return fmt.Errorf("create runtime HTTP server: %w", err)
	}

	app := newApp(info, runnerID, logger, runner, runtimeHTTP, &obs)
	if err := app.Run(); err != nil {
		return fmt.Errorf("app run failed: %w", err)
	}
	return nil
}

func appRunnerIDFromEnv() (string, error) {
	raw := strings.TrimSpace(os.Getenv("APP_RUNNER_ID"))
	id, err := uuid.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("APP_RUNNER_ID must be a UUID: %w", err)
	}
	return id.String(), nil
}

func observabilityConfigFrom(obsCfg *conf.Server_Observability) observability.Config {
	return observability.Config{
		Endpoint:           obsCfg.GetOtlpEndpoint(),
		Protocol:           obsCfg.GetOtlpProtocol(),
		Headers:            obsCfg.GetOtlpHeaders(),
		AuthHeader:         obsCfg.GetOtlpAuthHeader(),
		TracesSamplerRatio: obsCfg.GetTracesSamplerRatio(),
	}
}
