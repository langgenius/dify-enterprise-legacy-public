package pluginsync

import "time"

const (
	// Hash tag {enterprise:plugin:sync} keeps queue/processing/dlq in the same
	// Redis Cluster slot so RPOPLPUSH across them stays within a single slot.
	PluginSyncQueue      = "{enterprise:plugin:sync}:queue"
	PluginSyncProcessing = "{enterprise:plugin:sync}:processing"
	PluginSyncDLQ        = "{enterprise:plugin:sync}:dlq"

	DefaultMaxRetries        = 3
	DefaultRetryDelay        = 5 * time.Second
	DefaultProcessingTimeout = 100 * time.Second

	TaskTypeUninstallFromWorkspace = "uninstall_from_workspace"
)

type PluginSyncTask struct {
	TaskID      string `json:"task_id"`
	WorkspaceID string `json:"workspace_id"`
	RetryCount  int    `json:"retry_count"`
	CreatedAt   string `json:"created_at"`
	Source      string `json:"source"`
	Type        string `json:"type"`
}
