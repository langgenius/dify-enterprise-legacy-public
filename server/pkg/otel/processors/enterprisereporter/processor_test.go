package enterprisereporter

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	utilLog "github.com/langgenius/dify-enterprise/pkg/util/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/pdata/pmetric"
)

// MockEnterpriseExtension is a mock implementation of EnterpriseExtension
type MockEnterpriseExtension struct {
	mock.Mock
}

func (m *MockEnterpriseExtension) Start(ctx context.Context, host component.Host) error {
	args := m.Called(ctx, host)
	return args.Error(0)
}

func (m *MockEnterpriseExtension) Shutdown(ctx context.Context) error {
	args := m.Called(ctx)
	return args.Error(0)
}

func (m *MockEnterpriseExtension) ReportDataTransferred(dataTransferred int64) error {
	args := m.Called(dataTransferred)
	return args.Error(0)
}

func (m *MockEnterpriseExtension) ReportError(path string, statusCode int, body string) error {
	args := m.Called(path, statusCode, body)
	return args.Error(0)
}

func (m *MockEnterpriseExtension) ReportQueueSize(size int) error {
	args := m.Called(size)
	return args.Error(0)
}

func (m *MockEnterpriseExtension) GetLogger() *slog.Logger {
	return utilLog.NewLogger()
}

// parsePrometheusMetrics parses simple Prometheus text format and creates pmetric.Metrics
// Format: metric_name{label1="value1",label2="value2"} value
func parsePrometheusMetrics(metricsText string) pmetric.Metrics {
	md := pmetric.NewMetrics()
	rm := md.ResourceMetrics().AppendEmpty()
	sm := rm.ScopeMetrics().AppendEmpty()

	lines := strings.SplitSeq(strings.TrimSpace(metricsText), "\n")
	for line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// Parse: metric_name{labels} value
		parts := strings.SplitN(line, "{", 2)
		if len(parts) != 2 {
			continue
		}

		metricName := strings.TrimSpace(parts[0])
		rest := parts[1]

		// Split labels and value
		labelsPart := strings.SplitN(rest, "}", 2)
		if len(labelsPart) != 2 {
			continue
		}

		labels := parseLabels(labelsPart[0])
		valueStr := strings.TrimSpace(labelsPart[1])

		var value float64
		if _, err := fmt.Sscanf(valueStr, "%f", &value); err != nil {
			continue
		}

		// Create metric
		metric := sm.Metrics().AppendEmpty()
		metric.SetName(metricName)
		gauge := metric.SetEmptyGauge()
		dp := gauge.DataPoints().AppendEmpty()
		dp.SetDoubleValue(value)

		// Set attributes
		for k, v := range labels {
			dp.Attributes().PutStr(k, v)
		}
	}

	return md
}

// parseLabels parses Prometheus label string: key1="value1",key2="value2"
func parseLabels(labelsStr string) map[string]string {
	labels := make(map[string]string)
	pairs := strings.SplitSeq(labelsStr, ",")

	for pair := range pairs {
		kv := strings.SplitN(pair, "=", 2)
		if len(kv) == 2 {
			key := strings.TrimSpace(kv[0])
			value := strings.Trim(strings.TrimSpace(kv[1]), "\"")
			labels[key] = value
		}
	}

	return labels
}

