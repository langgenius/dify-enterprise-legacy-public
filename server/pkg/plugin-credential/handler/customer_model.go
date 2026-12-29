package handler

import (
	"context"
	"fmt"

	"github.com/langgenius/dify-enterprise/pkg/daemonclient"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient/types"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	pcerrors "github.com/langgenius/dify-enterprise/pkg/plugin-credential/errors"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
)

type CustomerModelHandler struct {
	*BaseHandler
	daemonClient                *daemonclient.DaemonClientset
	providerModelCredentialRepo pc.ProviderModelCredentialRepo
	providerModelRepo           pc.ProviderModelRepo
	loadBalancingUC             pc.LoadBalancingModelConfigCommonUsecase
	modelInstallationRepo       *plugin.ModelInstallationRepo
}

type CustomerModelCreateInput struct {
	TenantID        string
	Provider        string
	Name            string
	ModelName       string
	ModelType       string
	EncryptedConfig string
}

var _ Handler = (*CustomerModelHandler)(nil)

func NewCustomerModelHandler(
	baseHandler *BaseHandler,
	daemonClient *daemonclient.DaemonClientset,
	providerModelCredentialRepo pc.ProviderModelCredentialRepo,
	providerModelRepo pc.ProviderModelRepo,
	loadBalancingUC pc.LoadBalancingModelConfigCommonUsecase,
	modelInstallationRepo *plugin.ModelInstallationRepo,
) *CustomerModelHandler {
	return &CustomerModelHandler{
		BaseHandler:                 baseHandler,
		daemonClient:                daemonClient,
		providerModelCredentialRepo: providerModelCredentialRepo,
		providerModelRepo:           providerModelRepo,
		loadBalancingUC:             loadBalancingUC,
		modelInstallationRepo:       modelInstallationRepo,
	}
}

func (h *CustomerModelHandler) GetProvider(ctx context.Context, credential *pc.Credential) (string, error) {
	_, provider, err := h.getInstallationInfo(ctx, credential)
	return provider, err
}

func (h *CustomerModelHandler) GetTenantID(ctx context.Context, credential *pc.Credential) (string, error) {
	if credential.ValidationTenantID != "" {
		return credential.ValidationTenantID, nil
	}
	tenantID, _, err := h.getInstallationInfo(ctx, credential)
	return tenantID, err
}

func (h *CustomerModelHandler) getInstallationInfo(ctx context.Context, credential *pc.Credential) (tenantID, provider string, err error) {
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

func (h *CustomerModelHandler) Validate(ctx context.Context, credential *pc.Credential, tenantID, userID string) error {
	if len(credential.CustomModelArgs) == 0 {
		return nil
	}

	modelType, hasModelType := credential.CustomModelArgs["model_type"].(string)
	model, hasModel := credential.CustomModelArgs["model"].(string)
	if !hasModelType || !hasModel || modelType == "" || model == "" {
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
		result, err := h.daemonClient.Models().ValidateModelCredentials(
			ctx, tenantID, userID, credential.PluginID, provider, modelType, model, args,
		)
		if err != nil && credential.ValidationTenantID == "" {
			h.logger.Error("failed to validate customer model credentials", "error", err)
		}
		return result, err
	})
	return err
}

func (h *CustomerModelHandler) ValidateBeforeCreate(ctx context.Context, credential *pc.Credential) error {
	return nil
}

func (h *CustomerModelHandler) ValidateBeforeUpdate(ctx context.Context, credential *pc.Credential, existing *pc.Credential) error {
	if existing.CustomerModelName == credential.CustomerModelName {
		return nil
	}
	return nil
}

func (h *CustomerModelHandler) GetSecretFields(ctx context.Context, credential *pc.Credential) ([]string, error) {
	schemas, err := h.credentialFormSchemas(ctx, credential)
	if err != nil {
		return nil, err
	}
	return secretFieldNames(schemas), nil
}

func (h *CustomerModelHandler) credentialFormSchemas(ctx context.Context, credential *pc.Credential) ([]plugin_entities.ModelProviderCredentialFormSchema, error) {
	declaration, err := h.declarationHelper.GetDeclaration(ctx, credential)
	if err != nil {
		return nil, err
	}
	if declaration.Model == nil || declaration.Model.ModelCredentialSchema == nil {
		return []plugin_entities.ModelProviderCredentialFormSchema{}, nil
	}
	return declaration.Model.ModelCredentialSchema.CredentialFormSchemas, nil
}

func (h *CustomerModelHandler) BuildProvider(ctx context.Context, credential *pc.Credential) (string, error) {
	provider, err := h.GetProvider(ctx, credential)
	if err != nil {
		return "", err
	}
	return credential.PluginID + "/" + provider, nil
}

