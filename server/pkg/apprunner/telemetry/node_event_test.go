package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/otel/difyid"
)

const (
	sampleNodeRunID  = "11111111-1111-4111-8111-111111111111"
	sampleNodeExecID = "22222222-2222-4222-8222-222222222222"
)

func EmitNodeExecutionEvent(ctx context.Context, ev NodeExecutionEvent) {
	_ = (OTelSink{LogsStdoutEnabled: true}).EmitNodeExecutionEvent(ctx, ev)
}

func captureNodeLogs(t *testing.T) func() []map[string]any {
	t.Helper()
	buf := &bytes.Buffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	return func() []map[string]any {
		t.Helper()
		var out []map[string]any
		for line := range bytes.SplitSeq(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
			if len(line) == 0 {
				continue
			}
			rec := map[string]any{}
			if err := json.Unmarshal(line, &rec); err != nil {
				t.Fatalf("log line is not JSON: %v (%s)", err, line)
			}
			out = append(out, rec)
		}
		return out
	}
}

func nodeLogRecord(t *testing.T, logs func() []map[string]any) map[string]any {
	t.Helper()
	recs := logs()
	if len(recs) != 1 {
		t.Fatalf("expected exactly 1 log line, got %d", len(recs))
	}
	if got := recs[0]["msg"]; got != "telemetry.span_detail" {
		t.Fatalf("msg = %v, want telemetry.span_detail", got)
	}
	return recs[0]
}

func wantLogString(t *testing.T, rec map[string]any, key, want string) {
	t.Helper()
	v, ok := rec[key]
	if !ok {
		t.Fatalf("missing attribute %q", key)
	}
	got, ok := v.(string)
	if !ok {
		t.Fatalf("attribute %q = %v, want a string", key, v)
	}
	if got != want {
		t.Fatalf("attribute %q = %q, want %q", key, got, want)
	}
}

func wantLogNumber(t *testing.T, rec map[string]any, key string, want float64) {
	t.Helper()
	v, ok := rec[key]
	if !ok {
		t.Fatalf("missing numeric attribute %q", key)
	}
	got, ok := v.(float64)
	if !ok {
		t.Fatalf("attribute %q = %v, want a number", key, v)
	}
	if got != want {
		t.Fatalf("attribute %q = %v, want %v", key, got, want)
	}
}

func wantLogAbsent(t *testing.T, rec map[string]any, keys ...string) {
	t.Helper()
	for _, k := range keys {
		if _, ok := rec[k]; ok {
			t.Fatalf("attribute %q must be omitted, got %v", k, rec[k])
		}
	}
}

func sampleNodeEvent() NodeExecutionEvent {
	return NodeExecutionEvent{
		RunID:            sampleNodeRunID,
		TraceRunID:       sampleNodeRunID,
		NodeExecID:       sampleNodeExecID,
		NodeID:           "llm-node",
		NodeType:         "llm",
		NodeTitle:        "LLM",
		NodeIndex:        1,
		Status:           "succeeded",
		Failed:           false,
		StartUnixNano:    1000,
		EndUnixNano:      2000,
		Model:            "gpt-4o",
		Provider:         "langgenius/openai/openai",
		ModelMode:        "chat",
		FinishReason:     "stop",
		HasUsage:         true,
		PromptTokens:     10,
		CompletionTokens: 5,
		TotalTokens:      15,
		TotalPrice:       "0.0012",
		Currency:         "USD",
		AppID:            "app-1",
		TenantID:         "tenant-1",
		RevisionID:       "ins-1",
		EnvironmentID:    "env-1",
		DeploymentID:     "deploy-1",
		UserID:           "user-1",
		InvokedBy:        "user:user-1",
		InvokeFrom:       "web-app",
	}
}

