package trace

import (
	"context"
	"fmt"

	"go.opentelemetry.io/contrib/exporters/autoexport"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// NewProvider creates a TracerProvider using OTLP exporter configuration from env.
func NewProvider(res *resource.Resource) (*sdktrace.TracerProvider, error) {
	exporter, err := autoexport.NewSpanExporter(
		context.Background(),
		autoexport.WithFallbackSpanExporter(
			func(_ context.Context) (sdktrace.SpanExporter, error) {
				return noop, nil
			},
		),
	)
	if err != nil {
		return nil, fmt.Errorf("observability/trace: create exporter: %w", err)
	}

	return sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(res),
	), nil
}
