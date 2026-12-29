package log

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"google.golang.org/grpc/grpclog"
)

func TestNewGrpcLoggerAdapter(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(
		WithWriter(&buf),
		WithLevel(slog.LevelInfo),
		WithService("test-service"),
	)

	adapter := NewGrpcLoggerAdapter(logger)
	if adapter == nil {
		t.Fatal("expected non-nil gRPC logger adapter")
	}
}

func TestGrpcLoggerAdapterInfo(t *testing.T) {
	tests := []struct {
		name    string
		logFunc func(grpclog.LoggerV2)
		wantMsg string
	}{
		{
			name: "Info",
			logFunc: func(l grpclog.LoggerV2) {
				l.Info("info message")
			},
			wantMsg: "info message",
		},
		{
			name: "Infoln",
			logFunc: func(l grpclog.LoggerV2) {
				l.Infoln("infoln message")
			},
			wantMsg: "infoln message",
		},
		{
			name: "Infof",
			logFunc: func(l grpclog.LoggerV2) {
				l.Infof("infof %s %d", "message", 42)
			},
			wantMsg: "infof message 42",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := NewLogger(
				WithWriter(&buf),
				WithLevel(slog.LevelInfo),
				WithService("test-service"),
				WithFormat(FormatJSON),
				WithSource(false),
			)

			adapter := NewGrpcLoggerAdapter(logger)
			tt.logFunc(adapter)

			output := buf.String()

			var logEntry map[string]any
			if err := json.Unmarshal([]byte(output), &logEntry); err != nil {
				t.Fatalf("failed to parse JSON output: %v\nOutput: %s", err, output)
			}

			if level, ok := logEntry["severity"].(string); !ok || level != "INFO" {
				t.Errorf("expected severity to be INFO, got: %v", logEntry["severity"])
			}

			if msg, ok := logEntry["message"].(string); !ok || msg != tt.wantMsg {
				t.Errorf("expected message to be %q, got: %v", tt.wantMsg, logEntry["message"])
			}
		})
	}
}

func TestGrpcLoggerAdapterWarning(t *testing.T) {
	tests := []struct {
		name    string
		logFunc func(grpclog.LoggerV2)
		wantMsg string
	}{
		{
			name: "Warning",
			logFunc: func(l grpclog.LoggerV2) {
				l.Warning("warning message")
			},
			wantMsg: "warning message",
		},
		{
			name: "Warningln",
			logFunc: func(l grpclog.LoggerV2) {
				l.Warningln("warningln message")
			},
			wantMsg: "warningln message",
		},
		{
			name: "Warningf",
			logFunc: func(l grpclog.LoggerV2) {
				l.Warningf("warningf %s", "message")
			},
			wantMsg: "warningf message",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := NewLogger(
				WithWriter(&buf),
				WithLevel(slog.LevelWarn),
				WithService("test-service"),
				WithFormat(FormatJSON),
				WithSource(false),
			)

			adapter := NewGrpcLoggerAdapter(logger)
			tt.logFunc(adapter)

			output := buf.String()

			var logEntry map[string]any
			if err := json.Unmarshal([]byte(output), &logEntry); err != nil {
				t.Fatalf("failed to parse JSON output: %v", err)
			}

			if level, ok := logEntry["severity"].(string); !ok || level != "WARN" {
				t.Errorf("expected severity to be WARN, got: %v", logEntry["severity"])
			}

			if msg, ok := logEntry["message"].(string); !ok || msg != tt.wantMsg {
				t.Errorf("expected message to be %q, got: %v", tt.wantMsg, logEntry["message"])
			}
		})
	}
}

func TestGrpcLoggerAdapterError(t *testing.T) {
	tests := []struct {
		name    string
		logFunc func(grpclog.LoggerV2)
		wantMsg string
	}{
		{
			name: "Error",
			logFunc: func(l grpclog.LoggerV2) {
				l.Error("error message")
			},
			wantMsg: "error message",
		},
		{
			name: "Errorln",
			logFunc: func(l grpclog.LoggerV2) {
				l.Errorln("errorln message")
			},
			wantMsg: "errorln message",
		},
		{
			name: "Errorf",
			logFunc: func(l grpclog.LoggerV2) {
				l.Errorf("errorf %s", "message")
			},
			wantMsg: "errorf message",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := NewLogger(
				WithWriter(&buf),
				WithLevel(slog.LevelError),
				WithService("test-service"),
				WithFormat(FormatJSON),
				WithSource(false),
			)

			adapter := NewGrpcLoggerAdapter(logger)
			tt.logFunc(adapter)

			output := buf.String()

			var logEntry map[string]any
			if err := json.Unmarshal([]byte(output), &logEntry); err != nil {
				t.Fatalf("failed to parse JSON output: %v", err)
			}

			if level, ok := logEntry["severity"].(string); !ok || level != "ERROR" {
				t.Errorf("expected severity to be ERROR, got: %v", logEntry["severity"])
			}

			if msg, ok := logEntry["message"].(string); !ok || msg != tt.wantMsg {
				t.Errorf("expected message to be %q, got: %v", tt.wantMsg, logEntry["message"])
			}
		})
	}
}

