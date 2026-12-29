package log

import (
	"io"
	"log"
	"log/slog"
	"os"
	"strings"
)

// LogFormat represents the log output format
type LogFormat string

const (
	// FormatJSON outputs logs in JSON format (default)
	FormatJSON LogFormat = "json"
	// FormatText outputs logs in human-readable text format
	FormatText LogFormat = "text"
)

var (
	// Logger is the global logger instance
	Logger *slog.Logger
)

// ParseLogFormat converts a string to LogFormat
func ParseLogFormat(formatStr string) LogFormat {
	switch strings.ToLower(formatStr) {
	case "text":
		return FormatText
	default:
		return FormatJSON
	}
}

// ParseLogLevel converts a string log level to slog.Level
func ParseLogLevel(levelStr string) slog.Level {
	switch strings.ToUpper(levelStr) {
	case "DEBUG":
		return slog.LevelDebug
	case "INFO":
		return slog.LevelInfo
	case "WARN":
		return slog.LevelWarn
	case "ERROR":
		return slog.LevelError
	case "FATAL":
		return LevelFatal
	default:
		return slog.LevelInfo
	}
}

// LoggerOption configures logger creation
type LoggerOption func(*loggerOptions)

type loggerOptions struct {
	writer    io.Writer
	level     slog.Level
	service   string
	addSource bool
	format    LogFormat
}

// WithWriter sets the output writer
func WithWriter(w io.Writer) LoggerOption {
	return func(o *loggerOptions) {
		o.writer = w
	}
}

// WithLevel sets the minimum log level
func WithLevel(level slog.Level) LoggerOption {
	return func(o *loggerOptions) {
		o.level = level
	}
}

// WithService sets the service name
func WithService(service string) LoggerOption {
	return func(o *loggerOptions) {
		o.service = service
	}
}

// WithSource enables source code location in logs
func WithSource(enabled bool) LoggerOption {
	return func(o *loggerOptions) {
		o.addSource = enabled
	}
}

// WithFormat sets the log output format (json or text)
func WithFormat(format LogFormat) LoggerOption {
	return func(o *loggerOptions) {
		o.format = format
	}
}

// NewLogger creates a new slog.Logger with the appropriate handler
func NewLogger(opts ...LoggerOption) *slog.Logger {
	options := &loggerOptions{
		writer:    os.Stdout,
		level:     slog.LevelInfo,
		service:   "unknown",
		addSource: true,
		format:    FormatJSON,
	}

	for _, opt := range opts {
		opt(options)
	}

	handlerOpts := &slog.HandlerOptions{
		Level:     options.level,
		AddSource: options.addSource,
	}

	var handler slog.Handler
	switch options.format {
	case FormatText:
		handler = slog.NewTextHandler(options.writer, handlerOpts)
	default:
		handler = NewSchemaHandler(options.writer, options.service, handlerOpts)
	}

	return slog.New(handler)
}

// slogWriter is an io.Writer that writes to slog
type slogWriter struct {
	logger *slog.Logger
	level  slog.Level
}

// Write implements io.Writer interface
func (w *slogWriter) Write(p []byte) (n int, err error) {
	msg := strings.TrimSpace(string(p))
	if msg == "" {
		return len(p), nil
	}
	w.logger.Log(nil, w.level, msg)
	return len(p), nil
}

// RedirectStdLog redirects Go's standard log package output to slog.
// This ensures that logs from third-party libraries (like database drivers)
// are formatted consistently with the rest of the application.
func RedirectStdLog(logger *slog.Logger) {
	log.SetFlags(0) // Remove timestamp prefix since slog handles it
	log.SetOutput(&slogWriter{
		logger: logger,
		level:  slog.LevelInfo,
	})
}
