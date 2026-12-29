package worker

import (
	"encoding/json"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/telemetry"
)

type workflowTelemetryFrame struct {
	TraceRunID            string         `json:"trace_run_id"`
	WorkflowRunID         string         `json:"workflow_run_id"`
	WorkflowID            string         `json:"workflow_id"`
	WorkflowVersion       string         `json:"workflow_version"`
	AppID                 string         `json:"app_id"`
	AppName               string         `json:"app_name"`
	WorkspaceName         string         `json:"workspace_name"`
	ParentNodeExecutionID string         `json:"parent_node_execution_id"`
	ParentWorkflowRunID   string         `json:"parent_workflow_run_id"`
	ParentAppID           string         `json:"parent_app_id"`
	Status                string         `json:"status"`
	Failed                bool           `json:"failed"`
	Error                 string         `json:"error"`
	StartNS               int64          `json:"start_ns"`
	EndNS                 int64          `json:"end_ns"`
	TotalSteps            int            `json:"total_steps"`
	PromptTokens          int            `json:"prompt_tokens"`
	CompletionTokens      int            `json:"completion_tokens"`
	TotalTokens           int            `json:"total_tokens"`
	Inputs                map[string]any `json:"inputs"`
	Outputs               map[string]any `json:"outputs"`
}

func buildWorkflowRunEvent(rc LoadedRevision, task RunTask, raw json.RawMessage) (telemetry.WorkflowRunEvent, bool) {
	if task.InvokeFrom == runtimeidentity.InvokeFromDebugger {
		return telemetry.WorkflowRunEvent{}, false
	}
	var frame workflowTelemetryFrame
	if err := json.Unmarshal(raw, &frame); err != nil ||
		frame.TraceRunID == "" || frame.WorkflowRunID == "" ||
		frame.WorkflowID == "" || frame.WorkflowVersion == "" || frame.AppID == "" ||
		frame.ParentNodeExecutionID == "" || frame.StartNS <= 0 ||
		frame.ParentWorkflowRunID == "" || frame.ParentAppID == "" ||
		frame.EndNS < frame.StartNS {
		return telemetry.WorkflowRunEvent{}, false
	}
	createdByRole := telemetry.CreatedByRoleEndUser
	if task.UserFrom == runtimeidentity.UserFromAccount {
		createdByRole = telemetry.CreatedByRoleAccount
	} else if task.UserFrom != runtimeidentity.UserFromEndUser {
		return telemetry.WorkflowRunEvent{}, false
	}

	return telemetry.WorkflowRunEvent{
		RunID:                 frame.WorkflowRunID,
		TraceRunID:            frame.TraceRunID,
		ParentNodeExecutionID: frame.ParentNodeExecutionID,
		ParentWorkflowRunID:   frame.ParentWorkflowRunID,
		ParentAppID:           frame.ParentAppID,
		WorkflowID:            frame.WorkflowID,
		WorkflowVersion:       frame.WorkflowVersion,
		Status:                frame.Status,
		Failed:                frame.Failed,
		DurationSeconds:       float64(frame.EndNS-frame.StartNS) / float64(time.Second),
		TotalSteps:            frame.TotalSteps,
		TotalTokens:           frame.TotalTokens,
		PromptTokens:          frame.PromptTokens,
		CompletionTokens:      frame.CompletionTokens,
		CreatedAtUnix:         time.Unix(0, frame.StartNS).Unix(),
		FinishedAtUnix:        time.Unix(0, frame.EndNS).Unix(),
		AppID:                 frame.AppID,
		AppName:               frame.AppName,
		WorkspaceName:         frame.WorkspaceName,
		TenantID:              rc.TenantID,
		RevisionID:            task.RevisionID,
		EnvironmentID:         rc.EnvironmentID,
		DeploymentID:          rc.DeploymentID,
		ResponseMode:          task.ResponseMode,
		CreatedBy:             task.UserID,
		DifyTraceID:           task.TraceID,
		CreatedByRole:         createdByRole,
		InvokedBy:             difyInvokedBy(task.UserID),
		InvokeFrom:            task.InvokeFrom,
		IncludeContent:        task.IncludeContent,
		Inputs:                frame.Inputs,
		Outputs:               frame.Outputs,
		Error:                 frame.Error,
	}, true
}