func (h *CustomerModelHandler) CreateInDify(ctx context.Context, input *CreateInput) (string, error) {
	if input.Credential == nil {
		return "", pcerrors.ErrInvalidCredentials
	}

	modelName := input.Credential.CustomerModelName
	modelType := string(pc.NormalizeModelType(pc.ModelType(input.Credential.CustomerModelType)))

	fields := &pc.ProviderModelCredentialFields{
		ID:              input.ID,
		TenantID:        &input.TenantID,
		ProviderName:    &input.Provider,
		CredentialName:  &input.Name,
		ModelName:       &modelName,
		ModelType:       &modelType,
		EncryptedConfig: &input.EncryptedConfig,
	}

	cred, err := h.providerModelCredentialRepo.Create(ctx, fields)
	if err != nil && input.ID != "" {
		// The previous attempt may have written the projection before its lease expired.
		cred, err = h.providerModelCredentialRepo.Get(ctx, &pc.ProviderModelCredentialSelector{ID: &input.ID, TenantID: &input.TenantID, ProviderName: &input.Provider, ModelName: &modelName, ModelType: &modelType})
	}
	if err != nil {
		h.logger.Error("failed to create customer model credential", "error", err)
		return "", err
	}

	if input.ID != "" {
		// Batch assignments select the model through Dify's activation API.
		return cred.ID, nil
	}

	// Check if provider_model already exists (e.g., user-created credential for the same model).
	// If so, skip creating — we only need the provider_model_credential for available_credentials.
	modelExists, err := h.providerModelRepo.Exists(ctx, &pc.ProviderModelSelector{
		TenantID:     &input.TenantID,
		ProviderName: &input.Provider,
		ModelName:    &modelName,
		ModelType:    &modelType,
	})
	if err != nil {
		h.logger.Error("failed to check provider model existence", "error", err)
		_ = h.providerModelCredentialRepo.Delete(ctx, &pc.ProviderModelCredentialSelector{ID: &cred.ID})
		return "", err
	}

	if !modelExists {
		providerModelFields := &pc.ProviderModelFields{
			TenantID:     &input.TenantID,
			ProviderName: &input.Provider,
			ModelName:    &modelName,
			ModelType:    &modelType,
			CredentialID: &cred.ID,
		}
		_, err = h.providerModelRepo.Create(ctx, providerModelFields)
		if err != nil {
			h.logger.Error("failed to create provider model", "error", err)
			_ = h.providerModelCredentialRepo.Delete(ctx, &pc.ProviderModelCredentialSelector{ID: &cred.ID})
			return "", err
		}
	}

	h.logger.Debug("created customer model credential", "id", cred.ID)
	return cred.ID, nil
}

func (h *CustomerModelHandler) UpdateInDify(ctx context.Context, input *UpdateInput) error {
	if input.Credential == nil {
		return pcerrors.ErrInvalidCredentials
	}

	modelName := input.Credential.CustomerModelName
	modelType := string(pc.NormalizeModelType(pc.ModelType(input.Credential.CustomerModelType)))

	selector := &pc.ProviderModelCredentialSelector{
		ID: &input.DifyCredentialID,
	}
	if input.Credential != nil && input.Credential.LastRotationOperation != "" {
		selector.TenantID = &input.TenantID
	}
	fields := &pc.ProviderModelCredentialFields{
		ProviderName:    &input.Provider,
		CredentialName:  &input.Name,
		ModelName:       &modelName,
		ModelType:       &modelType,
		EncryptedConfig: &input.EncryptedConfig,
	}

	err := h.providerModelCredentialRepo.Update(ctx, selector, fields)
	if err != nil {
		h.logger.Error("failed to update customer model credential", "error", err, "id", input.DifyCredentialID)
		return err
	}

	providerModelSelector := &pc.ProviderModelSelector{
		CredentialID: &input.DifyCredentialID,
	}
	providerModelFields := &pc.ProviderModelFields{
		ProviderName: &input.Provider,
		ModelName:    &modelName,
		ModelType:    &modelType,
	}
	err = h.providerModelRepo.Update(ctx, providerModelSelector, providerModelFields)
	if err != nil {
		h.logger.Error("failed to update provider model", "error", err, "credential_id", input.DifyCredentialID)
		return err
	}

	// Best-effort: don't fail the credential update if LB snapshot refresh fails.
	if n, lbErr := h.loadBalancingUC.UpdateSnapshotByCredentialID(ctx, input.DifyCredentialID, pc.CredentialSourceTypeCustomModel, input.EncryptedConfig, input.Name); lbErr != nil {
		if input.Credential != nil && input.Credential.LastRotationOperation != "" {
			return lbErr
		}
		h.logger.Error("failed to propagate snapshot to load balancing configs",
			"error", lbErr, "credential_id", input.DifyCredentialID)
	} else if n > 0 {
		h.logger.Debug("propagated snapshot to load balancing configs",
			"credential_id", input.DifyCredentialID, "rows", n)
	}

	h.logger.Debug("updated customer model credential", "id", input.DifyCredentialID)
	return nil
}

