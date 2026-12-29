package telemetry

import (
	"context"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/log/global"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/otel/difyid"
)

type memLogExporter struct {
	mu      sync.Mutex
	records []sdklog.Record
}

func EmitWorkflowRunEvent(ctx context.Context, ev WorkflowRunEvent) {
	_ = (OTelSink{}).EmitWorkflowRunEvent(ctx, ev)
}

func (e *memLogExporter) Export(_ context.Context, records []sdklog.Record) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range records {
		e.records = append(e.records, records[i].Clone())
	}
	return nil
}

func (e *memLogExporter) Shutdown(context.Context) error   { return nil }
func (e *memLogExporter) ForceFlush(context.Context) error { return nil }

func (e *memLogExporter) all() []sdklog.Record {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]sdklog.Record(nil), e.records...)
}

func installMemLogProvider(t *testing.T) *memLogExporter {
	t.Helper()
	exp := &memLogExporter{}
	lp := sdklog.NewLoggerProvider(
		sdklog.WithProcessor(sdklog.NewSimpleProcessor(exp)),
	)
	prev := global.GetLoggerProvider()
	global.SetLoggerProvider(lp)
	t.Cleanup(func() {
		_ = lp.Shutdown(context.Background())
		global.SetLoggerProvider(prev)
	})
	return exp
}

func attrMap(t *testing.T, rec sdklog.Record) map[string]attribute.Value {
	t.Helper()
	out := make(map[string]attribute.Value, rec.AttributesLen())
	rec.WalkAttributes(func(kv attribute.KeyValue) bool {
		out[string(kv.Key)] = kv.Value
		return true
	})
	return out
}

const sampleRunID = "11111111-1111-4111-8111-111111111111"

func sampleEvent() WorkflowRunEvent {
	return WorkflowRunEvent{
		RunID:            sampleRunID,
		TraceRunID:       sampleRunID,
		WorkflowID:       "wf-1",
		WorkflowVersion:  "2026-08-28.1",
		Status:           "succeeded",
		Failed:           false,
		DurationSeconds:  1.5,
		TotalSteps:       4,
		PromptTokens:     80,
		CompletionTokens: 48,
		TotalTokens:      128,
		AppID:            "app-1",
		TenantID:         "tenant-1",
		RevisionID:       "ins-1",
		EnvironmentID:    "env-1",
		DeploymentID:     "deploy-1",
		ResponseMode:     "streaming",
		CreatedBy:        "user-1",
		CreatedByRole:    CreatedByRoleEndUser,
		InvokedBy:        "user:user-1",
		DifyTraceID:      "dify-trace-1",
		InvokeFrom:       runtimeidentity.InvokeFromWebApp,
	}
}

