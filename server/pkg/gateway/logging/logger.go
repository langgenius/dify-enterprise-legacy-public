package logging

import (
	"log/slog"
	"os"

	utilLog "github.com/langgenius/dify-enterprise/pkg/util/log"
)

// Logger is the gateway's slog logger instance
var Logger *slog.Logger

func init() {
	logLevel := utilLog.ParseLogLevel(os.Getenv("LOG_LEVEL"))
	logFormat := utilLog.ParseLogFormat(os.Getenv("LOG_FORMAT"))

	Logger = utilLog.NewLogger(
		utilLog.WithWriter(os.Stdout),
		utilLog.WithLevel(logLevel),
		utilLog.WithService("gateway"),
		utilLog.WithSource(true),
		utilLog.WithFormat(logFormat),
	)
}
