package membersync

import "time"

const (
	// Redis keys for member sync queue. These literal names are a wire contract
	// with an external producer — do not rename (including adding `{...}` hash
	// tags, which Redis treats as part of the key) without coordinating the
	// matching change upstream, or producer and consumer silently fork onto
	// different lists.
	MemberSyncQueue      = "enterprise:member:sync:queue"
	MemberSyncProcessing = "enterprise:member:sync:processing"
	MemberSyncDLQ        = "enterprise:member:sync:dlq" // Dead Letter Queue

	// Default configuration values
	DefaultMaxRetries        = 3
	DefaultRetryDelay        = 5 * time.Second
	DefaultProcessingTimeout = 100 * time.Second

	// Task types
	TaskTypeSyncMemberDeletionFromWorkspace = "sync_member_deletion_from_workspace" // Sync member deletion from workspace
)

// MemberSyncTask represents a task to sync member deletion from workspace
type MemberSyncTask struct {
	TaskID      string `json:"task_id"`
	WorkspaceID string `json:"workspace_id"`
	MemberID    string `json:"member_id"`
	RetryCount  int    `json:"retry_count"`
	CreatedAt   string `json:"created_at"`
	Source      string `json:"source"`
	Type        string `json:"type"`
}
