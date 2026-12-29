package enterprisereporter

import (
	"context"
	"log/slog"
	"strings"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"

	"github.com/langgenius/dify-enterprise/pkg/otel/common"
	"github.com/langgenius/dify-enterprise/pkg/otel/extensions/enterprise"
)

const (
	Name    = "enterprisereporter"
	Version = "dev"
)

func (mp *metricsProcessor) reportQueueSize(dataPoints pmetric.NumberDataPointSlice) error {
	len := dataPoints.Len()
	if len == 0 {
		return nil
	}

	for i := 0; i < dataPoints.Len(); i++ {
		dp := dataPoints.At(i)

		matches := mp.matchesLabelSelector(dp.Attributes(), map[string]string{common.SelfTelemetryLabelKey: common.SelfTelemetryLabelValue})
		if !matches {
			continue
		}
		exporter, exists := dp.Attributes().Get(common.MetricAttrExporter)
		if !exists {
			continue
		}
		if strings.Contains(exporter.Str(), string(common.SignalTypeTrace)) && mp.traceExtension != nil {
			mp.logger.Info("reporting queue size to trace extension", "queue size", dp.DoubleValue())
			mp.traceExtension.ReportQueueSize(int(dp.DoubleValue()))
		}
		if strings.Contains(exporter.Str(), string(common.SignalTypeMetric)) && mp.metricExtension != nil {
			mp.logger.Info("reporting queue size to metric extension", "queue size", dp.DoubleValue())
			mp.metricExtension.ReportQueueSize(int(dp.DoubleValue()))
		}
		if strings.HasSuffix(exporter.Str(), "/logs") && mp.logExtension != nil {
			mp.logger.Info("reporting queue size to log extension", "queue size", dp.DoubleValue())
			mp.logExtension.ReportQueueSize(int(dp.DoubleValue()))
		}
	}
	return nil
}

type metricsProcessor struct {
	config          *Config
	logger          *slog.Logger
	traceExtension  enterprise.EnterpriseExtension
	metricExtension enterprise.EnterpriseExtension
	logExtension    enterprise.EnterpriseExtension
}

func (mp *metricsProcessor) start(ctx context.Context, host component.Host) error {
	// Get the enterprise extension
	extensions := host.GetExtensions()

	traceExtension, exists := extensions[component.MustNewIDWithName(enterprise.Name, string(common.SignalTypeTrace))]
	if exists {
		mp.traceExtension = traceExtension.(enterprise.EnterpriseExtension)
	}
	metricExtension, exists := extensions[component.MustNewIDWithName(enterprise.Name, string(common.SignalTypeMetric))]
	if exists {
		mp.metricExtension = metricExtension.(enterprise.EnterpriseExtension)
	}
	logExtension, exists := extensions[component.MustNewIDWithName(enterprise.Name, string(common.SignalTypeLog))]
	if exists {
		mp.logExtension = logExtension.(enterprise.EnterpriseExtension)
	}
	return nil
}

func (mp *metricsProcessor) shutdown(ctx context.Context) error {
	return nil
}

// matchesLabelSelector checks if the attributes match the label selector
func (mp *metricsProcessor) matchesLabelSelector(attrs pcommon.Map, selector map[string]string) bool {
	if len(selector) == 0 {
		return true
	}

	for key, expectedValue := range selector {
		actualValue, exists := attrs.Get(key)
		if !exists || actualValue.Str() != expectedValue {
			return false
		}
	}
	return true
}

func (mp *metricsProcessor) processMetrics(ctx context.Context, md pmetric.Metrics) (pmetric.Metrics, error) {

	// Iterate through all metrics
	for i := 0; i < md.ResourceMetrics().Len(); i++ {
		rm := md.ResourceMetrics().At(i)

		for j := 0; j < rm.ScopeMetrics().Len(); j++ {
			sm := rm.ScopeMetrics().At(j)

			for k := 0; k < sm.Metrics().Len(); k++ {
				metric := sm.Metrics().At(k)

				// Extract gauge values
				if metric.Type() == pmetric.MetricTypeGauge {
					if metric.Name() == "otelcol_exporter_queue_size" {
						mp.reportQueueSize(metric.Gauge().DataPoints())
					}
				}
			}
		}
	}
	return md, nil
}
