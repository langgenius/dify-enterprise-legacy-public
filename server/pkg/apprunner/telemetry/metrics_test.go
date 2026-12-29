package telemetry

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
)

type fakeRegistry struct {
	mu       sync.RWMutex
	inflight map[string]int
	states   DeploymentStateCounts
}

func newFakeRegistry() *fakeRegistry {
	return &fakeRegistry{
		inflight: make(map[string]int),
	}
}

func (f *fakeRegistry) StateCounts() DeploymentStateCounts {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.states
}

func (f *fakeRegistry) TotalInflight() int {
	f.mu.RLock()
	defer f.mu.RUnlock()
	total := 0
	for _, v := range f.inflight {
		total += v
	}
	return total
}

func (f *fakeRegistry) addInflight(revisionID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inflight[revisionID]++
}

type fakeWorkers struct {
	total   int
	running int
	failed  int
	active  int
	depth   int
	cap     int
}

func (f fakeWorkers) WorkerCount() int        { return f.total }
func (f fakeWorkers) RunningWorkerCount() int { return f.running }
func (f fakeWorkers) FailedWorkerCount() int  { return f.failed }
func (f fakeWorkers) ActiveTaskCount() int    { return f.active }
func (f fakeWorkers) QueueDepth() int         { return f.depth }
func (f fakeWorkers) QueueCapacity() int      { return f.cap }

func newTestMetrics(t *testing.T) (*Metrics, *sdkmetric.ManualReader) {
	t.Helper()

	prev := otel.GetMeterProvider()
	t.Cleanup(func() { otel.SetMeterProvider(prev) })

	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	otel.SetMeterProvider(mp)

	metrics, err := NewMetrics(newFakeRegistry(), nil, MetricsOptions{RuntimeSignalsEnabled: true})
	require.NoError(t, err)
	return metrics, reader
}

func collectMetrics(t *testing.T, reader *sdkmetric.ManualReader) metricdata.ResourceMetrics {
	t.Helper()
	var rm metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(context.Background(), &rm))
	return rm
}

func findMetric(rm metricdata.ResourceMetrics, name string) (metricdata.Metrics, bool) {
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == name {
				return m, true
			}
		}
	}
	return metricdata.Metrics{}, false
}

func TestObserveRequestRecordsCountAndDuration(t *testing.T) {
	metrics, reader := newTestMetrics(t)

	metrics.ObserveRequest(context.Background(), "/v1/workflows/run", "POST", 200, 1500*time.Millisecond, "streaming")

	rm := collectMetrics(t, reader)

	count, ok := findMetric(rm, "server.request.count")
	require.True(t, ok, "server.request.count must be emitted")
	sum, ok := count.Data.(metricdata.Sum[int64])
	require.True(t, ok)
	require.Len(t, sum.DataPoints, 1)
	require.Equal(t, int64(1), sum.DataPoints[0].Value)

	duration, ok := findMetric(rm, "server.request.duration")
	require.True(t, ok, "server.request.duration must be emitted")
	hist, ok := duration.Data.(metricdata.Histogram[float64])
	require.True(t, ok)
	require.Len(t, hist.DataPoints, 1)
	require.Equal(t, uint64(1), hist.DataPoints[0].Count)

	mode, found := hist.DataPoints[0].Attributes.Value("response_mode")
	require.True(t, found)
	require.Equal(t, "streaming", mode.AsString())
}

func TestRuntimeSignalsAreDisabledByDefault(t *testing.T) {
	prev := otel.GetMeterProvider()
	t.Cleanup(func() { otel.SetMeterProvider(prev) })
	reader := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	metrics, err := NewMetrics(newFakeRegistry(), nil, MetricsOptions{})
	require.NoError(t, err)

	metrics.ObserveRequest(t.Context(), "/v1/workflows/run", "POST", 200, time.Second, "blocking")
	metrics.ObserveWorkflowRun(t.Context(), WorkflowRunEvent{Status: "succeeded"})
	rm := collectMetrics(t, reader)
	_, runtimeFound := findMetric(rm, "server.request.count")
	require.False(t, runtimeFound)
	_, businessFound := findMetric(rm, "dify.requests.total")
	require.True(t, businessFound)
}

