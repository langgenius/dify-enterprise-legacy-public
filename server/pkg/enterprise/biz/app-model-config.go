package biz

import (
	"context"
	"time"
)

type DifyAppModelConfigSelector struct {
	ID        string
	IDIn      []string
	AppID     string
	Provider  string
	Model     string
	Configs   string
	AgentMode string

	AgentModeContains string
}

type DifyAppModelConfig struct {
	ID                string
	AppID             string
	Provider          string
	Model             string
	Configs           string
	AgentMode         string
	AppIcon           string `json:"app_icon"`
	AppName           string `json:"app_name"`
	AppIconBackground string `json:"app_icon_background"`
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

type DifyAppModelConfigRepo interface {
	Get(ctx context.Context, selector *DifyAppModelConfigSelector) (*DifyAppModelConfig, error)
	List(ctx context.Context, selector *DifyAppModelConfigSelector, offset int, limit int) ([]*DifyAppModelConfig, error)
	ListWithoutPagination(ctx context.Context, selector *DifyAppModelConfigSelector) ([]*DifyAppModelConfig, error)
}
