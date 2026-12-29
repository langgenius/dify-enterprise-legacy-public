package metrics

import (
	"context"
)

type noopMetricsCollector struct {
}

func (c *noopMetricsCollector) Start(ctx context.Context) {
}

func (c *noopMetricsCollector) Stop(ctx context.Context) {
}
