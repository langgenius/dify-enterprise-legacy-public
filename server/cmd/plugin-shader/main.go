package main

import (
	"flag"
	"log/slog"
	"os"
	"runtime/debug"

	"github.com/langgenius/dify-enterprise/pkg/plugincrd/shader"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
)

var (
	Name     = "plugin-shader"
	Version  = "dev"
	mode     string
	flagconf string
)

func init() {
	flag.StringVar(&mode, "mode", "", "plugin shader running mode")
	flag.StringVar(&flagconf, "conf", "./config.json", "shader running config path, eg: -conf config.json")
}

func main() {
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

	slog.Info("shader running", "mode", mode, "config", flagconf)
	err := shader.Run(mode, flagconf)
	if err != nil {
		slog.Error("shader failed", "error", err)
		os.Exit(1)
	}
	os.Exit(0)
}
