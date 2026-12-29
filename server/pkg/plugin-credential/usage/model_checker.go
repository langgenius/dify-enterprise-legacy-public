package usage

import (
	"context"

	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/provider"
)

// ModelCredentialUsageChecker checks usage for general model credentials.
type ModelCredentialUsageChecker struct {
	providerRepo provider.Repo
}

// NewModelCredentialUsageChecker creates a model usage checker.
func NewModelCredentialUsageChecker(
	providerRepo provider.Repo,
) *ModelCredentialUsageChecker {
	return &ModelCredentialUsageChecker{
		providerRepo: providerRepo,
	}
}

// CheckUsage checks whether a model credential is referenced by providers.
func (c *ModelCredentialUsageChecker) CheckUsage(ctx context.Context, difyCredentialID, tenantID string) (*UsageResult, error) {
	if difyCredentialID == "" || tenantID == "" {
		return &UsageResult{InUse: false}, nil
	}

	exists, err := c.providerRepo.Exists(ctx, &dify.ProviderSelector{
		TenantID:     &tenantID,
		CredentialID: &difyCredentialID,
	})
	if err != nil {
		return nil, err
	}

	return &UsageResult{
		InUse:     exists,
		Workflows: nil,
	}, nil
}
