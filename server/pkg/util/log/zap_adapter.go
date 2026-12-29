package log

import (
	"log/slog"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// SlogToZapCore wraps slog.Logger to implement zapcore.Core interface.
// This allows OpenTelemetry Collector and other zap-based systems
// to use our unified slog-based logging.
type SlogToZapCore struct {
	logger *slog.Logger
}

// NewSlogToZapCore creates a zapcore.Core that bridges to slog.Logger
func NewSlogToZapCore(logger *slog.Logger) zapcore.Core {
	return &SlogToZapCore{logger: logger}
}

// Enabled implements zapcore.Core.Enabled
func (c *SlogToZapCore) Enabled(level zapcore.Level) bool {
	return c.logger.Enabled(nil, zapLevelToSlog(level))
}

// With implements zapcore.Core.With
func (c *SlogToZapCore) With(fields []zapcore.Field) zapcore.Core {
	attrs := make([]any, 0, len(fields)*2)
	enc := zapcore.NewMapObjectEncoder()

	for _, field := range fields {
		field.AddTo(enc)
	}

	for key, val := range enc.Fields {
		attrs = append(attrs, key, val)
	}

	return &SlogToZapCore{
		logger: c.logger.With(attrs...),
	}
}

// Check implements zapcore.Core.Check
func (c *SlogToZapCore) Check(entry zapcore.Entry, ce *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	if c.Enabled(entry.Level) {
		return ce.AddCore(entry, c)
	}
	return ce
}

// Write implements zapcore.Core.Write
func (c *SlogToZapCore) Write(entry zapcore.Entry, fields []zapcore.Field) error {
	attrs := make([]any, 0, len(fields)*2)
	enc := zapcore.NewMapObjectEncoder()

	for _, field := range fields {
		field.AddTo(enc)
	}

	for key, val := range enc.Fields {
		attrs = append(attrs, key, val)
	}

	// Add caller information if present
	if entry.Caller.Defined {
		attrs = append(attrs, "caller", entry.Caller.String())
	}

	// Add stack trace if present
	if entry.Stack != "" {
		attrs = append(attrs, "stacktrace", entry.Stack)
	}

	// Log using slog with appropriate level
	slogLevel := zapLevelToSlog(entry.Level)
	c.logger.Log(nil, slogLevel, entry.Message, attrs...)

	return nil
}

// Sync implements zapcore.Core.Sync
func (c *SlogToZapCore) Sync() error {
	// slog doesn't require explicit syncing
	return nil
}

// NewZapLogger creates a *zap.Logger that uses slog as the backend
func NewZapLogger(logger *slog.Logger) *zap.Logger {
	core := NewSlogToZapCore(logger)
	return zap.New(core, zap.AddCaller(), zap.AddStacktrace(zapcore.ErrorLevel))
}

// zapLevelToSlog converts zap log level to slog level
func zapLevelToSlog(level zapcore.Level) slog.Level {
	switch level {
	case zapcore.DebugLevel:
		return slog.LevelDebug
	case zapcore.InfoLevel:
		return slog.LevelInfo
	case zapcore.WarnLevel:
		return slog.LevelWarn
	case zapcore.ErrorLevel:
		return slog.LevelError
	case zapcore.DPanicLevel, zapcore.PanicLevel, zapcore.FatalLevel:
		return LevelFatal
	default:
		return slog.LevelInfo
	}
}
