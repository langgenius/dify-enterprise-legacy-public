package telemetry

import (
	"context"
	"fmt"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/otel/difyid"
)

func installSpanRecorder(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	sr := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithSpanProcessor(sr),
		sdktrace.WithIDGenerator(difyid.IDGenerator{}),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(1))),
	)
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() {
		_ = tp.Shutdown(context.Background())
		otel.SetTracerProvider(prev)
	})
	return sr
}

func spanAttrMap(t *testing.T, kvs []attribute.KeyValue) map[string]attribute.Value {
	t.Helper()
	out := make(map[string]attribute.Value, len(kvs))
	for _, kv := range kvs {
		out[string(kv.Key)] = kv.Value
	}
	return out
}

func TestWorkflowRunSpan_DeterministicIdentityAndBoundaries(t *testing.T) {
	sr := installSpanRecorder(t)
	installMemLogProvider(t)

	created := time.Date(2026, 5, 25, 8, 0, 0, 0, time.UTC)
	finished := created.Add(90 * time.Second)
	ev := sampleEvent()
	ev.CreatedAtUnix = created.Unix()
	ev.FinishedAtUnix = finished.Unix()
	ev.InvokeFrom = runtimeidentity.InvokeFromWebApp

	ctx, ambient := otel.Tracer("test").Start(context.Background(), "apprunner.http")
	EmitWorkflowRunEvent(ctx, ev)
	ambient.End()

	var span sdktrace.ReadOnlySpan
	for _, s := range sr.Ended() {
		if s.Name() == "dify.workflow.run" {
			span = s
		}
	}
	if span == nil {
		t.Fatal("no dify.workflow.run span was recorded")
	}

	wantTrace, wantSpan, err := difyid.SpanContext(ev.RunID)
	if err != nil {
		t.Fatalf("difyid.SpanContext: %v", err)
	}
	if got := span.SpanContext().TraceID(); got != wantTrace {
		t.Fatalf("TraceID = %v, want %v (derived from the run id)", got, wantTrace)
	}
	if got := span.SpanContext().SpanID(); got != wantSpan {
		t.Fatalf("SpanID = %v, want %v (derived from the run id)", got, wantSpan)
	}
	if span.Parent().IsValid() {
		t.Fatalf("run span must be a root, got parent %v", span.Parent())
	}
	if got := span.StartTime(); !got.Equal(created) {
		t.Fatalf("StartTime = %v, want the engine-reported start %v", got, created)
	}
	if got := span.EndTime(); !got.Equal(finished) {
		t.Fatalf("EndTime = %v, want the engine-reported finish %v", got, finished)
	}

	attrs := spanAttrMap(t, span.Attributes())
	wantStrings := map[string]string{
		"dify.trace_id":            "dify-trace-1",
		"dify.tenant_id":           "tenant-1",
		"dify.app_id":              "app-1",
		"dify.workflow.id":         "wf-1",
		"dify.workflow.run_id":     sampleRunID,
		"dify.workflow.status":     "succeeded",
		"dify.invoke_from":         "web-app",
		"gen_ai.user.id":           "user-1",
		"dify.invoked_by":          "user:user-1",
		"apprunner.revision_id":    "ins-1",
		"apprunner.environment_id": "env-1",
		"apprunner.deployment_id":  "deploy-1",
	}
	for k, want := range wantStrings {
		v, ok := attrs[k]
		if !ok {
			t.Fatalf("missing span attribute %q", k)
		}
		if got := v.AsString(); got != want {
			t.Fatalf("span attribute %q = %q, want %q", k, got, want)
		}
	}
	if v, ok := attrs["dify.workflow.elapsed_time"]; !ok || v.AsFloat64() != 1.5 {
		t.Fatalf("dify.workflow.elapsed_time = %v (ok=%v), want 1.5", v, ok)
	}
	if v, ok := attrs["gen_ai.usage.total_tokens"]; !ok || v.AsInt64() != 128 {
		t.Fatalf("gen_ai.usage.total_tokens = %v (ok=%v), want 128", v, ok)
	}
	for _, k := range []string{
		"dify.workflow.total_steps", "dify.response_mode",
		"dify.event.signal", "dify.runner",
		"dify.workflow.inputs", "dify.workflow.outputs",
	} {
		if _, ok := attrs[k]; ok {
			t.Fatalf("span attribute %q belongs to the companion log, not the span", k)
		}
	}
}