func TestEmitNodeExecutionEvent(t *testing.T) {
	sr := installSpanRecorder(t)
	logs := captureNodeLogs(t)

	EmitNodeExecutionEvent(context.Background(), sampleNodeEvent())

	spans := sr.Ended()
	if len(spans) != 1 {
		t.Fatalf("expected exactly 1 span alongside the companion log, got %d", len(spans))
	}
	if got := spans[0].Name(); got != eventNameNodeExecution {
		t.Fatalf("span name = %q, want %q", got, eventNameNodeExecution)
	}

	rec := nodeLogRecord(t, logs)

	if got := rec["level"]; got != "INFO" {
		t.Fatalf("level = %v, want INFO for a succeeded node", got)
	}

	wantLogString(t, rec, "dify.event.signal", "span_detail")
	wantLogAbsent(t, rec, "dify.runner")
	wantLogString(t, rec, "dify.workflow.run_id", sampleNodeRunID)

	wantStrings := map[string]string{
		"dify.node.type":                "llm",
		"dify.node.id":                  "llm-node",
		"dify.node.title":               "LLM",
		"dify.node.status":              "succeeded",
		"gen_ai.request.model":          "gpt-4o",
		"gen_ai.provider.name":          "langgenius/openai/openai",
		"gen_ai.framework":              "dify",
		"gen_ai.span.kind":              "LLM",
		"gen_ai.response.finish_reason": "stop",
		"dify.node.model_mode":          "chat",
		"dify.node.execution_id":        sampleNodeExecID,
		"dify.node.total_price":         "0.0012",
		"dify.node.currency":            "USD",
		"dify.app_id":                   "app-1",
		"dify.tenant_id":                "tenant-1",
		"apprunner.revision_id":         "ins-1",
		"apprunner.environment_id":      "env-1",
		"apprunner.deployment_id":       "deploy-1",
		"gen_ai.user.id":                "user-1",
		"dify.node.invoked_by":          "user:user-1",
		"dify.invoke_from":              "web-app",
	}
	for k, want := range wantStrings {
		wantLogString(t, rec, k, want)
	}

	wantNumbers := map[string]float64{
		"gen_ai.usage.input_tokens":  10,
		"gen_ai.usage.output_tokens": 5,
		"gen_ai.usage.total_tokens":  15,
		"dify.node.elapsed_time":     1e-6,
		"dify.node.index":            1,
	}
	for k, want := range wantNumbers {
		wantLogNumber(t, rec, k, want)
	}

	wantLogAbsent(t, rec,
		"gen_ai.usage.prompt_tokens",
		"gen_ai.usage.completion_tokens",
	)

	wantTrace, err := difyid.TraceID(sampleNodeRunID)
	if err != nil {
		t.Fatalf("difyid.TraceID: %v", err)
	}
	wantSpan, err := difyid.SpanID(sampleNodeExecID)
	if err != nil {
		t.Fatalf("difyid.SpanID: %v", err)
	}
	wantLogString(t, rec, "trace_id", wantTrace.String())
	wantLogString(t, rec, "span_id", wantSpan.String())
	wantLogString(t, rec, "tenant_id", "tenant-1")
	wantLogString(t, rec, "user_id", "user-1")

	runSpan, err := difyid.SpanID(sampleNodeRunID)
	if err != nil {
		t.Fatalf("difyid.SpanID: %v", err)
	}
	if rec["span_id"] == runSpan.String() {
		t.Fatal("node span id must differ from the run root span id")
	}
	if got := spans[0].SpanContext().SpanID(); got != wantSpan {
		t.Fatalf("span SpanID = %v, want %v (the id the log reports)", got, wantSpan)
	}
}

func TestEmitNodeExecutionEventToolMetadataIsLogOnly(t *testing.T) {
	spans := installSpanRecorder(t)
	logs := captureNodeLogs(t)
	event := sampleNodeEvent()
	event.NodeType = "tool"
	event.ToolName = "run"
	event.PluginName = "langgenius/search:1.0@test"

	EmitNodeExecutionEvent(t.Context(), event)

	record := nodeLogRecord(t, logs)
	wantLogString(t, record, "gen_ai.tool.name", "run")
	wantLogString(t, record, "dify.plugin.name", "langgenius/search:1.0@test")

	ended := spans.Ended()
	if len(ended) != 1 {
		t.Fatalf("ended spans = %d, want 1", len(ended))
	}
	attributes := spanAttrMap(t, ended[0].Attributes())
	for _, key := range []string{"gen_ai.tool.name", "dify.plugin.name"} {
		if _, ok := attributes[key]; ok {
			t.Fatalf("span attribute %q belongs to the companion log", key)
		}
	}
}

