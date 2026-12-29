package handler

import (
	"context"
	"log/slog"
	"maps"

	"github.com/google/uuid"

	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
)

// TypeOps defines type-specific operations that concrete handlers must implement
type TypeOps interface {
	GetSecretFields(ctx context.Context, credential *pc.Credential) ([]string, error)
	GetTenantID(ctx context.Context, credential *pc.Credential) (string, error)
	Validate(ctx context.Context, credential *pc.Credential, tenantID, userID string) error
	ValidateBeforeCreate(ctx context.Context, credential *pc.Credential) error
	ValidateBeforeUpdate(ctx context.Context, credential *pc.Credential, existing *pc.Credential) error
	BuildProvider(ctx context.Context, credential *pc.Credential) (string, error)
	CreateInDify(ctx context.Context, input *CreateInput) (string, error)
	UpdateInDify(ctx context.Context, input *UpdateInput) error
	DeleteFromDify(ctx context.Context, difyCredentialID string) error
}

// CreateInput contains data needed to create a credential in Dify DB
type CreateInput struct {
	ID              string
	TenantID        string
	Provider        string
	Name            string
	EncryptedConfig string
	Join            *pc.CredentialTenantJoin // for extra context (e.g., userID)
	Credential      *pc.Credential           // for type-specific fields (e.g., customer model)
}

// UpdateInput contains data needed to update a credential in Dify DB
type UpdateInput struct {
	TenantID         string
	DifyCredentialID string
	Provider         string
	Name             string
	EncryptedConfig  string
	Credential       *pc.Credential // for type-specific fields (e.g., customer model)
}

// BaseHandler provides shared functionality for all handler types
type BaseHandler struct {
	credentialRepo    pc.CredentialRepo
	encryptionHelper  *pc.EncryptionHelper
	declarationHelper *pc.DeclarationHelper
	syncHelper        *pc.CredentialSyncHelper
	logger            *slog.Logger
}

// NewBaseHandler creates a new BaseHandler
func NewBaseHandler(
	credentialRepo pc.CredentialRepo,
	encryptionHelper *pc.EncryptionHelper,
	declarationHelper *pc.DeclarationHelper,
	syncHelper *pc.CredentialSyncHelper,
	logger *slog.Logger,
) *BaseHandler {
	return &BaseHandler{
		credentialRepo:    credentialRepo,
		encryptionHelper:  encryptionHelper,
		declarationHelper: declarationHelper,
		syncHelper:        syncHelper,
		logger:            logger,
	}
}

// GetDeclaration retrieves the plugin declaration for a credential
func (b *BaseHandler) GetDeclaration(ctx context.Context, credential *pc.Credential) (*plugin_entities.PluginDeclaration, error) {
	return b.declarationHelper.GetDeclaration(ctx, credential)
}

// Encrypt encrypts the credential's plugin args with the specified tenant key
func (b *BaseHandler) Encrypt(ctx context.Context, credential *pc.Credential, secretFields []string, tenantID string) error {
	return b.encryptionHelper.Encrypt(ctx, credential, secretFields, tenantID)
}

// Decrypt decrypts the credential's plugin args with the specified tenant key
func (b *BaseHandler) Decrypt(ctx context.Context, credential *pc.Credential, secretFields []string, tenantID string) error {
	return b.encryptionHelper.Decrypt(ctx, credential, secretFields, tenantID)
}

// GetHidden replaces sensitive field values with HIDDEN_TOKEN for display
func (b *BaseHandler) GetHidden(credential *pc.Credential, secretFields []string) error {
	return b.encryptionHelper.GetHidden(credential, secretFields)
}

// GetHiddenCredential gets secret fields and replaces values with HIDDEN_TOKEN
func (b *BaseHandler) GetHiddenCredential(ctx context.Context, ops TypeOps, credential *pc.Credential) error {
	secretFields, err := ops.GetSecretFields(ctx, credential)
	if err != nil {
		return err
	}
	return b.GetHidden(credential, secretFields)
}

// DecryptCopy creates a copy of the credential and decrypts it
func (b *BaseHandler) DecryptCopy(ctx context.Context, credential *pc.Credential, secretFields []string, tenantID string) (*pc.Credential, error) {
	decryptedCredential := &pc.Credential{
		PluginArgs: make(map[string]any),
	}
	maps.Copy(decryptedCredential.PluginArgs, credential.PluginArgs)

	if err := b.encryptionHelper.Decrypt(ctx, decryptedCredential, secretFields, tenantID); err != nil {
		return nil, err
	}

	return decryptedCredential, nil
}

