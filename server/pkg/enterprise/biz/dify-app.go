package biz

import (
	"context"
	"time"
)

type DifyAppSelector struct {
	ID               string
	IDIn             []string
	AppModelConfigID string

	Mode   string
	ModeIn []string
}

type DifyApp struct {
	ID               string
	AppModelConfigID string
	WorkflowID       string
	TenantID         string
	Name             string
	Mode             string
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

type DifyAppRepo interface {
	Get(ctx context.Context, selector *DifyAppSelector) (*DifyApp, error)
	List(ctx context.Context, selector *DifyAppSelector, offset int, limit int) ([]*DifyApp, error)
	ListWithoutPagination(ctx context.Context, selector *DifyAppSelector) ([]*DifyApp, error)
	ListPublishedWorkflow(ctx context.Context, tenantID string) ([]*DifyApp, error)
	ListPublishedAgent(ctx context.Context, tenantID string) ([]*DifyApp, error)
}