func (h *CustomerModelHandler) DeleteFromDify(ctx context.Context, difyCredentialID string) error {
	// Hard-fail: leaving orphan LB rows after PMC delete is worse than aborting.
	if n, lbErr := h.loadBalancingUC.DeleteByCredentialIDs(ctx, []string{difyCredentialID}, pc.CredentialSourceTypeCustomModel); lbErr != nil {
		h.logger.Error("failed to delete dependent load balancing configs",
			"error", lbErr, "credential_id", difyCredentialID)
		return lbErr
	} else if n > 0 {
		h.logger.Debug("deleted dependent load balancing configs",
			"credential_id", difyCredentialID, "rows", n)
	}

	providerModelSelector := &pc.ProviderModelSelector{
		CredentialID: &difyCredentialID,
	}
	err := h.providerModelRepo.Delete(ctx, providerModelSelector)
	if err != nil {
		h.logger.Error("failed to delete provider model", "error", err, "credential_id", difyCredentialID)
		return err
	}

	selector := &pc.ProviderModelCredentialSelector{
		ID: &difyCredentialID,
	}
	err = h.providerModelCredentialRepo.Delete(ctx, selector)
	if err != nil {
		h.logger.Error("failed to delete customer model credential", "error", err, "id", difyCredentialID)
		return err
	}

	h.logger.Debug("deleted customer model credential", "id", difyCredentialID)
	return nil
}

func (h *CustomerModelHandler) EncryptForTenant(ctx context.Context, credential *pc.Credential, tenantID string) (string, error) {
	secretFields, err := h.GetSecretFields(ctx, credential)
	if err != nil {
		return "", err
	}

	encrypted, err := h.BaseHandler.EncryptForTenant(ctx, credential, secretFields, tenantID)
	if err != nil {
		return "", err
	}

	return pc.MapToJSON(encrypted)
}

func (h *CustomerModelHandler) Decrypt(ctx context.Context, credential *pc.Credential, tenantID string) error {
	secretFields, err := h.GetSecretFields(ctx, credential)
	if err != nil {
		return err
	}
	return h.BaseHandler.Decrypt(ctx, credential, secretFields, tenantID)
}

func (h *CustomerModelHandler) Get(ctx context.Context, difyCredentialID string) (*pc.ProviderModelCredential, error) {
	selector := &pc.ProviderModelCredentialSelector{
		ID: &difyCredentialID,
	}
	return h.providerModelCredentialRepo.Get(ctx, selector)
}

