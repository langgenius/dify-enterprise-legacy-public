package log

import (
	"log/slog"

	"github.com/go-logr/logr"
)

// NewLogrAdapter creates a logr.Logger that wraps slog.Logger
func NewLogrAdapter(logger *slog.Logger) logr.Logger {
	return logr.FromSlogHandler(logger.Handler())
}
