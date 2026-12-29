package log_test

import (
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/util/log"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/grpclog"
)

// Example_zapAdapter demonstrates how to use slog with OpenTelemetry Collector
// or any other systems that require *zap.Logger
func Example_zapAdapter() {
	// Create your standard slog logger
	logger := log.NewLogger(
		log.WithLevel(slog.LevelInfo),
		log.WithService("otel-collector"),
		log.WithFormat(log.FormatJSON),
	)

	// Convert slog.Logger to *zap.Logger
	zapLogger := log.NewZapLogger(logger)

	// Use zapLogger with OpenTelemetry Collector components
	zapLogger.Info("OTel collector started",
		zap.String("version", "v0.152.0"),
		zap.Int("port", 4317),
	)

	// Use in OTel Collector factory
	// In your OTel component factory.go:
	// logger := params.Logger // this is *zap.Logger from our adapter
	_ = zapLogger
}

// Example_grpcAdapter demonstrates how to configure gRPC to use slog
func Example_grpcAdapter() {
	// Create your standard slog logger
	logger := log.NewLogger(
		log.WithLevel(slog.LevelInfo),
		log.WithService("grpc-server"),
		log.WithFormat(log.FormatJSON),
	)

	// Configure gRPC global logger (do this once at startup)
	log.ConfigureGrpcLogger(logger)

	// Now all gRPC internal logs will use your slog logger
	grpclog.Info("gRPC server initialized")

	// Create gRPC server - it will automatically use the configured logger
	server := grpc.NewServer()
	_ = server
}

// Example_kratosGrpcWithAdapters demonstrates how to use both adapters
// in a Kratos gRPC application
func Example_kratosGrpcWithAdapters() {
	// 1. Create base slog logger
	logger := log.NewLogger(
		log.WithLevel(slog.LevelInfo),
		log.WithService("enterprise"),
		log.WithFormat(log.FormatJSON),
	)

	// 2. Configure gRPC to use slog (for gRPC internal logs)
	log.ConfigureGrpcLogger(logger)

	// 3. If you need to integrate with OTel Collector, create zap adapter
	zapLogger := log.NewZapLogger(logger)
	_ = zapLogger

	// Now you have:
	// - logger: *slog.Logger for your application code
	// - zapLogger: *zap.Logger for OTel Collector
	// - grpclog configured globally for gRPC internal logs
	//
	// All using the same underlying slog logging infrastructure
}
