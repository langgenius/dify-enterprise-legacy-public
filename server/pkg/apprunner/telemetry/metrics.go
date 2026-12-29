package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const meterName = "github.com/langgenius/dify-enterprise/pkg/app-runner"

// attrTokenAppID is the plain key the token-quota exporter looks for on
// dify.tokens.total data points; it is not the log-side dify.app_id.
const attrTokenAppID = "app_id"

const (
	revisionStateReady   = "ready"
	revisionStateLoading = "loading"
	revisionStatePending = "pending"
	revisionStateFailed  = "failed"
)

// Delivery is the transport's own outcome and never the workflow's: a broken
// socket says nothing about how the workflow itself ended.
const (
	DeliveryCompleted          = "completed"
	DeliveryClientDisconnected = "client_disconnected"
	DeliveryWriteFailed        = "write_failed"
)

var (
	requestDurationBuckets = []float64{1, 2.5, 5, 10, 30, 60, 120, 300, 600}
	ttftBuckets            = []float64{0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}
	defaultDurationBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}
	difyHistogramBuckets   = []float64{0, 5, 10, 25, 50, 75, 100, 250, 500, 750, 1000, 2500, 5000, 7500, 10000}
)

type DeploymentStateCounts struct {
	Assigned int
	Ready    int
	Loading  int
	Pending  int
	Failed   int
}

type RegistryReader interface {
	StateCounts() DeploymentStateCounts
	TotalInflight() int
}

type WorkerObserver interface {
	WorkerCount() int
	RunningWorkerCount() int
	FailedWorkerCount() int
	ActiveTaskCount() int
	QueueDepth() int
	QueueCapacity() int
}

type Metrics struct {
	runtimeSignalsEnabled bool
	requestCount          metric.Int64Counter
	requestDuration       metric.Float64Histogram
	runtimeTTFT           metric.Float64Histogram
	revisionLoad          metric.Float64Histogram
	reconcile             metric.Float64Histogram
	pullFailures          metric.Int64Counter
	telemetryDrops        metric.Int64Counter
	telemetryErrors       metric.Int64Counter

	deliveryCount metric.Int64Counter

	workflowDuration  metric.Float64Histogram
	requestsTotal     metric.Int64Counter
	errorsTotal       metric.Int64Counter
	tokensTotal       metric.Int64Counter
	inputTokensTotal  metric.Int64Counter
	outputTokensTotal metric.Int64Counter
	nodeDuration      metric.Float64Histogram
	messageDuration   metric.Float64Histogram
	messageTTFT       metric.Float64Histogram

	controlPlaneReachable   atomic.Int64
	controlPlaneLastSuccess atomic.Int64
	telemetrySink           sink
}

type MetricsOptions struct {
	RuntimeSignalsEnabled      bool
	TelemetryLogsStdoutEnabled bool
}

func NewMetrics(registry RegistryReader, workers WorkerObserver, options MetricsOptions) (*Metrics, error) {
	meter := otel.Meter(meterName)
	m := &Metrics{
		runtimeSignalsEnabled: options.RuntimeSignalsEnabled,
		telemetrySink:         OTelSink{LogsStdoutEnabled: options.TelemetryLogsStdoutEnabled},
	}
	var errs []error
	counter := func(name, description string) metric.Int64Counter {
		c, err := meter.Int64Counter(name, metric.WithDescription(description))
		if err != nil {
			errs = append(errs, fmt.Errorf("create %s: %w", name, err))
		}
		return c
	}
	seconds := func(name, description string, buckets []float64) metric.Float64Histogram {
		h, err := meter.Float64Histogram(name,
			metric.WithDescription(description),
			metric.WithUnit("s"),
			metric.WithExplicitBucketBoundaries(buckets...),
		)
		if err != nil {
			errs = append(errs, fmt.Errorf("create %s: %w", name, err))
		}
		return h
	}

	if options.RuntimeSignalsEnabled {
		m.requestCount = counter("server.request.count",
			"Total number of runtime requests handled by App Runner.")
		m.requestDuration = seconds("server.request.duration",
			"Runtime request duration.", requestDurationBuckets)
		m.runtimeTTFT = seconds("apprunner.runtime.ttft",
			"Runtime time to first token.", ttftBuckets)
		m.revisionLoad = seconds("apprunner.revision.load.duration",
			"Revision load duration.", defaultDurationBuckets)
		m.reconcile = seconds("apprunner.reconcile.duration",
			"Reconcile duration.", defaultDurationBuckets)
		m.pullFailures = counter("apprunner.controlplane.pull_failures",
			"Total number of control plane pull failures.")
		m.deliveryCount = counter("apprunner.delivery.total",
			"Total number of runtime responses grouped by how their delivery to the client ended.")
		m.telemetryDrops = counter("apprunner.telemetry.events_dropped",
			"Total number of telemetry events deliberately dropped before emission.")
		m.telemetryErrors = counter("apprunner.telemetry.emit_errors",
			"Total number of telemetry sink emission errors.")
	}
	m.workflowDuration = seconds("dify.workflow.duration",
		"Workflow run duration.", difyHistogramBuckets)
	m.requestsTotal = counter("dify.requests.total",
		"Total number of workflow requests.")
	m.errorsTotal = counter("dify.errors.total",
		"Total number of failed workflow requests.")
	m.tokensTotal = counter("dify.tokens.total",
		"Total number of tokens consumed by Dify operations.")
	m.inputTokensTotal = counter("dify.tokens.input",
		"Total number of input tokens consumed by Dify operations.")
	m.outputTokensTotal = counter("dify.tokens.output",
		"Total number of output tokens consumed by Dify operations.")
	m.nodeDuration = seconds("dify.node.duration", "Node execution duration.", difyHistogramBuckets)
	m.messageDuration = seconds("dify.message.duration", "Message duration.", difyHistogramBuckets)
	m.messageTTFT = seconds("dify.message.time_to_first_token", "Message time to first token.", difyHistogramBuckets)

	if options.RuntimeSignalsEnabled {
		if err := m.registerObservables(meter, registry, workers); err != nil {
			errs = append(errs, fmt.Errorf("register observables: %w", err))
		}
	}

	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return m, nil
}

