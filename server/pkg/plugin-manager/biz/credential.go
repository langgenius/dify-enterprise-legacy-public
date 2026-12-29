package biz

import (
	"context"
	"errors"
	"sort"
	"sync"

	"log/slog"

	"github.com/google/uuid"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	pccredential "github.com/langgenius/dify-enterprise/pkg/plugin-credential/credential"
	pcerrors "github.com/langgenius/dify-enterprise/pkg/plugin-credential/errors"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/handler"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/policy"
	"github.com/langgenius/dify-enterprise/pkg/util/workerpool"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
)

type CredentialUsecase struct {
	credentialUsecase        pc.CredentialCommonUsecase
	credentialRepo           pc.CredentialRepo // Only for cross-repo transactions (delete)
	logger                   *slog.Logger
	workspaceUsecase         *workspace.WorkspaceCommonUsecase
	serverConf               *conf.Server
	credentialTenantJoinRepo pc.CredentialTenantJoinRepo
	syncHelper               *SyncHelper
	credentialSyncHelper     *pc.CredentialSyncHelper
	policyRegistry           *policy.Registry
	handlerRegistry          *handler.HandlerRegistry
}

func NewCredentialUsecase(
	credentialUsecase pc.CredentialCommonUsecase,
	credentialRepo pc.CredentialRepo,
	serverConf *conf.Server,
	logger *slog.Logger,
	credentialTenantJoinRepo pc.CredentialTenantJoinRepo,
	workspaceUsecase *workspace.WorkspaceCommonUsecase,
	syncHelper *SyncHelper,
	credentialSyncHelper *pc.CredentialSyncHelper,
	policyRegistry *policy.Registry,
	handlerRegistry *handler.HandlerRegistry,
) *CredentialUsecase {
	return &CredentialUsecase{
		credentialUsecase:        credentialUsecase,
		credentialRepo:           credentialRepo,
		logger:                   logger,
		serverConf:               serverConf,
		credentialTenantJoinRepo: credentialTenantJoinRepo,
		workspaceUsecase:         workspaceUsecase,
		syncHelper:               syncHelper,
		credentialSyncHelper:     credentialSyncHelper,
		policyRegistry:           policyRegistry,
		handlerRegistry:          handlerRegistry,
	}
}

func (uc *CredentialUsecase) CreateCredential(ctx context.Context, credential *pc.Credential) (*pc.Credential, error) {
	if err := validateCustomerModelType(credential); err != nil {
		return nil, err
	}
	credential.SetCustomModelArgs()

	exists, err := uc.credentialUsecase.CheckCredentialNameExists(ctx, credential)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, ErrorCredentialNameExist
	}

	handler, err := uc.handlerRegistry.GetHandler(credential)
	if err != nil {
		return nil, err
	}

	created, err := handler.CreateEnterpriseCredential(ctx, credential)
	if err != nil {
		if errors.Is(err, pcerrors.ErrInvalidCredentials) {
			return nil, ErrorBadCredential
		}
		return nil, err
	}

	return created, nil
}

func (uc *CredentialUsecase) GetCredential(ctx context.Context, id string) (*pc.Credential, error) {
	credential, err := uc.credentialUsecase.Get(ctx, id)
	if err != nil {
		return nil, err
	}

	handler, err := uc.handlerRegistry.GetHandler(credential)
	if err != nil {
		return nil, err
	}

	if err := handler.GetHiddenCredential(ctx, credential); err != nil {
		return nil, err
	}

	return credential, nil
}

func (uc *CredentialUsecase) UpdateCredential(ctx context.Context, credential *pc.Credential) error {
	if err := validateCustomerModelType(credential); err != nil {
		return err
	}
	credential.SetCustomModelArgs()

	existCredential, err := uc.credentialUsecase.Get(ctx, credential.ID)
	if err != nil {
		if ent.IsNotFound(err) || errors.Is(err, pccredential.ErrCredentialNotFound) || errors.Is(err, pcerrors.ErrCredentialNotFound) {
			uc.logger.Error("credential not found", "error", err)
			return ErrorCredentialNotFound
		}
		return err
	}
	credential.Type = existCredential.Type

	if credential.DisplayName != existCredential.DisplayName {
		exists, err := uc.credentialUsecase.CheckCredentialNameExists(ctx, credential)
		if err != nil {
			uc.logger.Error("failed to check credential name exists", "error", err)
			return err
		}

		if exists {
			uc.logger.Error("credential name already exists")
			return ErrorCredentialNameExist
		}
	}

	handler, err := uc.handlerRegistry.GetHandler(credential)
	if err != nil {
		return err
	}

	if err := handler.UpdateEnterpriseCredential(ctx, credential, existCredential); err != nil {
		if errors.Is(err, pcerrors.ErrInvalidCredentials) {
			return ErrorBadCredential
		}
		uc.logger.Error("failed to update credential", "error", err)
		return err
	}

	if err := uc.SyncUpdateCredential(ctx, credential); err != nil {
		uc.logger.Error("failed to sync update credential (remote may be inconsistent)", "error", err)
	}

	return nil
}

