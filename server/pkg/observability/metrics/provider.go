package metrics

import (
	"context"
	"fmt"

	"go.opentelemetry.io/contrib/exporters/autoexport"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
)

// NewProvider creates a MeterProvider using OTLP exporter configuration from env.
func NewProvider(res *resource.Resource) (*metric.MeterProvider, error) {
	ctx := context.TODO()
	var (
		reader metric.Reader
		err    error
	)
	reader, err = autoexport.NewMetricReader(ctx, autoexport.WithFallbackMetricReader(
		func(ctx context.Context) (metric.Reader, error) {
			return noop, nil
		},
	))
	if err != nil {
		return nil, fmt.Errorf("observability/metrics: create exporter: %w", err)
	}

	return metric.NewMeterProvider(
		metric.WithReader(reader),
		metric.WithResource(res),
		metric.WithView(durationHistogramView("server.request.duration")),
	), nil
}

// DurationBuckets defines histogram bucket boundaries (in seconds) for HTTP/gRPC
// request duration. Matches the classic Prometheus client_golang defaults.
var DurationBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

func durationHistogramView(instrument string) metric.View {
	return metric.NewView(
		metric.Instrument{Name: instrument},
		metric.Stream{
			Aggregation: metric.AggregationExplicitBucketHistogram{
				Boundaries: DurationBuckets,
			},
		},
	)
}
