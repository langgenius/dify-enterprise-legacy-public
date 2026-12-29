package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"runtime/debug"

	pluginConfig "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	genConfig "github.com/langgenius/dify-enterprise/pkg/apis/generator/v1"
	"github.com/langgenius/dify-enterprise/pkg/connector/server"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
	intlog "github.com/langgenius/dify-enterprise/pkg/util/log"
)

// go build -ldflags "-X main.Name=x -X main.Version=x.y.z"
var (
	Name          = "plugin-connector"
	Version       = "dev"
	flagconf      string
	generatorConf string
)

func init() {
	flag.StringVar(&flagconf, "conf", "configs/config.yaml", "config path, eg: -conf config.yaml")
	flag.StringVar(&generatorConf, "gconf", "configs/generator_config.yaml", "generator config path, eg: -gconf generator_config.yaml")
}

func main() {
	flag.Parse()

	info := bootstrap.NewServiceInfo(Name, Version)
	logger := bootstrap.NewLogger(info)
	slog.SetDefault(logger)
	intlog.Logger = logger

	defer func() {
		if r := recover(); r != nil {
			slog.Error("panic recovered", "error", r, "stack_trace", string(debug.Stack()))
			os.Exit(1)
		}
	}()

	serverConf, cleanup1 := bootstrap.MustLoadConfig[pluginConfig.Bootstrap](flagconf, bootstrap.WithLogger(logger), bootstrap.WithEnvSource())
	defer cleanup1()

	generatorConfig, cleanup2 := bootstrap.MustLoadConfig[genConfig.GeneratorBootstrap](generatorConf, bootstrap.WithLogger(logger))
	defer cleanup2()

	if err := server.Run(context.Background(), serverConf, generatorConfig, logger); err != nil {
		slog.Error("plugin-connector exited with error", "error", err)
		os.Exit(1)
	}
}
