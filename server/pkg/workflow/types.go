package workflow

import "time"

const (
	TypeChat     = "chat"
	TypePipeline = "rag-pipeline"
	TypeWorkflow = "workflow"
)

type DifyWorkflow struct {
	ID                   string    `json:"id"`
	CreatedAt            time.Time `json:"created_at"`
	CreatedByID          string    `json:"created_by_id"`
	CreatedByName        string    `json:"created_by_name"`
	CreatedByEmail       string    `json:"created_by_email"`
	UpdatedAt            time.Time `json:"updated_at"`
	AppID                string    `json:"app_id"`
	AppIcon              string    `json:"app_icon"`
	AppName              string    `json:"app_name"`
	AppIconBackground    string    `json:"app_icon_background"`
	AppType              string    `json:"app_type"`
	Version              string    `json:"version"`
	VersionNumber        *int32    `json:"version_number,omitempty"`
	MarkedName           string    `json:"marked_name"`
	MarkedComment        string    `json:"marked_comment"`
	EnvironmentVariables string    `json:"environment_variables"`
}

type DifyWorkflowSelector struct {
	CredentialID string
	TenantID     string
	VersionNot   string
	IDIn         []string
}
