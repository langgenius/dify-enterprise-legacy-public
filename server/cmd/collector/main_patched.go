//go:build !windows

package main

import (
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
	utilLog "github.com/langgenius/dify-enterprise/pkg/util/log"
	"go.opentelemetry.io/collector/otelcol"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// This is a hack to enforce the use of the project logging format
func run(params otelcol.CollectorSettings) error {
	logger := bootstrap.NewLogger(bootstrap.NewServiceInfo("enterprise-collector", "dev"))
	utilLog.ConfigureGrpcLogger(logger)
	logger.Info("Configured OTEL collector to use project logging format")
	params.LoggingOptions = append(params.LoggingOptions, zap.WrapCore(func(core zapcore.Core) zapcore.Core {
		return utilLog.NewSlogToZapCore(logger)
	}))
	return runInteractive(params)
}