func TestDifyHistogramsUsePythonOTelDefaultBuckets(t *testing.T) {
	metrics, reader := newTestMetrics(t)
	ttft := 0.25
	metrics.ObserveWorkflowRun(t.Context(), WorkflowRunEvent{DurationSeconds: 1})
	metrics.ObserveNodeExecution(t.Context(), NodeExecutionEvent{
		NodeType: "llm", StartUnixNano: int64(time.Second), EndUnixNano: int64(2 * time.Second),
	})
	metrics.ObserveMessageRun(t.Context(), MessageRunEvent{DurationSeconds: 1, TimeToFirstToken: &ttft})

	rm := collectMetrics(t, reader)
	want := []float64{0, 5, 10, 25, 50, 75, 100, 250, 500, 750, 1000, 2500, 5000, 7500, 10000}
	for _, name := range []string{
		"dify.workflow.duration",
		"dify.node.duration",
		"dify.message.duration",
		"dify.message.time_to_first_token",
	} {
		measurement, found := findMetric(rm, name)
		require.True(t, found, "missing metric %s", name)
		histogram, ok := measurement.Data.(metricdata.Histogram[float64])
		require.True(t, ok, "metric %s is not a histogram", name)
		require.NotEmpty(t, histogram.DataPoints, "metric %s has no data points", name)
		require.Equal(t, want, histogram.DataPoints[0].Bounds, "metric %s has incompatible buckets", name)
	}
}

func TestObserveMessageRunRecordsDifyContract(t *testing.T) {
	metrics, reader := newTestMetrics(t)
	ttft := 0.25
	metrics.ObserveMessageRun(t.Context(), MessageRunEvent{
		TenantID: "tenant-1", AppID: "app-1", Status: "normal", InvokeFrom: "service-api",
		DurationSeconds: 2, PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15,
		TimeToFirstToken: &ttft,
	})

	rm := collectMetrics(t, reader)
	requests, ok := findMetric(rm, "dify.requests.total")
	require.True(t, ok)
	reqSum := requests.Data.(metricdata.Sum[int64])
	require.Equal(t, "message", metricAttribute(t, reqSum.DataPoints[0].Attributes, "type"))
	require.Equal(t, "normal", metricAttribute(t, reqSum.DataPoints[0].Attributes, "status"))
	require.Equal(t, "service-api", metricAttribute(t, reqSum.DataPoints[0].Attributes, "invoke_from"))

	tokens, ok := findMetric(rm, "dify.tokens.total")
	require.True(t, ok)
	tokenSum := tokens.Data.(metricdata.Sum[int64])
	require.Equal(t, "message", metricAttribute(t, tokenSum.DataPoints[0].Attributes, "operation_type"))
	for _, label := range []string{"tenant_id", "app_id", "model_provider", "model_name", "node_type"} {
		_, found := tokenSum.DataPoints[0].Attributes.Value(attribute.Key(label))
		require.True(t, found, "missing token label %s", label)
	}
	_, ok = findMetric(rm, "dify.tokens.input")
	require.True(t, ok)
	_, ok = findMetric(rm, "dify.tokens.output")
	require.True(t, ok)
	_, ok = findMetric(rm, "dify.message.duration")
	require.True(t, ok)
	_, ok = findMetric(rm, "dify.message.time_to_first_token")
	require.True(t, ok)
}