func TestEmitWorkflowRunEvent_Succeeded(t *testing.T) {
	exp := installMemLogProvider(t)

	ev := sampleEvent()
	before := time.Now()
	EmitWorkflowRunEvent(context.Background(), ev)
	after := time.Now()

	recs := exp.all()
	if len(recs) != 1 {
		t.Fatalf("expected exactly 1 LogRecord, got %d", len(recs))
	}
	rec := recs[0]

	if got := rec.EventName(); got != "dify.workflow.run" {
		t.Fatalf("EventName = %q, want dify.workflow.run", got)
	}
	if got := rec.Severity(); got != log.SeverityInfo {
		t.Fatalf("Severity = %v, want INFO for a succeeded run", got)
	}
	if got := rec.ObservedTimestamp(); got.Before(before) || got.After(after) {
		t.Fatalf("ObservedTimestamp = %v, want emit moment within [%v, %v]", got, before, after)
	}
	wantDuration := time.Duration(ev.DurationSeconds * float64(time.Second))
	if got := rec.ObservedTimestamp().Sub(rec.Timestamp()); got != wantDuration {
		t.Fatalf("end-start = %v, want %v (run duration)", got, wantDuration)
	}
	if got := rec.Timestamp(); got.After(before) {
		t.Fatalf("Timestamp = %v, want run start before the emit moment %v", got, before)
	}
	if rec.Body().Type() != attribute.INVALID {
		t.Fatalf("Body should be empty for a structured event, got %v", rec.Body())
	}

	attrs := attrMap(t, rec)
	wantStrings := map[string]string{
		"dify.event.signal":             "span_detail",
		"dify.runner":                   "apprunner",
		"dify.workflow.id":              "wf-1",
		"dify.workflow.version":         "2026-08-28.1",
		"dify.workflow.run_id":          sampleRunID,
		"dify.workflow.status":          "succeeded",
		"dify.workflow.error":           "",
		"dify.app_id":                   "app-1",
		"dify.tenant_id":                "tenant-1",
		"gen_ai.user.id":                "user-1",
		"dify.invoked_by":               "user:user-1",
		"dify.workflow.created_by_role": "end_user",
		"dify.trace_id":                 "dify-trace-1",
		"apprunner.revision_id":         "ins-1",
		"apprunner.environment_id":      "env-1",
		"apprunner.deployment_id":       "deploy-1",
		"dify.response_mode":            "streaming",
	}
	for k, want := range wantStrings {
		v, ok := attrs[k]
		if !ok {
			t.Fatalf("missing attribute %q", k)
		}
		if got := v.AsString(); got != want {
			t.Fatalf("attribute %q = %q, want %q", k, got, want)
		}
	}
	if v, ok := attrs["dify.workflow.elapsed_time"]; !ok || v.AsFloat64() != 1.5 {
		t.Fatalf("dify.workflow.elapsed_time = %v (ok=%v), want 1.5", v, ok)
	}
	if v, ok := attrs["gen_ai.usage.total_tokens"]; !ok || v.AsInt64() != 128 {
		t.Fatalf("gen_ai.usage.total_tokens = %v (ok=%v), want 128", v, ok)
	}
	if v, ok := attrs["gen_ai.usage.input_tokens"]; !ok || v.AsInt64() != 80 {
		t.Fatalf("gen_ai.usage.input_tokens = %v (ok=%v), want 80", v, ok)
	}
	if v, ok := attrs["gen_ai.usage.output_tokens"]; !ok || v.AsInt64() != 48 {
		t.Fatalf("gen_ai.usage.output_tokens = %v (ok=%v), want 48", v, ok)
	}
	if v, ok := attrs["dify.workflow.total_steps"]; !ok || v.AsInt64() != 4 {
		t.Fatalf("dify.workflow.total_steps = %v (ok=%v), want 4", v, ok)
	}
}

func TestWorkflowRunStdoutLogCanBeConfigured(t *testing.T) {
	installMemLogProvider(t)
	logs := captureNodeLogs(t)
	ev := sampleEvent()
	ev.Query = "hello"
	ev.IncludeContent = false

	if err := (OTelSink{}).EmitWorkflowRunEvent(t.Context(), ev); err != nil {
		t.Fatalf("EmitWorkflowRunEvent disabled: %v", err)
	}
	if got := logs(); len(got) != 0 {
		t.Fatalf("disabled stdout logs = %v, want none", got)
	}
	if err := (OTelSink{LogsStdoutEnabled: true}).EmitWorkflowRunEvent(t.Context(), ev); err != nil {
		t.Fatalf("EmitWorkflowRunEvent enabled: %v", err)
	}
	records := logs()
	if len(records) != 1 {
		t.Fatalf("enabled stdout logs = %d, want 1", len(records))
	}
	if got := records[0]["msg"]; got != "telemetry.span_detail" {
		t.Fatalf("msg = %v, want telemetry.span_detail", got)
	}
	if got := records[0][attrWorkflowQuery]; got != "ref:workflow_run_id="+ev.RunID {
		t.Fatalf("query = %v, want content reference", got)
	}
	if got := records[0][attrLogTenantID]; got != ev.TenantID {
		t.Fatalf("tenant_id = %v, want %s", got, ev.TenantID)
	}
	if got := records[0][attrLogUserID]; got != ev.CreatedBy {
		t.Fatalf("user_id = %v, want %s", got, ev.CreatedBy)
	}
	if records[0][attrLogTraceID] == "" || records[0][attrLogSpanID] == "" {
		t.Fatalf("trace correlation is incomplete: trace_id=%v span_id=%v", records[0][attrLogTraceID], records[0][attrLogSpanID])
	}
}

