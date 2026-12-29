package handler

import (
	"context"
	"fmt"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/daemonclient"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient/types"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	pcerrors "github.com/langgenius/dify-enterprise/pkg/plugin-credential/errors"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
)

type ModelHandler struct {
	*BaseHandler
	daemonClient               *daemonclient.DaemonClientset
	difyProviderCredentialRepo pc.DifyProviderCredentialRepo
	difyProviderRepo           pc.DifyProviderRepo
	loadBalancingUC            pc.LoadBalancingModelConfigCommonUsecase
	modelInstallationRepo      *plugin.ModelInstallationRepo
}

type ModelCreateInput struct {
	TenantID        string
	Provider        string
	Name            string
	EncryptedConfig string
}

var _ Handler = (*ModelHandler)(nil)

func NewModelHandler(
	baseHandler *BaseHandler,
	daemonClient *daemonclient.DaemonClientset,
	difyProviderCredentialRepo pc.DifyProviderCredentialRepo,
	difyProviderRepo pc.DifyProviderRepo,
	loadBalancingUC pc.LoadBalancingModelConfigCommonUsecase,
	modelInstallationRepo *plugin.ModelInstallationRepo,
) *ModelHandler {
	return &ModelHandler{
		BaseHandler:                baseHandler,
		daemonClient:               daemonClient,
		difyProviderCredentialRepo: difyProviderCredentialRepo,
		difyProviderRepo:           difyProviderRepo,
		loadBalancingUC:            loadBalancingUC,
		modelInstallationRepo:      modelInstallationRepo,
	}
}

func (h *ModelHandler) GetProvider(ctx context.Context, credential *pc.Credential) (string, error) {
	_, provider, err := h.getInstallationInfo(ctx, credential)
	return provider, err
}

func (h *ModelHandler) GetTenantID(ctx context.Context, credential *pc.Credential) (string, error) {
	if credential.ValidationTenantID != "" {
		return credential.ValidationTenantID, nil
	}
	tenantID, _, err := h.getInstallationInfo(ctx, credential)
	return tenantID, err
}

func (h *ModelHandler) getInstallationInfo(ctx context.Context, credential *pc.Credential) (tenantID, provider string, err error) {
	if credential.PluginVersion != "" {
		var identifier string
		identifier, err = h.declarationHelper.GetIdentifier(ctx, credential)
		if err == nil && identifier != "" {
			tenantID, provider, err = h.modelInstallationRepo.GetByIdentifier(ctx, identifier)
			if err == nil {
				return tenantID, provider, nil
			}
		}
	}
	return h.modelInstallationRepo.GetByPluginID(ctx, credential.PluginID)
}

func (h *ModelHandler) Validate(ctx context.Context, credential *pc.Credential, tenantID, userID string) error {
	if len(credential.PluginArgs) == 0 {
		return nil
	}

	schemas, err := h.credentialFormSchemas(ctx, credential)
	if err != nil {
		return err
	}

	provider, err := h.GetProvider(ctx, credential)
	if err != nil {
		return err
	}

	err = validateAndStoreReturned(credential, schemas, func(args map[string]any) (*types.ValidateCredentialsResult, error) {
		result, err := h.daemonClient.Models().ValidateModelProviderCredentials(
			ctx, tenantID, userID, credential.PluginID, provider, args,
		)
		if err != nil && credential.ValidationTenantID == "" {
			h.logger.Error("failed to validate model provider credentials", "error", err)
		}
		return result, err
	})
	return err
}

func (h *ModelHandler) ValidateBeforeCreate(ctx context.Context, credential *pc.Credential) error {
	return nil
}

func (h *ModelHandler) ValidateBeforeUpdate(ctx context.Context, credential *pc.Credential, existing *pc.Credential) error {
	return nil
}

func (h *ModelHandler) GetSecretFields(ctx context.Context, credential *pc.Credential) ([]string, error) {
	schemas, err := h.credentialFormSchemas(ctx, credential)
	if err != nil {
		return nil, err
	}
	return secretFieldNames(schemas), nil
}