func TestTokenMetricsMatchDifyLabelContract(t *testing.T) {
	metrics, reader := newTestMetrics(t)
	metrics.ObserveWorkflowRun(t.Context(), WorkflowRunEvent{
		TenantID: "tenant-1", AppID: "app-1", Status: "succeeded",
		PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15,
	})
	metrics.ObserveNodeExecution(t.Context(), NodeExecutionEvent{
		TenantID: "tenant-1", AppID: "app-1", Status: "succeeded",
		NodeType: "llm", Provider: "langgenius/openai/openai", Model: "gpt-4o",
		PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15,
	})
	metrics.ObserveMessageRun(t.Context(), MessageRunEvent{
		TenantID: "tenant-1", AppID: "app-1", Status: "normal", InvokeFrom: "service-api",
		PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15,
	})

	rm := collectMetrics(t, reader)
	wantKeys := []string{
		"tenant_id", "app_id", "operation_type", "model_provider", "model_name", "node_type",
	}
	for _, metricName := range []string{
		"dify.tokens.total", "dify.tokens.input", "dify.tokens.output",
	} {
		metric, found := findMetric(rm, metricName)
		require.True(t, found, "missing metric %s", metricName)
		points := metric.Data.(metricdata.Sum[int64]).DataPoints
		require.Len(t, points, 3)
		operations := make(map[string]attribute.Set, len(points))
		for _, point := range points {
			keys := make([]string, 0, point.Attributes.Len())
			for _, value := range point.Attributes.ToSlice() {
				keys = append(keys, string(value.Key))
			}
			require.ElementsMatch(t, wantKeys, keys, "metric %s has an incompatible label set", metricName)
			operations[metricAttribute(t, point.Attributes, "operation_type")] = point.Attributes
		}
		require.Equal(t, "", metricAttribute(t, operations["workflow"], "model_provider"))
		require.Equal(t, "langgenius/openai/openai", metricAttribute(t, operations["node_execution"], "model_provider"))
		require.Equal(t, "gpt-4o", metricAttribute(t, operations["node_execution"], "model_name"))
		require.Equal(t, "llm", metricAttribute(t, operations["node_execution"], "node_type"))
		require.Equal(t, "", metricAttribute(t, operations["message"], "model_provider"))
	}
}

func TestNodeDurationPluginLabelMatchesDifyContract(t *testing.T) {
	metrics, reader := newTestMetrics(t)
	for _, nodeType := range []string{"tool", "knowledge-retrieval", "llm"} {
		metrics.ObserveNodeExecution(t.Context(), NodeExecutionEvent{
			NodeType:      nodeType,
			PluginName:    "langgenius/search:1.0@test",
			StartUnixNano: int64(time.Second),
			EndUnixNano:   int64(2 * time.Second),
		})
	}

	rm := collectMetrics(t, reader)
	measurement, found := findMetric(rm, "dify.node.duration")
	require.True(t, found)
	histogram := measurement.Data.(metricdata.Histogram[float64])
	require.Len(t, histogram.DataPoints, 3)
	byNodeType := make(map[string]attribute.Set, len(histogram.DataPoints))
	for _, point := range histogram.DataPoints {
		byNodeType[metricAttribute(t, point.Attributes, "node_type")] = point.Attributes
	}
	for _, nodeType := range []string{"tool", "knowledge-retrieval"} {
		require.Equal(t, "langgenius/search:1.0@test", metricAttribute(t, byNodeType[nodeType], "plugin_name"))
	}
	llmAttributes := byNodeType["llm"]
	_, found = llmAttributes.Value("plugin_name")
	require.False(t, found)
}

func metricAttribute(t *testing.T, set attribute.Set, key string) string {
	t.Helper()
	value, found := set.Value(attribute.Key(key))
	require.True(t, found)
	return value.AsString()
}