func (h *CustomerModelHandler) CheckUsage(ctx context.Context, difyCredentialID, tenantID string) (*UsageResult, error) {
	exists, err := h.providerModelRepo.Exists(ctx, &pc.ProviderModelSelector{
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

func (h *CustomerModelHandler) BatchCreate(ctx context.Context, items []CustomerModelCreateInput) ([]string, error) {
	if len(items) == 0 {
		return []string{}, nil
	}

	for i, item := range items {
		if item.TenantID == "" || item.Provider == "" || item.Name == "" ||
			item.ModelName == "" || item.ModelType == "" || item.EncryptedConfig == "" {
			h.logger.Error("invalid batch item", "index", i)
			return nil, pcerrors.ErrInvalidCredentials
		}
		if !pc.IsValidModelType(pc.ModelType(item.ModelType)) {
			h.logger.Error("invalid model type in batch item", "index", i, "model_type", item.ModelType)
			return nil, pcerrors.ErrInvalidModelType
		}
	}

	ids := make([]string, 0, len(items))
	for i, item := range items {
		mockCredential := &pc.Credential{
			CustomerModelName: item.ModelName,
			CustomerModelType: plugin_entities.ModelType(item.ModelType),
		}
		id, err := h.CreateInDify(ctx, &CreateInput{
			TenantID:        item.TenantID,
			Provider:        item.Provider,
			Name:            item.Name,
			EncryptedConfig: item.EncryptedConfig,
			Credential:      mockCredential,
		})
		if err != nil {
			h.logger.Error("failed to create customer model credential in batch", "index", i, "error", err)
			return nil, err
		}
		ids = append(ids, id)
	}

	h.logger.Debug("batch created customer model credentials", "count", len(ids))
	return ids, nil
}

func (h *CustomerModelHandler) BatchDelete(ctx context.Context, difyCredentialIDs []string) error {
	if len(difyCredentialIDs) == 0 {
		return nil
	}

	if _, lbErr := h.loadBalancingUC.DeleteByCredentialIDs(ctx, difyCredentialIDs, pc.CredentialSourceTypeCustomModel); lbErr != nil {
		h.logger.Error("failed to batch delete dependent load balancing configs",
			"error", lbErr, "count", len(difyCredentialIDs))
		return lbErr
	}

	providerModelSelector := &pc.ProviderModelSelector{
		CredentialIDIn: difyCredentialIDs,
	}
	err := h.providerModelRepo.Delete(ctx, providerModelSelector)
	if err != nil {
		h.logger.Error("failed to batch delete provider models", "error", err, "count", len(difyCredentialIDs))
		return err
	}

	selector := &pc.ProviderModelCredentialSelector{
		IDIn: difyCredentialIDs,
	}
	err = h.providerModelCredentialRepo.Delete(ctx, selector)
	if err != nil {
		h.logger.Error("failed to batch delete customer model credentials", "error", err, "count", len(difyCredentialIDs))
		return err
	}

	h.logger.Debug("batch deleted customer model credentials", "count", len(difyCredentialIDs))
	return nil
}

func (h *CustomerModelHandler) BatchCheckUsage(ctx context.Context, items []UsageCheckInput) (map[string]*UsageResult, error) {
	result := make(map[string]*UsageResult)
	if len(items) == 0 {
		return result, nil
	}

	credentialIDs := make([]string, 0, len(items))
	for _, item := range items {
		credentialIDs = append(credentialIDs, item.DifyCredentialID)
	}

	selector := &pc.ProviderModelCredentialSelector{
		IDIn: credentialIDs,
	}
	existingCreds, err := h.providerModelCredentialRepo.List(ctx, selector, 0, len(credentialIDs))
	if err != nil {
		h.logger.Error("failed to batch check customer model credential usage", "error", err)
		return nil, err
	}

	existingMap := make(map[string]bool, len(existingCreds))
	for _, cred := range existingCreds {
		existingMap[cred.ID] = true
	}

	for _, item := range items {
		result[item.DifyCredentialID] = &UsageResult{
			InUse:     existingMap[item.DifyCredentialID],
			Workflows: nil,
		}
	}

	return result, nil
}

func (h *CustomerModelHandler) GetHiddenCredential(ctx context.Context, credential *pc.Credential) error {
	return h.BaseHandler.GetHiddenCredential(ctx, h, credential)
}

func (h *CustomerModelHandler) CreateEnterpriseCredential(ctx context.Context, credential *pc.Credential) (*pc.Credential, error) {
	return h.BaseHandler.CreateEnterpriseCredential(ctx, h, credential)
}

func (h *CustomerModelHandler) UpdateEnterpriseCredential(ctx context.Context, credential *pc.Credential, existing *pc.Credential) error {
	return h.BaseHandler.UpdateEnterpriseCredential(ctx, h, credential, existing)
}

func (h *CustomerModelHandler) SyncToWorkspace(ctx context.Context, credential *pc.Credential, join *pc.CredentialTenantJoin) (string, error) {
	return h.BaseHandler.SyncToWorkspace(ctx, h, credential, join)
}

func (h *CustomerModelHandler) SyncUpdate(ctx context.Context, credential *pc.Credential, join *pc.CredentialTenantJoin) error {
	return h.BaseHandler.SyncUpdate(ctx, h, credential, join)
}

func (h *CustomerModelHandler) SyncDelete(ctx context.Context, difyCredentialID string, tenantID string) error {
	return h.BaseHandler.SyncDelete(ctx, h, difyCredentialID, tenantID)
}

func (h *CustomerModelHandler) BatchSyncToWorkspace(ctx context.Context, items []*SyncInput) ([]string, error) {
	if len(items) == 0 {
		return []string{}, nil
	}

	tenantSet := make(map[string]struct{})
	createInputs := make([]CustomerModelCreateInput, 0, len(items))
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

		modelName := item.Credential.CustomerModelName
		modelType := string(pc.NormalizeModelType(pc.ModelType(item.Credential.CustomerModelType)))

		createInputs = append(createInputs, CustomerModelCreateInput{
			TenantID:        item.Join.AllocatedTenant,
			Provider:        provider,
			Name:            name,
			ModelName:       modelName,
			ModelType:       modelType,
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

func (h *CustomerModelHandler) BatchSyncUpdate(ctx context.Context, items []*SyncInput) error {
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

func (h *CustomerModelHandler) BatchSyncDelete(ctx context.Context, difyCredentialIDs []string, tenantIDs []string) error {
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