func TestEmitWorkflowRunEventRejectsMissingWorkflowVersion(t *testing.T) {
	ev := sampleEvent()
	ev.WorkflowVersion = "  "

	err := (OTelSink{}).EmitWorkflowRunEvent(t.Context(), ev)
	if err == nil {
		t.Fatal("expected an error for a workflow run without a version")
	}
}

func TestEmitWorkflowRunEvent_UsesEngineReportedBoundaries(t *testing.T) {
	exp := installMemLogProvider(t)

	created := time.Date(2026, 5, 25, 8, 0, 0, 0, time.UTC)
	finished := created.Add(90 * time.Second)
	ev := sampleEvent()
	ev.CreatedAtUnix = created.Unix()
	ev.FinishedAtUnix = finished.Unix()

	EmitWorkflowRunEvent(context.Background(), ev)

	recs := exp.all()
	if len(recs) != 1 {
		t.Fatalf("expected exactly 1 LogRecord, got %d", len(recs))
	}
	rec := recs[0]
	if got := rec.Timestamp(); !got.Equal(created) {
		t.Fatalf("Timestamp = %v, want the engine-reported start %v", got, created)
	}
	if got := rec.ObservedTimestamp(); !got.Equal(finished) {
		t.Fatalf("ObservedTimestamp = %v, want the engine-reported finish %v", got, finished)
	}
}

func TestEmitWorkflowRunEvent_ReconstructsBoundariesWhenUnreported(t *testing.T) {
	exp := installMemLogProvider(t)

	ev := sampleEvent()
	ev.Status = "abandoned"
	ev.CreatedAtUnix, ev.FinishedAtUnix = 0, 0
	before := time.Now()
	EmitWorkflowRunEvent(context.Background(), ev)
	after := time.Now()

	recs := exp.all()
	if len(recs) != 1 {
		t.Fatalf("expected exactly 1 LogRecord, got %d", len(recs))
	}
	rec := recs[0]
	if got := rec.ObservedTimestamp(); got.Before(before) || got.After(after) {
		t.Fatalf("ObservedTimestamp = %v, want emit moment within [%v, %v]", got, before, after)
	}
	wantDuration := time.Duration(ev.DurationSeconds * float64(time.Second))
	if got := rec.ObservedTimestamp().Sub(rec.Timestamp()); got != wantDuration {
		t.Fatalf("end-start = %v, want %v (run duration)", got, wantDuration)
	}
}

func TestEmitWorkflowRunEvent_Failed(t *testing.T) {
	exp := installMemLogProvider(t)

	ev := sampleEvent()
	ev.Status = "failed"
	ev.Failed = true
	EmitWorkflowRunEvent(context.Background(), ev)

	recs := exp.all()
	if len(recs) != 1 {
		t.Fatalf("expected exactly 1 LogRecord, got %d", len(recs))
	}
	if got := recs[0].Severity(); got != log.SeverityError {
		t.Fatalf("Severity = %v, want ERROR for a failed run", got)
	}
	if v, ok := attrMap(t, recs[0])["dify.workflow.status"]; !ok || v.AsString() != "failed" {
		t.Fatalf("dify.workflow.status = %v (ok=%v), want failed", v, ok)
	}
}

