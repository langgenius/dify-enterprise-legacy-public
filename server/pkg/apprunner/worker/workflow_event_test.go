package worker

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuildWorkflowRunEventCarriesChildContext(t *testing.T) {
	event, ok := buildWorkflowRunEvent(sampleRC(), sampleTask(), mustJSON(map[string]any{
		"trace_run_id":             sampleTask().WorkflowRunID,
		"workflow_run_id":          "22222222-2222-4222-8222-222222222222",
		"workflow_id":              "workflow-child",
		"workflow_version":         "1.0.0",
		"app_id":                   "app-child",
		"parent_node_execution_id": "33333333-3333-4333-8333-333333333333",
		"parent_workflow_run_id":   sampleTask().WorkflowRunID,
		"parent_app_id":            sampleTask().AppID,
		"status":                   "succeeded",
		"start_ns":                 int64(1_000_000_000),
		"end_ns":                   int64(2_500_000_000),
		"total_steps":              3,
		"prompt_tokens":            4,
		"completion_tokens":        5,
		"total_tokens":             9,
		"inputs":                   map[string]any{"sys.app_id": "app-child"},
		"outputs":                  map[string]any{"answer": "done"},
	}))

	require.True(t, ok)
	require.Equal(t, "22222222-2222-4222-8222-222222222222", event.RunID)
	require.Equal(t, sampleTask().WorkflowRunID, event.TraceRunID)
	require.Equal(t, "33333333-3333-4333-8333-333333333333", event.ParentNodeExecutionID)
	require.Equal(t, sampleTask().WorkflowRunID, event.ParentWorkflowRunID)
	require.Equal(t, sampleTask().AppID, event.ParentAppID)
	require.Equal(t, "app-child", event.AppID)
	require.Equal(t, "workflow-child", event.WorkflowID)
	require.Equal(t, 1.5, event.DurationSeconds)
	require.Equal(t, "app-child", event.Inputs["sys.app_id"])
}

func TestBuildWorkflowRunEventRejectsMissingParentContext(t *testing.T) {
	_, ok := buildWorkflowRunEvent(sampleRC(), sampleTask(), mustJSON(map[string]any{
		"trace_run_id":           sampleTask().WorkflowRunID,
		"workflow_run_id":        "22222222-2222-4222-8222-222222222222",
		"workflow_id":            "workflow-child",
		"workflow_version":       "1.0.0",
		"app_id":                 "app-child",
		"parent_workflow_run_id": sampleTask().WorkflowRunID,
		"parent_app_id":          sampleTask().AppID,
		"status":                 "succeeded",
		"start_ns":               int64(1_000_000_000),
		"end_ns":                 int64(2_000_000_000),
	}))

	require.False(t, ok)
}
