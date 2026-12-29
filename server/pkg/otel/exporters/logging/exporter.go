package logging

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

const (
	Version = "dev"
)

type loggingExporter struct {
	logger *slog.Logger
}

func newLoggingExporter(logger *slog.Logger) *loggingExporter {
	return &loggingExporter{
		logger: logger,
	}
}

func (e *loggingExporter) start(ctx context.Context, host component.Host) error {
	e.logger.Info("Starting logging exporter")
	return nil
}

func (e *loggingExporter) shutdown(ctx context.Context) error {
	e.logger.Info("Shutting down logging exporter")
	return nil
}

func (e *loggingExporter) pushLogs(ctx context.Context, ld plog.Logs) error {
	resourceLogs := ld.ResourceLogs()
	for i := 0; i < resourceLogs.Len(); i++ {
		rl := resourceLogs.At(i)
		scopeLogs := rl.ScopeLogs()
		for j := 0; j < scopeLogs.Len(); j++ {
			sl := scopeLogs.At(j)
			logRecords := sl.LogRecords()
			slog.Info("Logs exported",
				"resource_logs_count", resourceLogs.Len(),
				"scope_logs_count", scopeLogs.Len(),
				"log_records_count", logRecords.Len(),
			)
		}
	}
	return nil
}

func (e *loggingExporter) pushTraces(ctx context.Context, td ptrace.Traces) error {
	resourceSpans := td.ResourceSpans()
	spanCount := 0
	for i := 0; i < resourceSpans.Len(); i++ {
		rs := resourceSpans.At(i)
		scopeSpans := rs.ScopeSpans()
		for j := 0; j < scopeSpans.Len(); j++ {
			ss := scopeSpans.At(j)
			spanCount += ss.Spans().Len()
		}
	}
	slog.Info("Traces exported",
		"resource_spans_count", resourceSpans.Len(),
		"spans_count", spanCount,
	)
	return nil
}

func (e *loggingExporter) pushMetrics(ctx context.Context, md pmetric.Metrics) error {
	resourceMetrics := md.ResourceMetrics()
	metricCount := 0
	dataPointCount := 0
	for i := 0; i < resourceMetrics.Len(); i++ {
		rm := resourceMetrics.At(i)
		scopeMetrics := rm.ScopeMetrics()
		for j := 0; j < scopeMetrics.Len(); j++ {
			sm := scopeMetrics.At(j)
			metrics := sm.Metrics()
			metricCount += metrics.Len()
			for k := 0; k < metrics.Len(); k++ {
				metric := metrics.At(k)
				switch metric.Type() {
				case pmetric.MetricTypeGauge:
					dataPointCount += metric.Gauge().DataPoints().Len()
				case pmetric.MetricTypeSum:
					dataPointCount += metric.Sum().DataPoints().Len()
				case pmetric.MetricTypeHistogram:
					dataPointCount += metric.Histogram().DataPoints().Len()
				case pmetric.MetricTypeExponentialHistogram:
					dataPointCount += metric.ExponentialHistogram().DataPoints().Len()
				case pmetric.MetricTypeSummary:
					dataPointCount += metric.Summary().DataPoints().Len()
				}
			}
		}
	}
	slog.Info("Metrics exported",
		"resource_metrics_count", resourceMetrics.Len(),
		"metrics_count", metricCount,
		"data_points_count", dataPointCount,
	)
	return nil
}
