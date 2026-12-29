package server

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/app-runner-conf/v1"
	apprunner "github.com/langgenius/dify-enterprise/pkg/apprunner"
	"github.com/stretchr/testify/require"
)

const (
	testRunID          = "22222222-2222-4222-8222-222222222222"
	testConversationID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	testMessageID      = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newTestRunner(t *testing.T) *apprunner.Runner {
	t.Helper()
	runner, err := apprunner.NewDebugRunner(&conf.Server{
		Observability: &conf.Server_Observability{RuntimeSignalsEnabled: true},
	}, discardLogger())
	require.NoError(t, err)
	return runner.Runner
}

func newTestRunnerWithMetrics(t *testing.T) (*apprunner.Runner, *sdkmetric.ManualReader) {
	t.Helper()
	prev := otel.GetMeterProvider()
	t.Cleanup(func() { otel.SetMeterProvider(prev) })
	reader := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	return newTestRunner(t), reader
}

func deliveryOutcomes(t *testing.T, reader *sdkmetric.ManualReader) map[string]int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(context.Background(), &rm))
	counts := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "apprunner.delivery.total" {
				continue
			}
			sum, ok := m.Data.(metricdata.Sum[int64])
			require.True(t, ok)
			for _, dp := range sum.DataPoints {
				outcome, found := dp.Attributes.Value("delivery")
				require.True(t, found, "delivery metric must carry the delivery attribute")
				counts[outcome.AsString()] += dp.Value
			}
		}
	}
	return counts
}

func ttftObservationCount(t *testing.T, reader *sdkmetric.ManualReader) uint64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(context.Background(), &rm))
	var total uint64
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "apprunner.runtime.ttft" {
				continue
			}
			hist, ok := m.Data.(metricdata.Histogram[float64])
			require.True(t, ok)
			for _, dp := range hist.DataPoints {
				total += dp.Count
			}
		}
	}
	return total
}
