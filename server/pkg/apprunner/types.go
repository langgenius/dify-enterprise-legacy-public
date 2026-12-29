package apprunner

import (
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/worker"
)

const (
	ResponseModeBlocking  = "blocking"
	ResponseModeStreaming = "streaming"

	RunnerStatusOK       = "ok"
	RunnerStatusDegraded = "degraded"
	RunnerStatusNotReady = "not_ready"
)

type RevisionState string

const (
	RevisionPending   RevisionState = "pending"
	RevisionLoading   RevisionState = "loading"
	RevisionReady     RevisionState = "ready"
	RevisionFailed    RevisionState = "failed"
	RevisionUnloading RevisionState = "unloading"
)

type FailureStage string

const (
	FailureStageReconcile       FailureStage = "reconcile"
	FailureStageBundleFetch     FailureStage = "bundle_fetch"
	FailureStageDSLMaterialize  FailureStage = "dsl_materialize"
	FailureStageSecretPrepare   FailureStage = "secret_prepare"
	FailureStageGraphonLoad     FailureStage = "graphon_load"
	FailureStageWorkflowExecute FailureStage = "workflow_execute"
)

type WorkflowTarget struct {
	TenantID         string
	AppID            string
	EnvironmentID    string
	DeploymentID     string
	RevisionID       string
	Generation       int64
	RequestExpiresAt time.Time
}

func (t WorkflowTarget) coordinates() deploymentCoordinates {
	return deploymentCoordinates{tenantID: t.TenantID, appID: t.AppID, environmentID: t.EnvironmentID}
}

// ChatRequest is the chat-only part of a run request. Its presence is what
// makes a run a chat turn, and a chatflow revision requires it.
type ChatRequest struct {
	ParentMessageID *string
	Query           string
	ConversationID  string
}

type WorkflowRunRequest struct {
	Inputs         map[string]any
	ResponseMode   string
	UserID         string
	Files          []any
	TraceID        string
	TraceSessionID string
	TaskID         string
	Attribution    WorkflowRunAttribution
	Chat           *ChatRequest
}

type WorkflowRunData = worker.WorkflowRunData

type PreparedRevision struct {
	Kind            appdeploy.Kind `json:"kind"`
	AppName         string         `json:"app_name"`
	WorkspaceName   string         `json:"workspace_name"`
	SourceVersionID string         `json:"source_version_id"`
	SourceVersion   string         `json:"source_version"`
	DSLPath         string         `json:"dsl_path"`
	PreparedAt      time.Time      `json:"prepared_at"`
	// FilePolicy is what the control plane froze out of the DSL at deploy time.
	// Nil is a revision deployed before the policy existed, and leaves the
	// run's files unchecked here.
	FilePolicy *appdeploy.FilePolicy `json:"file_policy,omitempty"`
}

type PreparationFailure struct {
	Stage   FailureStage `json:"stage"`
	Message string       `json:"message"`
	At      time.Time    `json:"at"`
}

type RevisionDebugState struct {
	DeploymentID  string              `json:"deployment_id"`
	RevisionID    string              `json:"revision_id"`
	TenantID      string              `json:"tenant_id"`
	AppID         string              `json:"app_id"`
	EnvironmentID string              `json:"environment_id"`
	Generation    int64               `json:"generation"`
	State         RevisionState       `json:"state"`
	Prepared      *PreparedRevision   `json:"prepared,omitempty"`
	Failure       *PreparationFailure `json:"failure,omitempty"`
}

type DebugRevisionSummary struct {
	DeploymentID    string `json:"deployment_id"`
	RevisionID      string `json:"revision_id"`
	TenantID        string `json:"tenant_id"`
	AppID           string `json:"app_id"`
	EnvironmentID   string `json:"environment_id"`
	SourceVersionID string `json:"source_version_id"`
	Status          string `json:"status"`
	Loaded          bool   `json:"loaded"`
}

type DebugRevisionsResponse struct {
	Revisions []DebugRevisionSummary `json:"revisions"`
}

type HealthResponse struct {
	Status    string `json:"status"`
	RunnerID  string `json:"runner_id"`
	UptimeSec int64  `json:"uptime_sec"`
}

type ReadySummary struct {
	AssignedDeployments int `json:"assigned_deployments"`
	ReadyDeployments    int `json:"ready_deployments"`
	UnreadyDeployments  int `json:"unready_deployments"`
}

type ControlPlaneStatus struct {
	Reachable     bool       `json:"reachable"`
	LastSuccessAt *time.Time `json:"last_success_at,omitempty"`
}

type ReadyResponse struct {
	Status               string             `json:"status"`
	RunnerID             string             `json:"runner_id"`
	InitialReconcileDone bool               `json:"initial_reconcile_done"`
	Summary              ReadySummary       `json:"summary"`
	ControlPlane         ControlPlaneStatus `json:"control_plane"`
}

type DebugLoadRequest struct {
	DeploymentID  string         `json:"deployment_id,omitempty"`
	RevisionID    string         `json:"revision_id,omitempty"`
	TenantID      string         `json:"tenant_id,omitempty"`
	AppID         string         `json:"app_id,omitempty"`
	EnvironmentID string         `json:"environment_id,omitempty"`
	WorkflowID    string         `json:"workflow_id,omitempty"`
	YAML          string         `json:"yaml"`
	Credentials   map[string]any `json:"credentials,omitempty"`
	Reason        string         `json:"reason,omitempty"`
}

type DebugUnloadRequest struct {
	DeploymentID string `json:"deployment_id"`
	Reason       string `json:"reason,omitempty"`
}
