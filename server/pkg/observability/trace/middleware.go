package trace

import (
	"context"
	"encoding/hex"
	"strings"

	"github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/transport"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	oteltrace "go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/metadata"
)

const tracerName = "enterprise/server"

// Middleware creates OTel spans for each request and bridges the span
// context into the trace_id/span_id context keys used by the log handler.
func Middleware() middleware.Middleware {
	tracer := otel.Tracer(tracerName)
	propagator := otel.GetTextMapPropagator()

	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req any) (any, error) {
			var operation string
			if tr, ok := transport.FromServerContext(ctx); ok {
				operation = tr.Operation()
				ctx = propagator.Extract(ctx, transportHeaderCarrier{header: tr.RequestHeader()})
			}

			if operation == "" {
				operation = "unknown"
			}

			ctx, span := tracer.Start(ctx, operation, oteltrace.WithSpanKind(oteltrace.SpanKindServer))
			defer span.End()

			ctx = bridgeSpanToContext(ctx, span)

			reply, err := handler(ctx, req)
			if err != nil {
				span.SetStatus(codes.Error, err.Error())
				span.RecordError(err)
			}
			return reply, err
		}
	}
}

// ClientMiddleware propagates OTel trace context to outgoing Kratos client requests.
func ClientMiddleware() middleware.Middleware {
	propagator := otel.GetTextMapPropagator()

	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req any) (any, error) {
			if tr, ok := transport.FromClientContext(ctx); ok {
				propagator.Inject(ctx, transportHeaderCarrier{header: tr.RequestHeader()})
			}
			return handler(ctx, req)
		}
	}
}

// ExtractTraceFromGRPCMetadata extracts trace context from gRPC metadata.
func ExtractTraceFromGRPCMetadata(ctx context.Context) (string, string) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return "", ""
	}

	values := md.Get(TraceparentHeader)
	if len(values) == 0 {
		values = md.Get(strings.ToLower(TraceparentHeader))
	}
	if len(values) == 0 {
		return "", ""
	}

	tc, err := ParseTraceparent(values[0])
	if err != nil {
		return "", ""
	}

	return tc.TraceID, tc.SpanID
}

// InjectTraceToGRPCMetadata injects OTel trace context into gRPC outgoing metadata.
func InjectTraceToGRPCMetadata(ctx context.Context) context.Context {
	sc := oteltrace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return ctx
	}

	traceparent := FormatTraceparent(&TraceContext{
		TraceID: sc.TraceID().String(),
		SpanID:  sc.SpanID().String(),
		Sampled: sc.IsSampled(),
	})

	md, ok := metadata.FromOutgoingContext(ctx)
	if !ok {
		md = metadata.New(nil)
	} else {
		md = md.Copy()
	}
	md.Set(TraceparentHeader, traceparent)

	return metadata.NewOutgoingContext(ctx, md)
}

func bridgeSpanToContext(ctx context.Context, span oteltrace.Span) context.Context {
	sc := span.SpanContext()
	if sc.IsValid() {
		ctx = WithTraceID(ctx, sc.TraceID().String())
		ctx = WithSpanID(ctx, sc.SpanID().String())
		return ctx
	}

	// Fallback for noop tracer providers: preserve extracted remote trace context
	// when available, otherwise generate IDs to keep log correlation usable.
	if rsc := oteltrace.SpanContextFromContext(ctx); rsc.IsValid() {
		ctx = WithTraceID(ctx, rsc.TraceID().String())
		ctx = WithSpanID(ctx, GenerateSpanID())
		return ctx
	}
	ctx = WithTraceID(ctx, GenerateTraceID())
	ctx = WithSpanID(ctx, GenerateSpanID())
	return ctx
}

type transportHeaderCarrier struct {
	header transport.Header
}

func (c transportHeaderCarrier) Get(key string) string {
	return c.header.Get(key)
}

func (c transportHeaderCarrier) Set(key, value string) {
	c.header.Set(key, value)
}

func (c transportHeaderCarrier) Keys() []string {
	return c.header.Keys()
}

// SpanContextFromCustomTrace converts custom trace_id/span_id strings to an OTel SpanContext.
func SpanContextFromCustomTrace(traceID, spanID string) oteltrace.SpanContext {
	var tid oteltrace.TraceID
	var sid oteltrace.SpanID

	if b, err := hex.DecodeString(traceID); err == nil && len(b) == 16 {
		copy(tid[:], b)
	}
	if b, err := hex.DecodeString(spanID); err == nil && len(b) == 8 {
		copy(sid[:], b)
	}

	return oteltrace.NewSpanContext(oteltrace.SpanContextConfig{
		TraceID:    tid,
		SpanID:     sid,
		TraceFlags: oteltrace.FlagsSampled,
		Remote:     true,
	})
}
