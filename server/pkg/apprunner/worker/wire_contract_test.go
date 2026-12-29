package worker

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

// testdata frames are produced by the Python worker's own builders; regenerate
// with `make regen-wire-frames`.
func loadGoldenFrames(t *testing.T) map[string]frameEnvelope {
	t.Helper()
	raw, err := os.ReadFile("testdata/wire_frames.json")
	require.NoError(t, err, "run `make regen-wire-frames` in the app-runner dir")

	var byName map[string]frameEnvelope
	require.NoError(t, json.Unmarshal(raw, &byName))
	return byName
}

func TestGoDecodesEveryFrameThePythonWorkerSends(t *testing.T) {
	frames := loadGoldenFrames(t)

	for _, name := range []string{
		"ack", "pong", "task_event", "task_result", "task_result_chat",
		"node_telemetry", "workflow_telemetry",
		"load_result_success", "load_result_failure",
		"task_error_worker_busy", "task_error_revision_not_loaded",
		"task_error_workflow_execute_failed", "task_error_result_too_large",
	} {
		require.Contains(t, frames, name, "golden file is missing a frame")
		require.NotEmpty(t, frames[name].RequestID, "%s: reader routes by request_id", name)
	}

	t.Run("every task_event carries what runTask requires", func(t *testing.T) {
		for name, frame := range frames {
			if frame.Type != "task_event" {
				continue
			}
			var te taskEventData
			require.NoError(t, json.Unmarshal(frame.Data, &te), name)
			require.NotEmpty(t, te.Kind, "%s: runTask fails the run without kind", name)
			require.True(t, json.Valid(te.PublicPayload),
				"%s: runTask fails the run without public_payload", name)
		}
	})

	t.Run("workflow_telemetry carries explicit nesting context", func(t *testing.T) {
		event, ok := buildWorkflowRunEvent(sampleRC(), sampleTask(), frames["workflow_telemetry"].Data)
		require.True(t, ok)
		require.Equal(t, "22222222-2222-4222-8222-222222222222", event.RunID)
		require.Equal(t, sampleTask().WorkflowRunID, event.TraceRunID)
		require.Equal(t, "33333333-3333-4333-8333-333333333333", event.ParentNodeExecutionID)
		require.Equal(t, sampleTask().WorkflowRunID, event.ParentWorkflowRunID)
		require.Equal(t, "app-1", event.ParentAppID)
		require.Equal(t, "app-child", event.Inputs["sys.app_id"])
	})

	t.Run("every task_error decodes to a code this build knows", func(t *testing.T) {
		for name, frame := range frames {
			if frame.Type != "task_error" {
				continue
			}
			var terr taskErrorData
			require.NoError(t, json.Unmarshal(frame.Data, &terr), name)
			require.NotNil(t, terr.Error, name)
			require.Contains(t, taskFailureCodes, terr.Error.Code,
				"%s: python emits a failure code this build does not know", name)
		}
	})

	t.Run("task_result yields a run outcome", func(t *testing.T) {
		var tr taskResultData
		require.NoError(t, json.Unmarshal(frames["task_result"].Data, &tr))
		require.True(t, json.Valid(tr.PublicPayload))

		data, err := decodeRunData(tr.Outcome)
		require.NoError(t, err)
		require.Equal(t, "succeeded", data.Status)
		require.Equal(t, 7, data.TotalTokens)
	})

	t.Run("a chat task_result carries what the turn commit needs", func(t *testing.T) {
		var tr taskResultData
		require.NoError(t, json.Unmarshal(frames["task_result_chat"].Data, &tr))
		require.NotNil(t, tr.Chat)
		require.Equal(t, map[string]any{"total_tokens": float64(7)}, tr.Chat.Metadata["usage"])
		require.Equal(t, int64(1_000_000_000), tr.Chat.RequestStartedAtUnixNano)
		require.Equal(t, int64(2_500_000_000), tr.Chat.RequestFinishedAtUnixNano)
		require.Equal(t, int64(1_400_000_000), *tr.Chat.FirstOutputAtUnixNano)
		require.Equal(t, int64(2_200_000_000), *tr.Chat.LastOutputAtUnixNano)
		require.Equal(t, []RunFile{{
			ID:        "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee",
			Kind:      "tool",
			Name:      "chart.png",
			Extension: ".png",
			MIMEType:  "image/png",
			Size:      12,
		}}, tr.Chat.Files)
		require.Equal(t, []ChatVariable{{Name: "topic", ValueType: "string", Data: `"cats"`}}, tr.Chat.VariableUpdates)
	})

	t.Run("node_telemetry is the record itself", func(t *testing.T) {
		event, ok := buildNodeExecutionEvent(sampleRC(), sampleTask(), frames["node_telemetry"].Data)
		require.True(t, ok)
		require.Equal(t, "exec-1", event.NodeExecID)
		require.Equal(t, sampleTask().WorkflowRunID, event.RunID)
		require.Equal(t, "run", event.ToolName)
		require.Equal(t, "langgenius/search:1.0@test", event.PluginName)
	})

	t.Run("load_result decodes both outcomes", func(t *testing.T) {
		var success loadResultData
		require.NoError(t, json.Unmarshal(frames["load_result_success"].Data, &success))
		require.NotNil(t, success.Success)
		require.True(t, *success.Success)

		var failure loadResultData
		require.NoError(t, json.Unmarshal(frames["load_result_failure"].Data, &failure))
		require.NotNil(t, failure.Error)
		kind, ok := parseLoadFailureKind(failure.Error.Kind)
		require.True(t, ok, "python emits a failure kind Go does not know")
		require.Equal(t, appdeploy.PreparationFailureRevisionInvalid, kind)
	})
}

func TestValidateChatOutcomeRequiresRealTimingBoundaries(t *testing.T) {
	first := int64(1_400_000_000)
	last := int64(2_200_000_000)
	require.NoError(t, validateChatOutcome(&ChatOutcome{
		RequestStartedAtUnixNano:  1_000_000_000,
		RequestFinishedAtUnixNano: 2_500_000_000,
		FirstOutputAtUnixNano:     &first,
		LastOutputAtUnixNano:      &last,
	}))
	require.Error(t, validateChatOutcome(&ChatOutcome{}))
	require.Error(t, validateChatOutcome(&ChatOutcome{
		RequestStartedAtUnixNano:  1_000_000_000,
		RequestFinishedAtUnixNano: 2_500_000_000,
		FirstOutputAtUnixNano:     &first,
	}))
}

var taskFailureCodes = []string{
	"request_canceled",
	"request_timeout",
	"request_too_large",
	"result_too_large",
	"revision_not_loaded",
	"worker_busy",
	"worker_manager_stopped",
	"worker_not_running",
	"workflow_execute_failed",
	"workflow_request_error",
}