func TestProcessMetrics(t *testing.T) {
	const metricsText = `
otelcol_exporter_queue_size{collector_name="dify-enterprise-collector",data_type="metrics",exporter="otlp_grpc/metrics"} 11
otelcol_exporter_queue_size{collector_name="dify-enterprise-collector",data_type="traces",exporter="otlp_grpc/traces"} 22
	`

	// Create mock extensions
	mockTraceExt := &MockEnterpriseExtension{}
	mockMetricExt := &MockEnterpriseExtension{}

	// Setup expectations with exact values
	mockTraceExt.On("ReportQueueSize", 22).Return(nil)
	mockMetricExt.On("ReportQueueSize", 11).Return(nil)

	// Create processor with mocks
	mp := &metricsProcessor{
		config:          &Config{},
		logger:          utilLog.NewLogger(),
		traceExtension:  mockTraceExt,
		metricExtension: mockMetricExt,
	}

	// Parse metrics from text
	md := parsePrometheusMetrics(metricsText)

	// Process metrics
	resultMd, err := mp.processMetrics(context.Background(), md)

	// Assertions
	assert.NoError(t, err)
	assert.NotNil(t, resultMd)

	// Verify exact parameter values
	mockTraceExt.AssertCalled(t, "ReportQueueSize", 22)
	mockMetricExt.AssertCalled(t, "ReportQueueSize", 11)

	// Verify called exactly once with correct value
	assert.Equal(t, 1, len(mockTraceExt.Calls))
	assert.Equal(t, 22, mockTraceExt.Calls[0].Arguments.Get(0))

	assert.Equal(t, 1, len(mockMetricExt.Calls))
	assert.Equal(t, 11, mockMetricExt.Calls[0].Arguments.Get(0))
}

func TestProcessMetrics_TraceOnly(t *testing.T) {
	const metricsText = `
otelcol_exporter_queue_size{collector_name="dify-enterprise-collector",exporter="otlp_grpc/traces"} 100
	`

	mockTraceExt := &MockEnterpriseExtension{}
	mockTraceExt.On("ReportQueueSize", 100).Return(nil)

	mp := &metricsProcessor{
		config:         &Config{},
		logger:         utilLog.NewLogger(),
		traceExtension: mockTraceExt,
	}

	md := parsePrometheusMetrics(metricsText)
	resultMd, err := mp.processMetrics(context.Background(), md)

	assert.NoError(t, err)
	assert.NotNil(t, resultMd)

	// Verify exact parameter value
	mockTraceExt.AssertCalled(t, "ReportQueueSize", 100)
	assert.Equal(t, 1, len(mockTraceExt.Calls))
	assert.Equal(t, 100, mockTraceExt.Calls[0].Arguments.Get(0))
}

func TestProcessMetrics_MetricOnly(t *testing.T) {
	const metricsText = `
otelcol_exporter_queue_size{collector_name="dify-enterprise-collector",exporter="otlp_grpc/metrics"} 200
	`

	mockMetricExt := &MockEnterpriseExtension{}
	mockMetricExt.On("ReportQueueSize", 200).Return(nil)

	mp := &metricsProcessor{
		config:          &Config{},
		logger:          utilLog.NewLogger(),
		metricExtension: mockMetricExt,
	}

	md := parsePrometheusMetrics(metricsText)
	resultMd, err := mp.processMetrics(context.Background(), md)

	assert.NoError(t, err)
	assert.NotNil(t, resultMd)

	// Verify exact parameter value
	mockMetricExt.AssertCalled(t, "ReportQueueSize", 200)
	assert.Equal(t, 1, len(mockMetricExt.Calls))
	assert.Equal(t, 200, mockMetricExt.Calls[0].Arguments.Get(0))
}

func TestProcessMetrics_NoMatchingLabels(t *testing.T) {
	const metricsText = `
otelcol_exporter_queue_size{collector_name="other-collector",exporter="otlp_grpc/traces"} 50
	`

	mockTraceExt := &MockEnterpriseExtension{}

	mp := &metricsProcessor{
		config:         &Config{},
		logger:         utilLog.NewLogger(),
		traceExtension: mockTraceExt,
	}

	md := parsePrometheusMetrics(metricsText)
	resultMd, err := mp.processMetrics(context.Background(), md)

	assert.NoError(t, err)
	assert.NotNil(t, resultMd)

	// Should not be called because collector_name doesn't match
	mockTraceExt.AssertNotCalled(t, "ReportQueueSize")
	assert.Equal(t, 0, len(mockTraceExt.Calls))
}