func TestMetricsNeverCarryRevisionIDAttribute(t *testing.T) {
	metrics, reader := newTestMetrics(t)

	metrics.ObserveRequest(context.Background(), "/v1/workflows/run", "POST", 200, time.Second, "blocking")
	metrics.ObserveRuntimeTTFT(context.Background(), "blocking", 50*time.Millisecond)
	metrics.ObserveRevisionLoad(context.Background(), time.Second, nil)
	metrics.ObserveReconcile(context.Background(), time.Second)
	metrics.IncControlPlanePullFailure()

	rm := collectMetrics(t, reader)

	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			forEachAttributeSet(m, func(set metricdata.Metrics, key string) {
				require.NotEqual(t, "revision_id", key,
					"metric %q must not carry revision_id attribute", set.Name)
				require.NotEqual(t, "runtime_revision_id", key,
					"metric %q must not carry runtime_revision_id attribute", set.Name)
			})
		}
	}
}

func forEachAttributeSet(m metricdata.Metrics, fn func(metricdata.Metrics, string)) {
	switch data := m.Data.(type) {
	case metricdata.Sum[int64]:
		for _, dp := range data.DataPoints {
			for _, a := range dp.Attributes.ToSlice() {
				fn(m, string(a.Key))
			}
		}
	case metricdata.Sum[float64]:
		for _, dp := range data.DataPoints {
			for _, a := range dp.Attributes.ToSlice() {
				fn(m, string(a.Key))
			}
		}
	case metricdata.Gauge[int64]:
		for _, dp := range data.DataPoints {
			for _, a := range dp.Attributes.ToSlice() {
				fn(m, string(a.Key))
			}
		}
	case metricdata.Gauge[float64]:
		for _, dp := range data.DataPoints {
			for _, a := range dp.Attributes.ToSlice() {
				fn(m, string(a.Key))
			}
		}
	case metricdata.Histogram[int64]:
		for _, dp := range data.DataPoints {
			for _, a := range dp.Attributes.ToSlice() {
				fn(m, string(a.Key))
			}
		}
	case metricdata.Histogram[float64]:
		for _, dp := range data.DataPoints {
			for _, a := range dp.Attributes.ToSlice() {
				fn(m, string(a.Key))
			}
		}
	case metricdata.ExponentialHistogram[int64]:
		for _, dp := range data.DataPoints {
			for _, a := range dp.Attributes.ToSlice() {
				fn(m, string(a.Key))
			}
		}
	case metricdata.ExponentialHistogram[float64]:
		for _, dp := range data.DataPoints {
			for _, a := range dp.Attributes.ToSlice() {
				fn(m, string(a.Key))
			}
		}
	default:
		panic(fmt.Sprintf("unsupported metric data type %T for %q", m.Data, m.Name))
	}
}

