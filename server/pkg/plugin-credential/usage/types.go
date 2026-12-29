package usage

import (
	"context"

	usagetypes "github.com/langgenius/dify-enterprise/pkg/plugin-credential/usage/types"
)

// UsageResult contains the result of a usage check.
type UsageResult struct {
	InUse     bool
	Workflows []*usagetypes.WorkflowUsageInfo
	IsDefault bool
}

// CredentialUsageChecker defines how to check whether a credential is in use.
type CredentialUsageChecker interface {
	CheckUsage(ctx context.Context, difyCredentialID, tenantID string) (*UsageResult, error)
}
