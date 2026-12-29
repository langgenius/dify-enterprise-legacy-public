package metrics

import (
	"context"

	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

var (
	noop metric.Reader = &noopReader{
		ManualReader: metric.NewManualReader(),
	}
)

type noopReader struct {
	*metric.ManualReader
}

func (n *noopReader) Collect(ctx context.Context, rm *metricdata.ResourceMetrics) error {
	return nil
}

// Shutdown implements metric.Reader.
func (n *noopReader) Shutdown(context.Context) error {
	return nil
}