func TestObserveWorkflowRunRecordsBusinessMetrics(t *testing.T) {
	metrics, reader := newTestMetrics(t)

	metrics.ObserveWorkflowRun(context.Background(), WorkflowRunEvent{
		Status: "succeeded", DurationSeconds: 12.5, TotalTokens: 300, InvokeFrom: runtimeidentity.InvokeFromWebApp, AppID: "app-1",
	})
	metrics.ObserveWorkflowRun(context.Background(), WorkflowRunEvent{
		Status: "failed", DurationSeconds: 3.0, Failed: true, Error: "failed", InvokeFrom: runtimeidentity.InvokeFromWebApp, AppID: "app-1",
	})

	rm := collectMetrics(t, reader)

	duration, ok := findMetric(rm, "dify.workflow.duration")
	require.True(t, ok, "dify.workflow.duration must be emitted")
	durHist, ok := duration.Data.(metricdata.Histogram[float64])
	require.True(t, ok)
	require.Len(t, durHist.DataPoints, 2, "one data point per status")

	requests, ok := findMetric(rm, "dify.requests.total")
	require.True(t, ok, "dify.requests.total must be emitted")
	reqSum, ok := requests.Data.(metricdata.Sum[int64])
	require.True(t, ok)
	var reqTotal int64
	for _, dp := range reqSum.DataPoints {
		reqTotal += dp.Value
		typ, found := dp.Attributes.Value("type")
		require.True(t, found)
		require.Equal(t, "workflow", typ.AsString())
		invokeFrom, found := dp.Attributes.Value("invoke_from")
		require.True(t, found, "dify.requests.total must carry invoke_from to align with upstream dify telemetry")
		require.Equal(t, "web-app", invokeFrom.AsString())
	}
	require.Equal(t, int64(2), reqTotal, "two workflow requests recorded")

	for _, name := range []string{"dify.workflow.duration", "dify.errors.total", "dify.tokens.total"} {
		m, found := findMetric(rm, name)
		if !found {
			continue
		}
		forEachAttributeSet(m, func(set metricdata.Metrics, key string) {
			require.NotEqual(t, "invoke_from", key,
				"metric %q must not carry invoke_from attribute (upstream parity)", set.Name)
		})
	}

	errs, ok := findMetric(rm, "dify.errors.total")
	require.True(t, ok, "dify.errors.total must be emitted")
	errSum, ok := errs.Data.(metricdata.Sum[int64])
	require.True(t, ok)
	require.Len(t, errSum.DataPoints, 1, "only the failed run increments errors")
	require.Equal(t, int64(1), errSum.DataPoints[0].Value)

	tokens, ok := findMetric(rm, "dify.tokens.total")
	require.True(t, ok, "dify.tokens.total must be emitted")
	tokSum, ok := tokens.Data.(metricdata.Sum[int64])
	require.True(t, ok)
	var tokTotal int64
	for _, dp := range tokSum.DataPoints {
		tokTotal += dp.Value
	}
	require.Equal(t, int64(300), tokTotal, "token counts summed across runs")

	var sawTokenAppID bool
	for _, dp := range tokSum.DataPoints {
		appID, found := dp.Attributes.Value("app_id")
		require.True(t, found,
			"dify.tokens.total must carry app_id: the token-quota exporter books consumption by app")
		require.Equal(t, "app-1", appID.AsString())
		sawTokenAppID = true
	}
	require.True(t, sawTokenAppID, "dify.tokens.total must have at least one data point")

	for _, name := range []string{"dify.workflow.duration", "dify.requests.total", "dify.errors.total", "dify.tokens.total"} {
		m, found := findMetric(rm, name)
		require.True(t, found)
		forEachAttributeSet(m, func(set metricdata.Metrics, key string) {
			require.False(t, strings.HasPrefix(key, "dify."),
				"metric %q attribute %q must not carry a dify. prefix", set.Name, key)
		})
	}
}

func TestObserveWorkflowRunKeepsEmptyTokenLabels(t *testing.T) {
	metrics, reader := newTestMetrics(t)

	metrics.ObserveWorkflowRun(context.Background(), WorkflowRunEvent{
		Status: "succeeded", DurationSeconds: 1, TotalTokens: 10, InvokeFrom: runtimeidentity.InvokeFromWebApp,
	})

	rm := collectMetrics(t, reader)
	tokens, ok := findMetric(rm, "dify.tokens.total")
	require.True(t, ok)
	tokSum, ok := tokens.Data.(metricdata.Sum[int64])
	require.True(t, ok)
	appID, found := tokSum.DataPoints[0].Attributes.Value("app_id")
	require.True(t, found)
	require.Empty(t, appID.AsString())
}

func TestObserveDeliveryRecordsOutcomePerRun(t *testing.T) {
	metrics, reader := newTestMetrics(t)

	metrics.ObserveDelivery(context.Background(), "streaming", DeliveryClientDisconnected)
	metrics.ObserveDelivery(context.Background(), "streaming", DeliveryClientDisconnected)
	metrics.ObserveDelivery(context.Background(), "blocking", DeliveryCompleted)

	rm := collectMetrics(t, reader)
	delivery, ok := findMetric(rm, "apprunner.delivery.total")
	require.True(t, ok, "apprunner.delivery.total must be emitted")
	sum, ok := delivery.Data.(metricdata.Sum[int64])
	require.True(t, ok)

	counts := map[string]int64{}
	for _, dp := range sum.DataPoints {
		outcome, found := dp.Attributes.Value("delivery")
		require.True(t, found)
		mode, found := dp.Attributes.Value("response_mode")
		require.True(t, found, "delivery must be readable per response mode")
		counts[mode.AsString()+"/"+outcome.AsString()] += dp.Value
	}
	require.Equal(t, map[string]int64{
		"streaming/client_disconnected": 2,
		"blocking/completed":            1,
	}, counts)
}

