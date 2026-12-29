package credentialsync

import "time"

const (
	// Redis keys for workspace credential sync queue. These literal names are a
	// wire contract with an external producer — do not rename (including adding
	// `{...}` hash tags, which Redis treats as part of the key) without
	// coordinating the matching change upstream, or producer and consumer
	// silently fork onto different lists.
	WorkspaceSyncQueue      = "enterprise:workspace:sync:queue"
	WorkspaceSyncProcessing = "enterprise:workspace:sync:processing"
	WorkspaceSyncDLQ        = "enterprise:workspace:sync:dlq" // Dead Letter Queue

	// Default configuration values
	DefaultMaxRetries        = 3
	DefaultRetryDelay        = 5 * time.Second
	DefaultProcessingTimeout = 100 * time.Second

	// Task types
	TaskTypeSyncToWorkspace      = "sync_to_workspace"      // Sync available credentials to new workspace
	TaskTypeCleanupFromWorkspace = "cleanup_from_workspace" // Cleanup ALL credentials when workspace deleted
)

// WorkspaceSyncTask represents a task to sync credentials for a workspace
type WorkspaceSyncTask struct {
	TaskID      string `json:"task_id"`
	WorkspaceID string `json:"workspace_id"`
	RetryCount  int    `json:"retry_count"`
	CreatedAt   string `json:"created_at"`
	Source      string `json:"source"`
	Type        string `json:"type"`
}
