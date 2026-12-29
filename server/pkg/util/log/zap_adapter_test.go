package log

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func TestNewZapLogger(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(
		WithWriter(&buf),
		WithLevel(slog.LevelDebug),
		WithService("test-service"),
		WithFormat(FormatJSON),
	)

	zapLogger := NewZapLogger(logger)
	if zapLogger == nil {
		t.Fatal("expected non-nil zap logger")
	}
}

func TestZapLoggerLevels(t *testing.T) {
	tests := []struct {
		name      string
		logFunc   func(*zap.Logger)
		wantLevel string
	}{
		{
			name: "debug level",
			logFunc: func(l *zap.Logger) {
				l.Debug("debug message")
			},
			wantLevel: "DEBUG",
		},
		{
			name: "info level",
			logFunc: func(l *zap.Logger) {
				l.Info("info message")
			},
			wantLevel: "INFO",
		},
		{
			name: "warn level",
			logFunc: func(l *zap.Logger) {
				l.Warn("warn message")
			},
			wantLevel: "WARN",
		},
		{
			name: "error level",
			logFunc: func(l *zap.Logger) {
				l.Error("error message")
			},
			wantLevel: "ERROR",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := NewLogger(
				WithWriter(&buf),
				WithLevel(slog.LevelDebug),
				WithService("test-service"),
				WithFormat(FormatJSON),
				WithSource(false),
			)

			zapLogger := NewZapLogger(logger)
			tt.logFunc(zapLogger)

			output := buf.String()
			if !strings.Contains(output, tt.wantLevel) {
				t.Errorf("expected output to contain %q, got: %s", tt.wantLevel, output)
			}
		})
	}
}

func TestZapLoggerWithFields(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(
		WithWriter(&buf),
		WithLevel(slog.LevelInfo),
		WithService("test-service"),
		WithFormat(FormatJSON),
		WithSource(false),
	)

	zapLogger := NewZapLogger(logger)
	zapLogger.Info("test message",
		zap.String("key1", "value1"),
		zap.Int("key2", 42),
		zap.Bool("key3", true),
	)

	output := buf.String()

	// Parse JSON output
	var logEntry map[string]any
	if err := json.Unmarshal([]byte(output), &logEntry); err != nil {
		t.Fatalf("failed to parse JSON output: %v\nOutput: %s", err, output)
	}

	// Check message
	if msg, ok := logEntry["message"].(string); !ok || msg != "test message" {
		t.Errorf("expected message to be 'test message', got: %v", logEntry["message"])
	}

	// Check fields (they should be in the attributes map)
	attrs, ok := logEntry["attributes"].(map[string]any)
	if !ok {
		t.Fatalf("expected attributes map, got: %v", logEntry["attributes"])
	}

	if val, ok := attrs["key1"].(string); !ok || val != "value1" {
		t.Errorf("expected key1 to be 'value1', got: %v", attrs["key1"])
	}

	if val, ok := attrs["key2"].(float64); !ok || val != 42 {
		t.Errorf("expected key2 to be 42, got: %v", attrs["key2"])
	}

	if val, ok := attrs["key3"].(bool); !ok || val != true {
		t.Errorf("expected key3 to be true, got: %v", attrs["key3"])
	}
}

func TestZapLoggerWith(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(
		WithWriter(&buf),
		WithLevel(slog.LevelInfo),
		WithService("test-service"),
		WithFormat(FormatJSON),
		WithSource(false),
	)

	zapLogger := NewZapLogger(logger)

	// Create child logger with additional fields
	childLogger := zapLogger.With(
		zap.String("request_id", "abc123"),
		zap.String("user_id", "user456"),
	)

	childLogger.Info("child log message")

	output := buf.String()

	// Parse JSON output
	var logEntry map[string]any
	if err := json.Unmarshal([]byte(output), &logEntry); err != nil {
		t.Fatalf("failed to parse JSON output: %v", err)
	}

	// Check that child fields are present in attributes
	attrs, ok := logEntry["attributes"].(map[string]any)
	if !ok {
		t.Fatalf("expected attributes map, got: %v", logEntry["attributes"])
	}

	if val, ok := attrs["request_id"].(string); !ok || val != "abc123" {
		t.Errorf("expected request_id to be 'abc123', got: %v", attrs["request_id"])
	}

	if val, ok := attrs["user_id"].(string); !ok || val != "user456" {
		t.Errorf("expected user_id to be 'user456', got: %v", attrs["user_id"])
	}
}

func TestZapLevelToSlog(t *testing.T) {
	tests := []struct {
		zapLevel  zapcore.Level
		slogLevel slog.Level
	}{
		{zapcore.DebugLevel, slog.LevelDebug},
		{zapcore.InfoLevel, slog.LevelInfo},
		{zapcore.WarnLevel, slog.LevelWarn},
		{zapcore.ErrorLevel, slog.LevelError},
		{zapcore.DPanicLevel, LevelFatal},
		{zapcore.PanicLevel, LevelFatal},
		{zapcore.FatalLevel, LevelFatal},
	}

	for _, tt := range tests {
		t.Run(tt.zapLevel.String(), func(t *testing.T) {
			got := zapLevelToSlog(tt.zapLevel)
			if got != tt.slogLevel {
				t.Errorf("zapLevelToSlog(%v) = %v, want %v", tt.zapLevel, got, tt.slogLevel)
			}
		})
	}
}

func TestSlogToZapCoreEnabled(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(
		WithWriter(&buf),
		WithLevel(slog.LevelWarn), // Only WARN and above
		WithService("test-service"),
	)

	core := NewSlogToZapCore(logger)

	if core.Enabled(zapcore.DebugLevel) {
		t.Error("expected DEBUG to be disabled when level is WARN")
	}

	if core.Enabled(zapcore.InfoLevel) {
		t.Error("expected INFO to be disabled when level is WARN")
	}

	if !core.Enabled(zapcore.WarnLevel) {
		t.Error("expected WARN to be enabled when level is WARN")
	}

	if !core.Enabled(zapcore.ErrorLevel) {
		t.Error("expected ERROR to be enabled when level is WARN")
	}
}

func TestSlogToZapCoreSync(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(
		WithWriter(&buf),
		WithLevel(slog.LevelInfo),
		WithService("test-service"),
	)

	core := NewSlogToZapCore(logger)

	// Sync should not return an error
	if err := core.Sync(); err != nil {
		t.Errorf("unexpected error from Sync: %v", err)
	}
}
