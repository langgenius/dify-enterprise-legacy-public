package usage

import (
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	pcerrors "github.com/langgenius/dify-enterprise/pkg/plugin-credential/errors"
)

// CredentialUsageRegistry resolves the correct usage checker based on credential type.
type CredentialUsageRegistry struct {
	toolChecker          CredentialUsageChecker
	modelChecker         CredentialUsageChecker
	customerModelChecker CredentialUsageChecker
}

// NewCredentialUsageRegistry creates a registry with all usage checkers.
func NewCredentialUsageRegistry(
	toolChecker *ToolCredentialUsageChecker,
	modelChecker *ModelCredentialUsageChecker,
	customerModelChecker *CustomerModelCredentialUsageChecker,
) *CredentialUsageRegistry {
	return &CredentialUsageRegistry{
		toolChecker:          toolChecker,
		modelChecker:         modelChecker,
		customerModelChecker: customerModelChecker,
	}
}

// GetChecker returns the appropriate usage checker for the given credential type.
func (r *CredentialUsageRegistry) GetChecker(credentialType v1.CredentialType, generalModel v1.GeneralModel) (CredentialUsageChecker, error) {
	switch credentialType {
	case v1.CredentialType_CREDENTIAL_TYPE_PLUGIN:
		return r.toolChecker, nil
	case v1.CredentialType_CREDENTIAL_TYPE_MODEL:
		if generalModel == v1.GeneralModel_GENERAL_MODEL_CUSTOMER {
			return r.customerModelChecker, nil
		}
		return r.modelChecker, nil
	default:
		return nil, pcerrors.ErrUnsupportedCredentialType
	}
}
