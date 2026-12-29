package log

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	golog "log"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// testHandler captures log output for testing
type testHandler struct {
	buf    *bytes.Buffer
	level  slog.Level
	attrs  []slog.Attr
	groups []string
}

func newTestHandler(buf *bytes.Buffer) *testHandler {
	return &testHandler{
		buf:   buf,
		level: slog.LevelDebug,
	}
}

func (h *testHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.level
}

func (h *testHandler) Handle(_ context.Context, r slog.Record) error {
	entry := make(map[string]any)
	entry["level"] = r.Level.String()
	entry["message"] = r.Message

	attrs := make(map[string]any)
	r.Attrs(func(a slog.Attr) bool {
		attrs[a.Key] = a.Value.Any()
		return true
	})
	if len(attrs) > 0 {
		entry["attributes"] = attrs
	}

	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	h.buf.Write(data)
	h.buf.WriteByte('\n')
	return nil
}

func (h *testHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	newHandler := &testHandler{
		buf:    h.buf,
		level:  h.level,
		attrs:  append(h.attrs, attrs...),
		groups: h.groups,
	}
	return newHandler
}

func (h *testHandler) WithGroup(name string) slog.Handler {
	newHandler := &testHandler{
		buf:    h.buf,
		level:  h.level,
		attrs:  h.attrs,
		groups: append(h.groups, name),
	}
	return newHandler
}

// getLastLog parses the last log entry from the buffer
func getLastLog(buf *bytes.Buffer) map[string]any {
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) == 0 {
		return nil
	}
	lastLine := lines[len(lines)-1]
	var result map[string]any
	if err := json.Unmarshal([]byte(lastLine), &result); err != nil {
		return nil
	}
	return result
}

// getArgsValue extracts the args value from log attributes
func getArgsValue(logEntry map[string]any) string {
	if logEntry == nil {
		return ""
	}
	attrs, ok := logEntry["attributes"].(map[string]any)
	if !ok {
		return ""
	}
	if args, ok := attrs["args"].(string); ok {
		return args
	}
	return ""
}

// hasArgs checks if args is present in the log entry
func hasArgs(logEntry map[string]any) bool {
	if logEntry == nil {
		return false
	}
	attrs, ok := logEntry["attributes"].(map[string]any)
	if !ok {
		return false
	}
	_, exists := attrs["args"]
	return exists
}

// Test request struct
type testRequest struct {
	ID   string
	Name string
	Data map[string]any
}

func (r testRequest) String() string {
	return fmt.Sprintf("TestRequest{ID:%s, Name:%s}", r.ID, r.Name)
}

func TestServerMiddleware_DebugLevel(t *testing.T) {
	// Set LOG_LEVEL to DEBUG
	os.Setenv("LOG_LEVEL", "DEBUG")
	defer os.Unsetenv("LOG_LEVEL")

	var buf bytes.Buffer
	handler := newTestHandler(&buf)
	logger := slog.New(handler)

	middleware := Server(logger)

	handlerFunc := middleware(func(ctx context.Context, req any) (any, error) {
		return "response", nil
	})

	req := testRequest{
		ID:   "123",
		Name: "test",
		Data: map[string]any{"key": "value"},
	}

	_, err := handlerFunc(context.Background(), req)
	assert.NoError(t, err)

	logEntry := getLastLog(&buf)
	// At DEBUG level, args should be included
	assert.True(t, hasArgs(logEntry), "args should be present at DEBUG level")

	args := getArgsValue(logEntry)
	assert.Contains(t, args, "TestRequest")
	assert.Contains(t, args, "123")
}

func TestServerMiddleware_InfoLevel(t *testing.T) {
	// Set LOG_LEVEL to INFO
	os.Setenv("LOG_LEVEL", "INFO")
	defer os.Unsetenv("LOG_LEVEL")

	var buf bytes.Buffer
	handler := newTestHandler(&buf)
	logger := slog.New(handler)

	middleware := Server(logger)

	handlerFunc := middleware(func(ctx context.Context, req any) (any, error) {
		return "response", nil
	})

	req := testRequest{
		ID:   "123",
		Name: "test",
		Data: map[string]any{"key": "value"},
	}

	_, err := handlerFunc(context.Background(), req)
	assert.NoError(t, err)

	logEntry := getLastLog(&buf)
	// At INFO level, args should NOT be included
	assert.False(t, hasArgs(logEntry), "args should NOT be present at INFO level")
}

