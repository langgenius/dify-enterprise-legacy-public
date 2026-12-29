package log

import (
	"fmt"
	"log/slog"

	"google.golang.org/grpc/grpclog"
)

// GrpcLoggerAdapter adapts *slog.Logger to grpc.grpcLoggerV2 interface
type GrpcLoggerAdapter struct {
	logger *slog.Logger
}

// NewGrpcLoggerAdapter creates a new gRPC logger adapter from *slog.Logger
func NewGrpcLoggerAdapter(logger *slog.Logger) grpclog.LoggerV2 {
	return &GrpcLoggerAdapter{logger: logger}
}

// Info logs to INFO level
func (a *GrpcLoggerAdapter) Info(args ...any) {
	a.logger.Info(fmt.Sprint(args...))
}

// Infoln logs to INFO level
func (a *GrpcLoggerAdapter) Infoln(args ...any) {
	a.logger.Info(fmt.Sprint(args...))
}

// Infof logs to INFO level with format
func (a *GrpcLoggerAdapter) Infof(format string, args ...any) {
	a.logger.Info(fmt.Sprintf(format, args...))
}

// Warning logs to WARN level
func (a *GrpcLoggerAdapter) Warning(args ...any) {
	a.logger.Warn(fmt.Sprint(args...))
}

// Warningln logs to WARN level
func (a *GrpcLoggerAdapter) Warningln(args ...any) {
	a.logger.Warn(fmt.Sprint(args...))
}

// Warningf logs to WARN level with format
func (a *GrpcLoggerAdapter) Warningf(format string, args ...any) {
	a.logger.Warn(fmt.Sprintf(format, args...))
}

// Error logs to ERROR level
func (a *GrpcLoggerAdapter) Error(args ...any) {
	a.logger.Error(fmt.Sprint(args...))
}

// Errorln logs to ERROR level
func (a *GrpcLoggerAdapter) Errorln(args ...any) {
	a.logger.Error(fmt.Sprint(args...))
}

// Errorf logs to ERROR level with format
func (a *GrpcLoggerAdapter) Errorf(format string, args ...any) {
	a.logger.Error(fmt.Sprintf(format, args...))
}

// Fatal logs to ERROR level (slog doesn't have fatal)
func (a *GrpcLoggerAdapter) Fatal(args ...any) {
	a.logger.Log(nil, LevelFatal, fmt.Sprint(args...))
}

// Fatalln logs to ERROR level
func (a *GrpcLoggerAdapter) Fatalln(args ...any) {
	a.logger.Log(nil, LevelFatal, fmt.Sprint(args...))
}

// Fatalf logs to ERROR level with format
func (a *GrpcLoggerAdapter) Fatalf(format string, args ...any) {
	a.logger.Log(nil, LevelFatal, fmt.Sprintf(format, args...))
}

// V reports whether verbosity level l is at least the requested verbose level
func (a *GrpcLoggerAdapter) V(l int) bool {
	// Map gRPC verbosity to slog levels
	// gRPC V() returns true if the current log level is verbose enough
	// Higher verbosity levels mean more verbose logging
	// 0: only ERROR and above are logged (least verbose)
	// 1: WARNING and above are logged
	// 2: INFO and above are logged (default)
	// 3+: DEBUG and above are logged (most verbose)

	// The method should return true if the logger would log at the level
	// corresponding to the verbosity
	var checkLevel slog.Level
	switch l {
	case 0:
		checkLevel = slog.LevelError
	case 1:
		checkLevel = slog.LevelWarn
	case 2:
		checkLevel = slog.LevelInfo
	default: // 3+
		checkLevel = slog.LevelDebug
	}

	// Return true if the logger would accept logs at this level or lower
	// This means we need to check if DEBUG is enabled when asked about verbosity 3
	return a.logger.Enabled(nil, checkLevel)
}

// ConfigureGrpcLogger sets the global gRPC logger to use slog
func ConfigureGrpcLogger(logger *slog.Logger) {
	grpclog.SetLoggerV2(NewGrpcLoggerAdapter(logger))
}
