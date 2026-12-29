package handler

import (
	"context"
	"fmt"

	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	pcerrors "github.com/langgenius/dify-enterprise/pkg/plugin-credential/errors"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
)

type ToolHandler struct {
	*BaseHandler
	daemonClient            *daemonclient.DaemonClientset
	builtinToolProviderRepo pc.BuiltinToolProviderRepo
	toolInstallationRepo    *plugin.ToolInstallationRepo
	workflowUsecase         workflow.WorkflowUsecase
	appRepo                 app.DifyAppRepo
	appModelConfigRepo      pc.DifyAppModelConfigRepo
}

type ToolCreateInput struct {
	TenantID        string
	UserID          string
	Provider        string
	Name            string
	EncryptedConfig string
}

var _ Handler = (*ToolHandler)(nil)

func NewToolHandler(
	baseHandler *BaseHandler,
	daemonClient *daemonclient.DaemonClientset,
	builtinToolProviderRepo pc.BuiltinToolProviderRepo,
	toolInstallationRepo *plugin.ToolInstallationRepo,
	workflowUsecase workflow.WorkflowUsecase,
	appRepo app.DifyAppRepo,
	appModelConfigRepo pc.DifyAppModelConfigRepo,
) *ToolHandler {
	return &ToolHandler{
		BaseHandler:             baseHandler,
		daemonClient:            daemonClient,
		builtinToolProviderRepo: builtinToolProviderRepo,
		toolInstallationRepo:    toolInstallationRepo,
		workflowUsecase:         workflowUsecase,
		appRepo:                 appRepo,
		appModelConfigRepo:      appModelConfigRepo,
	}
}

func (h *ToolHandler) GetProvider(ctx context.Context, credential *pc.Credential) (string, error) {
	_, provider, err := h.getInstallationInfo(ctx, credential)
	return provider, err
}

func (h *ToolHandler) GetTenantID(ctx context.Context, credential *pc.Credential) (string, error) {
	tenantID, _, err := h.getInstallationInfo(ctx, credential)
	return tenantID, err
}

func (h *ToolHandler) getInstallationInfo(ctx context.Context, credential *pc.Credential) (tenantID, provider string, err error) {
	if credential.PluginVersion != "" {
		var identifier string
		identifier, err = h.declarationHelper.GetIdentifier(ctx, credential)
		if err == nil && identifier != "" {
			tenantID, provider, err = h.toolInstallationRepo.GetByIdentifier(ctx, identifier)
			if err == nil {
				return tenantID, provider, nil
			}
		}
	}
	return h.toolInstallationRepo.GetByPluginID(ctx, credential.PluginID)
}

func (h *ToolHandler) Validate(ctx context.Context, credential *pc.Credential, tenantID, userID string) error {
	if len(credential.PluginArgs) == 0 {
		return nil
	}

	provider, err := h.GetProvider(ctx, credential)
	if err != nil {
		return err
	}

	valid, err := h.daemonClient.Tools().ValidateToolProviderCredentials(
		ctx, tenantID, userID, provider, credential.PluginID, credential.PluginArgs,
	)
	if err != nil {
		h.logger.Error("failed to validate tool provider credentials", "error", err)
		return err
	}
	if !valid {
		return pcerrors.ErrInvalidCredentials
	}
	return nil
}

func (h *ToolHandler) ValidateBeforeCreate(ctx context.Context, credential *pc.Credential) error {
	return nil
}

func (h *ToolHandler) ValidateBeforeUpdate(ctx context.Context, credential *pc.Credential, existing *pc.Credential) error {
	return nil
}

func (h *ToolHandler) GetSecretFields(ctx context.Context, credential *pc.Credential) ([]string, error) {
	declaration, err := h.declarationHelper.GetDeclaration(ctx, credential)
	if err != nil {
		return nil, err
	}

	secretFields := make([]string, 0)
	if declaration.Tool == nil || declaration.Tool.CredentialsSchema == nil {
		return secretFields, nil
	}

	for _, schema := range declaration.Tool.CredentialsSchema {
		if schema.Type == plugin_entities.CONFIG_TYPE_SECRET_INPUT {
			secretFields = append(secretFields, schema.Name)
		}
	}
	return secretFields, nil
}

func (h *ToolHandler) BuildProvider(ctx context.Context, credential *pc.Credential) (string, error) {
	declaration, err := h.declarationHelper.GetDeclaration(ctx, credential)
	if err != nil {
		return "", err
	}

	if declaration.Tool == nil {
		return credential.PluginID + "/unknown", nil
	}
	return credential.PluginID + "/" + declaration.Tool.Identity.Name, nil
}

