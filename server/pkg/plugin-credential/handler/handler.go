package handler

import (
	"context"

	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
)

type Handler interface {
	GetProvider(ctx context.Context, credential *pc.Credential) (string, error)
	GetTenantID(ctx context.Context, credential *pc.Credential) (string, error)
	GetSecretFields(ctx context.Context, credential *pc.Credential) ([]string, error)
	GetDeclaration(ctx context.Context, credential *pc.Credential) (*plugin_entities.PluginDeclaration, error)
	GetHiddenCredential(ctx context.Context, credential *pc.Credential) error

	CheckUsage(ctx context.Context, difyCredentialID, tenantID string) (*UsageResult, error)
	Validate(ctx context.Context, credential *pc.Credential, tenantID, userID string) error
	ValidateBeforeCreate(ctx context.Context, credential *pc.Credential) error
	ValidateBeforeUpdate(ctx context.Context, credential *pc.Credential, existing *pc.Credential) error

	CreateEnterpriseCredential(ctx context.Context, credential *pc.Credential) (*pc.Credential, error)
	UpdateEnterpriseCredential(ctx context.Context, credential *pc.Credential, existing *pc.Credential) error

	SyncToWorkspace(ctx context.Context, credential *pc.Credential, join *pc.CredentialTenantJoin) (string, error)
	SyncUpdate(ctx context.Context, credential *pc.Credential, join *pc.CredentialTenantJoin) error
	SyncDelete(ctx context.Context, difyCredentialID string, tenantID string) error

	BatchSyncToWorkspace(ctx context.Context, items []*SyncInput) ([]string, error)
	BatchSyncUpdate(ctx context.Context, items []*SyncInput) error
	BatchSyncDelete(ctx context.Context, difyCredentialIDs []string, tenantIDs []string) error
}