func (h *ModelHandler) credentialFormSchemas(ctx context.Context, credential *pc.Credential) ([]plugin_entities.ModelProviderCredentialFormSchema, error) {
	declaration, err := h.declarationHelper.GetDeclaration(ctx, credential)
	if err != nil {
		return nil, err
	}
	if declaration.Model == nil || declaration.Model.ProviderCredentialSchema == nil {
		return []plugin_entities.ModelProviderCredentialFormSchema{}, nil
	}
	return declaration.Model.ProviderCredentialSchema.CredentialFormSchemas, nil
}

func (h *ModelHandler) BuildProvider(ctx context.Context, credential *pc.Credential) (string, error) {
	provider, err := h.GetProvider(ctx, credential)
	if err != nil {
		return "", err
	}
	return credential.PluginID + "/" + provider, nil
}

func (h *ModelHandler) CreateInDify(ctx context.Context, input *CreateInput) (string, error) {
	fields := &pc.DifyProviderCredentialFields{
		ID:              input.ID,
		TenantID:        &input.TenantID,
		ProviderName:    &input.Provider,
		CredentialName:  &input.Name,
		EncryptedConfig: &input.EncryptedConfig,
	}

	cred, err := h.difyProviderCredentialRepo.Create(ctx, fields)
	if err != nil && input.ID != "" {
		// The previous attempt may have written the projection before its lease expired.
		cred, err = h.difyProviderCredentialRepo.Get(ctx, &pc.DifyProviderCredentialSelector{ID: &input.ID, TenantID: &input.TenantID, ProviderName: &input.Provider})
	}
	if err != nil {
		h.logger.Error("failed to create model credential", "error", err)
		return "", err
	}

	h.logger.Debug("created model credential", "id", cred.ID)
	return cred.ID, nil
}

func (h *ModelHandler) UpdateInDify(ctx context.Context, input *UpdateInput) error {
	selector := &pc.DifyProviderCredentialSelector{
		ID: &input.DifyCredentialID,
	}
	if input.Credential != nil && input.Credential.LastRotationOperation != "" {
		selector.TenantID = &input.TenantID
	}
	fields := &pc.DifyProviderCredentialFields{
		ProviderName:    &input.Provider,
		CredentialName:  &input.Name,
		EncryptedConfig: &input.EncryptedConfig,
	}

	err := h.difyProviderCredentialRepo.Update(ctx, selector, fields)
	if err != nil {
		h.logger.Error("failed to update model credential", "error", err, "id", input.DifyCredentialID)
		return err
	}

	// Best-effort: don't fail the credential update if LB snapshot refresh fails.
	if n, lbErr := h.loadBalancingUC.UpdateSnapshotByCredentialID(ctx, input.DifyCredentialID, pc.CredentialSourceTypeProvider, input.EncryptedConfig, input.Name); lbErr != nil {
		if input.Credential != nil && input.Credential.LastRotationOperation != "" {
			return lbErr
		}
		h.logger.Error("failed to propagate snapshot to load balancing configs",
			"error", lbErr, "credential_id", input.DifyCredentialID)
	} else if n > 0 {
		h.logger.Debug("propagated snapshot to load balancing configs",
			"credential_id", input.DifyCredentialID, "rows", n)
	}

	h.logger.Debug("updated model credential", "id", input.DifyCredentialID)
	return nil
}

