package worker

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/telemetry"
)

type fakeTelemetrySink struct {
	emitWorkflow func(context.Context, telemetry.WorkflowRunEvent) error
	emitNode     func(context.Context, telemetry.NodeExecutionEvent) error
}

var _ BusinessTelemetrySink = fakeTelemetrySink{}

func (f fakeTelemetrySink) EmitWorkflowRunEvent(ctx context.Context, ev telemetry.WorkflowRunEvent) error {
	if f.emitWorkflow == nil {
		return nil
	}
	return f.emitWorkflow(ctx, ev)
}

func (f fakeTelemetrySink) EmitNodeExecutionEvent(ctx context.Context, ev telemetry.NodeExecutionEvent) error {
	if f.emitNode == nil {
		return nil
	}
	return f.emitNode(ctx, ev)
}

func mustJSON(m map[string]any) json.RawMessage {
	if _, ok := m["trace_run_id"]; !ok {
		m["trace_run_id"] = "11111111-1111-4111-8111-111111111111"
	}
	if _, ok := m["workflow_run_id"]; !ok {
		m["workflow_run_id"] = "11111111-1111-4111-8111-111111111111"
	}
	if _, ok := m["workflow_id"]; !ok {
		m["workflow_id"] = "workflow-task"
	}
	if _, ok := m["workflow_version"]; !ok {
		m["workflow_version"] = "1.0.0"
	}
	if _, ok := m["app_id"]; !ok {
		m["app_id"] = "app-task"
	}
	raw, err := json.Marshal(m)
	if err != nil {
		panic(err)
	}
	return raw
}

func sampleRC() LoadedRevision {
	return LoadedRevision{
		AppID:         "app-rc",
		TenantID:      "tenant-rc",
		EnvironmentID: "env-rc",
		DeploymentID:  "rel-rc",
		RevisionID:    "ins-rc",
	}
}

func sampleTask() RunTask {
	return RunTask{MaxExecutionTime: time.Hour,
		AppID:          "app-task",
		RevisionID:     "ins-task",
		WorkflowID:     "workflow-task",
		UserID:         "user-task",
		UserFrom:       runtimeidentity.UserFromEndUser,
		InvokeFrom:     runtimeidentity.InvokeFromWebApp,
		WorkflowRunID:  "11111111-1111-4111-8111-111111111111",
		TraceID:        "trace-task",
		IncludeContent: true,
	}
}

func sampleNodeTelemetryTask() RunTask {
	task := sampleTask()
	task.RunSecrets = &RunSecrets{Credentials: []RunCredential{{
		ProviderID: "langgenius/openai/openai",
		Category:   appdeploy.PluginCategoryModel,
	}}}
	return task
}