func TestObserveWorkflowRunSuccessDoesNotIncrementErrors(t *testing.T) {
	metrics, reader := newTestMetrics(t)

	metrics.ObserveWorkflowRun(context.Background(), WorkflowRunEvent{
		Status: "succeeded", DurationSeconds: 1.0, TotalTokens: 10, InvokeFrom: runtimeidentity.InvokeFromWebApp,
	})

	rm := collectMetrics(t, reader)
	_, ok := findMetric(rm, "dify.errors.total")
	require.False(t, ok, "dify.errors.total must not be emitted when no run failed")
}

func TestObservableGaugeReadsLiveState(t *testing.T) {
	prev := otel.GetMeterProvider()
	t.Cleanup(func() { otel.SetMeterProvider(prev) })

	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	otel.SetMeterProvider(mp)

	registry := newFakeRegistry()
	metrics, err := NewMetrics(registry, nil, MetricsOptions{RuntimeSignalsEnabled: true})
	require.NoError(t, err)

	registry.addInflight("revision-1")
	registry.addInflight("revision-1")
	registry.addInflight("revision-2")
	metrics.SetControlPlaneReachable(true)

	rm := collectMetrics(t, reader)

	inflight, ok := findMetric(rm, "apprunner.inflight_requests")
	require.True(t, ok, "apprunner.inflight_requests must be emitted")
	gauge, ok := inflight.Data.(metricdata.Gauge[int64])
	require.True(t, ok)
	require.Len(t, gauge.DataPoints, 1)
	require.Equal(t, int64(3), gauge.DataPoints[0].Value, "process-wide inflight total")

	reachable, ok := findMetric(rm, "apprunner.controlplane.reachable")
	require.True(t, ok, "apprunner.controlplane.reachable must be emitted")
	reachableGauge, ok := reachable.Data.(metricdata.Gauge[int64])
	require.True(t, ok)
	require.Len(t, reachableGauge.DataPoints, 1)
	require.Equal(t, int64(1), reachableGauge.DataPoints[0].Value)
}

func TestObservableGaugeReadsWorkerBusyIdleState(t *testing.T) {
	prev := otel.GetMeterProvider()
	t.Cleanup(func() { otel.SetMeterProvider(prev) })

	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	otel.SetMeterProvider(mp)

	_, err := NewMetrics(newFakeRegistry(), fakeWorkers{
		total:   5,
		running: 4,
		failed:  1,
		active:  3,
		depth:   7,
		cap:     10,
	}, MetricsOptions{RuntimeSignalsEnabled: true})
	require.NoError(t, err)

	rm := collectMetrics(t, reader)
	pool, ok := findMetric(rm, "apprunner.worker_pool.workers")
	require.True(t, ok)
	gauge, ok := pool.Data.(metricdata.Gauge[int64])
	require.True(t, ok)

	values := map[string]int64{}
	for _, dp := range gauge.DataPoints {
		state, found := dp.Attributes.Value("state")
		require.True(t, found)
		values[state.AsString()] = dp.Value
	}
	require.Equal(t, int64(5), values["configured"], "the pool the runner actually built, not the configured size")
	require.Equal(t, int64(4), values["running"])
	require.Equal(t, int64(1), values["failed"])
	require.Equal(t, int64(3), values["busy"])
	require.Equal(t, int64(1), values["idle"])
}