func (m *Metrics) registerObservables(meter metric.Meter, registry RegistryReader, workers WorkerObserver) error {
	var errs []error
	gauge := func(name, description string, opts ...metric.Int64ObservableGaugeOption) metric.Int64ObservableGauge {
		g, err := meter.Int64ObservableGauge(name,
			append([]metric.Int64ObservableGaugeOption{metric.WithDescription(description)}, opts...)...)
		if err != nil {
			errs = append(errs, fmt.Errorf("create %s: %w", name, err))
		}
		return g
	}
	deployments := gauge("apprunner.deployments",
		"Number of deployments on the current runner grouped by state.")
	inflight := gauge("apprunner.inflight_requests",
		"Process-wide in-flight workflow requests.")
	poolWorkers := gauge("apprunner.worker_pool.workers",
		"Number of workers in the App Runner worker pool grouped by state.")
	poolQueue := gauge("apprunner.worker_pool.queue",
		"Worker pool queue size grouped by state.")
	cpReachable := gauge("apprunner.controlplane.reachable",
		"Whether the last control plane reconcile attempt succeeded (0/1).")
	cpLastSuccess := gauge("apprunner.controlplane.last_success",
		"Unix timestamp of the last successful control plane reconcile.", metric.WithUnit("s"))
	if _, err := meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("app-runner metrics observable callback panicked", "panic", r)
			}
		}()

		byState := func(g metric.Int64ObservableGauge, value int, state string) {
			o.ObserveInt64(g, int64(value), metric.WithAttributes(attribute.String("state", state)))
		}

		if registry != nil {
			counts := registry.StateCounts()
			byState(deployments, counts.Assigned, "assigned")
			byState(deployments, counts.Ready, revisionStateReady)
			byState(deployments, counts.Loading, revisionStateLoading)
			byState(deployments, counts.Pending, revisionStatePending)
			byState(deployments, counts.Failed, revisionStateFailed)
			o.ObserveInt64(inflight, int64(registry.TotalInflight()))
		}

		if workers != nil {
			running := workers.RunningWorkerCount()
			active := min(workers.ActiveTaskCount(), running)
			// The pool the runner actually built: an env override can make it differ from
			// the configured size.
			byState(poolWorkers, workers.WorkerCount(), "configured")
			byState(poolWorkers, running, "running")
			byState(poolWorkers, workers.FailedWorkerCount(), "failed")
			byState(poolWorkers, active, "busy")
			byState(poolWorkers, running-active, "idle")
			byState(poolQueue, workers.QueueDepth(), "depth")
			byState(poolQueue, workers.QueueCapacity(), "capacity")
		}

		o.ObserveInt64(cpReachable, m.controlPlaneReachable.Load())
		o.ObserveInt64(cpLastSuccess, m.controlPlaneLastSuccess.Load())
		return nil
	}, deployments, inflight, poolWorkers, poolQueue, cpReachable, cpLastSuccess); err != nil {
		errs = append(errs, fmt.Errorf("register observable callback: %w", err))
	}

	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

func (m *Metrics) ObserveRequest(
	ctx context.Context,
	path, method string,
	statusCode int,
	duration time.Duration,
	responseMode string,
) {
	if !m.runtimeSignalsEnabled {
		return
	}
	m.requestCount.Add(ctx, 1, metric.WithAttributes(
		attribute.String("http.route", path),
		attribute.String("http.request.method", method),
		attribute.Int("status_code", statusCode),
	))
	m.requestDuration.Record(ctx, duration.Seconds(), metric.WithAttributes(
		attribute.String("http.route", path),
		attribute.String("http.request.method", method),
		attribute.String("response_mode", responseMode),
	))
}

