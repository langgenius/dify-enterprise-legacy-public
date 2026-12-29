package trace

import (
	"context"
	"net/http"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	obstrace "github.com/langgenius/dify-enterprise/pkg/observability/trace"
	"go.uber.org/zap"
)

func init() {
	caddy.RegisterModule(Middleware{})
	httpcaddyfile.RegisterHandlerDirective("dify_trace", parseCaddyfile)
}

// Context keys for trace propagation within Caddy
type contextKey string

const (
	TraceIDKey contextKey = "trace_id"
	SpanIDKey  contextKey = "span_id"
)

// Middleware is a Caddy handler that extracts or generates W3C trace context
type Middleware struct{}

func (Middleware) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.handlers.dify_trace",
		New: func() caddy.Module { return new(Middleware) },
	}
}

func (m *Middleware) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	var tc *obstrace.TraceContext

	// Try to extract traceparent from request header
	traceparent := r.Header.Get(obstrace.TraceparentHeader)
	if traceparent != "" {
		parsed, err := obstrace.ParseTraceparent(traceparent)
		if err == nil {
			tc = parsed
		}
	}

	// If no valid trace context, generate new one
	if tc == nil {
		tc = obstrace.NewTraceContext()
	}

	// Store trace IDs in request context
	ctx := r.Context()
	ctx = context.WithValue(ctx, TraceIDKey, tc.TraceID)
	ctx = context.WithValue(ctx, SpanIDKey, tc.SpanID)

	// Also store in log context for slog
	ctx = obstrace.WithTraceID(ctx, tc.TraceID)
	ctx = obstrace.WithSpanID(ctx, tc.SpanID)

	r = r.WithContext(ctx)

	// Set/update traceparent header for downstream propagation
	newTraceparent := obstrace.FormatTraceparent(tc)

	// ensure trace_id in access log
	if extra, ok := ctx.Value(caddyhttp.ExtraLogFieldsCtxKey).(*caddyhttp.ExtraLogFields); ok {
		extra.Add(zap.String("trace_id", tc.TraceID))
		extra.Add(zap.String("span_id", tc.SpanID))
	}

	r.Header.Set(obstrace.TraceparentHeader, newTraceparent)

	// Also set response header for client correlation
	w.Header().Set(obstrace.TraceparentHeader, newTraceparent)

	return next.ServeHTTP(w, r)
}

func (m *Middleware) UnmarshalCaddyfile(d *caddyfile.Dispenser) error {
	// No configuration needed
	d.Next()
	return nil
}

func parseCaddyfile(h httpcaddyfile.Helper) (caddyhttp.MiddlewareHandler, error) {
	m := new(Middleware)
	err := m.UnmarshalCaddyfile(h.Dispenser)
	return m, err
}

// GetTraceID retrieves trace_id from request context
func GetTraceID(r *http.Request) string {
	if v, ok := r.Context().Value(TraceIDKey).(string); ok {
		return v
	}
	return ""
}

// GetSpanID retrieves span_id from request context
func GetSpanID(r *http.Request) string {
	if v, ok := r.Context().Value(SpanIDKey).(string); ok {
		return v
	}
	return ""
}

var (
	_ caddyhttp.MiddlewareHandler = (*Middleware)(nil)
	_ caddyfile.Unmarshaler       = (*Middleware)(nil)
)