func (h *ModelHandler) DeleteFromDify(ctx context.Context, difyCredentialID string) error {
	// Hard-fail: leaving orphan LB rows after PC delete is worse than aborting.
	if n, lbErr := h.loadBalancingUC.DeleteByCredentialIDs(ctx, []string{difyCredentialID}, pc.CredentialSourceTypeProvider); lbErr != nil {
		h.logger.Error("failed to delete dependent load balancing configs",
			"error", lbErr, "credential_id", difyCredentialID)
		return lbErr
	} else if n > 0 {
		h.logger.Debug("deleted dependent load balancing configs",
			"credential_id", difyCredentialID, "rows", n)
	}

	selector := &pc.DifyProviderCredentialSelector{
		ID: &difyCredentialID,
	}

	err := h.difyProviderCredentialRepo.Delete(ctx, selector)
	if err != nil {
		h.logger.Error("failed to delete model credential", "error", err, "id", difyCredentialID)
		return err
	}

	h.logger.Debug("deleted model credential", "id", difyCredentialID)
	return nil
}

func (h *ModelHandler) Get(ctx context.Context, difyCredentialID string) (*pc.DifyProviderCredential, error) {
	selector := &pc.DifyProviderCredentialSelector{
		ID: &difyCredentialID,
	}
	return h.difyProviderCredentialRepo.Get(ctx, selector)
}

