package telemetry

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
)

type failingTelemetrySink struct {
	workflowErr error
	nodeErr     error
}

func (s failingTelemetrySink) EmitWorkflowRunEvent(context.Context, WorkflowRunEvent) error {
	return s.workflowErr
}

func (s failingTelemetrySink) EmitNodeExecutionEvent(context.Context, NodeExecutionEvent) error {
	return s.nodeErr
}

func (s failingTelemetrySink) EmitMessageRunEvent(context.Context, MessageRunEvent) error {
	return nil
}

func TestObserveAndEmit_ProducesBothMetricAndLog(t *testing.T) {
	metrics, reader := newTestMetrics(t)
	logExp := installMemLogProvider(t)

	ev := sampleEvent()
	ev.Status = "succeeded"
	ev.Failed = false
	ev.TotalTokens = 256
	ev.InvokeFrom = runtimeidentity.InvokeFromWebApp

	metrics.ObserveAndEmit(context.Background(), ev)

	rm := collectMetrics(t, reader)
	requests, ok := findMetric(rm, "dify.requests.total")
	require.True(t, ok, "ObserveAndEmit must record dify.requests.total")
	reqSum, ok := requests.Data.(metricdata.Sum[int64])
	require.True(t, ok)
	require.Len(t, reqSum.DataPoints, 1)
	require.Equal(t, int64(1), reqSum.DataPoints[0].Value)
	invokeFrom, found := reqSum.DataPoints[0].Attributes.Value("invoke_from")
	require.True(t, found, "invoke_from must reach the metric side")
	require.Equal(t, "web-app", invokeFrom.AsString())
	_, found = reqSum.DataPoints[0].Attributes.Value("tenant_id")
	require.True(t, found)
	_, found = reqSum.DataPoints[0].Attributes.Value("app_id")
	require.True(t, found)

	tokens, ok := findMetric(rm, "dify.tokens.total")
	require.True(t, ok, "ObserveAndEmit must record dify.tokens.total")
	tokSum, ok := tokens.Data.(metricdata.Sum[int64])
	require.True(t, ok)
	require.Equal(t, int64(256), tokSum.DataPoints[0].Value)

	recs := logExp.all()
	require.Len(t, recs, 1, "ObserveAndEmit must emit exactly one log event")
	require.Equal(t, "dify.workflow.run", recs[0].EventName())
	attrs := attrMap(t, recs[0])
	runID, ok := attrs["dify.workflow.run_id"]
	require.True(t, ok)
	require.Equal(t, ev.RunID, runID.AsString())

	_, hasInvokeFrom := attrs["invoke_from"]
	require.False(t, hasInvokeFrom, "the bare metric label must not reach the log wire; the log key is dify.invoke_from")
	logInvokeFrom, ok := attrs["dify.invoke_from"]
	require.True(t, ok)
	require.Equal(t, "web-app", logInvokeFrom.AsString())
}

func TestObserveAndEmit_FailedRunIncrementsErrors(t *testing.T) {
	metrics, reader := newTestMetrics(t)
	installMemLogProvider(t)

	ev := sampleEvent()
	ev.Status = "failed"
	ev.Failed = true
	ev.Error = "failed"
	ev.InvokeFrom = runtimeidentity.InvokeFromWebApp

	metrics.ObserveAndEmit(context.Background(), ev)

	rm := collectMetrics(t, reader)
	errs, ok := findMetric(rm, "dify.errors.total")
	require.True(t, ok, "a failed run must increment dify.errors.total")
	errSum, ok := errs.Data.(metricdata.Sum[int64])
	require.True(t, ok)
	require.Equal(t, int64(1), errSum.DataPoints[0].Value)
}

func TestTelemetrySinkDropAndErrorMetrics(t *testing.T) {
	metrics, reader := newTestMetrics(t)
	metrics.telemetrySink = failingTelemetrySink{
		workflowErr: fmt.Errorf("%w: invalid workflow run id", errDropped),
		nodeErr:     errors.New("emit failed"),
	}

	metrics.ObserveAndEmit(context.Background(), sampleEvent())
	require.Error(t, metrics.EmitNodeExecutionEvent(context.Background(), NodeExecutionEvent{}))

	rm := collectMetrics(t, reader)
	drops, ok := findMetric(rm, "apprunner.telemetry.events_dropped")
	require.True(t, ok)
	dropSum, ok := drops.Data.(metricdata.Sum[int64])
	require.True(t, ok)
	require.Len(t, dropSum.DataPoints, 1)
	require.Equal(t, int64(1), dropSum.DataPoints[0].Value)
	event, found := dropSum.DataPoints[0].Attributes.Value("event")
	require.True(t, found)
	require.Equal(t, eventNameWorkflowRun, event.AsString())

	emitErrors, ok := findMetric(rm, "apprunner.telemetry.emit_errors")
	require.True(t, ok)
	errSum, ok := emitErrors.Data.(metricdata.Sum[int64])
	require.True(t, ok)
	require.Len(t, errSum.DataPoints, 1)
	require.Equal(t, int64(1), errSum.DataPoints[0].Value)
	event, found = errSum.DataPoints[0].Attributes.Value("event")
	require.True(t, found)
	require.Equal(t, eventNameNodeExecution, event.AsString())
}
