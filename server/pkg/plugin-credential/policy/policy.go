package policy

import (
	"context"
	"slices"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/credentialregistry"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
)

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

// Manager defines the interface for type-specific policy and CRUD operations.
// Each credential type has its own implementation.
type Manager interface {
	// CredentialType returns the credential type this manager handles
	CredentialType() v1.CredentialType

	// InstallationType returns the installation type string for querying plugin installations
	// Returns "tool" for tools or "model" for models
	InstallationType() string

	// ================== Policy Operations ==================

	// Field accessors for CredentialPolicy
	Get(policy *pc.CredentialPolicy) (allowCustomToken bool, exceptPlugins []string)
	Set(policy *pc.CredentialPolicy, allowCustomToken bool, exceptPlugins []string)

	// Proto request extraction
	ExtractFromRequest(req *v1.UpdateCredentialPolicyRequest) (allowCustomToken bool, exceptPlugins []string)

	// MQ pattern type for syncing
	PatternType() credentialregistry.PatternType

	// CheckPolicyUsage checks customer credential usage when changing policy settings
	CheckPolicyUsage(ctx context.Context, policy *pc.CredentialPolicy) ([]*v1.CheckCredentialPolicyReplyItem, error)

	// IsProviderAllowedCustomCredentials checks if a provider is allowed to use custom credentials
	IsProviderAllowedCustomCredentials(policy *pc.CredentialPolicy, providerName string) bool
}

// allowedByAllowExcept evaluates the allow/except rule logic.
// If allow=true: provider is allowed unless it's in the except list (inverted).
// If allow=false: provider is denied unless it's in the except list (exception to deny).
func allowedByAllowExcept(allow bool, except []string, providerName string) bool {
	if allow {
		return !slices.Contains(except, providerName)
	}
	return slices.Contains(except, providerName)
}
