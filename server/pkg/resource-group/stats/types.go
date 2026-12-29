package stats

import v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"

type GroupSummary struct {
	TokenUsage int64
	TokenQuota int64
	AppCount   int64
	RPMStatus  v1.LimitStatus
	ConcStatus v1.LimitStatus
}

type AppStat struct {
	AppID         string
	AppName       string
	WorkspaceID   string
	WorkspaceName string
	AppStatus     v1.AppStatus
	TokenUsage    int64
	RPM           int64
	Concurrency   int64
}
