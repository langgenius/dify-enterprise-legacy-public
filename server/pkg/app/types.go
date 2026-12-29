package app

import "time"

type DifyApp struct {
	ID               string
	AppModelConfigID string
	WorkflowID       string
	TenantID         string
	Name             string
	Mode             string
	IconType         string
	Icon             string
	IconBackground   string
	Status           string
	EnableSite       bool
	EnableAPI        bool
	APIRpm           int
	APIRph           int
	IsDemo           bool
	IsPublic         bool
	CreatedAt        time.Time
	UpdatedAt        time.Time
	IsUniversal      bool
}

// App represents a Dify app enriched with workspace and creator metadata.
// Used by the dashboard app selector.
type App struct {
	ID             string
	Name           string
	WorkspaceID    string
	WorkspaceName  string
	Status         string
	Mode           string
	Icon           string
	IconType       string
	IconBackground string
	CreatedByName  string
}

// SearchQuery provides parameters for searching apps across workspaces.
type SearchQuery struct {
	Name           string
	WorkspaceID    string
	ExcludeGroupID string // if set, caller passes excluded app IDs to repo
	Page           int32
	Limit          int32
}

// Site is a Dify published site row (DifySite).
type Site struct {
	AppCode string
	AppID   string
	Title   string
}
