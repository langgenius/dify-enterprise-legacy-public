package biz

import (
	"context"
	"time"

	"github.com/google/uuid"
)

const (
	MaxModelCredentialJobItemsInFlight = 1000

	// MaxModelCredentialJobAttempts counts execution failures and abandoned leases.
	MaxModelCredentialJobAttempts = 3

	credentialJobQueued    = "queued"
	credentialJobRunning   = "running"
	credentialJobSucceeded = "succeeded"
	credentialJobFailed    = "failed"
)

type ModelCredentialJob struct {
	ID             uuid.UUID
	IdempotencyKey string
	RequestHash    string
	Operation      string
	PluginID       string
	PluginVersion  string
	Total          int
}

type ModelCredentialJobItem struct {
	ID             uuid.UUID
	JobID          uuid.UUID
	OperationID    uuid.UUID
	WorkspaceID    uuid.UUID
	Ordinal        int
	ItemRef        string
	PayloadHash    string
	EncryptedInput string
	Status         string
	Stage          string
	CredentialID   string
	Revision       string
	ErrorCode      string
	Retryable      bool
	Attempts       int
	NextRun        time.Time
	LeaseToken     string
}

type EnterpriseCredentialFilter struct {
	Type, PluginID, Keyword string
	Cursor                  uuid.UUID
	Limit                   int
}

// EnterpriseCredentialSummary contains only metadata safe for the Admin API.
type EnterpriseCredentialSummary struct {
	CredentialID            uuid.UUID
	Type, Name, Scope       string
	PluginID, PluginVersion string
	ModelName, ModelType    string
	Revision                time.Time
	IsShared, IsAllTenant   bool
	WorkspaceCount          int
}

type ModelCredentialAllocation struct {
	EnterpriseCredentialSummary
	ID, WorkspaceID      uuid.UUID
	Synchronized, Active bool
}

// ModelCredentialJobStore owns submission transactions, accounts for expired
// leases on claim, and fences each result update with the lease that claimed it.
type ModelCredentialJobStore interface {
	CheckAdmission(ctx context.Context, idempotencyKey string, itemCount int) (*ModelCredentialJob, error)
	Submit(ctx context.Context, job ModelCredentialJob, items []ModelCredentialJobItem) (ModelCredentialJob, error)
	Job(ctx context.Context, jobID uuid.UUID) (ModelCredentialJob, error)
	Counts(ctx context.Context, jobID uuid.UUID) (map[string]int, error)
	Items(ctx context.Context, jobID uuid.UUID, status string, cursor, limit int) ([]ModelCredentialJobItem, error)
	Claim(ctx context.Context, now time.Time, lease time.Duration) (*ModelCredentialJobItem, error)
	Finish(ctx context.Context, item ModelCredentialJobItem) error
	ProjectionExists(ctx context.Context, workspaceID, credentialID string, customModel bool) (bool, error)
	ToolProjectionExists(ctx context.Context, workspaceID, credentialID, provider string) (bool, error)
	ListEnterpriseCredentials(ctx context.Context, filter EnterpriseCredentialFilter) ([]EnterpriseCredentialSummary, error)
	Allocations(ctx context.Context, workspaceID uuid.UUID, pluginID string, cursor uuid.UUID, limit int) ([]ModelCredentialAllocation, error)
}