func TestNodeExecutionStdoutLogCanBeDisabled(t *testing.T) {
	logs := captureNodeLogs(t)
	if err := (OTelSink{}).EmitNodeExecutionEvent(t.Context(), sampleNodeEvent()); err != nil {
		t.Fatalf("EmitNodeExecutionEvent: %v", err)
	}
	if got := logs(); len(got) != 0 {
		t.Fatalf("stdout logs = %v, want none", got)
	}
}

func TestEmitNodeExecutionEvent_Failed(t *testing.T) {
	logs := captureNodeLogs(t)
	ev := sampleNodeEvent()
	ev.Status = "failed"
	ev.Failed = true
	ev.Error = "boom"
	EmitNodeExecutionEvent(context.Background(), ev)

	rec := nodeLogRecord(t, logs)
	if got := rec["level"]; got != "ERROR" {
		t.Fatalf("level = %v, want ERROR for a failed node", got)
	}
	wantLogString(t, rec, "dify.node.error", "boom")
}

func TestEmitNodeExecutionEvent_SpanKinds(t *testing.T) {
	cases := map[string]string{
		"llm":                 "LLM",
		"knowledge-retrieval": "RETRIEVER",
		"tool":                "TOOL",
		"code":                "TASK",
		"if-else":             "TASK",
	}
	for nodeType, wantKind := range cases {
		t.Run(nodeType, func(t *testing.T) {
			logs := captureNodeLogs(t)
			ev := sampleNodeEvent()
			ev.NodeType = nodeType
			EmitNodeExecutionEvent(context.Background(), ev)
			wantLogString(t, nodeLogRecord(t, logs), "gen_ai.span.kind", wantKind)
		})
	}
}

func TestEmitNodeExecutionEvent_TokenGate(t *testing.T) {
	t.Run("no usage: gen_ai.usage.* omitted but cost/model_mode kept", func(t *testing.T) {
		logs := captureNodeLogs(t)
		ev := sampleNodeEvent()
		ev.NodeType = "code"
		ev.HasUsage = false
		ev.Model = ""
		ev.Provider = ""
		ev.PromptTokens, ev.CompletionTokens, ev.TotalTokens = 0, 0, 0
		ev.ModelMode = ""
		ev.FinishReason = ""
		EmitNodeExecutionEvent(context.Background(), ev)

		rec := nodeLogRecord(t, logs)
		wantLogAbsent(t, rec,
			"gen_ai.usage.input_tokens", "gen_ai.usage.output_tokens", "gen_ai.usage.total_tokens",
			"gen_ai.request.model", "gen_ai.provider.name",
		)
		wantLogString(t, rec, "dify.node.total_price", "0.0012")
	})

	t.Run("zero-token usage still emits (HasUsage gate, not >0)", func(t *testing.T) {
		logs := captureNodeLogs(t)
		ev := sampleNodeEvent()
		ev.HasUsage = true
		ev.PromptTokens, ev.CompletionTokens, ev.TotalTokens = 0, 0, 0
		EmitNodeExecutionEvent(context.Background(), ev)

		wantLogNumber(t, nodeLogRecord(t, logs), "gen_ai.usage.total_tokens", 0)
	})
}

