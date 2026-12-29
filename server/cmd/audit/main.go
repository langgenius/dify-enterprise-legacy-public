package main

import (
	"flag"
	"log/slog"
	"os"
	"runtime/debug"

	_ "github.com/go-kratos/kratos/contrib/encoding/json/v3"
	"github.com/go-kratos/kratos/v3"
	"github.com/go-kratos/kratos/v3/transport/grpc"
	"github.com/go-kratos/kratos/v3/transport/http"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/audit-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/audit/server"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
)

// go build -ldflags "-X main.Name=x -X main.Version=x.y.z"
var (
	Name     = "audit"
	Version  = "dev"
	flagconf string
)

func init() {
	flag.StringVar(&flagconf, "conf", "./configs", "config path, eg: -conf config.yaml")
}

func newApp(info bootstrap.ServiceInfo, logger *slog.Logger, gs *grpc.Server, hs *http.Server, as *server.AuditLogServer) *kratos.App {
	return kratos.New(
		kratos.ID(info.ID),
		kratos.Name(info.Name),
		kratos.Version(info.Version),
		kratos.Metadata(map[string]string{}),
		kratos.Logger(logger),
		kratos.Server(
			gs,
			hs,
			as,
		),
	)
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		if err := runMigrate(os.Args[2:]); err != nil {
			slog.Error("audit migration command failed", "error", err)
			os.Exit(1)
		}
		return
	}
	flag.Parse()

	info := bootstrap.NewServiceInfo(Name, Version)
	logger := bootstrap.NewLogger(info)
	slog.SetDefault(logger)

	defer func() {
		if r := recover(); r != nil {
			slog.Error("panic recovered", "error", r, "stack_trace", string(debug.Stack()))
			os.Exit(1)
		}
	}()

	bc, configCleanup := bootstrap.MustLoadConfig[conf.Bootstrap](flagconf, bootstrap.WithEnvSource(), bootstrap.WithLogger(logger))
	defer configCleanup()

	app, cleanup, err := wireApp(info, bc.Server, bc.Data, logger)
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
