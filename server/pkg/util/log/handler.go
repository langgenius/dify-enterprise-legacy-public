package log

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"runtime"
	"strings"
	"sync"
	"time"

	obstrace "github.com/langgenius/dify-enterprise/pkg/observability/trace"
	oteltrace "go.opentelemetry.io/otel/trace"
)

// SchemaHandler implements slog.Handler with JSON output matching the target schema
type SchemaHandler struct {
	writer  io.Writer
	opts    *slog.HandlerOptions
	service string
	attrs   []slog.Attr
	groups  []string
	mu      sync.Mutex
}

// NewSchemaHandler creates a new schema-compliant JSON handler
func NewSchemaHandler(w io.Writer, service string, opts *slog.HandlerOptions) *SchemaHandler {
	if opts == nil {
		opts = &slog.HandlerOptions{}
	}
	return &SchemaHandler{
		writer:  w,
		opts:    opts,
		service: service,
		attrs:   make([]slog.Attr, 0),
		groups:  make([]string, 0),
	}
}

// Enabled reports whether the handler handles records at the given level
func (h *SchemaHandler) Enabled(_ context.Context, level slog.Level) bool {
	minLevel := slog.LevelInfo
	if h.opts.Level != nil {
		minLevel = h.opts.Level.Level()
	}
	return level >= minLevel
}

// Handle processes a log record and writes it as JSON
func (h *SchemaHandler) Handle(ctx context.Context, r slog.Record) error {
	entry := schemaEntry{
		Timestamp: r.Time.UTC().Format(time.RFC3339Nano),
		Severity:  levelToSeverity(r.Level),
		Service:   h.service,
		Message:   r.Message,
	}

	// Set caller information
	if h.opts.AddSource && r.PC != 0 {
		fs := runtime.CallersFrames([]uintptr{r.PC})
		f, _ := fs.Next()
		entry.Caller = formatCaller(f.File, f.Line)
	}

	// Extract trace info from context (custom keys first, OTel span context as fallback)
	if traceID := obstrace.TraceIDFromContext(ctx); traceID != "" {
		entry.TraceID = traceID
	}
	if spanID := obstrace.SpanIDFromContext(ctx); spanID != "" {
		entry.SpanID = spanID
	}
	if entry.TraceID == "" || entry.SpanID == "" {
		if sc := oteltrace.SpanContextFromContext(ctx); sc.IsValid() {
			if entry.TraceID == "" {
				entry.TraceID = sc.TraceID().String()
			}
			if entry.SpanID == "" {
				entry.SpanID = sc.SpanID().String()
			}
		}
	}

	// Extract identity from context
	if identity := IdentityFromContext(ctx); identity != nil && !identity.IsEmpty() {
		entry.Identity = identity
	}

	// Process attributes
	attrs := make(map[string]any)

	// Add handler-level attrs first
	for _, a := range h.attrs {
		processAttr(a, attrs, &entry)
	}

	// Add record-level attrs
	r.Attrs(func(a slog.Attr) bool {
		processAttr(a, attrs, &entry)
		return true
	})

	// Set attributes if any non-special fields exist
	if len(attrs) > 0 {
		entry.Attributes = attrs
	}

	// Auto-capture stack trace on ERROR or higher
	if r.Level >= slog.LevelError && entry.StackTrace == "" {
		entry.StackTrace = captureStackTrace(2) // Skip: runtime.Callers, captureStackTrace; filtering handles log internals
	}

	// Marshal and write
	h.mu.Lock()
	defer h.mu.Unlock()

	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	_, err = h.writer.Write(data)
	return err
}

// WithAttrs returns a new Handler with the given attributes added
func (h *SchemaHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	newAttrs := make([]slog.Attr, len(h.attrs), len(h.attrs)+len(attrs))
	copy(newAttrs, h.attrs)
	newAttrs = append(newAttrs, attrs...)

	return &SchemaHandler{
		writer:  h.writer,
		opts:    h.opts,
		service: h.service,
		attrs:   newAttrs,
		groups:  h.groups,
	}
}

// WithGroup returns a new Handler with the given group appended to the receiver's groups
func (h *SchemaHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	newGroups := make([]string, len(h.groups), len(h.groups)+1)
	copy(newGroups, h.groups)
	newGroups = append(newGroups, name)

	return &SchemaHandler{
		writer:  h.writer,
		opts:    h.opts,
		service: h.service,
		attrs:   h.attrs,
		groups:  newGroups,
	}
}

// schemaEntry represents a structured log entry following the target schema
type schemaEntry struct {
	Timestamp  string         `json:"ts"`
	Severity   string         `json:"severity"`
	Service    string         `json:"service"`
	Caller     string         `json:"caller"`
	TraceID    string         `json:"trace_id"`
	SpanID     string         `json:"span_id"`
	Message    string         `json:"message"`
	Identity   *Identity      `json:"identity,omitempty"`
	Attributes map[string]any `json:"attributes,omitempty"`
	StackTrace string         `json:"stack_trace,omitempty"`
}

