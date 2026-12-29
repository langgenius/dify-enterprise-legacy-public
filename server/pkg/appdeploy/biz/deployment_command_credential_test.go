package biz

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

type deploymentCommandCredentialCatalog struct {
	credentials  []VisibleCredential
	customDenied bool
	tenantID     uuid.UUID
}

func (r *deploymentCommandCredentialCatalog) ListResolvable(_ context.Context, tenantID uuid.UUID, _ appdeploy.CredentialSlot) ([]VisibleCredential, error) {
	r.tenantID = tenantID
	return r.credentials, nil
}

func (r *deploymentCommandCredentialCatalog) CustomCredentialAllowed(context.Context, appdeploy.CredentialSlot) (bool, error) {
	return !r.customDenied, nil
}

func TestSlotCredentialsCandidates_DropsCustomCredentialsDeniedByPolicy(t *testing.T) {
	t.Parallel()

	slot := appdeploy.CredentialSlot{ProviderID: "langgenius/openai/openai", Category: appdeploy.PluginCategoryModel}
	enterprise := VisibleCredential{ID: uuid.New(), ProviderID: "openai", Category: slot.Category, FromEnterprise: true}
	custom := VisibleCredential{ID: uuid.New(), ProviderID: "openai", Category: slot.Category}

	tests := map[string]struct {
		customDenied bool
		want         []VisibleCredential
	}{
		"custom allowed": {want: []VisibleCredential{enterprise, custom}},
		"custom denied":  {customDenied: true, want: []VisibleCredential{enterprise}},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			catalog := &deploymentCommandCredentialCatalog{
				credentials:  []VisibleCredential{enterprise, custom},
				customDenied: test.customDenied,
			}

			credentials, err := loadSlotCredentials(t.Context(), catalog, uuid.New(), slot)

			require.NoError(t, err)
			require.Equal(t, test.want, credentials.candidates())
		})
	}
}

func TestDeploymentDraftBuilderResolveCredentialRefsUsesTenantScopedCatalog(t *testing.T) {
	t.Parallel()

	tenantID := uuid.New()
	revisionID := uuid.New()
	credentialID := uuid.New()
	reader := &deploymentCommandCredentialCatalog{credentials: []VisibleCredential{{
		ID:         credentialID,
		ProviderID: "openai",
		Category:   appdeploy.PluginCategoryModel,
	}}}
	builder := &DeploymentDraftBuilder{
		credentials: reader,
		now:         func() time.Time { return time.Time{} },
	}
	slot := appdeploy.CredentialSlot{
		ProviderID: "langgenius/openai/openai",
		Category:   appdeploy.PluginCategoryModel,
	}

	refs, err := builder.resolveCredentialRefs(t.Context(), tenantID, revisionID, []appdeploy.CredentialSlot{slot}, []CredentialSelection{{
		ProviderID:   slot.ProviderID,
		Category:     slot.Category,
		CredentialID: credentialID,
	}})

	require.NoError(t, err)
	require.Equal(t, tenantID, reader.tenantID)
	require.Len(t, refs, 1)
	require.Equal(t, revisionID, refs[0].RevisionID)
	require.Equal(t, credentialSlotKey(slot.ProviderID, slot.Category), refs[0].SlotKey)
	require.Equal(t, slot.ProviderID, refs[0].ProviderID)
	require.Equal(t, slot.Category, refs[0].Category)
	require.Equal(t, credentialID, refs[0].CredentialID)
}

func TestDeploymentDraftBuilderResolveCredentialRefsRejectsUnusableCredential(t *testing.T) {
	t.Parallel()

	slot := appdeploy.CredentialSlot{
		ProviderID: "langgenius/openai/openai",
		Category:   appdeploy.PluginCategoryModel,
	}
	credentialID := uuid.New()
	custom := VisibleCredential{ID: credentialID, ProviderID: "openai", Category: slot.Category}

	tests := map[string]struct {
		catalog *deploymentCommandCredentialCatalog
		wantErr error
	}{
		"unknown credential": {
			catalog: &deploymentCommandCredentialCatalog{},
			wantErr: ErrInvalidCredentialSelection,
		},
		"custom credential denied by policy": {
			catalog: &deploymentCommandCredentialCatalog{credentials: []VisibleCredential{custom}, customDenied: true},
			wantErr: ErrCredentialDeniedByPolicy,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			builder := &DeploymentDraftBuilder{
				credentials: test.catalog,
				now:         func() time.Time { return time.Time{} },
			}

			refs, err := builder.resolveCredentialRefs(t.Context(), uuid.New(), uuid.New(), []appdeploy.CredentialSlot{slot}, []CredentialSelection{{
				ProviderID:   slot.ProviderID,
				Category:     slot.Category,
				CredentialID: credentialID,
			}})

			require.ErrorIs(t, err, test.wantErr)
			require.Nil(t, refs)
		})
	}
}