func (h *ToolHandler) CreateInDify(ctx context.Context, input *CreateInput) (string, error) {
	if input.Join == nil || input.Join.Workspace == nil || input.Join.Workspace.Owner == nil {
		return "", pcerrors.ErrInvalidCredentials
	}

	userID := input.Join.Workspace.Owner.ID
	if userID == "" || input.TenantID == "" || input.Provider == "" {
		return "", pcerrors.ErrInvalidCredentials
	}

	fields := &pc.BuiltinToolProviderFields{
		ID:                   input.ID,
		TenantID:             &input.TenantID,
		UserID:               &userID,
		Provider:             &input.Provider,
		Name:                 &input.Name,
		EncryptedCredentials: &input.EncryptedConfig,
	}

	created, err := h.builtinToolProviderRepo.Create(ctx, fields)
	if err != nil && input.ID != "" {
		// A previous attempt may have committed before the allocation was linked.
		// Never adopt an OAuth credential or a projection from another workspace.
		apiKey := "api-key"
		created, err = h.builtinToolProviderRepo.Get(ctx, &pc.BuiltinToolProviderSelector{
			ID: &input.ID, TenantID: &input.TenantID, Provider: &input.Provider, CredentialType: &apiKey,
		})
	}
	if err != nil {
		return "", err
	}

	return created.ID, nil
}

// SetDefaultInWorkspace selects a projected tool API key without changing workflow-specific choices.
func (h *ToolHandler) SetDefaultInWorkspace(ctx context.Context, tenantID, provider, difyCredentialID string) error {
	if err := h.builtinToolProviderRepo.SetDefaultAPIKey(ctx, tenantID, provider, difyCredentialID); err != nil {
		return err
	}
	return h.syncHelper.RevokeToolCache(ctx, tenantID, provider, difyCredentialID)
}

func (h *ToolHandler) UpdateInDify(ctx context.Context, input *UpdateInput) error {
	selector := &pc.BuiltinToolProviderSelector{
		ID: &input.DifyCredentialID,
	}
	fields := &pc.BuiltinToolProviderFields{
		Provider:             &input.Provider,
		Name:                 &input.Name,
		EncryptedCredentials: &input.EncryptedConfig,
	}

	return h.builtinToolProviderRepo.Update(ctx, selector, fields)
}

func (h *ToolHandler) DeleteFromDify(ctx context.Context, difyCredentialID string) error {
	selector := &pc.BuiltinToolProviderSelector{
		ID: &difyCredentialID,
	}

	return h.builtinToolProviderRepo.Delete(ctx, selector)
}

func (h *ToolHandler) CheckUsage(ctx context.Context, difyCredentialID, tenantID string) (*UsageResult, error) {
	isDefault, err := h.isDefaultCredential(ctx, difyCredentialID, tenantID)
	if err != nil {
		return nil, err
	}

	workflows, err := h.getWorkflowUsage(ctx, difyCredentialID, tenantID)
	if err != nil {
		return nil, err
	}

	return &UsageResult{
		InUse:     isDefault || len(workflows) > 0,
		Workflows: workflows,
		IsDefault: isDefault,
	}, nil
}

func (h *ToolHandler) isDefaultCredential(ctx context.Context, credentialID, tenantID string) (bool, error) {
	credential, err := h.builtinToolProviderRepo.Get(ctx, &pc.BuiltinToolProviderSelector{
		ID:       &credentialID,
		TenantID: &tenantID,
	})
	if err != nil {
		return false, err
	}
	if credential == nil {
		return false, nil
	}

	if credential.IsDefault {
		return true, nil
	}

	// Check if another credential is explicitly marked as default
	trueVal := true
	defaultCredentials, err := h.builtinToolProviderRepo.ListWithoutPagination(ctx, &pc.BuiltinToolProviderSelector{
		TenantID:  &tenantID,
		Provider:  &credential.Provider,
		IsDefault: &trueVal,
	})
	if err != nil {
		return false, err
	}
	if len(defaultCredentials) > 0 {
		return false, nil
	}

	// No explicit default: implicit default is the oldest credential
	allCredentials, err := h.builtinToolProviderRepo.ListWithoutPagination(ctx, &pc.BuiltinToolProviderSelector{
		TenantID: &tenantID,
		Provider: &credential.Provider,
	})
	if err != nil {
		return false, err
	}
	if len(allCredentials) == 0 {
		return false, nil
	}

	oldest := allCredentials[0]
	for _, c := range allCredentials[1:] {
		if c.CreatedAt.Before(oldest.CreatedAt) {
			oldest = c
		}
	}

	return oldest.ID == credential.ID, nil
}