// processAttr processes a single attribute and adds it to the entry
func processAttr(a slog.Attr, attrs map[string]any, entry *schemaEntry) {
	if a.Equal(slog.Attr{}) {
		return
	}

	key := a.Key
	val := a.Value.Resolve()

	// Handle special fields
	switch key {
	case "trace_id":
		if s, ok := val.Any().(string); ok {
			entry.TraceID = s
		}
	case "span_id":
		if s, ok := val.Any().(string); ok {
			entry.SpanID = s
		}
	case "identity":
		if id, ok := val.Any().(*Identity); ok {
			entry.Identity = id
		}
	case "stack_trace", "stack":
		if s, ok := val.Any().(string); ok && s != "" {
			entry.StackTrace = s
		}
	case "error":
		// Handle error specially - convert to string and extract stack if available
		switch v := val.Any().(type) {
		case error:
			attrs[key] = v.Error()
			// Try to extract stack trace from error (pkg/errors, cockroachdb/errors, etc.)
			if entry.StackTrace == "" {
				if stackErr, ok := v.(interface{ StackTrace() string }); ok {
					entry.StackTrace = stackErr.StackTrace()
				} else if stackErr, ok := v.(interface{ Stack() []byte }); ok {
					entry.StackTrace = string(stackErr.Stack())
				} else if fmtErr, ok := v.(interface{ Format(s fmt.State, verb rune) }); ok {
					// pkg/errors implements Format with %+v for stack trace
					entry.StackTrace = fmt.Sprintf("%+v", fmtErr)
				}
			}
		case string:
			attrs[key] = v
		default:
			attrs[key] = val.Any()
		}
	default:
		// Put in attributes
		attrs[key] = resolveValue(val)
	}
}

// resolveValue converts slog.Value to a native Go type
func resolveValue(v slog.Value) any {
	switch v.Kind() {
	case slog.KindString:
		return v.String()
	case slog.KindInt64:
		return v.Int64()
	case slog.KindUint64:
		return v.Uint64()
	case slog.KindFloat64:
		return v.Float64()
	case slog.KindBool:
		return v.Bool()
	case slog.KindDuration:
		return v.Duration().String()
	case slog.KindTime:
		return v.Time().UTC().Format(time.RFC3339Nano)
	case slog.KindGroup:
		attrs := v.Group()
		m := make(map[string]any, len(attrs))
		for _, a := range attrs {
			m[a.Key] = resolveValue(a.Value.Resolve())
		}
		return m
	case slog.KindAny:
		return resolveAny(v.Any())
	default:
		return resolveAny(v.Any())
	}
}

// resolveAny renders errors as their message. Most error types marshal to an
// empty JSON object, which would erase the only useful part of the log line.
func resolveAny(v any) any {
	if err, ok := v.(error); ok {
		return err.Error()
	}
	return v
}

// levelToSeverity converts slog level to uppercase severity string
func levelToSeverity(level slog.Level) string {
	switch {
	case level < slog.LevelInfo:
		return "DEBUG"
	case level < slog.LevelWarn:
		return "INFO"
	case level < slog.LevelError:
		return "WARN"
	case level < slog.LevelError+4: // slog doesn't have FATAL, use ERROR+4
		return "ERROR"
	default:
		return "FATAL"
	}
}

// formatCaller formats file and line as "file:line"
func formatCaller(file string, line int) string {
	// Get just the filename, not the full path
	short := file
	for i := len(file) - 1; i > 0; i-- {
		if file[i] == '/' {
			short = file[i+1:]
			break
		}
	}
	return short + ":" + itoa(line)
}

// itoa converts int to string without importing strconv
func itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return itoa(i/10) + string(rune('0'+i%10))
}

// captureStackTrace captures the stack trace, skipping the specified number of frames
func captureStackTrace(skip int) string {
	const maxDepth = 32
	var pcs [maxDepth]uintptr
	n := runtime.Callers(skip, pcs[:])
	if n == 0 {
		return ""
	}

	frames := runtime.CallersFrames(pcs[:n])
	var sb strings.Builder
	for {
		frame, more := frames.Next()
		// Skip runtime, reflect, and log internals
		if strings.HasPrefix(frame.Function, "runtime.") ||
			strings.HasPrefix(frame.Function, "reflect.") ||
			strings.HasPrefix(frame.Function, "log/slog.") ||
			strings.Contains(frame.Function, "pkg/util/log.") {
			if !more {
				break
			}
			continue
		}
		fmt.Fprintf(&sb, "%s\n\t%s:%d\n", frame.Function, frame.File, frame.Line)
		if !more {
			break
		}
	}
	return sb.String()
}

// Custom log levels
const (
	LevelFatal = slog.Level(12) // ERROR + 4
)