// MergeHiddenTokens replaces HIDDEN_TOKEN values with actual decrypted values from existing credential
// Returns true if any non-hidden changes were detected
func (b *BaseHandler) MergeHiddenTokens(newCredential *pc.Credential, existingDecrypted *pc.Credential, secretFields []string) bool {
	return b.encryptionHelper.ReplaceHiddenTokens(newCredential, existingDecrypted, secretFields)
}

// EncryptForTenant encrypts credential for a specific tenant and returns the map
func (b *BaseHandler) EncryptForTenant(ctx context.Context, credential *pc.Credential, secretFields []string, tenantID string) (map[string]any, error) {
	return b.encryptionHelper.EncryptForTenant(ctx, credential, secretFields, tenantID)
}

// Keep the original model job ID scheme. Interactive allocations of dashboard
// credentials continue to use generated IDs.
func workspaceProjectionID(credential *pc.Credential, join *pc.CredentialTenantJoin) string {
	if !join.UseStableProjectionID && credential.ProvisioningHash == "" {
		return ""
	}
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(credential.ID+":"+join.AllocatedTenant)).String()
}

// SyncToWorkspace syncs a credential to a workspace: decrypt global → encrypt tenant → create in Dify → MQ sync → cache revoke
func (b *BaseHandler) SyncToWorkspace(ctx context.Context, ops TypeOps, credential *pc.Credential, join *pc.CredentialTenantJoin) (string, error) {
	// 1. Get secret fields (type-specific)
	secretFields, err := ops.GetSecretFields(ctx, credential)
	if err != nil {
		return "", err
	}

	// 2. Decrypt with global key (shared)
	decryptedArgs, err := b.encryptionHelper.DecryptArgs(ctx, credential.PluginArgs, secretFields, "")
	if err != nil {
		return "", err
	}

	// 3. Encrypt for tenant (shared)
	encrypted, err := b.encryptionHelper.EncryptForTenantArgs(ctx, decryptedArgs, secretFields, join.AllocatedTenant)
	if err != nil {
		return "", err
	}
	encryptedJSON, err := pc.MapToJSON(encrypted)
	if err != nil {
		return "", err
	}

	// 4. Build provider string (type-specific)
	provider, err := ops.BuildProvider(ctx, credential)
	if err != nil {
		return "", err
	}

	// 5. Get name
	name := join.DisplayName
	if name == "" {
		name = credential.DisplayName
	}

	id, err := ops.CreateInDify(ctx, &CreateInput{
		ID:              workspaceProjectionID(credential, join),
		TenantID:        join.AllocatedTenant,
		Provider:        provider,
		Name:            name,
		EncryptedConfig: encryptedJSON,
		Join:            join,
		Credential:      credential,
	})
	if err != nil {
		return "", err
	}

	// 7. MQ sync + cache revoke (shared)
	if err := b.syncHelper.SyncAndRevoke(ctx, id, join.AllocatedTenant); err != nil {
		return "", err
	}

	return id, nil
}

// SyncUpdate updates a credential in a workspace: decrypt global → encrypt tenant → update in Dify → MQ sync → cache revoke
func (b *BaseHandler) SyncUpdate(ctx context.Context, ops TypeOps, credential *pc.Credential, join *pc.CredentialTenantJoin) error {
	// 1. Get secret fields (type-specific)
	secretFields, err := ops.GetSecretFields(ctx, credential)
	if err != nil {
		return err
	}

	// 2. Decrypt with global key (shared)
	decryptedArgs, err := b.encryptionHelper.DecryptArgs(ctx, credential.PluginArgs, secretFields, "")
	if err != nil {
		return err
	}

	// 3. Encrypt for tenant (shared)
	encrypted, err := b.encryptionHelper.EncryptForTenantArgs(ctx, decryptedArgs, secretFields, join.AllocatedTenant)
	if err != nil {
		return err
	}
	encryptedJSON, err := pc.MapToJSON(encrypted)
	if err != nil {
		return err
	}

	// 4. Build provider string (type-specific)
	provider, err := ops.BuildProvider(ctx, credential)
	if err != nil {
		return err
	}

	// 5. Get name
	name := join.DisplayName
	if name == "" {
		name = credential.DisplayName
	}

	// 6. Update in Dify DB (type-specific)
	if err := ops.UpdateInDify(ctx, &UpdateInput{
		TenantID:         join.AllocatedTenant,
		DifyCredentialID: join.DifyCredentialId,
		Provider:         provider,
		Name:             name,
		EncryptedConfig:  encryptedJSON,
		Credential:       credential,
	}); err != nil {
		return err
	}

	// 7. MQ sync + cache revoke (shared)
	if err := b.syncHelper.SyncAndRevoke(ctx, join.DifyCredentialId, join.AllocatedTenant); err != nil {
		return err
	}

	return nil
}

