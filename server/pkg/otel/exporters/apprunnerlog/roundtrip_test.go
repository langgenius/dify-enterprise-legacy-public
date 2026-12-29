package apprunnerlog

import (
	"context"
	"reflect"
	"sync"
	"testing"

	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/log/global"
	sdklog "go.opentelemetry.io/otel/sdk/log"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/telemetry"
)

type memLogExporter struct {
	mu      sync.Mutex
	records []sdklog.Record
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

func sdkAttrsToPdata(t *testing.T, rec sdklog.Record) pcommon.Map {
	t.Helper()
	m := pcommon.NewMap()
	rec.WalkAttributes(func(kv attribute.KeyValue) bool {
		switch kv.Value.Type() {
		case attribute.STRING:
			m.PutStr(string(kv.Key), kv.Value.AsString())
		case attribute.INT64:
			m.PutInt(string(kv.Key), kv.Value.AsInt64())
		case attribute.FLOAT64:
			m.PutDouble(string(kv.Key), kv.Value.AsFloat64())
		default:
			t.Fatalf("attribute %q has an unsupported kind %v for the workflow.run record", kv.Key, kv.Value.Type())
		}
		return true
	})
	return m
}

// TestWorkflowRunEvent_RoundTrip drives a real producer record through this
// exporter's read side. Producer and exporter each hold their own copy of the
// attribute keys; this is what proves the copies still spell the same thing.
func TestWorkflowRunEvent_RoundTrip(t *testing.T) {
	exp := installMemLogProvider(t)

	emitted := telemetry.WorkflowRunEvent{
		RunID:            "run-1",
		TraceRunID:       "11111111-1111-4111-8111-111111111111",
		WorkflowID:       "wf-1",
		WorkflowVersion:  "test-version",
		Status:           "succeeded",
		Failed:           true,
		DurationSeconds:  1.5,
		TotalSteps:       4,
		PromptTokens:     80,
		CompletionTokens: 48,
		TotalTokens:      128,
		AppID:            workflowRunAppID.String(),
		AppName:          "app-name-1",
		TenantID:         "tenant-1",
		WorkspaceName:    "workspace-name-1",
		RevisionID:       "revision-1",
		EnvironmentID:    "env-1",
		DeploymentID:     "deployment-1",
		ResponseMode:     "streaming",
		CreatedBy:        "user-1",
		CreatedByRole:    telemetry.CreatedByRoleAccount,
		InvokedBy:        "account:user-1",
		DifyTraceID:      "dify-trace-1",
		InvokeFrom:       runtimeidentity.InvokeFromWebApp,
		ConversationID:   "conversation-1",
		MessageID:        "message-1",
		IncludeContent:   true,
		Inputs:           map[string]any{"prompt": "sensitive input"},
		Outputs:          map[string]any{"answer": "sensitive output"},
		Query:            "hello",
		Error:            "node llm failed",
	}
	requireAllWireFieldsSet(t, emitted)

	if err := (telemetry.OTelSink{}).EmitWorkflowRunEvent(context.Background(), emitted); err != nil {
		t.Fatalf("emit workflow run event: %v", err)
	}

	recs := exp.all()
	if len(recs) != 1 {
		t.Fatalf("expected exactly 1 LogRecord, got %d", len(recs))
	}

	want := workflowRunEvent{
		Status:          "succeeded",
		DurationSeconds: 1.5,
		TotalTokens:     128,
		AppID:           workflowRunAppID,
		TenantID:        "tenant-1",
		RevisionID:      "revision-1",
		EnvironmentID:   "env-1",
		DeploymentID:    "deployment-1",
		CreatedBy:       "user-1",
		CreatedByRole:   "account",
		InvokeFrom:      "web-app",
		WorkflowError:   "node llm failed",
	}
	attrs := sdkAttrsToPdata(t, recs[0])
	got, err := parseWorkflowRunEvent(attrs)
	if err != nil {
		t.Fatalf("parse workflow run event: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round-trip mismatch:\n got = %+v\nwant = %+v", got, want)
	}

	wantRawAttributes := map[string]string{
		"dify.workflow.error": "node llm failed",
		"dify.workflow.id":    "wf-1",
		"dify.response_mode":  "streaming",
		"dify.trace_id":       "dify-trace-1",
		"dify.workflow.query": "hello",
	}
	for key, want := range wantRawAttributes {
		value, ok := attrs.Get(key)
		if !ok {
			t.Fatalf("%s is missing", key)
		}
		if value.AsString() != want {
			t.Fatalf("%s = %q, want %q", key, value.AsString(), want)
		}
	}
	if v, ok := attrs.Get("dify.workflow.version"); !ok || v.AsString() != "test-version" {
		t.Fatalf("dify.workflow.version = %q (present=%v), want %q", v.AsString(), ok, "test-version")
	}
	if v, ok := attrs.Get("dify.conversation.id"); !ok || v.AsString() != "conversation-1" {
		t.Fatalf("dify.conversation.id = %q (present=%v), want %q", v.AsString(), ok, "conversation-1")
	}
	if v, ok := attrs.Get("dify.message.id"); !ok || v.AsString() != "message-1" {
		t.Fatalf("dify.message.id = %q (present=%v), want %q", v.AsString(), ok, "message-1")
	}
}

func requireAllWireFieldsSet(t *testing.T, ev telemetry.WorkflowRunEvent) {
	t.Helper()
	exempt := map[string]bool{
		"Failed": true, "IncludeContent": true, "Inputs": true, "Outputs": true,
		"ParentNodeExecutionID": true, "ParentWorkflowRunID": true, "ParentAppID": true,
		// The run boundaries become the record's own timestamps, not attributes.
		"CreatedAtUnix": true, "FinishedAtUnix": true,
	}
	v := reflect.ValueOf(ev)
	typ := v.Type()
	for i := 0; i < v.NumField(); i++ {
		if exempt[typ.Field(i).Name] {
			continue
		}
		if v.Field(i).IsZero() {
			t.Fatalf("round-trip emitted.%s is the zero value; populate every wire field so a dropped field is detectable", typ.Field(i).Name)
		}
	}
}

func TestIntAttr_CoercesDouble(t *testing.T) {
	m := pcommon.NewMap()
	m.PutDouble("k", 128)
	if got := intAttr(m, "k"); got != 128 {
		t.Fatalf("intAttr(Double 128) = %d, want 128", got)
	}
}

func TestFloatAttr_CoercesInt(t *testing.T) {
	m := pcommon.NewMap()
	m.PutInt("k", 3)
	if got := floatAttr(m, "k"); got != 3 {
		t.Fatalf("floatAttr(Int 3) = %v, want 3", got)
	}
}

func TestAttrHelpers_MissingKeyZero(t *testing.T) {
	m := pcommon.NewMap()
	if got := stringAttr(m, "absent"); got != "" {
		t.Fatalf("stringAttr(absent) = %q, want empty", got)
	}
	if got := intAttr(m, "absent"); got != 0 {
		t.Fatalf("intAttr(absent) = %d, want 0", got)
	}
	if got := floatAttr(m, "absent"); got != 0 {
		t.Fatalf("floatAttr(absent) = %v, want 0", got)
	}
}

func TestParseWorkflowRunEventRequiresRunID(t *testing.T) {
	_, err := parseWorkflowRunEvent(pcommon.NewMap())
	if err == nil {
		t.Fatal("parseWorkflowRunEvent() error = nil, want missing workflow run id")
	}
}
