package telemetry

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMessageRunStdoutLogMatchesDifyContract(t *testing.T) {
	logs := captureNodeLogs(t)
	ttft := 0.4
	streamingDuration := 0.8
	ev := MessageRunEvent{
		MessageID:         "22222222-2222-4222-8222-222222222222",
		ConversationID:    "33333333-3333-4333-8333-333333333333",
		WorkflowRunID:     sampleNodeRunID,
		WorkflowID:        "workflow-1",
		AppID:             "app-1",
		TenantID:          "tenant-1",
		UserID:            "end-user-1",
		Status:            "normal",
		InvokeFrom:        "service-api",
		ConversationMode:  "advanced-chat",
		DurationSeconds:   2.5,
		PromptTokens:      10,
		CompletionTokens:  5,
		TotalTokens:       15,
		TimeToFirstToken:  &ttft,
		StreamingDuration: &streamingDuration,
		Streaming:         true,
		IncludeContent:    false,
		Inputs:            "",
		Outputs:           "world",
	}
	require.NoError(t, (OTelSink{LogsStdoutEnabled: true}).EmitMessageRunEvent(t.Context(), ev))

	records := logs()
	require.Len(t, records, 1)
	record := records[0]
	require.Equal(t, "telemetry.metric_only", record["msg"])
	require.Equal(t, eventNameMessageRun, record[attrEventName])
	require.Equal(t, signalMetricOnly, record[attrEventSignal])
	require.Equal(t, "service-api", record[attrInvokeFrom])
	require.Equal(t, "api", record[attrMessageFromSource])
	require.Equal(t, ev.UserID, record[attrMessageFromEndUserID])
	require.Equal(t, "", record[attrMessageFromAccountID])
	require.Equal(t, "normal", record[attrMessageStatus])
	require.Equal(t, ttft, record[attrMessageTTFT])
	require.Equal(t, streamingDuration, record[attrMessageStreamingDuration])
	require.Equal(t, ev.TenantID, record[attrLogTenantID])
	require.Equal(t, ev.UserID, record[attrLogUserID])
	require.Equal(t, "ref:message_id="+ev.MessageID, record[attrMessageInputs])
	require.Equal(t, "ref:message_id="+ev.MessageID, record[attrMessageOutputs])
}

func TestMessageRunStdoutLogIncludesStringContent(t *testing.T) {
	logs := captureNodeLogs(t)
	ev := MessageRunEvent{
		MessageID:      "22222222-2222-4222-8222-222222222222",
		ConversationID: "33333333-3333-4333-8333-333333333333",
		WorkflowRunID:  sampleNodeRunID,
		IncludeContent: true,
		Inputs:         "",
		Outputs:        "world",
	}

	require.NoError(t, (OTelSink{LogsStdoutEnabled: true}).EmitMessageRunEvent(t.Context(), ev))
	records := logs()
	require.Len(t, records, 1)
	require.Equal(t, "", records[0][attrMessageInputs])
	require.Equal(t, "world", records[0][attrMessageOutputs])
}

func TestMessageRunStdoutLogCanBeDisabled(t *testing.T) {
	logs := captureNodeLogs(t)
	ev := MessageRunEvent{
		MessageID:      "22222222-2222-4222-8222-222222222222",
		ConversationID: "33333333-3333-4333-8333-333333333333",
		WorkflowRunID:  sampleNodeRunID,
	}
	require.NoError(t, (OTelSink{}).EmitMessageRunEvent(t.Context(), ev))
	require.Empty(t, logs())
}