// SyncDelete deletes a credential from a workspace: delete from Dify → cache revoke
func (b *BaseHandler) SyncDelete(ctx context.Context, ops TypeOps, difyCredentialID string, tenantID string) error {
	// 1. Delete from Dify DB (type-specific)
	if err := ops.DeleteFromDify(ctx, difyCredentialID); err != nil {
		return err
	}

	// 2. MQ delete + cache revoke (shared)
	if err := b.syncHelper.DeleteAndRevoke(ctx, difyCredentialID, tenantID); err != nil {
		return err
	}

	return nil
}

// SyncUpdateToWorkspaces syncs a credential update to all allocated workspaces
func (b *BaseHandler) SyncUpdateToWorkspaces(ctx context.Context, ops TypeOps, credential *pc.Credential, joins []*pc.CredentialTenantJoin) error {
	for _, join := range joins {
		if err := b.SyncUpdate(ctx, ops, credential, join); err != nil {
			b.logger.Error("failed to sync update to workspace", "error", err, "workspace", join.AllocatedTenant)
			return err
		}
	}
	return nil
}

// CreateEnterpriseCredential validates, encrypts, and creates a credential in enterprise DB
func (b *BaseHandler) CreateEnterpriseCredential(ctx context.Context, ops TypeOps, credential *pc.Credential) (*pc.Credential, error) {
	tenantID, err := ops.GetTenantID(ctx, credential)
	if err != nil {
		b.logger.Warn("Failed to get tenant ID for plugin", "plugin_id", credential.PluginID, "error", err)
	} else {
		if err := ops.Validate(ctx, credential, tenantID, "unknown"); err != nil {
			return nil, err
		}
	}

	declaration, err := b.GetDeclaration(ctx, credential)
	if err != nil {
		return nil, err
	}

	if err := ops.ValidateBeforeCreate(ctx, credential); err != nil {
		return nil, err
	}

	credential.PluginIcon = declaration.Icon
	credential.PluginName = declaration.Name
	credential.PluginIconDark = declaration.IconDark

	secretFields, err := ops.GetSecretFields(ctx, credential)
	if err != nil {
		return nil, err
	}

	if err := b.Encrypt(ctx, credential, secretFields, ""); err != nil {
		return nil, err
	}

	return b.credentialRepo.Create(ctx, credential)
}

// UpdateEnterpriseCredential validates, encrypts, and updates a credential in enterprise DB
func (b *BaseHandler) UpdateEnterpriseCredential(ctx context.Context, ops TypeOps, credential *pc.Credential, existing *pc.Credential) error {
	declaration, err := b.GetDeclaration(ctx, credential)
	if err != nil {
		b.logger.Error("failed to get plugin declaration", "error", err)
		return err
	}

	if err := ops.ValidateBeforeUpdate(ctx, credential, existing); err != nil {
		return err
	}

	secretFields, err := ops.GetSecretFields(ctx, credential)
	if err != nil {
		b.logger.Error("failed to get secret field names", "error", err)
		return err
	}

	if err := b.validateForUpdate(ctx, ops, credential, existing, secretFields); err != nil {
		return err
	}

	if err := b.Encrypt(ctx, credential, secretFields, ""); err != nil {
		b.logger.Error("failed to encrypt plugin args", "error", err)
		return err
	}

	credential.PluginIcon = declaration.Icon
	credential.PluginName = declaration.Name
	credential.PluginIconDark = declaration.IconDark

	return b.credentialRepo.Update(ctx, credential)
}

func (b *BaseHandler) validateForUpdate(ctx context.Context, ops TypeOps, credential, existing *pc.Credential, secretFields []string) error {
	decrypted, err := b.DecryptCopy(ctx, existing, secretFields, "")
	if err != nil && credential.ExpectedRevision != nil {
		return err
	}
	if err != nil {
		b.logger.Warn("Failed to decrypt existing credential, proceeding with validation", "credential_id", credential.ID, "error", err)
	} else {
		b.MergeHiddenTokens(credential, decrypted, secretFields)
		if credential.ExpectedRevision != nil {
			maps.Copy(decrypted.PluginArgs, credential.PluginArgs)
			credential.PluginArgs = decrypted.PluginArgs
		}
	}

	tenantID, err := ops.GetTenantID(ctx, credential)
	if err != nil {
		b.logger.Warn("Failed to get tenant ID for plugin", "plugin_id", credential.PluginID, "error", err)
		return nil
	}

	return ops.Validate(ctx, credential, tenantID, "unknown")
}