func TestBuildNodeExecutionEvent(t *testing.T) {
	tests := []struct {
		name   string
		data   map[string]any
		wantOK bool
		want   telemetry.NodeExecutionEvent
	}{
		{
			name: "llm succeeded with usage + cost",
			data: map[string]any{
				"node_exec_id":        "22222222-2222-4222-8222-222222222222",
				"node_id":             "llm1",
				"node_type":           "llm",
				"node_title":          "LLM",
				"status":              "succeeded",
				"failed":              false,
				"error":               nil,
				"start_ns":            float64(1000),
				"end_ns":              float64(2000),
				"completion_start_ns": float64(1300),
				"model":               "gpt-4o",
				"provider":            "openai",
				"model_mode":          "chat",
				"finish_reason":       "stop",
				"prompt_tokens":       float64(10),
				"completion_tokens":   float64(5),
				"total_tokens":        float64(15),
				"total_price":         "0.0012",
				"currency":            "USD",
				"predecessor_node_id": "start1",
				"iteration_id":        "iter1",
				"iteration_index":     float64(2),
				"content": map[string]any{
					"prompts":      []any{map[string]any{"role": "user"}},
					"completion":   "hi",
					"inputs":       map[string]any{"q": "hi"},
					"outputs":      map[string]any{"text": "hi"},
					"process_data": map[string]any{"model_name": "gpt-4o"},
				},
			},
			wantOK: true,
			want: telemetry.NodeExecutionEvent{
				RunID:                   "11111111-1111-4111-8111-111111111111",
				NodeExecID:              "22222222-2222-4222-8222-222222222222",
				NodeID:                  "llm1",
				NodeType:                "llm",
				NodeTitle:               "LLM",
				Status:                  "succeeded",
				Failed:                  false,
				Error:                   "",
				StartUnixNano:           1000,
				EndUnixNano:             2000,
				CompletionStartUnixNano: 1300,
				Model:                   "gpt-4o",
				Provider:                "langgenius/openai/openai",
				ModelMode:               "chat",
				FinishReason:            "stop",
				HasUsage:                true,
				PromptTokens:            10,
				CompletionTokens:        5,
				TotalTokens:             15,
				TotalPrice:              "0.0012",
				Currency:                "USD",
				PredecessorNodeID:       "start1",
				IterationID:             "iter1",
				IterationIndex:          new(2),
				AppID:                   "app-task",
				TenantID:                "tenant-rc",
				RevisionID:              "ins-task",
				EnvironmentID:           "env-rc",
				DeploymentID:            "rel-rc",
				UserID:                  "user-task",
				InvokedBy:               "user:user-task",
				InvokeFrom:              "web-app",
				WorkflowID:              "workflow-task",
				DifyTraceID:             "trace-task",
				IncludeContent:          true,
				Prompt:                  `[{"role":"user"}]`,
				Completion:              "hi",
				Inputs:                  map[string]any{"q": "hi"},
				Outputs:                 map[string]any{"text": "hi"},
				ProcessData:             map[string]any{"model_name": "gpt-4o"},
			},
		},
		{
			name: "failed node carries error + Failed, no usage",
			data: map[string]any{
				"node_exec_id": "33333333-3333-4333-8333-333333333333",
				"node_id":      "code1",
				"node_type":    "code",
				"status":       "failed",
				"failed":       true,
				"error":        "boom",
				"start_ns":     float64(1000),
				"end_ns":       float64(1500),
			},
			wantOK: true,
			want: telemetry.NodeExecutionEvent{
				RunID:          "11111111-1111-4111-8111-111111111111",
				NodeExecID:     "33333333-3333-4333-8333-333333333333",
				NodeID:         "code1",
				NodeType:       "code",
				Status:         "failed",
				Failed:         true,
				Error:          "boom",
				StartUnixNano:  1000,
				EndUnixNano:    1500,
				HasUsage:       false,
				AppID:          "app-task",
				TenantID:       "tenant-rc",
				RevisionID:     "ins-task",
				EnvironmentID:  "env-rc",
				DeploymentID:   "rel-rc",
				UserID:         "user-task",
				InvokedBy:      "user:user-task",
				InvokeFrom:     "web-app",
				WorkflowID:     "workflow-task",
				DifyTraceID:    "trace-task",
				IncludeContent: true,
			},
		},
		{
			name: "non-llm node: no model, no tokens",
			data: map[string]any{
				"node_exec_id": "44444444-4444-4444-8444-444444444444",
				"node_id":      "if1",
				"node_type":    "if-else",
				"status":       "succeeded",
				"start_ns":     float64(1000),
				"end_ns":       float64(1100),
			},
			wantOK: true,
			want: telemetry.NodeExecutionEvent{
				RunID:          "11111111-1111-4111-8111-111111111111",
				NodeExecID:     "44444444-4444-4444-8444-444444444444",
				NodeID:         "if1",
				NodeType:       "if-else",
				Status:         "succeeded",
				StartUnixNano:  1000,
				EndUnixNano:    1100,
				HasUsage:       false,
				AppID:          "app-task",
				TenantID:       "tenant-rc",
				RevisionID:     "ins-task",
				EnvironmentID:  "env-rc",
				DeploymentID:   "rel-rc",
				UserID:         "user-task",
				InvokedBy:      "user:user-task",
				InvokeFrom:     "web-app",
				WorkflowID:     "workflow-task",
				DifyTraceID:    "trace-task",
				IncludeContent: true,
			},
		},
		{
			name: "node inside an iteration container carries iteration + index",
			data: map[string]any{
				"node_exec_id":    "66666666-6666-4666-8666-666666666666",
				"node_id":         "tmpl1",
				"node_type":       "template-transform",
				"status":          "succeeded",
				"start_ns":        float64(1000),
				"end_ns":          float64(1100),
				"iteration_id":    "iter-9",
				"iteration_index": float64(0),
			},
			wantOK: true,
			want: telemetry.NodeExecutionEvent{
				RunID:          "11111111-1111-4111-8111-111111111111",
				NodeExecID:     "66666666-6666-4666-8666-666666666666",
				NodeID:         "tmpl1",
				NodeType:       "template-transform",
				Status:         "succeeded",
				StartUnixNano:  1000,
				EndUnixNano:    1100,
				HasUsage:       false,
				IterationID:    "iter-9",
				IterationIndex: new(0), // index 0 preserved, not collapsed to absent
				AppID:          "app-task",
				TenantID:       "tenant-rc",
				RevisionID:     "ins-task",
				EnvironmentID:  "env-rc",
				DeploymentID:   "rel-rc",
				UserID:         "user-task",
				InvokedBy:      "user:user-task",
				InvokeFrom:     "web-app",
				WorkflowID:     "workflow-task",
				DifyTraceID:    "trace-task",
				IncludeContent: true,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.wantOK {
				tt.data["node_index"] = 1
				tt.want.NodeIndex = 1
				tt.want.TraceRunID = sampleTask().WorkflowRunID
			}
			ev, ok := buildNodeExecutionEvent(sampleRC(), sampleNodeTelemetryTask(), mustJSON(tt.data))
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if !ok {
				return
			}
			if !reflect.DeepEqual(ev, tt.want) {
				t.Fatalf("event mismatch:\n got = %#v\nwant = %#v", ev, tt.want)
			}
		})
	}
}

