package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"

	pluginConfig "github.com/langgenius/dify-enterprise/pkg/apis/generator/v1"
	"github.com/langgenius/dify-enterprise/pkg/generator"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
)

var (
	Name     = "plugin-dockerfile-generator"
	Version  = "dev"
	flagconf string
	difyPkg  string
	dst      string
	compress bool
)

func init() {
	flag.StringVar(&flagconf, "conf", "configs/generator_config.yaml", "generator config path, eg: -conf config.yaml")
	flag.StringVar(&difyPkg, "pkg", "pkg", "dify plugin pkg path, eg: -pkg google.difypkg")
	flag.StringVar(&dst, "dst", "/tmp", "destination of Dockerfile")
	flag.BoolVar(&compress, "compress", false, "re-compress with dockerfile")
}

func main() {
	flag.Parse()

	info := bootstrap.NewServiceInfo(Name, Version)
	logger := bootstrap.NewLogger(info, bootstrap.WithLogLevel("ERROR"))
	slog.SetDefault(logger)

	defer func() {
		if r := recover(); r != nil {
			slog.Error("panic recovered", "error", r, "stack_trace", string(debug.Stack()))
			os.Exit(1)
		}
	}()

	bc, cleanup := bootstrap.MustLoadConfig[pluginConfig.GeneratorBootstrap](flagconf)
	defer cleanup()

	g := generator.NewGenerator(bc.Generator)
	output, path, err := g.Run(difyPkg, dst, compress)
	if err != nil {
		slog.Error("generator failed", "error", err)
		return
	}
	fmt.Fprintln(os.Stdout, string(output))
	if compress {
		fmt.Fprintln(os.Stdout, fmt.Sprintf("Archive File: %s", path))
	}
}
