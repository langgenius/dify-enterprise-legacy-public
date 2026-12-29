package worker

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
)

func startRuntimeSpan(
	ctx context.Context,
	enabled bool,
	name string,
	options ...trace.SpanStartOption,
) (context.Context, trace.Span) {
	if !enabled {
		return ctx, trace.SpanFromContext(context.Background())
	}
	return otel.Tracer(tracerScope).Start(ctx, name, options...)
}