func (m *Metrics) ObserveRuntimeTTFT(ctx context.Context, responseMode string, duration time.Duration) {
	if !m.runtimeSignalsEnabled {
		return
	}
	m.runtimeTTFT.Record(ctx, duration.Seconds(), metric.WithAttributes(
		attribute.String("response_mode", responseMode),
	))
}

func (m *Metrics) ObserveDelivery(ctx context.Context, responseMode, delivery string) {
	if !m.runtimeSignalsEnabled {
		return
	}
	m.deliveryCount.Add(ctx, 1, metric.WithAttributes(
		attribute.String("response_mode", responseMode),
		attribute.String("delivery", delivery),
	))
}

func (m *Metrics) ObserveAndEmit(ctx context.Context, ev WorkflowRunEvent) {
	m.ObserveWorkflowRun(ctx, ev)
	_ = m.EmitWorkflowRunEvent(ctx, ev)
}

func (m *Metrics) EmitWorkflowRunEvent(ctx context.Context, ev WorkflowRunEvent) error {
	return m.emit(ctx, eventNameWorkflowRun, func(s sink) error {
		return s.EmitWorkflowRunEvent(ctx, ev)
	})
}

func (m *Metrics) EmitNodeExecutionEvent(ctx context.Context, ev NodeExecutionEvent) error {
	m.ObserveNodeExecution(ctx, ev)
	return m.emit(ctx, eventNameNodeExecution, func(s sink) error {
		return s.EmitNodeExecutionEvent(ctx, ev)
	})
}

func (m *Metrics) ObserveAndEmitMessage(ctx context.Context, ev MessageRunEvent) {
	m.ObserveMessageRun(ctx, ev)
	_ = m.emit(ctx, eventNameMessageRun, func(s sink) error {
		return s.EmitMessageRunEvent(ctx, ev)
	})
}

func (m *Metrics) emit(ctx context.Context, eventName string, emit func(sink) error) error {
	err := emit(m.telemetrySink)
	m.recordTelemetrySinkError(ctx, eventName, err)
	return err
}

func (m *Metrics) recordTelemetrySinkError(ctx context.Context, eventName string, err error) {
	if err == nil || !m.runtimeSignalsEnabled {
		return
	}
	attrs := metric.WithAttributes(attribute.String("event", eventName))
	if isDropped(err) {
		m.telemetryDrops.Add(ctx, 1, attrs)
		return
	}
	m.telemetryErrors.Add(ctx, 1, attrs)
}

func (m *Metrics) ObserveWorkflowRun(ctx context.Context, ev WorkflowRunEvent) {
	labels := []attribute.KeyValue{
		attribute.String("tenant_id", ev.TenantID),
		attribute.String("app_id", ev.AppID),
	}
	m.workflowDuration.Record(ctx, ev.DurationSeconds, metric.WithAttributes(
		labels[0], labels[1],
		attribute.String("status", ev.Status),
	))
	m.requestsTotal.Add(ctx, 1, metric.WithAttributes(
		labels[0], labels[1],
		attribute.String("type", "workflow"),
		attribute.String("status", ev.Status),
		attribute.String("invoke_from", string(ev.InvokeFrom)),
	))
	if errToString(ev.Error) != "" {
		m.errorsTotal.Add(ctx, 1, metric.WithAttributes(
			labels[0], labels[1],
			attribute.String("type", "workflow"),
		))
	}
	tokenAttrs := tokenMetricAttributes(ev.TenantID, ev.AppID, "workflow", "", "", "")
	m.tokensTotal.Add(ctx, int64(ev.TotalTokens), metric.WithAttributes(tokenAttrs...))
	if ev.PromptTokens > 0 {
		m.inputTokensTotal.Add(ctx, int64(ev.PromptTokens), metric.WithAttributes(tokenAttrs...))
	}
	if ev.CompletionTokens > 0 {
		m.outputTokensTotal.Add(ctx, int64(ev.CompletionTokens), metric.WithAttributes(tokenAttrs...))
	}
}