func (h *ToolHandler) getWorkflowUsage(ctx context.Context, credentialID, tenantID string) ([]*pc.WorkflowUsageInfo, error) {
	appsWithWorkflow, err := h.appRepo.ListPublishedWorkflow(ctx, tenantID)
	if err != nil {
		return nil, err
	}

	appsWithModelConfig, err := h.appRepo.ListPublishedAgent(ctx, tenantID)
	if err != nil {
		return nil, err
	}

	workflowIds := make([]string, 0, len(appsWithWorkflow))
	for _, app := range appsWithWorkflow {
		if app.WorkflowID != "" {
			workflowIds = append(workflowIds, app.WorkflowID)
		}
	}

	appModelConfigIds := make([]string, 0, len(appsWithModelConfig))
	for _, app := range appsWithModelConfig {
		if app.AppModelConfigID != "" {
			appModelConfigIds = append(appModelConfigIds, app.AppModelConfigID)
		}
	}

	result := make([]*pc.WorkflowUsageInfo, 0)

	if len(workflowIds) > 0 {
		selector := &workflow.DifyWorkflowSelector{
			IDIn:         workflowIds,
			TenantID:     tenantID,
			CredentialID: credentialID,
			VersionNot:   "draft",
		}

		workflows, err := h.workflowUsecase.GetWorkflowsByCredentialID(ctx, selector)
		if err != nil {
			return nil, err
		}

		for _, wf := range workflows {
			result = append(result, &pc.WorkflowUsageInfo{
				ID:                wf.ID,
				AppID:             wf.AppID,
				AppName:           wf.AppName,
				AppIcon:           wf.AppIcon,
				AppIconBackground: wf.AppIconBackground,
			})
		}
	}

	if len(appModelConfigIds) > 0 {
		configs, err := h.appModelConfigRepo.ListWithoutPagination(ctx, &pc.DifyAppModelConfigSelector{
			IDIn:              appModelConfigIds,
			AgentModeContains: credentialID,
		})
		if err != nil {
			return nil, err
		}

		for _, config := range configs {
			result = append(result, &pc.WorkflowUsageInfo{
				ID:                config.ID,
				AppID:             config.AppID,
				AppName:           config.AppName,
				AppIcon:           config.AppIcon,
				AppIconBackground: config.AppIconBackground,
			})
		}
	}

	return result, nil
}

func (h *ToolHandler) BatchCreate(ctx context.Context, items []ToolCreateInput) ([]string, error) {
	if len(items) == 0 {
		return []string{}, nil
	}

	fieldsList := make([]*pc.BuiltinToolProviderFields, 0, len(items))
	for i, item := range items {
		if item.TenantID == "" || item.UserID == "" || item.Provider == "" || item.Name == "" || item.EncryptedConfig == "" {
			h.logger.Error("invalid batch item", "index", i)
			return nil, pcerrors.ErrInvalidCredentials
		}

		fields := &pc.BuiltinToolProviderFields{
			TenantID:             &item.TenantID,
			UserID:               &item.UserID,
			Provider:             &item.Provider,
			Name:                 &item.Name,
			EncryptedCredentials: &item.EncryptedConfig,
		}
		fieldsList = append(fieldsList, fields)
	}

	txRepo, err := h.builtinToolProviderRepo.Begin(ctx)
	if err != nil {
		h.logger.Error("failed to begin transaction", "error", err)
		return nil, err
	}
	defer txRepo.GetTx().Rollback()

	created, err := txRepo.Unwrap().CreateBulk(ctx, fieldsList)
	if err != nil {
		h.logger.Error("failed to batch create tool credentials", "error", err, "count", len(items))
		return nil, err
	}

	ids := make([]string, 0, len(created))
	for _, c := range created {
		ids = append(ids, c.ID)
	}

	if err := txRepo.GetTx().Commit(); err != nil {
		h.logger.Error("failed to commit transaction", "error", err)
		return nil, err
	}

	h.logger.Debug("batch created tool credentials", "count", len(ids))
	return ids, nil
}