func TestServerMiddleware_WithPlaceholder(t *testing.T) {
	// Set LOG_LEVEL to INFO
	os.Setenv("LOG_LEVEL", "INFO")
	defer os.Unsetenv("LOG_LEVEL")

	var buf bytes.Buffer
	handler := newTestHandler(&buf)
	logger := slog.New(handler)

	middleware := Server(logger, WithHideArgsPlaceholder("[HIDDEN]"))

	handlerFunc := middleware(func(ctx context.Context, req any) (any, error) {
		return "response", nil
	})

	req := testRequest{
		ID:   "123",
		Name: "test",
	}

	_, err := handlerFunc(context.Background(), req)
	assert.NoError(t, err)

	logEntry := getLastLog(&buf)
	// At INFO level with placeholder, args should be "[HIDDEN]"
	assert.True(t, hasArgs(logEntry), "args field should be present")

	args := getArgsValue(logEntry)
	assert.Equal(t, "[HIDDEN]", args)
}

func TestServerMiddleware_CustomProcessor(t *testing.T) {
	// Set LOG_LEVEL to DEBUG
	os.Setenv("LOG_LEVEL", "DEBUG")
	defer os.Unsetenv("LOG_LEVEL")

	var buf bytes.Buffer
	handler := newTestHandler(&buf)
	logger := slog.New(handler)

	// Custom processor that redacts sensitive data
	processor := ArgsProcessorFunc(func(req any) string {
		// Simple redaction: replace numbers with XXX
		str := fmt.Sprintf("%+v", req)
		return strings.ReplaceAll(str, "123", "XXX")
	})

	middleware := Server(logger, WithArgsProcessor(processor))

	handlerFunc := middleware(func(ctx context.Context, req any) (any, error) {
		return "response", nil
	})

	req := testRequest{
		ID:   "123",
		Name: "test123",
	}

	_, err := handlerFunc(context.Background(), req)
	assert.NoError(t, err)

	logEntry := getLastLog(&buf)
	args := getArgsValue(logEntry)
	assert.Contains(t, args, "XXX")
	assert.NotContains(t, args, "123")
}

func TestClientMiddleware(t *testing.T) {
	// Set LOG_LEVEL to INFO
	os.Setenv("LOG_LEVEL", "INFO")
	defer os.Unsetenv("LOG_LEVEL")

	var buf bytes.Buffer
	handler := newTestHandler(&buf)
	logger := slog.New(handler)

	middleware := Client(logger)

	handlerFunc := middleware(func(ctx context.Context, req any) (any, error) {
		return "response", nil
	})

	req := testRequest{
		ID:   "456",
		Name: "client-test",
	}

	_, err := handlerFunc(context.Background(), req)
	assert.NoError(t, err)

	logEntry := getLastLog(&buf)
	// At INFO level, args should NOT be included
	assert.False(t, hasArgs(logEntry), "args should NOT be present at INFO level for client")

	attrs, ok := logEntry["attributes"].(map[string]any)
	assert.True(t, ok)
	assert.Equal(t, "client", attrs["kind"])
}

func TestParseLogLevel(t *testing.T) {
	tests := []struct {
		input    string
		expected slog.Level
	}{
		{"debug", slog.LevelDebug},
		{"DEBUG", slog.LevelDebug},
		{"info", slog.LevelInfo},
		{"INFO", slog.LevelInfo},
		{"warn", slog.LevelWarn},
		{"WARN", slog.LevelWarn},
		{"error", slog.LevelError},
		{"ERROR", slog.LevelError},
		{"fatal", LevelFatal},
		{"FATAL", LevelFatal},
		{"unknown", slog.LevelInfo}, // Default
		{"", slog.LevelInfo},        // Default
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			level := ParseLogLevel(tt.input)
			assert.Equal(t, tt.expected, level)
		})
	}
}