func (m *Metrics) ObserveNodeExecution(ctx context.Context, ev NodeExecutionEvent) {
	requestType := "node"
	labels := []attribute.KeyValue{
		attribute.String("tenant_id", ev.TenantID),
		attribute.String("app_id", ev.AppID),
		attribute.String("node_type", ev.NodeType),
		attribute.String("model_provider", ev.Provider),
		attribute.String("model_name", ev.Model),
	}
	m.requestsTotal.Add(ctx, 1, metric.WithAttributes(append(labels,
		attribute.String("type", requestType),
		attribute.String("status", ev.Status),
	)...))
	if ev.Error != "" {
		m.errorsTotal.Add(ctx, 1, metric.WithAttributes(append(labels,
			attribute.String("type", requestType),
		)...))
	}
	if elapsed, ok := nodeElapsedSeconds(ev); ok {
		durationLabels := labels
		if ev.PluginName != "" && (ev.NodeType == "tool" || ev.NodeType == "knowledge-retrieval") {
			durationLabels = append(slices.Clone(labels), attribute.String("plugin_name", ev.PluginName))
		}
		m.nodeDuration.Record(ctx, elapsed, metric.WithAttributes(durationLabels...))
	}
	if ev.TotalTokens <= 0 {
		return
	}
	tokenAttrs := tokenMetricAttributes(ev.TenantID, ev.AppID, "node_execution", ev.Provider, ev.Model, ev.NodeType)
	m.tokensTotal.Add(ctx, int64(ev.TotalTokens), metric.WithAttributes(tokenAttrs...))
	if ev.PromptTokens > 0 {
		m.inputTokensTotal.Add(ctx, int64(ev.PromptTokens), metric.WithAttributes(tokenAttrs...))
	}
	if ev.CompletionTokens > 0 {
		m.outputTokensTotal.Add(ctx, int64(ev.CompletionTokens), metric.WithAttributes(tokenAttrs...))
	}
}

func (m *Metrics) ObserveMessageRun(ctx context.Context, ev MessageRunEvent) {
	labels := []attribute.KeyValue{
		attribute.String("tenant_id", ev.TenantID),
		attribute.String("app_id", ev.AppID),
		attribute.String("model_provider", ""),
		attribute.String("model_name", ""),
	}
	m.requestsTotal.Add(ctx, 1, metric.WithAttributes(append(labels,
		attribute.String("type", "message"),
		attribute.String("status", ev.Status),
		attribute.String("invoke_from", ev.InvokeFrom),
	)...))
	if ev.Error != "" {
		m.errorsTotal.Add(ctx, 1, metric.WithAttributes(append(labels,
			attribute.String("type", "message"),
		)...))
	}
	m.messageDuration.Record(ctx, ev.DurationSeconds, metric.WithAttributes(labels...))
	if ev.TimeToFirstToken != nil {
		m.messageTTFT.Record(ctx, *ev.TimeToFirstToken, metric.WithAttributes(labels...))
	}
	tokenAttrs := tokenMetricAttributes(ev.TenantID, ev.AppID, "message", "", "", "")
	m.tokensTotal.Add(ctx, int64(ev.TotalTokens), metric.WithAttributes(tokenAttrs...))
	if ev.PromptTokens > 0 {
		m.inputTokensTotal.Add(ctx, int64(ev.PromptTokens), metric.WithAttributes(tokenAttrs...))
	}
	if ev.CompletionTokens > 0 {
		m.outputTokensTotal.Add(ctx, int64(ev.CompletionTokens), metric.WithAttributes(tokenAttrs...))
	}
}

func tokenMetricAttributes(tenantID, appID, operationType, provider, model, nodeType string) []attribute.KeyValue {
	return []attribute.KeyValue{
		attribute.String("tenant_id", tenantID),
		attribute.String(attrTokenAppID, appID),
		attribute.String("operation_type", operationType),
		attribute.String("model_provider", provider),
		attribute.String("model_name", model),
		attribute.String("node_type", nodeType),
	}
}

func (m *Metrics) ObserveRevisionLoad(ctx context.Context, duration time.Duration, err error) {
	if !m.runtimeSignalsEnabled {
		return
	}
	result := "success"
	if err != nil {
		result = "error"
	}
	m.revisionLoad.Record(ctx, duration.Seconds(), metric.WithAttributes(
		attribute.String("result", result),
	))
}

func (m *Metrics) ObserveReconcile(ctx context.Context, duration time.Duration) {
	if !m.runtimeSignalsEnabled {
		return
	}
	m.reconcile.Record(ctx, duration.Seconds())
}

func (m *Metrics) IncControlPlanePullFailure() {
	if !m.runtimeSignalsEnabled {
		return
	}
	m.pullFailures.Add(context.Background(), 1)
}

func (m *Metrics) SetControlPlaneReachable(reachable bool) {
	if !m.runtimeSignalsEnabled {
		return
	}
	var v int64
	if reachable {
		v = 1
	}
	m.controlPlaneReachable.Store(v)
}

func (m *Metrics) SetControlPlaneLastSuccess(t time.Time) {
	if !m.runtimeSignalsEnabled {
		return
	}
	if t.IsZero() {
		m.controlPlaneLastSuccess.Store(0)
		return
	}
	m.controlPlaneLastSuccess.Store(t.Unix())
}