func (uc *CredentialUsecase) DeleteCredential(ctx context.Context, id string) error {
	cred, err := uc.credentialUsecase.Get(ctx, id)
	if err != nil {
		return err
	}

	// Get credential tenant joins before deletion
	credentialTenantJoins, err := uc.credentialTenantJoinRepo.GetByCredentialId(ctx, cred.ID)
	if err != nil {
		return err
	}

	// Step 1: Delete from DB in a short transaction
	if err = uc.credentialRepo.WithTx(ctx, func(tx *ent.Tx) error {
		// Delete all tenant joins first
		for _, credentialTenantJoin := range credentialTenantJoins {
			if err := uc.credentialTenantJoinRepo.DeleteWithTx(ctx, tx, credentialTenantJoin.ID); err != nil {
				return err
			}
		}

		// Then delete the credential itself
		if err = uc.credentialRepo.DeleteWithTx(ctx, tx, id); err != nil {
			return err
		}
		return nil
	}); err != nil {
		return err
	}

	// Step 2: Perform external operations (gRPC, cache) outside transaction
	if err = uc.SyncDeleteCredentialExternal(ctx, cred, credentialTenantJoins); err != nil {
		// Log error but don't fail - DB already updated
		uc.logger.Error("failed to sync delete credential externally (remote may be inconsistent)", "error", err)
	}

	return nil
}

func (uc *CredentialUsecase) ListAllWithoutPagination(ctx context.Context, selector pc.CredentialSelector) ([]*pc.ListCredentialGroupByPluginItem, error) {
	credentials, err := uc.credentialUsecase.List(ctx, selector)
	if err != nil {
		return nil, err
	}

	groupByPlugin := make(map[string][]*pc.Credential)
	pluginIDs := make([]string, 0)

	for _, cred := range credentials {
		if _, exists := groupByPlugin[cred.PluginID]; !exists {
			pluginIDs = append(pluginIDs, cred.PluginID)
		}
		groupByPlugin[cred.PluginID] = append(groupByPlugin[cred.PluginID], cred)
	}

	sort.Strings(pluginIDs)

	result := make([]*pc.ListCredentialGroupByPluginItem, 0, len(pluginIDs))
	for _, pluginID := range pluginIDs {

		// each Credentials should be sorted by plugin version like 1.0.0, 1.0.1, 1.0.2; 1.0.2 should be front of 1.0.1
		sort.Slice(groupByPlugin[pluginID], func(i, j int) bool {
			return groupByPlugin[pluginID][i].PluginVersion > groupByPlugin[pluginID][j].PluginVersion
		})

		result = append(result, &pc.ListCredentialGroupByPluginItem{
			PluginID:    pluginID,
			PluginName:  groupByPlugin[pluginID][0].PluginName,
			Credentials: groupByPlugin[pluginID],
		})
	}

	return result, nil
}

func (uc *CredentialUsecase) ListAllWithGroupByPlugin(ctx context.Context, op pc.ListOption) (*pc.ListAllWithGroupByPluginResult, error) {
	res, err := uc.credentialUsecase.ListWithGroupByPlugin(ctx, op)
	if err != nil {
		return nil, err
	}

	workspaceIds := []uuid.UUID{}
	for _, item := range res.Items {
		for _, cred := range item.Credentials {
			// if not all tenant, add allocated workspace info into struct
			if !cred.IsAllTenant {
				for _, join := range cred.CredentialTenantJoins {
					workspaceIds = append(workspaceIds, uuid.MustParse(join.AllocatedTenant))
				}
			}
		}
	}
	var workspaces []*workspace.Workspace
	if len(workspaceIds) > 0 {
		workspaces, err = uc.workspaceUsecase.List(ctx, workspace.Selector{
			WorkspaceIDs: workspaceIds,
		})
		if err != nil {
			return nil, err
		}
	}

	workspaceMap := make(map[string]*workspace.Workspace)
	for _, ws := range workspaces {
		workspaceMap[ws.ID] = ws
	}

	// add workspacce info into struct
	for _, item := range res.Items {
		for _, cred := range item.Credentials {
			// if not all tenant, add allocated workspace info into struct
			if !cred.IsAllTenant {
				// add allocated workspace info into struct
				for _, join := range cred.CredentialTenantJoins {
					if _, ok := workspaceMap[join.AllocatedTenant]; ok {
						cred.AllocatedWorkspace = append(cred.AllocatedWorkspace, workspaceMap[join.AllocatedTenant])
					}
				}
			}
		}
	}

	return res, nil
}