func TestEmitNodeExecutionEvent_ContainerIDs(t *testing.T) {
	t.Run("present: iteration node with id + index 0, loop + parallel", func(t *testing.T) {
		logs := captureNodeLogs(t)
		ev := sampleNodeEvent()
		ev.IterationID = "iter-1"
		idx0 := 0
		ev.IterationIndex = &idx0
		ev.LoopID = "loop-1"
		idx3 := 3
		ev.LoopIndex = &idx3
		ev.ParallelID = "par-1"
		EmitNodeExecutionEvent(context.Background(), ev)

		rec := nodeLogRecord(t, logs)
		for k, want := range map[string]string{
			"dify.node.iteration_id": "iter-1",
			"dify.node.loop_id":      "loop-1",
			"dify.node.parallel_id":  "par-1",
		} {
			wantLogString(t, rec, k, want)
		}
		for k, want := range map[string]float64{
			"dify.node.iteration_index": 0,
			"dify.node.loop_index":      3,
		} {
			wantLogNumber(t, rec, k, want)
		}
	})

	t.Run("absent: no container ids emitted", func(t *testing.T) {
		logs := captureNodeLogs(t)
		EmitNodeExecutionEvent(context.Background(), sampleNodeEvent())
		wantLogAbsent(t, nodeLogRecord(t, logs),
			"dify.node.iteration_id", "dify.node.iteration_index",
			"dify.node.loop_id", "dify.node.loop_index", "dify.node.parallel_id",
		)
	})
}

func TestEmitNodeExecutionEvent_ContentGating(t *testing.T) {
	t.Run("content present", func(t *testing.T) {
		logs := captureNodeLogs(t)
		ev := sampleNodeEvent()
		ev.IncludeContent = true
		ev.Prompt = "[{\"role\":\"user\"}]"
		ev.Completion = "hello"
		ev.Inputs = map[string]any{"q": "hi"}
		ev.Outputs = map[string]any{"text": "hello"}
		ev.ProcessData = map[string]any{"model_name": "gpt-4o"}
		EmitNodeExecutionEvent(context.Background(), ev)

		rec := nodeLogRecord(t, logs)
		for k, want := range map[string]string{
			"gen_ai.prompt":          "[{\"role\":\"user\"}]",
			"gen_ai.completion":      "hello",
			"dify.node.inputs":       `{"q":"hi"}`,
			"dify.node.outputs":      `{"text":"hello"}`,
			"dify.node.process_data": `{"model_name":"gpt-4o"}`,
		} {
			wantLogString(t, rec, k, want)
		}
	})

	t.Run("include_content on but field empty: omitted", func(t *testing.T) {
		logs := captureNodeLogs(t)
		ev := sampleNodeEvent()
		ev.IncludeContent = true
		EmitNodeExecutionEvent(context.Background(), ev)
		wantLogAbsent(t, nodeLogRecord(t, logs),
			"gen_ai.prompt", "gen_ai.completion",
			"dify.node.inputs", "dify.node.outputs", "dify.node.process_data",
		)
	})

	t.Run("include_content off: every content field becomes a node ref", func(t *testing.T) {
		logs := captureNodeLogs(t)
		ev := sampleNodeEvent()
		ev.IncludeContent = false
		ev.Prompt = "[{\"role\":\"user\"}]"
		ev.Completion = "hello"
		ev.Inputs = map[string]any{"q": "hi"}
		ev.Outputs = map[string]any{"text": "hello"}
		ev.ProcessData = map[string]any{"model_name": "gpt-4o"}
		EmitNodeExecutionEvent(context.Background(), ev)

		rec := nodeLogRecord(t, logs)
		wantRef := "ref:node_execution_id=" + sampleNodeExecID
		for _, k := range []string{
			"gen_ai.prompt", "gen_ai.completion",
			"dify.node.inputs", "dify.node.outputs", "dify.node.process_data",
		} {
			wantLogString(t, rec, k, wantRef)
		}
	})
}

func TestEmitNodeExecutionEvent_InvalidIDsSkip(t *testing.T) {
	sr := installSpanRecorder(t)
	logs := captureNodeLogs(t)
	ev := sampleNodeEvent()
	ev.NodeExecID = "not-a-uuid"
	EmitNodeExecutionEvent(context.Background(), ev)

	if got := len(logs()); got != 0 {
		t.Fatalf("expected no log line for an unparseable node id, got %d", got)
	}
	if got := len(sr.Ended()); got != 0 {
		t.Fatalf("expected no span for an unparseable node id, got %d", got)
	}
}

func TestEmitNodeExecutionEvent_NoopSafe(t *testing.T) {
	logs := captureNodeLogs(t)
	EmitNodeExecutionEvent(context.Background(), sampleNodeEvent())
	nodeLogRecord(t, logs)
}