func (h *ToolHandler) BatchDelete(ctx context.Context, difyCredentialIDs []string) error {
	if len(difyCredentialIDs) == 0 {
		return nil
	}

	selector := &pc.BuiltinToolProviderSelector{
		IDIn: difyCredentialIDs,
	}

	err := h.builtinToolProviderRepo.Delete(ctx, selector)
	if err != nil {
		h.logger.Error("failed to batch delete tool credentials", "error", err, "count", len(difyCredentialIDs))
		return err
	}

	h.logger.Debug("batch deleted tool credentials", "count", len(difyCredentialIDs))
	return nil
}

func (h *ToolHandler) BatchCheckUsage(ctx context.Context, items []UsageCheckInput) (map[string]*UsageResult, error) {
	result := make(map[string]*UsageResult)
	if len(items) == 0 {
		return result, nil
	}

	tenantGroups := make(map[string][]UsageCheckInput)
	for _, item := range items {
		tenantGroups[item.TenantID] = append(tenantGroups[item.TenantID], item)
	}

	for tenantID, tenantItems := range tenantGroups {
		appsWithWorkflow, err := h.appRepo.ListPublishedWorkflow(ctx, tenantID)
		if err != nil {
			return nil, err
		}

		workflowIds := make([]string, 0, len(appsWithWorkflow))
		for _, app := range appsWithWorkflow {
			if app.WorkflowID != "" {
				workflowIds = append(workflowIds, app.WorkflowID)
			}
		}

		defaultProviderMap, err := h.batchGetProviderIDIfDefault(ctx, tenantItems, tenantID)
		if err != nil {
			return nil, err
		}

		for _, item := range tenantItems {
			if providerID, ok := defaultProviderMap[item.DifyCredentialID]; ok && providerID != "" {
				result[item.DifyCredentialID] = &UsageResult{
					InUse:     true,
					Workflows: []*pc.WorkflowUsageInfo{},
					IsDefault: true,
				}
				continue
			}

			workflows := make([]*pc.WorkflowUsageInfo, 0)

			if len(workflowIds) > 0 {
				selector := &workflow.DifyWorkflowSelector{
					IDIn:         workflowIds,
					TenantID:     tenantID,
					CredentialID: item.DifyCredentialID,
					VersionNot:   "draft",
				}

				wfs, err := h.workflowUsecase.GetWorkflowsByCredentialID(ctx, selector)
				if err != nil {
					return nil, err
				}

				for _, wf := range wfs {
					workflows = append(workflows, &pc.WorkflowUsageInfo{
						ID:    wf.ID,
						AppID: wf.AppID,
					})
				}
			}

			result[item.DifyCredentialID] = &UsageResult{
				InUse:     len(workflows) > 0,
				Workflows: workflows,
			}
		}
	}

	return result, nil
}

func (h *ToolHandler) batchGetProviderIDIfDefault(ctx context.Context, items []UsageCheckInput, tenantID string) (map[string]string, error) {
	result := make(map[string]string)
	if len(items) == 0 {
		return result, nil
	}

	credentialIDs := make([]string, 0, len(items))
	for _, item := range items {
		credentialIDs = append(credentialIDs, item.DifyCredentialID)
	}

	credentials, err := h.builtinToolProviderRepo.ListWithoutPagination(ctx, &pc.BuiltinToolProviderSelector{
		IDIn:     credentialIDs,
		TenantID: &tenantID,
	})
	if err != nil {
		return nil, err
	}

	credentialMap := make(map[string]*pc.BuiltinToolProvider)
	providers := make(map[string]struct{})
	for _, c := range credentials {
		credentialMap[c.ID] = c
		providers[c.Provider] = struct{}{}
	}

	providerList := make([]string, 0, len(providers))
	for p := range providers {
		providerList = append(providerList, p)
	}

	allProviderCredentials, err := h.builtinToolProviderRepo.ListWithoutPagination(ctx, &pc.BuiltinToolProviderSelector{
		TenantID:   &tenantID,
		ProviderIn: providerList,
	})
	if err != nil {
		return nil, err
	}

	type providerInfo struct {
		hasExplicitDefault bool
		oldestCredentialID string
		oldestCreatedAt    *pc.BuiltinToolProvider
	}
	providerInfoMap := make(map[string]*providerInfo)

	for _, c := range allProviderCredentials {
		info, ok := providerInfoMap[c.Provider]
		if !ok {
			info = &providerInfo{oldestCredentialID: c.ID, oldestCreatedAt: c}
			providerInfoMap[c.Provider] = info
		}
		if c.IsDefault {
			info.hasExplicitDefault = true
		}
		if c.CreatedAt.Before(info.oldestCreatedAt.CreatedAt) {
			info.oldestCredentialID = c.ID
			info.oldestCreatedAt = c
		}
	}

	for credID, cred := range credentialMap {
		if cred.IsDefault {
			result[credID] = cred.Provider
			continue
		}

		info := providerInfoMap[cred.Provider]
		if info == nil {
			continue
		}

		if info.hasExplicitDefault {
			continue
		}

		if info.oldestCredentialID == credID {
			result[credID] = cred.Provider
		}
	}

	return result, nil
}

