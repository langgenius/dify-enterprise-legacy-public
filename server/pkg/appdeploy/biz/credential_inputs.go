package biz

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

type CredentialCatalogRepo interface {
	ListResolvable(ctx context.Context, tenantID uuid.UUID, slot appdeploy.CredentialSlot) ([]VisibleCredential, error)
	CustomCredentialAllowed(ctx context.Context, slot appdeploy.CredentialSlot) (bool, error)
}

type CredentialSelection struct {
	ProviderID   string
	Category     appdeploy.PluginCategory
	CredentialID uuid.UUID
}

type CredentialMaterializationQuery struct {
	CredentialID uuid.UUID
	ProviderID   string
	Category     appdeploy.PluginCategory
}

// Plaintext exists only during materialization and is never persisted or logged.
type MaterializedCredential struct {
	CredentialID uuid.UUID
	ProviderID   string
	Category     appdeploy.PluginCategory
	Plaintext    []byte
}

type VisibleCredential struct {
	ID             uuid.UUID
	ProviderID     string
	Category       appdeploy.PluginCategory
	DisplayName    string
	FromEnterprise bool
}

// Model slots accept Dify's short provider name; tool slots require an exact ID.
func CredentialMatchesSlot(providerID string, category appdeploy.PluginCategory, slot appdeploy.CredentialSlot) bool {
	if category != slot.Category {
		return false
	}
	if providerID == slot.ProviderID {
		return true
	}
	return slot.Category == appdeploy.PluginCategoryModel &&
		strings.HasSuffix(slot.ProviderID, "/"+providerID)
}

type slotCredentials struct {
	resolvable    []VisibleCredential
	customAllowed bool
}

func loadSlotCredentials(ctx context.Context, catalog CredentialCatalogRepo, tenantID uuid.UUID, slot appdeploy.CredentialSlot) (slotCredentials, error) {
	resolvable, err := catalog.ListResolvable(ctx, tenantID, slot)
	if err != nil {
		return slotCredentials{}, err
	}
	customAllowed, err := catalog.CustomCredentialAllowed(ctx, slot)
	if err != nil {
		return slotCredentials{}, err
	}
	return slotCredentials{resolvable: resolvable, customAllowed: customAllowed}, nil
}

func (s slotCredentials) allows(c VisibleCredential) bool {
	return c.FromEnterprise || s.customAllowed
}

func (s slotCredentials) candidates() []VisibleCredential {
	return slices.DeleteFunc(slices.Clone(s.resolvable), func(c VisibleCredential) bool { return !s.allows(c) })
}

func (s slotCredentials) check(credentialID uuid.UUID) error {
	i := slices.IndexFunc(s.resolvable, func(c VisibleCredential) bool { return c.ID == credentialID })
	if i < 0 {
		return ErrInvalidCredentialSelection
	}
	if !s.allows(s.resolvable[i]) {
		return ErrCredentialDeniedByPolicy
	}
	return nil
}

func credentialSlotKey(providerID string, category appdeploy.PluginCategory) string {
	return string(category) + ":" + providerID
}