func TestGrpcLoggerAdapterFatal(t *testing.T) {
	tests := []struct {
		name    string
		logFunc func(grpclog.LoggerV2)
		wantMsg string
	}{
		{
			name: "Fatal",
			logFunc: func(l grpclog.LoggerV2) {
				l.Fatal("fatal message")
			},
			wantMsg: "fatal message",
		},
		{
			name: "Fatalln",
			logFunc: func(l grpclog.LoggerV2) {
				l.Fatalln("fatalln message")
			},
			wantMsg: "fatalln message",
		},
		{
			name: "Fatalf",
			logFunc: func(l grpclog.LoggerV2) {
				l.Fatalf("fatalf %s", "message")
			},
			wantMsg: "fatalf message",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := NewLogger(
				WithWriter(&buf),
				WithLevel(slog.LevelError),
				WithService("test-service"),
				WithFormat(FormatJSON),
				WithSource(false),
			)

			adapter := NewGrpcLoggerAdapter(logger)
			tt.logFunc(adapter)

			output := buf.String()

			if !strings.Contains(output, "FATAL") {
				t.Errorf("expected output to contain FATAL, got: %s", output)
			}

			if !strings.Contains(output, tt.wantMsg) {
				t.Errorf("expected output to contain %q, got: %s", tt.wantMsg, output)
			}
		})
	}
}

func TestGrpcLoggerAdapterV(t *testing.T) {
	tests := []struct {
		name       string
		logLevel   slog.Level
		verbosity  int
		wantResult bool
	}{
		// When logger level is ERROR (least verbose):
		{"ERROR level, verbosity 0", slog.LevelError, 0, true},  // Can log ERROR
		{"ERROR level, verbosity 1", slog.LevelError, 1, false}, // Cannot log WARN
		{"ERROR level, verbosity 2", slog.LevelError, 2, false}, // Cannot log INFO
		{"ERROR level, verbosity 3", slog.LevelError, 3, false}, // Cannot log DEBUG

		// When logger level is WARN:
		{"WARN level, verbosity 0", slog.LevelWarn, 0, true},  // Can log ERROR
		{"WARN level, verbosity 1", slog.LevelWarn, 1, true},  // Can log WARN
		{"WARN level, verbosity 2", slog.LevelWarn, 2, false}, // Cannot log INFO
		{"WARN level, verbosity 3", slog.LevelWarn, 3, false}, // Cannot log DEBUG

		// When logger level is INFO:
		{"INFO level, verbosity 0", slog.LevelInfo, 0, true},  // Can log ERROR
		{"INFO level, verbosity 1", slog.LevelInfo, 1, true},  // Can log WARN
		{"INFO level, verbosity 2", slog.LevelInfo, 2, true},  // Can log INFO
		{"INFO level, verbosity 3", slog.LevelInfo, 3, false}, // Cannot log DEBUG

		// When logger level is DEBUG (most verbose):
		{"DEBUG level, verbosity 0", slog.LevelDebug, 0, true}, // Can log ERROR
		{"DEBUG level, verbosity 1", slog.LevelDebug, 1, true}, // Can log WARN
		{"DEBUG level, verbosity 2", slog.LevelDebug, 2, true}, // Can log INFO
		{"DEBUG level, verbosity 3", slog.LevelDebug, 3, true}, // Can log DEBUG
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := NewLogger(
				WithWriter(&buf),
				WithLevel(tt.logLevel),
				WithService("test-service"),
			)

			adapter := NewGrpcLoggerAdapter(logger)
			got := adapter.V(tt.verbosity)

			if got != tt.wantResult {
				t.Errorf("V(%d) with level %v = %v, want %v",
					tt.verbosity, tt.logLevel, got, tt.wantResult)
			}
		})
	}
}

func TestConfigureGrpcLogger(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(
		WithWriter(&buf),
		WithLevel(slog.LevelInfo),
		WithService("test-service"),
		WithFormat(FormatJSON),
		WithSource(false),
	)

	// Configure global gRPC logger
	ConfigureGrpcLogger(logger)

	// Use global gRPC logger
	grpclog.Info("test message from global logger")

	output := buf.String()

	var logEntry map[string]any
	if err := json.Unmarshal([]byte(output), &logEntry); err != nil {
		t.Fatalf("failed to parse JSON output: %v", err)
	}

	if msg, ok := logEntry["message"].(string); !ok || msg != "test message from global logger" {
		t.Errorf("expected message to be 'test message from global logger', got: %v", logEntry["message"])
	}
}
