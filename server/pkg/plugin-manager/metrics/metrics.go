package metrics

import (
	"context"

	"github.com/google/wire"
)

var (
	ProviderSet = wire.NewSet(
		NewMetricQuerier, NewMetricsStore, NewNodeMetricsCollector, NewMetricsServer,
	)
)

type MetricsServer struct {
	collector MetricsCollector
	querier   MetricQuerier
}

func NewMetricsServer(collector MetricsCollector, querier MetricQuerier) *MetricsServer {
	return &MetricsServer{
		collector: collector,
		querier:   querier,
	}
}

func (s *MetricsServer) Start(ctx context.Context) error {
	s.collector.Start(ctx)
	return nil
}

func (s *MetricsServer) Stop(ctx context.Context) error {
	s.collector.Stop(ctx)
	return nil
}