func TestBuildNodeExecutionEventRejectsUnknownModelProvider(t *testing.T) {
	_, ok := buildNodeExecutionEvent(sampleRC(), sampleNodeTelemetryTask(), mustJSON(map[string]any{
		"node_exec_id": "22222222-2222-4222-8222-222222222222",
		"node_index":   1,
		"node_type":    "llm",
		"provider":     "anthropic",
	}))
	if ok {
		t.Fatal("unknown model provider must not enter business telemetry")
	}
}

func TestBuildNodeExecutionEventCarriesToolMetadata(t *testing.T) {
	event, ok := buildNodeExecutionEvent(sampleRC(), sampleNodeTelemetryTask(), mustJSON(map[string]any{
		"node_exec_id": "77777777-7777-4777-8777-777777777777",
		"node_index":   1,
		"node_type":    "tool",
		"tool_name":    "run",
		"plugin_name":  "langgenius/search:1.0@test",
	}))
	require.True(t, ok)
	require.Equal(t, "run", event.ToolName)
	require.Equal(t, "langgenius/search:1.0@test", event.PluginName)
}

func TestBuildNodeExecutionEvent_BadFrame(t *testing.T) {
	t.Run("missing node_exec_id", func(t *testing.T) {
		_, ok := buildNodeExecutionEvent(sampleRC(), sampleTask(), mustJSON(map[string]any{
			"node_id":   "x",
			"node_type": "llm",
		}))
		if ok {
			t.Fatal("expected ok=false for a frame missing node_exec_id")
		}
	})

	t.Run("missing node index", func(t *testing.T) {
		_, ok := buildNodeExecutionEvent(sampleRC(), sampleTask(), mustJSON(map[string]any{
			"node_exec_id": "22222222-2222-4222-8222-222222222222",
		}))
		if ok {
			t.Fatal("expected ok=false for a frame missing node_index")
		}
	})

	t.Run("undecodable data", func(t *testing.T) {
		_, ok := buildNodeExecutionEvent(sampleRC(), sampleTask(), json.RawMessage("{not json"))
		if ok {
			t.Fatal("expected ok=false for undecodable frame data")
		}
	})
}

func TestBuildNodeExecutionEventSkipsDebuggerRuns(t *testing.T) {
	task := sampleTask()
	task.InvokeFrom = runtimeidentity.InvokeFromDebugger
	_, ok := buildNodeExecutionEvent(sampleRC(), task, mustJSON(map[string]any{
		"node_exec_id": "22222222-2222-4222-8222-222222222222",
	}))
	if ok {
		t.Fatal("debugger node telemetry must be disabled")
	}
}

func TestBuildNodeExecutionEvent_RunIDFromFrameContext(t *testing.T) {
	raw := mustJSON(map[string]any{
		"workflow_run_id": "77777777-7777-4777-8777-777777777777",
		"node_exec_id":    "55555555-5555-4555-8555-555555555555",
		"node_index":      1,
		"node_type":       "llm",
		"status":          "succeeded",
	})
	ev, ok := buildNodeExecutionEvent(sampleRC(), sampleTask(), raw)
	if !ok {
		t.Fatal("expected ok=true")
	}
	require.Equal(t, "77777777-7777-4777-8777-777777777777", ev.RunID)
	require.Equal(t, sampleTask().WorkflowRunID, ev.TraceRunID)
}

func nodeTelemetryEnvelope(requestID string, record json.RawMessage) frameEnvelope {
	return frameEnvelope{Type: "node_telemetry", RequestID: requestID, Data: record}
}

func TestTelemetryHandler(t *testing.T) {
	p := &pythonProcess{telemetryCh: make(chan businessTelemetryEvent, 1), metrics: noopWorkerMetrics{}}
	handler := p.telemetryHandler(sampleRC(), sampleTask())
	handler(nodeTelemetryEnvelope("run-1", mustJSON(map[string]any{
		"node_exec_id": "22222222-2222-4222-8222-222222222222",
		"node_index":   1,
		"node_type":    "llm",
		"status":       "succeeded",
	})))
	got := <-p.telemetryCh
	require.Equal(t, "22222222-2222-4222-8222-222222222222", got.node.NodeExecID)
}
