package handler

import pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"

// SyncInput contains credential and join for sync operations
type SyncInput struct {
	Credential *pc.Credential
	Join       *pc.CredentialTenantJoin
}

// DeleteInput contains credential and IDs needed for delete operations
type DeleteInput struct {
	Credential       *pc.Credential
	DifyCredentialID string
	TenantID         string
}

// UsageCheckInput for batch usage check operations
type UsageCheckInput struct {
	DifyCredentialID string
	TenantID         string
}

// UsageResult contains the result of a usage check
type UsageResult struct {
	InUse     bool
	Workflows []*pc.WorkflowUsageInfo
	IsDefault bool
}