func (h *ModelHandler) CheckUsage(ctx context.Context, difyCredentialID, tenantID string) (*UsageResult, error) {
	exists, err := h.difyProviderRepo.Exists(ctx, &pc.DifyProviderSelector{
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

func (h *ModelHandler) BatchCreate(ctx context.Context, items []ModelCreateInput) ([]string, error) {
	if len(items) == 0 {
		return []string{}, nil
	}

	for i, item := range items {
		if item.TenantID == "" || item.Provider == "" || item.Name == "" || item.EncryptedConfig == "" {
			h.logger.Error("invalid batch item", "index", i)
			return nil, pcerrors.ErrInvalidCredentials
		}
	}

	var ids []string
	err := h.difyProviderCredentialRepo.WithTx(ctx, func(tx *dify_ent.Tx) error {
		now := time.Now().UTC()
		builders := make([]*dify_ent.DifyProviderCredentialCreate, 0, len(items))

		for _, item := range items {
			builder := tx.DifyProviderCredential.Create().
				SetCreatedAt(now).
				SetUpdatedAt(now).
				SetTenantID(item.TenantID).
				SetProviderName(item.Provider).
				SetCredentialName(item.Name).
				SetEncryptedConfig(item.EncryptedConfig)
			builders = append(builders, builder)
		}

		created, err := tx.DifyProviderCredential.CreateBulk(builders...).Save(ctx)
		if err != nil {
			return err
		}

		ids = make([]string, 0, len(created))
		for _, cred := range created {
			ids = append(ids, cred.ID.String())
		}
		return nil
	})
	if err != nil {
		h.logger.Error("failed to batch create model credentials", "error", err, "count", len(items))
		return nil, err
	}

	h.logger.Debug("batch created model credentials", "count", len(ids))
	return ids, nil
}

func (h *ModelHandler) BatchDelete(ctx context.Context, difyCredentialIDs []string) error {
	if len(difyCredentialIDs) == 0 {
		return nil
	}

	if _, lbErr := h.loadBalancingUC.DeleteByCredentialIDs(ctx, difyCredentialIDs, pc.CredentialSourceTypeProvider); lbErr != nil {
		h.logger.Error("failed to batch delete dependent load balancing configs",
			"error", lbErr, "count", len(difyCredentialIDs))
		return lbErr
	}

	selector := &pc.DifyProviderCredentialSelector{
		IDIn: difyCredentialIDs,
	}

	err := h.difyProviderCredentialRepo.Delete(ctx, selector)
	if err != nil {
		h.logger.Error("failed to batch delete model credentials", "error", err, "count", len(difyCredentialIDs))
		return err
	}

	h.logger.Debug("batch deleted model credentials", "count", len(difyCredentialIDs))
	return nil
}

func (h *ModelHandler) BatchCheckUsage(ctx context.Context, items []UsageCheckInput) (map[string]*UsageResult, error) {
	result := make(map[string]*UsageResult)
	if len(items) == 0 {
		return result, nil
	}

	credentialIDs := make([]string, 0, len(items))
	for _, item := range items {
		credentialIDs = append(credentialIDs, item.DifyCredentialID)
	}

	providers, err := h.difyProviderRepo.ListWithoutPagination(ctx, &pc.DifyProviderSelector{
		CredentialIDIn: credentialIDs,
	})
	if err != nil {
		h.logger.Error("failed to batch check model credential usage", "error", err)
		return nil, err
	}

	inUseMap := make(map[string]bool, len(providers))
	for _, provider := range providers {
		if provider.CredentialID != "" {
			inUseMap[provider.CredentialID] = true
		}
	}

	for _, item := range items {
		result[item.DifyCredentialID] = &UsageResult{
			InUse:     inUseMap[item.DifyCredentialID],
			Workflows: nil,
		}
	}

	return result, nil
}

func (h *ModelHandler) GetHiddenCredential(ctx context.Context, credential *pc.Credential) error {
	return h.BaseHandler.GetHiddenCredential(ctx, h, credential)
}

func (h *ModelHandler) CreateEnterpriseCredential(ctx context.Context, credential *pc.Credential) (*pc.Credential, error) {
	return h.BaseHandler.CreateEnterpriseCredential(ctx, h, credential)
}

func (h *ModelHandler) UpdateEnterpriseCredential(ctx context.Context, credential *pc.Credential, existing *pc.Credential) error {
	return h.BaseHandler.UpdateEnterpriseCredential(ctx, h, credential, existing)
}

func (h *ModelHandler) SyncToWorkspace(ctx context.Context, credential *pc.Credential, join *pc.CredentialTenantJoin) (string, error) {
	id, err := h.BaseHandler.SyncToWorkspace(ctx, h, credential, join)
	if err != nil {
		return "", err
	}

	provider, err := h.BuildProvider(ctx, credential)
	if err != nil {
		return "", err
	}

	if err := h.ensureProviderExists(ctx, join.AllocatedTenant, provider); err != nil {
		h.logger.Error("failed to ensure provider exists", "error", err)
		return "", err
	}

	return id, nil
}

func (h *ModelHandler) ensureProviderExists(ctx context.Context, tenantID, providerName string) error {
	exists, err := h.difyProviderRepo.Exists(ctx, &pc.DifyProviderSelector{
		TenantID:     &tenantID,
		ProviderName: &providerName,
	})
	if err != nil {
		return err
	}
	if exists {
		return nil
	}

	providerType := "custom"
	isValid := true
	_, err = h.difyProviderRepo.Create(ctx, &pc.DifyProviderFields{
		TenantID:     &tenantID,
		ProviderName: &providerName,
		ProviderType: &providerType,
		IsValid:      &isValid,
	})
	return err
}

func (h *ModelHandler) SyncUpdate(ctx context.Context, credential *pc.Credential, join *pc.CredentialTenantJoin) error {
	return h.BaseHandler.SyncUpdate(ctx, h, credential, join)
}

func (h *ModelHandler) SyncDelete(ctx context.Context, difyCredentialID string, tenantID string) error {
	return h.BaseHandler.SyncDelete(ctx, h, difyCredentialID, tenantID)
}

func (h *ModelHandler) BatchSyncToWorkspace(ctx context.Context, items []*SyncInput) ([]string, error) {
	if len(items) == 0 {
		return []string{}, nil
	}

	tenantSet := make(map[string]struct{})
	createInputs := make([]ModelCreateInput, 0, len(items))
	batchCache := NewBatchEncryptionCache()
	successfulIndices := make([]int, 0, len(items))

	for i, item := range items {
		provider, err := h.BuildProvider(ctx, item.Credential)
		if err != nil {
			return nil, err
		}

		decryptedArgs, secretFields, err := batchCache.DecryptedArgs(ctx, h, h.encryptionHelper, item.Credential)
		if err != nil {
			return nil, err
		}

		encrypted, err := h.encryptionHelper.EncryptForTenantArgs(ctx, decryptedArgs, secretFields, item.Join.AllocatedTenant)
		if err != nil {
			h.logger.Warn("skipping credential sync due to encryption failure",
				"join_id", item.Join.ID,
				"tenant_id", item.Join.AllocatedTenant,
				"credential_id", item.Credential.ID,
				"error", err)
			continue
		}

		encryptedConfig, err := pc.MapToJSON(encrypted)
		if err != nil {
			return nil, err
		}

		name := item.Join.DisplayName
		if name == "" {
			name = item.Credential.DisplayName
		}

		createInputs = append(createInputs, ModelCreateInput{
			TenantID:        item.Join.AllocatedTenant,
			Provider:        provider,
			Name:            name,
			EncryptedConfig: encryptedConfig,
		})
		tenantSet[item.Join.AllocatedTenant] = struct{}{}
		successfulIndices = append(successfulIndices, i)
	}

	if len(createInputs) == 0 {
		h.logger.Warn("all credential syncs were skipped due to encryption failures", "total_items", len(items))
		result := make([]string, len(items))
		return result, nil
	}

	ids, err := h.BatchCreate(ctx, createInputs)
	if err != nil {
		return nil, err
	}

	for _, input := range createInputs {
		if err := h.ensureProviderExists(ctx, input.TenantID, input.Provider); err != nil {
			h.logger.Error("failed to ensure provider exists", "error", err, "tenant_id", input.TenantID, "provider", input.Provider)
			return nil, err
		}
	}

	tenantIDs := make([]string, 0, len(tenantSet))
	for tenantID := range tenantSet {
		tenantIDs = append(tenantIDs, tenantID)
	}
	if err := h.syncHelper.BatchSyncAndRevoke(ctx, ids, tenantIDs); err != nil {
		return nil, err
	}

	result := make([]string, len(items))
	for i, id := range ids {
		originalIndex := successfulIndices[i]
		result[originalIndex] = id
	}

	return result, nil
}

func (h *ModelHandler) BatchSyncUpdate(ctx context.Context, items []*SyncInput) error {
	if len(items) == 0 {
		return nil
	}

	tenantSet := make(map[string]struct{})
	difyCredentialIDs := make([]string, 0, len(items))

	for _, item := range items {
		if err := h.SyncUpdate(ctx, item.Credential, item.Join); err != nil {
			return err
		}
		difyCredentialIDs = append(difyCredentialIDs, item.Join.DifyCredentialId)
		tenantSet[item.Join.AllocatedTenant] = struct{}{}
	}

	tenantIDs := make([]string, 0, len(tenantSet))
	for tenantID := range tenantSet {
		tenantIDs = append(tenantIDs, tenantID)
	}
	if err := h.syncHelper.BatchSyncAndRevoke(ctx, difyCredentialIDs, tenantIDs); err != nil {
		return err
	}

	return nil
}

func (h *ModelHandler) BatchSyncDelete(ctx context.Context, difyCredentialIDs []string, tenantIDs []string) error {
	if len(difyCredentialIDs) == 0 {
		return nil
	}

	if err := h.BatchDelete(ctx, difyCredentialIDs); err != nil {
		return err
	}

	for _, id := range difyCredentialIDs {
		if err := h.syncHelper.Delete(ctx, id); err != nil {
			return fmt.Errorf("delete credential %s from registry: %w", id, err)
		}
	}

	for _, tenantID := range uniqueStrings(tenantIDs) {
		if err := h.syncHelper.RevokeCache(ctx, tenantID); err != nil {
			return err
		}
	}

	return nil
}

func uniqueStrings(s []string) []string {
	seen := make(map[string]struct{}, len(s))
	result := make([]string, 0, len(s))
	for _, v := range s {
		if _, ok := seen[v]; !ok {
			seen[v] = struct{}{}
			result = append(result, v)
		}
	}
	return result
}