func TestWorkflowRunSpan_FailedRunGetsErrorStatus(t *testing.T) {
	sr := installSpanRecorder(t)
	installMemLogProvider(t)

	ev := sampleEvent()
	ev.Status = "failed"
	ev.Failed = true
	ev.Error = "boom"
	EmitWorkflowRunEvent(context.Background(), ev)

	spans := sr.Ended()
	if len(spans) != 1 {
		t.Fatalf("expected exactly 1 span, got %d", len(spans))
	}
	if got := spans[0].Status().Code; got != codes.Error {
		t.Fatalf("span status = %v, want Error", got)
	}
	if got := spans[0].Status().Description; got != "boom" {
		t.Fatalf("span status description = %q, want boom", got)
	}
}

func TestWorkflowRunSpan_CalledWorkflowParentsOnToolNode(t *testing.T) {
	sr := installSpanRecorder(t)
	logs := installMemLogProvider(t)

	ev := sampleEvent()
	ev.RunID = "22222222-2222-4222-8222-222222222222"
	ev.TraceRunID = sampleRunID
	ev.ParentNodeExecutionID = "33333333-3333-4333-8333-333333333333"
	ev.ParentWorkflowRunID = sampleRunID
	ev.ParentAppID = "app-root"
	EmitWorkflowRunEvent(context.Background(), ev)

	spans := sr.Ended()
	if len(spans) != 1 {
		t.Fatalf("expected exactly 1 span, got %d", len(spans))
	}
	span := spans[0]
	wantTrace, wantSpan, err := difyid.ChildSpanContext(ev.TraceRunID, ev.RunID)
	if err != nil {
		t.Fatalf("workflow span context: %v", err)
	}
	wantParent, err := difyid.SpanID(ev.ParentNodeExecutionID)
	if err != nil {
		t.Fatalf("parent span id: %v", err)
	}
	if got := span.SpanContext().TraceID(); got != wantTrace {
		t.Fatalf("TraceID = %v, want root trace %v", got, wantTrace)
	}
	if got := span.SpanContext().SpanID(); got != wantSpan {
		t.Fatalf("SpanID = %v, want child workflow span %v", got, wantSpan)
	}
	if got := span.Parent().SpanID(); got != wantParent {
		t.Fatalf("parent SpanID = %v, want tool node %v", got, wantParent)
	}
	attrs := attrMap(t, logs.all()[0])
	if got := attrs[attrParentWorkflowRunID].AsString(); got != ev.ParentWorkflowRunID {
		t.Fatalf("parent workflow run id = %q, want %q", got, ev.ParentWorkflowRunID)
	}
	if got := attrs[attrParentAppID].AsString(); got != ev.ParentAppID {
		t.Fatalf("parent app id = %q, want %q", got, ev.ParentAppID)
	}
	if got := attrs[attrParentTraceID].AsString(); got != ev.TraceRunID {
		t.Fatalf("parent trace id = %q, want %q", got, ev.TraceRunID)
	}
	if got := attrs[attrParentNodeExecID].AsString(); got != ev.ParentNodeExecutionID {
		t.Fatalf("parent node execution id = %q, want %q", got, ev.ParentNodeExecutionID)
	}
}