// SyncDeleteCredentialExternal performs external operations (DB deletes, MQ, cache) for credential deletion.
// This should be called AFTER the DB transaction commits to avoid holding DB connections during external I/O.
// Uses SyncHelper which handles: DB delete → MQ delete → cache revocation atomically.
func (uc *CredentialUsecase) SyncDeleteCredentialExternal(ctx context.Context, credential *pc.Credential, credentialTenantJoins []*pc.CredentialTenantJoin) error {
	// Revoke cache for all-tenant credentials
	if credential.IsAllTenant {
		err := uc.credentialSyncHelper.RevokeCache(ctx, "*")
		if err != nil {
			uc.logger.Error("failed to revoke all-tenant credential cache", "error", err)
			// Continue anyway
		}
	}

	// Collect credential IDs and tenant IDs for batch deletion
	difyCredentialIDs := make([]string, 0, len(credentialTenantJoins))
	tenantIDs := make([]string, 0, len(credentialTenantJoins))

	for _, join := range credentialTenantJoins {
		if join.DifyCredentialId != "" {
			difyCredentialIDs = append(difyCredentialIDs, join.DifyCredentialId)
			tenantIDs = append(tenantIDs, join.AllocatedTenant)
		}
	}

	if len(difyCredentialIDs) == 0 {
		return nil
	}

	// Batch delete using handler (handler handles: DB → MQ → cache)
	err := uc.syncHelper.BatchDeleteFromWorkspaces(ctx, credential, difyCredentialIDs, tenantIDs)
	if err != nil {
		uc.logger.Error("failed to batch delete credentials from workspaces", "error", err)
		return err
	}

	return nil
}

// SyncDeleteCredential is the old function kept for backward compatibility if used elsewhere
// Deprecated: Use SyncDeleteCredentialExternal instead
func (uc *CredentialUsecase) SyncDeleteCredential(ctx context.Context, tx *ent.Tx, credential *pc.Credential) error {
	credentialTenantJoins, err := uc.credentialTenantJoinRepo.GetByCredentialId(ctx, credential.ID)
	if err != nil {
		return err
	}

	// Delete from DB
	for _, credentialTenantJoin := range credentialTenantJoins {
		if err := uc.credentialTenantJoinRepo.DeleteWithTx(ctx, tx, credentialTenantJoin.ID); err != nil {
			return err
		}
	}

	// External operations should be done outside transaction
	return uc.SyncDeleteCredentialExternal(ctx, credential, credentialTenantJoins)
}

// SyncUpdateCredential updates a credential in all workspaces where it's deployed.
// Uses SyncHelper which handles: decrypt → encrypt → DB update → MQ sync → cache revocation atomically.
func (uc *CredentialUsecase) SyncUpdateCredential(ctx context.Context, credential *pc.Credential) error {
	// Get tenant joins for this credential
	credentialTenantJoins, err := uc.credentialTenantJoinRepo.GetByCredentialId(ctx, credential.ID)
	if err != nil {
		uc.logger.Error("failed to get credential tenant joins", "error", err)
		return err
	}

	if len(credentialTenantJoins) == 0 {
		return nil
	}

	// Batch update using handler (handler handles all encryption/DB/MQ/cache)
	group := workerpool.New(grpcWorkerLimit(uc.serverConf))
	for _, join := range credentialTenantJoins {
		if join.DifyCredentialId == "" {
			continue
		}
		join := join
		group.Go(func() error {
			return uc.syncHelper.UpdateInWorkspace(ctx, credential, join)
		})
	}

	if err := group.Wait(); err != nil {
		return err
	}

	return nil
}

type DeleteCredentialCheckUsageResult struct {
	Credential           *pc.Credential
	CredentialTenantJoin *pc.CredentialTenantJoin
	Workspace            *workspace.Workspace
	Workflows            []*pc.WorkflowUsageInfo
	ModelType            v1.GeneralModel
	ModelName            string
	IsDefault            bool
}