func TestProcessMetrics_DifferentMetricName(t *testing.T) {
	const metricsText = `
otelcol_exporter_sent_spans{collector_name="dify-enterprise-collector",exporter="otlp_grpc/traces"} 100
	`

	mockTraceExt := &MockEnterpriseExtension{}

	mp := &metricsProcessor{
		config:         &Config{},
		logger:         utilLog.NewLogger(),
		traceExtension: mockTraceExt,
	}

	md := parsePrometheusMetrics(metricsText)
	resultMd, err := mp.processMetrics(context.Background(), md)

	assert.NoError(t, err)
	assert.NotNil(t, resultMd)

	// Should not be called because metric name is different
	mockTraceExt.AssertNotCalled(t, "ReportQueueSize")
	assert.Equal(t, 0, len(mockTraceExt.Calls))
}

func TestProcessMetrics_MultipleValues(t *testing.T) {
	const metricsText = `
otelcol_exporter_queue_size{collector_name="dify-enterprise-collector",exporter="otlp_grpc/traces"} 10
otelcol_exporter_queue_size{collector_name="dify-enterprise-collector",exporter="otlp_grpc/traces"} 20
otelcol_exporter_queue_size{collector_name="dify-enterprise-collector",exporter="otlp_grpc/metrics"} 30
otelcol_exporter_queue_size{collector_name="dify-enterprise-collector",exporter="otlp_grpc/metrics"} 40
	`

	mockTraceExt := &MockEnterpriseExtension{}
	mockMetricExt := &MockEnterpriseExtension{}

	mockTraceExt.On("ReportQueueSize", 10).Return(nil)
	mockTraceExt.On("ReportQueueSize", 20).Return(nil)
	mockMetricExt.On("ReportQueueSize", 30).Return(nil)
	mockMetricExt.On("ReportQueueSize", 40).Return(nil)

	mp := &metricsProcessor{
		config:          &Config{},
		logger:          utilLog.NewLogger(),
		traceExtension:  mockTraceExt,
		metricExtension: mockMetricExt,
	}

	md := parsePrometheusMetrics(metricsText)
	resultMd, err := mp.processMetrics(context.Background(), md)

	assert.NoError(t, err)
	assert.NotNil(t, resultMd)

	// Verify trace extension received 10 and 20
	assert.Equal(t, 2, len(mockTraceExt.Calls))
	assert.Equal(t, 10, mockTraceExt.Calls[0].Arguments.Get(0))
	assert.Equal(t, 20, mockTraceExt.Calls[1].Arguments.Get(0))

	// Verify metric extension received 30 and 40
	assert.Equal(t, 2, len(mockMetricExt.Calls))
	assert.Equal(t, 30, mockMetricExt.Calls[0].Arguments.Get(0))
	assert.Equal(t, 40, mockMetricExt.Calls[1].Arguments.Get(0))
}

func TestProcessMetrics_LogExporterOnly(t *testing.T) {
	const metricsText = `
otelcol_exporter_queue_size{collector_name="dify-enterprise-collector",exporter="otlp_grpc/logs"} 45
otelcol_exporter_queue_size{collector_name="dify-enterprise-collector",exporter="difyeeapprunnerlog"} 99
	`

	mockLogExt := &MockEnterpriseExtension{}
	mockLogExt.On("ReportQueueSize", 45).Return(nil)

	mp := &metricsProcessor{
		config:       &Config{},
		logger:       utilLog.NewLogger(),
		logExtension: mockLogExt,
	}

	md := parsePrometheusMetrics(metricsText)
	resultMd, err := mp.processMetrics(context.Background(), md)

	assert.NoError(t, err)
	assert.NotNil(t, resultMd)

	mockLogExt.AssertCalled(t, "ReportQueueSize", 45)
	assert.Equal(t, 1, len(mockLogExt.Calls))
}
