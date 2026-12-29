package log

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/transport"
	"github.com/go-kratos/kratos/v3/transport/http/status"
	"google.golang.org/grpc/codes"
)

// ArgsProcessor defines how to process request args
type ArgsProcessor interface {
	Process(req any) string
}

// ArgsProcessorFunc is a function adapter for ArgsProcessor
type ArgsProcessorFunc func(req any) string

// Process implements ArgsProcessor interface
func (f ArgsProcessorFunc) Process(req any) string {
	return f(req)
}

// Redacter defines how to log an object
type Redacter interface {
	Redact() string
}

// MiddlewareOptions defines configuration for the middleware
type MiddlewareOptions struct {
	// ShowArgsMinLevel is the minimum log level to show args
	// Default is LevelDebug, meaning only DEBUG level shows args
	ShowArgsMinLevel slog.Level

	// ArgsProcessor is optional custom processor for args
	ArgsProcessor ArgsProcessor

	// HideArgsPlaceholder is the placeholder when hiding args at INFO level
	HideArgsPlaceholder string

	// GetLogLevel returns current log level
	GetLogLevel func() slog.Level
}

// DefaultMiddlewareOptions returns default options
func DefaultMiddlewareOptions() *MiddlewareOptions {
	return &MiddlewareOptions{
		ShowArgsMinLevel:    slog.LevelDebug,
		HideArgsPlaceholder: "",
		GetLogLevel:         defaultGetLogLevel,
	}
}

// MiddlewareOption is a function to configure MiddlewareOptions
type MiddlewareOption func(*MiddlewareOptions)

// WithShowArgsMinLevel sets the minimum level to show args
func WithShowArgsMinLevel(level slog.Level) MiddlewareOption {
	return func(o *MiddlewareOptions) {
		o.ShowArgsMinLevel = level
	}
}

// WithArgsProcessor sets custom args processor
func WithArgsProcessor(processor ArgsProcessor) MiddlewareOption {
	return func(o *MiddlewareOptions) {
		o.ArgsProcessor = processor
	}
}

// WithHideArgsPlaceholder sets placeholder when hiding args
func WithHideArgsPlaceholder(placeholder string) MiddlewareOption {
	return func(o *MiddlewareOptions) {
		o.HideArgsPlaceholder = placeholder
	}
}

// WithGetLogLevel sets custom function to get current log level
func WithGetLogLevel(f func() slog.Level) MiddlewareOption {
	return func(o *MiddlewareOptions) {
		o.GetLogLevel = f
	}
}

// Server is a server logging middleware with slog
func Server(logger *slog.Logger, opts ...MiddlewareOption) middleware.Middleware {
	options := DefaultMiddlewareOptions()
	for _, opt := range opts {
		opt(options)
	}

	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req any) (reply any, err error) {
			var (
				code      int32
				reason    string
				kind      string
				operation string
			)

			code = int32(status.FromGRPCCode(codes.OK))

			startTime := time.Now()
			if info, ok := transport.FromServerContext(ctx); ok {
				kind = info.Kind().String()
				operation = info.Operation()
			}

			reply, err = handler(ctx, req)

			if se := errors.FromError(err); se != nil {
				code = se.Code
				reason = se.Reason
			}

			level, stack := extractErrorLevel(err)
			latency := time.Since(startTime).Milliseconds()

			// Process args based on current log level
			argsValue := processArgsWithOptions(req, options)

			// Build message
			message := fmt.Sprintf("%s %s", kind, operation)

			// Build attributes
			attrs := []slog.Attr{
				slog.String("kind", "server"),
				slog.String("component", kind),
				slog.String("operation", operation),
				slog.Int("status", int(code)),
				slog.Int64("latency_ms", latency),
			}

			if argsValue != "" {
				attrs = append(attrs, slog.String("args", argsValue))
			}
			if reason != "" {
				attrs = append(attrs, slog.String("reason", reason))
			}

			// Add identity if available
			if identity := ExtractIdentity(ctx); identity != nil {
				attrs = append(attrs, slog.Any("identity", identity))
			}

			// Add stack trace for errors
			if stack != "" {
				attrs = append(attrs, slog.String("stack_trace", stack))
			}

			// Log with appropriate level
			logger.LogAttrs(ctx, level, message, attrs...)

			return reply, err
		}
	}
}

// Client is a client logging middleware with slog
func Client(logger *slog.Logger, opts ...MiddlewareOption) middleware.Middleware {
	options := DefaultMiddlewareOptions()
	for _, opt := range opts {
		opt(options)
	}

	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req any) (reply any, err error) {
			var (
				code      int32
				reason    string
				kind      string
				operation string
			)

			code = int32(status.FromGRPCCode(codes.OK))

			startTime := time.Now()
			if info, ok := transport.FromClientContext(ctx); ok {
				kind = info.Kind().String()
				operation = info.Operation()
			}

			reply, err = handler(ctx, req)

			if se := errors.FromError(err); se != nil {
				code = se.Code
				reason = se.Reason
			}

			level, stack := extractErrorLevel(err)
			latency := time.Since(startTime).Seconds()

			// Process args based on current log level
			argsValue := processArgsWithOptions(req, options)

			// Build message
			message := fmt.Sprintf("%s %s", kind, operation)

			// Build attributes
			attrs := []slog.Attr{
				slog.String("kind", "client"),
				slog.String("component", kind),
				slog.String("operation", operation),
				slog.Int("code", int(code)),
				slog.Float64("latency", latency),
			}

			if argsValue != "" {
				attrs = append(attrs, slog.String("args", argsValue))
			}
			if reason != "" {
				attrs = append(attrs, slog.String("reason", reason))
			}

			// Add identity if available
			if identity := ExtractIdentity(ctx); identity != nil {
				attrs = append(attrs, slog.Any("identity", identity))
			}

			// Add stack trace for errors
			if stack != "" {
				attrs = append(attrs, slog.String("stack_trace", stack))
			}

			// Log with appropriate level
			logger.LogAttrs(ctx, level, message, attrs...)

			return reply, err
		}
	}
}

// processArgsWithOptions processes request args based on current log level
func processArgsWithOptions(req any, options *MiddlewareOptions) string {
	currentLevel := options.GetLogLevel()

	// If current level is higher than ShowArgsMinLevel, hide args
	if currentLevel > options.ShowArgsMinLevel {
		return options.HideArgsPlaceholder
	}

	// If we have a custom processor, use it
	if options.ArgsProcessor != nil {
		return options.ArgsProcessor.Process(req)
	}

	// Use default extraction
	return extractArgs(req)
}

// extractArgs returns the string representation of the request
func extractArgs(req any) string {
	if redacter, ok := req.(Redacter); ok {
		return redacter.Redact()
	}
	if stringer, ok := req.(fmt.Stringer); ok {
		return stringer.String()
	}
	return fmt.Sprintf("%+v", req)
}

// extractErrorLevel returns the log level and error stack
func extractErrorLevel(err error) (slog.Level, string) {
	if err != nil {
		return slog.LevelError, fmt.Sprintf("%+v", err)
	}
	return slog.LevelInfo, ""
}

// defaultGetLogLevel returns current log level from environment variable
func defaultGetLogLevel() slog.Level {
	levelStr := os.Getenv("LOG_LEVEL")
	if levelStr == "" {
		return slog.LevelInfo
	}
	return ParseLogLevel(levelStr)
}
