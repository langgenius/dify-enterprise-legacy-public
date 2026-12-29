package worker

import (
	"encoding/json"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

type frameEnvelope struct {
	Type      string          `json:"type"`
	RequestID string          `json:"request_id,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
}

type loadRevisionData struct {
	RevisionID           string                   `json:"revision_id,omitempty"`
	AppID                string                   `json:"app_id,omitempty"`
	AppName              string                   `json:"app_name,omitempty"`
	EnvironmentID        string                   `json:"environment_id,omitempty"`
	TenantID             string                   `json:"tenant_id,omitempty"`
	WorkspaceName        string                   `json:"workspace_name,omitempty"`
	DeploymentID         string                   `json:"deployment_id,omitempty"`
	SourceVersionID      string                   `json:"source_version_id,omitempty"`
	SourceVersion        string                   `json:"source_version,omitempty"`
	DSLPath              string                   `json:"dsl_path,omitempty"`
	LoadPlan             LoadPlan                 `json:"load_plan"`
	WorkflowTemplates    []WorkflowTemplateRef    `json:"workflow_templates,omitempty"`
	WorkflowToolBindings []workflowToolBindingRef `json:"workflow_tool_bindings,omitempty"`
}

type workflowToolBindingRef struct {
	CallerTemplateID string `json:"caller_template_id,omitempty"`
	ToolNodeID       string `json:"tool_node_id"`
	CalleeTemplateID string `json:"callee_template_id"`
}

func workflowToolBindingRefs(bindings []appdeploy.WorkflowToolBinding) []workflowToolBindingRef {
	refs := make([]workflowToolBindingRef, 0, len(bindings))
	for _, binding := range bindings {
		refs = append(refs, workflowToolBindingRef{
			CallerTemplateID: binding.CallerTemplateID,
			ToolNodeID:       binding.ToolNodeID,
			CalleeTemplateID: binding.CalleeTemplateID,
		})
	}
	return refs
}

type unloadRevisionData struct {
	RevisionID string `json:"revision_id,omitempty"`
}

type runTaskData struct {
	TaskID                   string      `json:"task_id,omitempty"`
	WorkflowRunID            string      `json:"workflow_run_id,omitempty"`
	WorkflowID               string      `json:"workflow_id,omitempty"`
	RevisionID               string      `json:"revision_id,omitempty"`
	ResponseMode             string      `json:"response_mode,omitempty"`
	ContentEnabled           bool        `json:"content_enabled,omitempty"`
	TraceID                  string      `json:"trace_id,omitempty"`
	TraceSessionID           string      `json:"trace_session_id,omitempty"`
	UserID                   string      `json:"user_id,omitempty"`
	UserFrom                 string      `json:"user_from,omitempty"`
	InvokeFrom               string      `json:"invoke_from,omitempty"`
	RequestStartedAtUnixNano int64       `json:"request_started_at_unix_nano"`
	Payload                  Payload     `json:"payload"`
	RunSecrets               *RunSecrets `json:"run_secrets"`
	FileContext              *RunFiles   `json:"file_context,omitempty"`
	Chat                     *ChatTurn   `json:"chat,omitempty"`
	MaxExecutionSteps        int64       `json:"max_execution_steps,omitempty"`
}

type taskEventData struct {
	Kind          string          `json:"kind,omitempty"`
	PublicPayload json.RawMessage `json:"public_payload,omitempty"`
}

type taskResultData struct {
	PublicPayload   json.RawMessage `json:"public_payload"`
	Outcome         json.RawMessage `json:"outcome"`
	EffectiveInputs map[string]any  `json:"effective_inputs"`
	Chat            *ChatOutcome    `json:"chat,omitempty"`
}

type WorkflowRunData struct {
	ID              string           `json:"id"`
	WorkflowID      string           `json:"workflow_id"`
	Status          string           `json:"status"`
	Outputs         map[string]any   `json:"outputs"`
	Error           *string          `json:"error"`
	ExceptionsCount int              `json:"exceptions_count"`
	ElapsedTime     float64          `json:"elapsed_time"`
	TotalTokens     int              `json:"total_tokens"`
	Usage           WorkflowRunUsage `json:"usage"`
	TotalSteps      int              `json:"total_steps"`
	CreatedAt       int64            `json:"created_at"`
	FinishedAt      int64            `json:"finished_at"`
}

type WorkflowRunUsage struct {
	PromptTokens     int      `json:"prompt_tokens"`
	CompletionTokens int      `json:"completion_tokens"`
	TotalTokens      int      `json:"total_tokens"`
	TimeToFirstToken *float64 `json:"time_to_first_token"`
}

// taskErrorData carries no run identity: the supervisor issued the run and is
// authoritative for task_id/workflow_run_id via its own request context.
type taskErrorData struct {
	Error *TaskFailure `json:"error,omitempty"`
}

type loadResultData struct {
	Success *bool            `json:"success,omitempty"`
	Error   *loadFailureData `json:"error,omitempty"`
}

type loadFailureData struct {
	Kind    string `json:"kind,omitempty"`
	Message string `json:"message,omitempty"`
}
