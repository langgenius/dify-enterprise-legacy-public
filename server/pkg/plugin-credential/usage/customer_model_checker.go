package usage

import (
	"context"

	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify"
	providermodel "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/provider_model"
)

// CustomerModelCredentialUsageChecker checks usage for customer model credentials.
type CustomerModelCredentialUsageChecker struct {
	providerModelUsecase providermodel.CommonUsecase
}

// NewCustomerModelCredentialUsageChecker creates a customer model usage checker.
func NewCustomerModelCredentialUsageChecker(
	providerModelUsecase providermodel.CommonUsecase,
) *CustomerModelCredentialUsageChecker {
	return &CustomerModelCredentialUsageChecker{
		providerModelUsecase: providerModelUsecase,
	}
}

// CheckUsage checks whether a customer model credential is referenced by provider models.
func (c *CustomerModelCredentialUsageChecker) CheckUsage(ctx context.Context, difyCredentialID, tenantID string) (*UsageResult, error) {
	if difyCredentialID == "" || tenantID == "" {
		return &UsageResult{InUse: false}, nil
	}

	exists, err := c.providerModelUsecase.Exists(ctx, &dify.ProviderModelSelector{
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
