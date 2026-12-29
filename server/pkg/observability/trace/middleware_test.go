package trace

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/go-kratos/kratos/v3/transport"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	oteltrace "go.opentelemetry.io/otel/trace"
)

// mockTransporter implements transport.Transporter for middleware tests.
type mockTransporter struct {
	kind          transport.Kind
	operation     string
	requestHeader transport.Header
	replyHeader   transport.Header
}

func (m *mockTransporter) Kind() transport.Kind            { return m.kind }
func (m *mockTransporter) Endpoint() string                { return "test://local" }
func (m *mockTransporter) Operation() string               { return m.operation }
func (m *mockTransporter) RequestHeader() transport.Header { return m.requestHeader }
func (m *mockTransporter) ReplyHeader() transport.Header   { return m.replyHeader }

// stringMapHeader is a minimal transport.Header backed by a map.
type stringMapHeader map[string]string

func (h stringMapHeader) Get(key string) string { return h[strings.ToLower(key)] }

func (h stringMapHeader) Set(key, value string) { h[strings.ToLower(key)] = value }

func (h stringMapHeader) Add(key, value string) { h.Set(key, value) }

func (h stringMapHeader) Keys() []string {
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	return keys
}

func (h stringMapHeader) Values(key string) []string {
	if v := h.Get(key); v != "" {
		return []string{v}
	}
	return nil
}

func TestMiddleware_IncomingTraceparentBridgesToContext(t *testing.T) {
	sr := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
	otel.SetTracerProvider(tp)
	t.Cleanup(func() {
		_ = tp.Shutdown(context.Background())
	})

	prevProp := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}))
	t.Cleanup(func() { otel.SetTextMapPropagator(prevProp) })

	const wantTraceID = "4bf92f3577b34da6a3ce929d0e0e4736"
	hdr := stringMapHeader{}
	hdr.Set("traceparent", "00-"+wantTraceID+"-00f067aa0ba902b7-01")

	tr := &mockTransporter{
		kind:          transport.KindHTTP,
		operation:     "/api.Test/Op",
		requestHeader: hdr,
	}
	ctx := transport.NewServerContext(context.Background(), tr)

	var gotTraceID string
	mw := Middleware()
	h := mw(func(ctx context.Context, req any) (any, error) {
		gotTraceID = TraceIDFromContext(ctx)
		if gotTraceID == "" {
			t.Error("TraceIDFromContext: empty")
		}
		if SpanIDFromContext(ctx) == "" {
			t.Error("SpanIDFromContext: empty")
		}
		return "ok", nil
	})

	reply, err := h(ctx, struct{}{})
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	if reply != "ok" {
		t.Fatalf("reply = %v", reply)
	}
	if gotTraceID != wantTraceID {
		t.Errorf("TraceIDFromContext = %q, want %q", gotTraceID, wantTraceID)
	}
}

func TestMiddleware_HandlerErrorMarksSpanError(t *testing.T) {
	sr := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	prevProp := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTextMapPropagator(prevProp) })

	tr := &mockTransporter{
		kind:          transport.KindGRPC,
		operation:     "/svc.Method",
		requestHeader: stringMapHeader{},
	}
	ctx := transport.NewServerContext(context.Background(), tr)

	mw := Middleware()
	h := mw(func(ctx context.Context, req any) (any, error) {
		return nil, errors.New("handler failed")
	})

	_, err := h(ctx, nil)
	if err == nil {
		t.Fatal("expected error")
	}

	spans := sr.Ended()
	if len(spans) != 1 {
		t.Fatalf("ended spans = %d, want 1", len(spans))
	}
	if spans[0].Status().Code != codes.Error {
		t.Errorf("span status = %v, want Error", spans[0].Status().Code)
	}
}

func TestClientMiddleware_InjectsTraceparent(t *testing.T) {
	sr := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	prevProp := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}))
	t.Cleanup(func() { otel.SetTextMapPropagator(prevProp) })

	ctx, span := tp.Tracer("test").Start(context.Background(), "client-op")
	defer span.End()

	outHdr := stringMapHeader{}
	tr := &mockTransporter{
		kind:          transport.KindHTTP,
		operation:     "POST",
		requestHeader: outHdr,
	}
	ctx = transport.NewClientContext(ctx, tr)

	mw := ClientMiddleware()
	h := mw(func(ctx context.Context, req any) (any, error) {
		return nil, nil
	})
	if _, err := h(ctx, nil); err != nil {
		t.Fatal(err)
	}

	v := outHdr.Get("traceparent")
	if v == "" {
		t.Fatal("expected traceparent header to be injected")
	}
	if _, err := ParseTraceparent(v); err != nil {
		t.Fatalf("injected traceparent invalid: %v", err)
	}
}

func TestMiddleware_NoopTracer_FallbackGeneratesTraceID(t *testing.T) {
	prevTP := otel.GetTracerProvider()
	otel.SetTracerProvider(oteltrace.NewNoopTracerProvider())
	t.Cleanup(func() { otel.SetTracerProvider(prevTP) })

	prevProp := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}))
	t.Cleanup(func() { otel.SetTextMapPropagator(prevProp) })

	tr := &mockTransporter{
		kind:          transport.KindHTTP,
		operation:     "/noop/fallback",
		requestHeader: stringMapHeader{},
	}
	ctx := transport.NewServerContext(context.Background(), tr)

	mw := Middleware()
	h := mw(func(ctx context.Context, req any) (any, error) {
		if TraceIDFromContext(ctx) == "" {
			t.Fatal("expected trace_id in context")
		}
		if SpanIDFromContext(ctx) == "" {
			t.Fatal("expected span_id in context")
		}
		return nil, nil
	})
	if _, err := h(ctx, nil); err != nil {
		t.Fatal(err)
	}
}