func TestWithShowArgsMinLevel(t *testing.T) {
	var buf bytes.Buffer
	handler := newTestHandler(&buf)
	logger := slog.New(handler)

	// Configure to show args at WARN level and below
	middleware := Server(logger,
		WithShowArgsMinLevel(slog.LevelWarn),
		WithGetLogLevel(func() slog.Level { return slog.LevelInfo }),
	)

	handlerFunc := middleware(func(ctx context.Context, req any) (any, error) {
		return "response", nil
	})

	req := testRequest{ID: "789"}
	_, err := handlerFunc(context.Background(), req)
	assert.NoError(t, err)

	logEntry := getLastLog(&buf)
	// INFO > WARN, so args should be shown (INFO is less verbose than WARN)
	// Wait, slog.LevelInfo (0) < slog.LevelWarn (4)
	// So if current level is INFO (0) and ShowArgsMinLevel is WARN (4)
	// currentLevel (0) > ShowArgsMinLevel (4) is false, so args should be shown
	assert.True(t, hasArgs(logEntry), "args should be present when current level is below min level")
}

// TestRedacter tests compatibility with Redacter interface
type testRedactRequest struct {
	Secret string
}

func (r testRedactRequest) Redact() string {
	return "TestRedactRequest{Secret:[REDACTED]}"
}

func TestRedacterInterface(t *testing.T) {
	os.Setenv("LOG_LEVEL", "DEBUG")
	defer os.Unsetenv("LOG_LEVEL")

	var buf bytes.Buffer
	handler := newTestHandler(&buf)
	logger := slog.New(handler)

	middleware := Server(logger)

	handlerFunc := middleware(func(ctx context.Context, req any) (any, error) {
		return "response", nil
	})

	req := testRedactRequest{Secret: "my-secret-password"}
	_, err := handlerFunc(context.Background(), req)
	assert.NoError(t, err)

	logEntry := getLastLog(&buf)
	args := getArgsValue(logEntry)
	assert.Equal(t, "TestRedactRequest{Secret:[REDACTED]}", args)
	assert.NotContains(t, args, "my-secret-password")
}

func TestParseLogFormat(t *testing.T) {
	tests := []struct {
		input    string
		expected LogFormat
	}{
		{"json", FormatJSON},
		{"JSON", FormatJSON},
		{"text", FormatText},
		{"TEXT", FormatText},
		{"Text", FormatText},
		{"", FormatJSON},        // Default
		{"unknown", FormatJSON}, // Default
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			format := ParseLogFormat(tt.input)
			assert.Equal(t, tt.expected, format)
		})
	}
}

func TestNewLoggerWithFormat(t *testing.T) {
	t.Run("JSON format", func(t *testing.T) {
		var buf bytes.Buffer
		logger := NewLogger(
			WithWriter(&buf),
			WithService("test-service"),
			WithFormat(FormatJSON),
		)

		logger.Info("test message", "key", "value")

		output := buf.String()
		// JSON format should have structured JSON
		assert.Contains(t, output, `"message":"test message"`)
		assert.Contains(t, output, `"service":"test-service"`)
	})

	t.Run("Text format", func(t *testing.T) {
		var buf bytes.Buffer
		logger := NewLogger(
			WithWriter(&buf),
			WithService("test-service"),
			WithFormat(FormatText),
		)

		logger.Info("test message", "key", "value")

		output := buf.String()
		// Text format uses slog.TextHandler format
		assert.Contains(t, output, "msg=\"test message\"")
		assert.Contains(t, output, "key=value")
	})
}

func TestRedirectStdLog(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(
		WithWriter(&buf),
		WithService("test-service"),
		WithFormat(FormatJSON),
	)

	// Redirect standard log to slog
	RedirectStdLog(logger)

	// Use Go's standard log package
	stdlog := golog.New(golog.Writer(), "", 0)
	stdlog.Println("message from standard log")

	output := buf.String()
	// Standard log output should be formatted as JSON by slog
	assert.Contains(t, output, `"message":"message from standard log"`)
	assert.Contains(t, output, `"service":"test-service"`)
}