func (uc *CredentialUsecase) CredentialCheckUsage(ctx context.Context, credential *pc.Credential) ([]*DeleteCredentialCheckUsageResult, error) {
	credentialTenantJoins, err := uc.credentialTenantJoinRepo.GetByCredentialId(ctx, credential.ID)
	if err != nil {
		return nil, err
	}

	// Get handler for this credential type
	handler, err := uc.handlerRegistry.GetHandler(credential)
	if err != nil {
		return nil, err
	}

	result := make([]*DeleteCredentialCheckUsageResult, 0)

	var mu sync.Mutex
	group := workerpool.New(grpcWorkerLimit(uc.serverConf))
	for _, credentialTenantJoin := range credentialTenantJoins {
		group.Go(func() error {
			ws, err := uc.workspaceUsecase.Get(ctx, credentialTenantJoin.AllocatedTenant)
			if err != nil {
				return err
			}

			difyCredentialID := credentialTenantJoin.DifyCredentialId
			tenantID := credentialTenantJoin.AllocatedTenant

			// Use polymorphic handler call
			usageResult, err := handler.CheckUsage(ctx, difyCredentialID, tenantID)
			if err != nil {
				return err
			}

			if usageResult.InUse {
				mu.Lock()
				result = append(result, &DeleteCredentialCheckUsageResult{
					CredentialTenantJoin: credentialTenantJoin,
					Workspace:            ws,
					Workflows:            usageResult.Workflows,
					ModelType:            credential.GeneralModel,
					ModelName:            credential.CustomerModelName,
					IsDefault:            usageResult.IsDefault,
				})
				mu.Unlock()
			}

			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}

	return result, nil
}

func (uc *CredentialUsecase) GetAllUsedWorkspaceAndWorkflows(ctx context.Context, credentialType v1.CredentialType) ([]*DeleteCredentialCheckUsageResult, error) {
	credentials, err := uc.credentialUsecase.List(ctx, pc.CredentialSelector{
		Type: credentialType,
	})
	if err != nil {
		return nil, err
	}

	result := make([]*DeleteCredentialCheckUsageResult, 0)
	for _, credential := range credentials {
		results, err := uc.CredentialCheckUsage(ctx, credential)
		if err != nil {
			return nil, err
		}

		for _, result := range results {
			result.Credential = credential
		}

		result = append(result, results...)
	}
	return result, nil
}

// GetAllUsedWorkspaceAndWorkflowsByCredentialIds returns usage info for all credentials that are in use
func (uc *CredentialUsecase) GetAllUsedWorkspaceAndWorkflowsByCredentialIds(ctx context.Context, credentialIds []string, credentialType v1.CredentialType) ([]*DeleteCredentialCheckUsageResult, error) {
	credentials, err := uc.credentialUsecase.List(ctx, pc.CredentialSelector{
		CredentialIDs: credentialIds,
		Type:          credentialType,
	})
	if err != nil {
		return nil, err
	}

	resp := make([]*DeleteCredentialCheckUsageResult, 0)

	for _, credential := range credentials {
		results, err := uc.CredentialCheckUsage(ctx, credential)
		if err != nil {
			return nil, err
		}

		// CredentialCheckUsage already filters to only return "in use" results
		for _, result := range results {
			result.Credential = credential
			resp = append(resp, result)
		}
	}

	return resp, nil
}

func validateCustomerModelType(credential *pc.Credential) error {
	modelType := credential.CustomerModelType
	if credential.GeneralModel != v1.GeneralModel_GENERAL_MODEL_CUSTOMER {
		if modelType != "" {
			return ErrorBadCredential
		}
		return nil
	}
	if !pc.IsValidModelType(pc.ModelType(string(modelType))) {
		return ErrorBadCredential
	}
	return nil
}

func (uc *CredentialUsecase) SyncAllForPlugin(ctx context.Context, pluginID string) error {
	pluginCredentials, err := uc.ListAllWithoutPagination(ctx, pc.CredentialSelector{
		PluginIDs: []string{pluginID},
	})
	if err != nil {
		return err
	}

	var errs []error
	for _, pluginCredential := range pluginCredentials {
		for _, cred := range pluginCredential.Credentials {
			if err := uc.SyncUpdateCredential(ctx, cred); err != nil {
				uc.logger.Error("failed to sync credential after plugin upgrade",
					"error", err, "credential_id", cred.ID, "plugin_id", pluginID)
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}