func TestNodeExecutionSpan_ParentsOnTheRunWithoutTheRunSpan(t *testing.T) {
	sr := installSpanRecorder(t)
	captureNodeLogs(t)

	ev := sampleNodeEvent()
	ev.WorkflowID = "wf-1"
	ev.DifyTraceID = "dify-trace-1"
	EmitNodeExecutionEvent(context.Background(), ev)

	spans := sr.Ended()
	if len(spans) != 1 {
		t.Fatalf("expected exactly 1 span, got %d", len(spans))
	}
	span := spans[0]
	if got := span.Name(); got != "dify.node.execution" {
		t.Fatalf("span name = %q, want dify.node.execution", got)
	}

	wantTrace, wantSpan, err := difyid.ChildSpanContext(ev.RunID, ev.NodeExecID)
	if err != nil {
		t.Fatalf("difyid.ChildSpanContext: %v", err)
	}
	if got := span.SpanContext().TraceID(); got != wantTrace {
		t.Fatalf("TraceID = %v, want %v (derived from the run id)", got, wantTrace)
	}
	if got := span.SpanContext().SpanID(); got != wantSpan {
		t.Fatalf("SpanID = %v, want %v (derived from the node execution id)", got, wantSpan)
	}

	_, runSpanID, err := difyid.SpanContext(ev.RunID)
	if err != nil {
		t.Fatalf("difyid.SpanContext: %v", err)
	}
	if got := span.Parent().SpanID(); got != runSpanID {
		t.Fatalf("parent SpanID = %v, want the run span %v (no run span had to exist yet)", got, runSpanID)
	}
	if got := span.StartTime(); !got.Equal(time.Unix(0, ev.StartUnixNano)) {
		t.Fatalf("StartTime = %v, want %v", got, time.Unix(0, ev.StartUnixNano))
	}
	if got := span.EndTime(); !got.Equal(time.Unix(0, ev.EndUnixNano)) {
		t.Fatalf("EndTime = %v, want %v", got, time.Unix(0, ev.EndUnixNano))
	}

	attrs := spanAttrMap(t, span.Attributes())
	wantStrings := map[string]string{
		"dify.trace_id":          "dify-trace-1",
		"dify.tenant_id":         "tenant-1",
		"dify.app_id":            "app-1",
		"dify.workflow.id":       "wf-1",
		"dify.workflow.run_id":   sampleNodeRunID,
		"dify.node.execution_id": sampleNodeExecID,
		"dify.node.id":           "llm-node",
		"dify.node.type":         "llm",
		"dify.node.title":        "LLM",
		"dify.node.status":       "succeeded",
		"gen_ai.request.model":   "gpt-4o",
		"gen_ai.provider.name":   "langgenius/openai/openai",
		"gen_ai.user.id":         "user-1",
		"dify.node.invoked_by":   "user:user-1",
	}
	for k, want := range wantStrings {
		v, ok := attrs[k]
		if !ok {
			t.Fatalf("missing span attribute %q", k)
		}
		if got := v.AsString(); got != want {
			t.Fatalf("span attribute %q = %q, want %q", k, got, want)
		}
	}
	if v, ok := attrs["gen_ai.usage.total_tokens"]; !ok || v.AsInt64() != 15 {
		t.Fatalf("gen_ai.usage.total_tokens = %v (ok=%v), want 15", v, ok)
	}
	for _, k := range []string{
		"gen_ai.framework", "gen_ai.span.kind", "dify.node.total_price",
		"dify.node.model_mode", "dify.event.signal", "dify.node.inputs",
	} {
		if _, ok := attrs[k]; ok {
			t.Fatalf("span attribute %q belongs to the companion log, not the span", k)
		}
	}
}

func TestNodeExecutionSpan_SkippedWithoutBoundaries(t *testing.T) {
	sr := installSpanRecorder(t)
	logs := captureNodeLogs(t)

	ev := sampleNodeEvent()
	ev.StartUnixNano, ev.EndUnixNano = 0, 0
	EmitNodeExecutionEvent(context.Background(), ev)

	if got := len(sr.Ended()); got != 0 {
		t.Fatalf("expected no span for a node with no boundaries, got %d", got)
	}
	nodeLogRecord(t, logs)
}

func TestNodeCompanionLogIsSupersetOfSpan(t *testing.T) {
	sr := installSpanRecorder(t)
	logs := captureNodeLogs(t)

	ev := sampleNodeEvent()
	ev.WorkflowID = "wf-1"
	ev.DifyTraceID = "dify-trace-1"
	EmitNodeExecutionEvent(context.Background(), ev)

	spans := sr.Ended()
	if len(spans) != 1 {
		t.Fatalf("expected exactly 1 span, got %d", len(spans))
	}
	rec := nodeLogRecord(t, logs)
	for _, kv := range spans[0].Attributes() {
		got, ok := rec[string(kv.Key)]
		if !ok {
			t.Fatalf("span attribute %q is missing from the companion log", kv.Key)
		}
		if fmt.Sprint(got) != fmt.Sprint(kv.Value.AsInterface()) {
			t.Fatalf("attribute %q: log has %v, span has %v", kv.Key, got, kv.Value)
		}
	}
}

func TestCompanionLogIsSupersetOfSpan(t *testing.T) {
	sr := installSpanRecorder(t)
	logExp := installMemLogProvider(t)

	ev := sampleEvent()
	ev.InvokeFrom = runtimeidentity.InvokeFromWebApp
	ev.Error = "boom"
	EmitWorkflowRunEvent(context.Background(), ev)

	spans := sr.Ended()
	if len(spans) != 1 {
		t.Fatalf("expected exactly 1 span, got %d", len(spans))
	}
	logAttrs := attrMap(t, logExp.all()[0])
	for _, kv := range spans[0].Attributes() {
		got, ok := logAttrs[string(kv.Key)]
		if !ok {
			t.Fatalf("span attribute %q is missing from the companion log", kv.Key)
		}
		if got.String() != logValue(kv.Value).String() {
			t.Fatalf("attribute %q: log has %v, span has %v", kv.Key, got, kv.Value)
		}
	}
}
