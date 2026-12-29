package worker

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/telemetry"
)

type BusinessTelemetrySink interface {
	EmitWorkflowRunEvent(context.Context, telemetry.WorkflowRunEvent) error
	EmitNodeExecutionEvent(context.Context, telemetry.NodeExecutionEvent) error
}

type noopBusinessTelemetrySink struct{}

func (noopBusinessTelemetrySink) EmitWorkflowRunEvent(context.Context, telemetry.WorkflowRunEvent) error {
	return nil
}

func (noopBusinessTelemetrySink) EmitNodeExecutionEvent(context.Context, telemetry.NodeExecutionEvent) error {
	return nil
}

type nodeTelemetryFrame struct {
	TraceRunID      string `json:"trace_run_id"`
	WorkflowRunID   string `json:"workflow_run_id"`
	WorkflowID      string `json:"workflow_id"`
	WorkflowVersion string `json:"workflow_version"`
	AppID           string `json:"app_id"`
	AppName         string `json:"app_name"`
	WorkspaceName   string `json:"workspace_name"`
	NodeExecID      string `json:"node_exec_id"`
	NodeID          string `json:"node_id"`
	NodeType        string `json:"node_type"`
	NodeTitle       string `json:"node_title"`
	NodeIndex       int    `json:"node_index"`
	ModelMode       string `json:"model_mode"`
	ToolName        string `json:"tool_name"`
	PluginName      string `json:"plugin_name"`
	Status          string `json:"status"`
	Failed          bool   `json:"failed"`
	Error           string `json:"error"`

	StartNS           int64 `json:"start_ns"`
	EndNS             int64 `json:"end_ns"`
	CompletionStartNS int64 `json:"completion_start_ns"`

	Model            string `json:"model"`
	Provider         string `json:"provider"`
	PromptTokens     *int   `json:"prompt_tokens"`
	CompletionTokens *int   `json:"completion_tokens"`
	TotalTokens      *int   `json:"total_tokens"`

	TotalPrice string `json:"total_price"`
	Currency   string `json:"currency"`

	FinishReason      string `json:"finish_reason"`
	PredecessorNodeID string `json:"predecessor_node_id"`

	IterationID    string `json:"iteration_id"`
	IterationIndex *int   `json:"iteration_index"`
	LoopID         string `json:"loop_id"`
	LoopIndex      *int   `json:"loop_index"`
	ParallelID     string `json:"parallel_id"`

	Content *nodeTelemetryContent `json:"content"`
}

type nodeTelemetryContent struct {
	Prompts     any            `json:"prompts"`
	Completion  string         `json:"completion"`
	Inputs      map[string]any `json:"inputs"`
	Outputs     map[string]any `json:"outputs"`
	ProcessData map[string]any `json:"process_data"`
}

func buildNodeExecutionEvent(rc LoadedRevision, task RunTask, raw json.RawMessage) (telemetry.NodeExecutionEvent, bool) {
	if task.InvokeFrom == runtimeidentity.InvokeFromDebugger {
		return telemetry.NodeExecutionEvent{}, false
	}
	var nf nodeTelemetryFrame
	if err := json.Unmarshal(raw, &nf); err != nil ||
		nf.TraceRunID == "" || nf.WorkflowRunID == "" || nf.WorkflowID == "" ||
		nf.WorkflowVersion == "" || nf.AppID == "" || nf.NodeExecID == "" ||
		nf.NodeIndex <= 0 {
		return telemetry.NodeExecutionEvent{}, false
	}
	provider, ok := modelProviderID(nf.Provider, task.RunSecrets)
	if !ok {
		return telemetry.NodeExecutionEvent{}, false
	}

	ev := telemetry.NodeExecutionEvent{
		RunID:                   nf.WorkflowRunID,
		TraceRunID:              nf.TraceRunID,
		NodeExecID:              nf.NodeExecID,
		NodeID:                  nf.NodeID,
		NodeType:                nf.NodeType,
		NodeTitle:               nf.NodeTitle,
		NodeIndex:               nf.NodeIndex,
		Status:                  nf.Status,
		Failed:                  nf.Failed,
		Error:                   nf.Error,
		StartUnixNano:           nf.StartNS,
		EndUnixNano:             nf.EndNS,
		CompletionStartUnixNano: nf.CompletionStartNS,
		Model:                   nf.Model,
		Provider:                provider,
		ModelMode:               nf.ModelMode,
		ToolName:                nf.ToolName,
		PluginName:              nf.PluginName,
		FinishReason:            nf.FinishReason,
		TotalPrice:              nf.TotalPrice,
		Currency:                nf.Currency,
		PredecessorNodeID:       nf.PredecessorNodeID,
		IterationID:             nf.IterationID,
		IterationIndex:          nf.IterationIndex,
		LoopID:                  nf.LoopID,
		LoopIndex:               nf.LoopIndex,
		ParallelID:              nf.ParallelID,
		AppID:                   nf.AppID,
		AppName:                 nf.AppName,
		WorkspaceName:           nf.WorkspaceName,
		WorkflowID:              nf.WorkflowID,
		DifyTraceID:             task.TraceID,
		TenantID:                rc.TenantID,
		RevisionID:              task.RevisionID,
		EnvironmentID:           rc.EnvironmentID,
		DeploymentID:            rc.DeploymentID,
		UserID:                  task.UserID,
		InvokedBy:               difyInvokedBy(task.UserID),
		InvokeFrom:              string(task.InvokeFrom),
		IncludeContent:          task.IncludeContent,
	}
	if task.Chat != nil {
		ev.ConversationID = task.Chat.ConversationID
		ev.MessageID = task.Chat.MessageID
	}

	if nf.PromptTokens != nil || nf.CompletionTokens != nil || nf.TotalTokens != nil {
		ev.HasUsage = true
		ev.PromptTokens = derefInt(nf.PromptTokens)
		ev.CompletionTokens = derefInt(nf.CompletionTokens)
		ev.TotalTokens = derefInt(nf.TotalTokens)
	}

	if nf.Content != nil {
		ev.Prompt = jsonStringOrEmpty(nf.Content.Prompts)
		ev.Completion = nf.Content.Completion
		ev.Inputs = nf.Content.Inputs
		ev.Outputs = nf.Content.Outputs
		ev.ProcessData = nf.Content.ProcessData
	}

	return ev, true
}

func modelProviderID(provider string, secrets *RunSecrets) (string, bool) {
	if provider == "" {
		return "", true
	}
	if secrets == nil {
		return "", false
	}

	resolved := ""
	for _, credential := range secrets.Credentials {
		if credential.Category != appdeploy.PluginCategoryModel {
			continue
		}
		providerID := credential.ProviderID
		if providerID != provider && providerID[strings.LastIndexByte(providerID, '/')+1:] != provider {
			continue
		}
		if resolved != "" && resolved != providerID {
			return "", false
		}
		resolved = providerID
	}
	return resolved, resolved != ""
}

func difyInvokedBy(userID string) string {
	return "user:" + userID
}

func derefInt(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func jsonStringOrEmpty(v any) string {
	if v == nil {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}
