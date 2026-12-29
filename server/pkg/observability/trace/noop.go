package trace

import (
	"context"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

var (
	noop sdktrace.SpanExporter = &noopSpanExporter{}
)

type noopSpanExporter struct {
}

// ExportSpans implements trace.SpanExporter.
func (n *noopSpanExporter) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	return nil
}

// Shutdown implements trace.SpanExporter.
func (n *noopSpanExporter) Shutdown(ctx context.Context) error {
	return nil
}