func (h *ToolHandler) GetHiddenCredential(ctx context.Context, credential *pc.Credential) error {
	return h.BaseHandler.GetHiddenCredential(ctx, h, credential)
}

func (h *ToolHandler) CreateEnterpriseCredential(ctx context.Context, credential *pc.Credential) (*pc.Credential, error) {
	return h.BaseHandler.CreateEnterpriseCredential(ctx, h, credential)
}

func (h *ToolHandler) UpdateEnterpriseCredential(ctx context.Context, credential *pc.Credential, existing *pc.Credential) error {
	return h.BaseHandler.UpdateEnterpriseCredential(ctx, h, credential, existing)
}

func (h *ToolHandler) SyncToWorkspace(ctx context.Context, credential *pc.Credential, join *pc.CredentialTenantJoin) (string, error) {
	return h.BaseHandler.SyncToWorkspace(ctx, h, credential, join)
}

func (h *ToolHandler) SyncUpdate(ctx context.Context, credential *pc.Credential, join *pc.CredentialTenantJoin) error {
	return h.BaseHandler.SyncUpdate(ctx, h, credential, join)
}

func (h *ToolHandler) SyncDelete(ctx context.Context, difyCredentialID string, tenantID string) error {
	return h.BaseHandler.SyncDelete(ctx, h, difyCredentialID, tenantID)
}

func (h *ToolHandler) BatchSyncToWorkspace(ctx context.Context, items []*SyncInput) ([]string, error) {
	if len(items) == 0 {
		return []string{}, nil
	}

	tenantSet := make(map[string]struct{})
	createInputs := make([]ToolCreateInput, 0, len(items))
	batchCache := NewBatchEncryptionCache()
	// Track which items succeed for proper ID mapping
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

		encryptedMap, err := h.encryptionHelper.EncryptForTenantArgs(ctx, decryptedArgs, secretFields, item.Join.AllocatedTenant)
		if err != nil {
			// Skip items that fail encryption due to missing tenant (data error)
			// This typically happens when the tenant doesn't exist or is inaccessible
			h.logger.Warn("skipping credential sync due to encryption failure",
				"join_id", item.Join.ID,
				"tenant_id", item.Join.AllocatedTenant,
				"credential_id", item.Credential.ID,
				"error", err)
			continue
		}

		encryptedConfig, err := pc.MapToJSON(encryptedMap)
		if err != nil {
			return nil, err
		}

		name := item.Join.DisplayName
		if name == "" {
			name = item.Credential.DisplayName
		}

		var userID string
		if item.Join.Workspace != nil && item.Join.Workspace.Owner != nil {
			userID = item.Join.Workspace.Owner.ID
		}
		if userID == "" {
			return nil, pcerrors.ErrInvalidCredentials
		}

		createInputs = append(createInputs, ToolCreateInput{
			TenantID:        item.Join.AllocatedTenant,
			UserID:          userID,
			Provider:        provider,
			Name:            name,
			EncryptedConfig: encryptedConfig,
		})
		tenantSet[item.Join.AllocatedTenant] = struct{}{}
		successfulIndices = append(successfulIndices, i)
	}

	// If all items failed, return empty array
	if len(createInputs) == 0 {
		h.logger.Warn("all credential syncs were skipped due to encryption failures", "total_items", len(items))
		// Return array of empty strings to match input length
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

	// Map IDs back to original positions, empty string for skipped items
	result := make([]string, len(items))
	for i, id := range ids {
		originalIndex := successfulIndices[i]
		result[originalIndex] = id
	}

	return result, nil
}

func (h *ToolHandler) BatchSyncUpdate(ctx context.Context, items []*SyncInput) error {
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

func (h *ToolHandler) BatchSyncDelete(ctx context.Context, difyCredentialIDs []string, tenantIDs []string) error {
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
