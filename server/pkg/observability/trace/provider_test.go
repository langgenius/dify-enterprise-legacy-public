package trace

import (
	"context"
	"testing"

	"go.opentelemetry.io/contrib/exporters/autoexport"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func TestFallbackExporter(t *testing.T) {
	t.Run("none uses autoexport noop exporter", func(t *testing.T) {
		t.Setenv("OTEL_TRACES_EXPORTER", "none")

		exporter, err := autoexport.NewSpanExporter(context.Background())
		if err != nil {
			t.Fatalf("NewSpanExporter: %v", err)
		}
		if !autoexport.IsNoneSpanExporter(exporter) {
			t.Error("expected IsNoneSpanExporter to be true when OTEL_TRACES_EXPORTER=none")
		}
	})

	t.Run("empty falls back to our noop exporter", func(t *testing.T) {
		t.Setenv("OTEL_TRACES_EXPORTER", "")

		exporter, err := autoexport.NewSpanExporter(context.Background(),
			autoexport.WithFallbackSpanExporter(func(_ context.Context) (sdktrace.SpanExporter, error) {
				return noop, nil
			}),
		)
		if err != nil {
			t.Fatalf("NewSpanExporter: %v", err)
		}
		if exporter != noop {
			t.Error("expected fallback to return our noop exporter")
		}
	})
}