func TestErrToStringPointer(t *testing.T) {
	message := "workflow failed"
	var nilMessage *string

	tests := map[string]struct {
		err  any
		want string
	}{
		"nil pointer": {
			err: nilMessage,
		},
		"message pointer": {
			err:  &message,
			want: message,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := errToString(tc.err); got != tc.want {
				t.Fatalf("errToString() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestEmitWorkflowRunEvent_NoopSafe(t *testing.T) {
	prev := global.GetLoggerProvider()
	t.Cleanup(func() { global.SetLoggerProvider(prev) })
	EmitWorkflowRunEvent(context.Background(), sampleEvent())
}

func TestEmitWorkflowRunEvent_DeterministicID(t *testing.T) {
	exp := installMemLogProvider(t)

	tp := sdktrace.NewTracerProvider(sdktrace.WithSampler(sdktrace.AlwaysSample()))
	prevTP := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() {
		_ = tp.Shutdown(context.Background())
		otel.SetTracerProvider(prevTP)
	})
	ctx, span := tp.Tracer("test").Start(context.Background(), "apprunner.http")
	ambientTraceID := span.SpanContext().TraceID()

	ev := sampleEvent()
	EmitWorkflowRunEvent(ctx, ev)
	span.End()

	wantTrace, wantSpan, err := difyid.SpanContext(ev.RunID)
	if err != nil {
		t.Fatalf("difyid.SpanContext(%q): %v", ev.RunID, err)
	}
	recs := exp.all()
	if len(recs) != 1 {
		t.Fatalf("expected exactly 1 LogRecord, got %d", len(recs))
	}
	rec := recs[0]
	if got := rec.TraceID(); got != wantTrace {
		t.Fatalf("LogRecord TraceID = %v, want %v (derived from workflow_run_id)", got, wantTrace)
	}
	if rec.TraceID() == ambientTraceID {
		t.Fatal("LogRecord TraceID must be the deterministic id, not the ambient span's")
	}
	if got := rec.SpanID(); got != wantSpan {
		t.Fatalf("LogRecord SpanID = %v, want %v (derived from workflow_run_id)", got, wantSpan)
	}
}

func TestEmitWorkflowRunEvent_ContentGating(t *testing.T) {
	t.Run("on: inputs/outputs emitted as JSON", func(t *testing.T) {
		exp := installMemLogProvider(t)
		ev := sampleEvent()
		ev.IncludeContent = true
		ev.Inputs = map[string]any{"q": "hi"}
		ev.Outputs = map[string]any{"a": "ok"}
		EmitWorkflowRunEvent(context.Background(), ev)

		attrs := attrMap(t, exp.all()[0])
		if got, ok := attrs["dify.workflow.inputs"]; !ok || got.AsString() != `{"q":"hi"}` {
			t.Fatalf(`dify.workflow.inputs = %v (ok=%v), want {"q":"hi"}`, got, ok)
		}
		if got, ok := attrs["dify.workflow.outputs"]; !ok || got.AsString() != `{"a":"ok"}` {
			t.Fatalf(`dify.workflow.outputs = %v (ok=%v), want {"a":"ok"}`, got, ok)
		}
	})

	t.Run("off: inputs/outputs replaced by a run-id ref", func(t *testing.T) {
		exp := installMemLogProvider(t)
		ev := sampleEvent()
		ev.IncludeContent = false
		ev.Inputs = map[string]any{"q": "hi"}
		ev.Outputs = map[string]any{"a": "ok"}
		EmitWorkflowRunEvent(context.Background(), ev)

		attrs := attrMap(t, exp.all()[0])
		wantRef := "ref:workflow_run_id=" + sampleRunID
		for _, k := range []string{"dify.workflow.inputs", "dify.workflow.outputs"} {
			v, ok := attrs[k]
			if !ok {
				t.Fatalf("%s must still be emitted when IncludeContent is false", k)
			}
			if got := v.AsString(); got != wantRef {
				t.Fatalf("%s = %q, want %q", k, got, wantRef)
			}
		}
	})
}

func TestEmitWorkflowRunEvent_ErrorNotGated(t *testing.T) {
	exp := installMemLogProvider(t)
	ev := sampleEvent()
	ev.Status = "failed"
	ev.Failed = true
	ev.Error = "boom"
	ev.IncludeContent = false
	EmitWorkflowRunEvent(context.Background(), ev)

	attrs := attrMap(t, exp.all()[0])
	if got, ok := attrs["dify.workflow.error"]; !ok || got.AsString() != "boom" {
		t.Fatalf("dify.workflow.error = %v (ok=%v), want boom", got, ok)
	}
}
