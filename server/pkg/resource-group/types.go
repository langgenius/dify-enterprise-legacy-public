package resourcegroup

import (
	"time"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
)

type ResourceGroup struct {
	ID                        string
	Name                      string
	Description               string
	Enabled                   bool
	TokenQuota                int64
	TokenAction               v1.LimitAction
	RPMLimit                  int32
	RPMAction                 v1.LimitAction
	ConcurrencyLimit          int32
	ConcurrencyAction         v1.LimitAction
	RPMLimitReachedAt         *time.Time
	ConcurrencyLimitReachedAt *time.Time
	TokenLimitReachedAt       *time.Time
	CreatedAt                 time.Time
	UpdatedAt                 time.Time
}

type ResourceGroupApp struct {
	ID              string
	ResourceGroupID string
	AppID           string
	CreatedAt       time.Time
	// Cached from Dify DB in enterprise DB (refreshed periodically by StateWorker).
	AppName       string
	AppStatus     v1.AppStatus
	WorkspaceID   string
	WorkspaceName string
	// Enrich-only: fetched live from Dify DB, not stored in enterprise DB.
	Icon           string
	IconType       string
	IconBackground string
	CreatedByName  string
}

type TokenUsage struct {
	ResourceGroupID string
	AppID           string
	TokenCount      int64
	UpdatedAt       time.Time
}
