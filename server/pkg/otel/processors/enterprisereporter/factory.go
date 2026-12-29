package enterprisereporter

import (
	"context"
	"fmt"

	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/processor"
	"go.opentelemetry.io/collector/processor/processorhelper"
)

const (
	TypeStr   = "enterprisereporter"
	stability = component.StabilityLevelDevelopment
)

// NewFactory creates a factory for the enterprise reporter processor
func NewFactory() processor.Factory {
	return processor.NewFactory(
		component.MustNewType(TypeStr),
		createDefaultConfig,
		processor.WithMetrics(createMetricsProcessor, stability),
	)
}

func createMetricsProcessor(
	ctx context.Context,
	set processor.Settings,
	cfg component.Config,
	nextConsumer consumer.Metrics,
) (processor.Metrics, error) {
	processorConfig, ok := cfg.(*Config)
	if !ok {
		return nil, fmt.Errorf("invalid config type: %T", cfg)
	}

	mp := &metricsProcessor{
		config: processorConfig,
		logger: bootstrap.NewLogger(
			bootstrap.NewServiceInfo(Name, Version),
		),
	}

	return processorhelper.NewMetrics(
		ctx,
		set,
		cfg,
		nextConsumer,
		mp.processMetrics,
		processorhelper.WithCapabilities(consumer.Capabilities{MutatesData: false}),
		processorhelper.WithStart(mp.start),
		processorhelper.WithShutdown(mp.shutdown),
	)
}
