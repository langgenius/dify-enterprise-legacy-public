package metrics

import (
	"context"
	"slices"
	"testing"

	"go.opentelemetry.io/contrib/exporters/autoexport"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestFallbackExporter(t *testing.T) {
	t.Run("none uses autoexport noop reader", func(t *testing.T) {
		t.Setenv("OTEL_METRICS_EXPORTER", "none")

		reader, err := autoexport.NewMetricReader(context.Background())
		if err != nil {
			t.Fatalf("NewMetricReader: %v", err)
		}
		if !autoexport.IsNoneMetricReader(reader) {
			t.Error("expected IsNoneMetricReader to be true when OTEL_METRICS_EXPORTER=none")
		}
	})

	t.Run("empty falls back to our noop reader", func(t *testing.T) {
		t.Setenv("OTEL_METRICS_EXPORTER", "")

		reader, err := autoexport.NewMetricReader(context.Background(),
			autoexport.WithFallbackMetricReader(func(ctx context.Context) (metric.Reader, error) {
				return noop, nil
			}),
		)
		if err != nil {
			t.Fatalf("NewMetricReader: %v", err)
		}
		if reader != noop {
			t.Error("expected fallback to return our noop reader")
		}
	})
}

// TestDurationHistogramView_NonMatchingInstrument confirms that the view is
// NOT applied to instruments with a different name (they retain SDK defaults).
func TestDurationHistogramView_NonMatchingInstrument(t *testing.T) {
	reader := metric.NewManualReader()
	mp := metric.NewMeterProvider(
		metric.WithReader(reader),
		metric.WithView(durationHistogramView("server.request.duration")),
	)
	t.Cleanup(func() { _ = mp.Shutdown(context.Background()) })

	hist, err := mp.Meter("test").Float64Histogram("other.metric")
	if err != nil {
		t.Fatal(err)
	}
	hist.Record(context.Background(), 0.042)

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	if len(rm.ScopeMetrics) == 0 || len(rm.ScopeMetrics[0].Metrics) == 0 {
		t.Fatal("expected at least one metric")
	}

	hd, ok := rm.ScopeMetrics[0].Metrics[0].Data.(metricdata.Histogram[float64])
	if !ok {
		t.Fatalf("expected Histogram data, got %T", rm.ScopeMetrics[0].Metrics[0].Data)
	}
	if slices.Equal(hd.DataPoints[0].Bounds, DurationBuckets) {
		t.Error("non-matching instrument should NOT use DurationBuckets; SDK defaults expected")
	}
}
