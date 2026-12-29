package biz

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/credentialregistry"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	pcerrors "github.com/langgenius/dify-enterprise/pkg/plugin-credential/errors"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/handler"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/policy"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/util/scheduler"
	"github.com/langgenius/dify-enterprise/pkg/util/slice"
	"github.com/langgenius/dify-enterprise/pkg/util/workerpool"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
)

type CredentialTenantJoinUsecase struct {
	credentialTenantJoinUsecase pc.CredentialTenantJoinCommonUsecase
	credentialUsecase           pc.CredentialCommonUsecase
	serverConf                  *conf.Server
	logger                      *slog.Logger
	workspaceUsecase            *workspace.WorkspaceCommonUsecase
	providerConfigCache         *ProviderConfigCache
	installedPluginUsecase      *InstalledPluginUsecase
	mcm                         *credentialregistry.CredentialManager
	redis                       *redisutil.DifyRedis
	syncHelper                  *SyncHelper
	policyRegistry              *policy.Registry
	handlerRegistry             *handler.HandlerRegistry
}

func NewCredentialTenantJoinUsecase(
	credentialTenantJoinUsecase pc.CredentialTenantJoinCommonUsecase,
	credentialUsecase pc.CredentialCommonUsecase,
	serverConf *conf.Server,
	redis *redisutil.DifyRedis,
	logger *slog.Logger,
	providerConfigCache *ProviderConfigCache,
	workspaceUsecase *workspace.WorkspaceCommonUsecase,
	installedPluginUsecase *InstalledPluginUsecase,
	syncHelper *SyncHelper,
	policyRegistry *policy.Registry,
	handlerRegistry *handler.HandlerRegistry,
) *CredentialTenantJoinUsecase {
	mcm := credentialregistry.NewCredentialManager(redis)
	return &CredentialTenantJoinUsecase{
		credentialTenantJoinUsecase: credentialTenantJoinUsecase,
		credentialUsecase:           credentialUsecase,
		serverConf:                  serverConf,
		logger:                      logger,
		providerConfigCache:         providerConfigCache,
		installedPluginUsecase:      installedPluginUsecase,
		mcm:                         mcm,
		redis:                       redis,
		workspaceUsecase:            workspaceUsecase,
		syncHelper:                  syncHelper,
		policyRegistry:              policyRegistry,
		handlerRegistry:             handlerRegistry,
	}
}

func (uc *CredentialTenantJoinUsecase) CreateCredentialTenantJoin(ctx context.Context, credentialTenantJoin *pc.CredentialTenantJoin) (*pc.CredentialTenantJoin, error) {
	// 1. Get credential
	credential, err := uc.credentialUsecase.Get(ctx, credentialTenantJoin.CredentialID)
	if err != nil {
		return nil, err
	}

	// 2. Check if already exists
	exists, err := uc.credentialTenantJoinUsecase.CheckExists(ctx, credentialTenantJoin)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, fmt.Errorf("credential [%s] already allocated to workspace [%s]", credential.DisplayName, credentialTenantJoin.DisplayName)
	}

	// 3. Create join record in enterprise DB
	cred, err := uc.credentialTenantJoinUsecase.Create(ctx, credentialTenantJoin)
	if err != nil {
		return nil, err
	}

	// 4. Load workspace info for sync
	ws, err := uc.workspaceUsecase.Get(ctx, cred.AllocatedTenant)
	if err != nil {
		uc.logger.Error("failed to get workspace", "error", err)
		_ = uc.credentialTenantJoinUsecase.Delete(ctx, cred.ID)
		return nil, err
	}

	// Populate workspace info on join
	cred.Workspace = ws

	// 5. Sync to Dify via policy manager (handles: decrypt → encrypt → DB create → MQ sync → cache revoke)
	difyCredentialId, err := uc.syncHelper.SyncToWorkspace(ctx, credential, cred)
	if err != nil {
		_ = uc.credentialTenantJoinUsecase.Delete(ctx, cred.ID)
		return nil, fmt.Errorf("failed to sync credential: %w", err)
	}

	// 6. Update join with dify credential ID
	err = uc.credentialTenantJoinUsecase.UpdateDifyCredentialId(ctx, cred.ID, difyCredentialId)
	if err != nil {
		uc.logger.Error("failed to update dify credential id", "error", err)
		return nil, fmt.Errorf("failed to update credential ID: %w", err)
	}
	cred.DifyCredentialId = difyCredentialId

	return cred, nil
}

// HasCredentialTenantJoin reports whether a Dify credential was allocated by the enterprise,
// that is, whether a tenant join points at it. It reads the joins only. The runtime policy
// check asks this for every model a request builds and has no use for the workspace and owner
// that ListCredentialTenantJoins loads from the Dify database for each join.
func (uc *CredentialTenantJoinUsecase) HasCredentialTenantJoin(ctx context.Context, difyCredentialID string) (bool, error) {
	joins, err := uc.credentialTenantJoinUsecase.List(ctx, &pc.CredentialTenantJoinSelector{
		DifyCredentialId: difyCredentialID,
	})
	if err != nil {
		return false, err
	}
	return len(joins) > 0, nil
}

func (uc *CredentialTenantJoinUsecase) ListCredentialTenantJoins(ctx context.Context, op pc.CredentialTenantJoinSelector) ([]*pc.CredentialTenantJoin, error) {
	credentialTenantJoins, err := uc.credentialTenantJoinUsecase.List(ctx, &op)
	if err != nil {
		return nil, err
	}

	result := make([]*pc.CredentialTenantJoin, len(credentialTenantJoins))
	group := workerpool.New(grpcWorkerLimit(uc.serverConf))
	for idx, join := range credentialTenantJoins {
		group.Go(func() error {
			ws, err := uc.workspaceUsecase.Get(ctx, join.AllocatedTenant)
			if err != nil {
				return err
			}
			join.Workspace = ws
			result[idx] = join
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}

	filtered := make([]*pc.CredentialTenantJoin, 0, len(result))
	for _, join := range result {
		if join != nil {
			filtered = append(filtered, join)
		}
	}
	return filtered, nil
}

func (uc *CredentialTenantJoinUsecase) GetCredentialTenantJoin(ctx context.Context, id string) (*pc.CredentialTenantJoin, error) {
	return uc.credentialTenantJoinUsecase.Get(ctx, id)
}

func (uc *CredentialTenantJoinUsecase) UpdateCredentialTenantJoin(ctx context.Context, credentialTenantJoin *pc.CredentialTenantJoin) error {
	return uc.credentialTenantJoinUsecase.Update(ctx, credentialTenantJoin)
}

func (uc *CredentialTenantJoinUsecase) DeleteCredentialTenantJoin(ctx context.Context, id string) error {
	// 1. Get credential tenant join
	credentialTenantJoin, err := uc.credentialTenantJoinUsecase.Get(ctx, id)
	if err != nil {
		// Check if not found - return nil for idempotency
		if err == pcerrors.ErrCredentialTenantJoinNotFound {
			return nil
		}
		return err
	}

	// 2. Delete join record from enterprise DB
	if err := uc.credentialTenantJoinUsecase.Delete(ctx, id); err != nil {
		return err
	}

	// 3. Delete from Dify via policy manager (handles: DB delete → MQ delete → cache revoke)
	credential, err := uc.credentialUsecase.Get(ctx, credentialTenantJoin.CredentialID)
	if err != nil {
		uc.logger.Error("failed to get credential for sync delete (remote may be inconsistent)", "error", err)
		return nil // Don't fail - join is already deleted
	}

	err = uc.syncHelper.DeleteFromWorkspace(ctx, credential, credentialTenantJoin.DifyCredentialId, credentialTenantJoin.AllocatedTenant)
	if err != nil {
		uc.logger.Error("failed to sync delete credential (remote may be inconsistent)", "error", err)
		return nil // Don't fail - join is already deleted
	}

	return nil
}

func (uc *CredentialTenantJoinUsecase) BatchDeleteCredentialTenantJoins(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}

	// 1. Deduplicate IDs
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}

	// 2. Load joins
	joins, err := uc.credentialTenantJoinUsecase.ListByIDs(ctx, unique)
	if err != nil {
		return err
	}

	joinMap := make(map[string]*pc.CredentialTenantJoin, len(joins))
	for _, join := range joins {
		joinMap[join.ID] = join
	}

	selectedJoins := make([]*pc.CredentialTenantJoin, 0, len(unique))
	credentialIDs := make(map[string]struct{})

	for _, id := range unique {
		if join, ok := joinMap[id]; ok {
			selectedJoins = append(selectedJoins, join)
			credentialIDs[join.CredentialID] = struct{}{}
		}
	}

	if len(selectedJoins) == 0 {
		return nil
	}

	// 3. Load credentials
	credIDList := make([]string, 0, len(credentialIDs))
	for id := range credentialIDs {
		credIDList = append(credIDList, id)
	}

	credentials, err := uc.credentialUsecase.List(ctx, pc.CredentialSelector{
		CredentialIDs: credIDList,
		Type:          v1.CredentialType_CREDENTIAL_TYPE_ALL,
	})
	if err != nil {
		return err
	}

	credentialMap := make(map[string]*pc.Credential, len(credentials))
	for _, cred := range credentials {
		cred.SetCustomModelArgs()
		credentialMap[cred.ID] = cred
	}

	// 4. Build delete items (syncHelper handles type grouping internally)
	deleteItems := make([]*handler.DeleteInput, 0, len(selectedJoins))
	for _, join := range selectedJoins {
		cred, ok := credentialMap[join.CredentialID]
		if !ok || join.DifyCredentialId == "" {
			continue
		}
		deleteItems = append(deleteItems, &handler.DeleteInput{
			Credential:       cred,
			DifyCredentialID: join.DifyCredentialId,
			TenantID:         join.AllocatedTenant,
		})
	}

	// 5. Delete from Dify using syncHelper (handles type grouping, DB delete → MQ delete → cache revoke)
	if err := uc.syncHelper.BatchDeleteItems(ctx, deleteItems); err != nil {
		return fmt.Errorf("failed to delete credentials: %w", err)
	}

	// 6. Delete join records from enterprise DB
	if err := uc.credentialTenantJoinUsecase.BatchDelete(ctx, unique); err != nil {
		return err
	}

	return nil
}

func (uc *CredentialTenantJoinUsecase) BatchCreateCredentialTenantJoins(ctx context.Context, credentialTenantJoins []*pc.CredentialTenantJoin) error {
	if len(credentialTenantJoins) == 0 {
		return nil
	}

	// 1. Deduplicate and filter candidates
	candidates := make([]*pc.CredentialTenantJoin, 0, len(credentialTenantJoins))
	seen := make(map[string]struct{})
	for _, join := range credentialTenantJoins {
		if join == nil {
			continue
		}
		key := fmt.Sprintf("%s:%s", join.CredentialID, join.AllocatedTenant)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		candidates = append(candidates, join)
	}

	if len(candidates) == 0 {
		return nil
	}

	// 2. Collect unique credential and workspace IDs
	credentialIDs := make(map[string]struct{}, len(candidates))
	workspaceIDs := make(map[string]struct{}, len(candidates))
	for _, join := range candidates {
		credentialIDs[join.CredentialID] = struct{}{}
		workspaceIDs[join.AllocatedTenant] = struct{}{}
	}

	credIDList := make([]string, 0, len(credentialIDs))
	for id := range credentialIDs {
		credIDList = append(credIDList, id)
	}
	workspaceIDList := make([]string, 0, len(workspaceIDs))
	for id := range workspaceIDs {
		workspaceIDList = append(workspaceIDList, id)
	}

	// 3. Filter out already existing allocations
	existing, err := uc.credentialTenantJoinUsecase.ListByCredentialIDsAndTenantIDs(ctx, credIDList, workspaceIDList)
	if err != nil {
		return err
	}

	existingMap := make(map[string]struct{}, len(existing))
	for _, join := range existing {
		key := fmt.Sprintf("%s:%s", join.CredentialID, join.AllocatedTenant)
		existingMap[key] = struct{}{}
	}

	filtered := make([]*pc.CredentialTenantJoin, 0, len(candidates))
	for _, join := range candidates {
		key := fmt.Sprintf("%s:%s", join.CredentialID, join.AllocatedTenant)
		if _, ok := existingMap[key]; ok {
			uc.logger.Debug("credential already allocated to workspace", "credential_id", join.CredentialID, "allocated_tenant", join.AllocatedTenant)
			continue
		}
		filtered = append(filtered, join)
	}

	if len(filtered) == 0 {
		return nil
	}

	// 4. Load credentials
	credentials, err := uc.credentialUsecase.List(ctx, pc.CredentialSelector{
		CredentialIDs: credIDList,
		Type:          v1.CredentialType_CREDENTIAL_TYPE_ALL,
	})
	if err != nil {
		return err
	}

	credentialMap := make(map[string]*pc.Credential, len(credentials))
	for _, cred := range credentials {
		cred.SetCustomModelArgs()
		credentialMap[cred.ID] = cred
	}

	if len(credentialMap) != len(credentialIDs) {
		return fmt.Errorf("failed to load all credentials for batch create")
	}

	// 5. Load workspaces
	workspaceUUIDList := make([]uuid.UUID, 0, len(workspaceIDs))
	for id := range workspaceIDs {
		workspaceUUIDList = append(workspaceUUIDList, uuid.MustParse(id))
	}

	workspaces, err := uc.workspaceUsecase.List(ctx, workspace.Selector{
		WorkspaceIDs: workspaceUUIDList,
	})
	if err != nil {
		return err
	}

	workspaceMap := make(map[string]*workspace.Workspace, len(workspaces))
	for _, ws := range workspaces {
		workspaceMap[ws.ID] = ws
	}

	for id := range workspaceIDs {
		if _, ok := workspaceMap[id]; !ok {
			return fmt.Errorf("workspace [%s] not found for batch credential creation", id)
		}
	}

	// 6. Create join records in enterprise DB first
	created, err := uc.credentialTenantJoinUsecase.BatchCreate(ctx, filtered)
	if err != nil {
		return err
	}

	if len(created) == 0 {
		return nil
	}

	createdIDs := make([]string, 0, len(created))
	for _, join := range created {
		createdIDs = append(createdIDs, join.ID)
	}

	rollbackCreated := func() {
		if len(createdIDs) == 0 {
			return
		}
		if err := uc.credentialTenantJoinUsecase.BatchDelete(ctx, createdIDs); err != nil {
			uc.logger.Error("failed to rollback credential tenant joins after batch creation failure", "error", err)
		}
	}

	// 7. Build SyncInput items with workspace info populated on joins
	items := make([]*handler.SyncInput, 0, len(created))
	for _, join := range created {
		cred, ok := credentialMap[join.CredentialID]
		if !ok {
			rollbackCreated()
			return fmt.Errorf("credential not found for join: %s", join.CredentialID)
		}

		ws, ok := workspaceMap[join.AllocatedTenant]
		if !ok || ws == nil {
			rollbackCreated()
			return fmt.Errorf("workspace [%s] not available for credential %s", join.AllocatedTenant, join.CredentialID)
		}

		// Populate workspace info on join
		join.Workspace = ws

		items = append(items, &handler.SyncInput{
			Credential: cred,
			Join:       join,
		})
	}

	// 8. Batch sync to workspaces via handlers (encryption + DB + MQ + cache)
	difyIDMap, err := uc.syncHelper.BatchSyncToWorkspaces(ctx, items)
	if err != nil {
		rollbackCreated()
		return fmt.Errorf("batch sync to workspaces failed: %w", err)
	}

	// 9. Update joins with the dify credential IDs (skip those that failed to sync)
	idMap := make(map[string]string)
	var skippedJoins []string
	for _, join := range created {
		difyID, ok := difyIDMap[join.ID]
		if !ok || difyID == "" {
			skippedJoins = append(skippedJoins, join.ID)
			continue
		}
		idMap[join.ID] = difyID
	}

	if len(skippedJoins) > 0 {
		uc.logger.Warn("some credential joins were skipped due to sync failures (likely missing tenant)",
			"skipped_count", len(skippedJoins),
			"skipped_join_ids", skippedJoins)
	}

	if len(idMap) > 0 {
		if err := uc.credentialTenantJoinUsecase.BatchUpdateDifyCredentialIds(ctx, idMap); err != nil {
			uc.logger.Error("failed to update join records with dify credential IDs", "error", err)
			return err
		}
	}

	return nil
}

func (uc *CredentialTenantJoinUsecase) GetPluginDeclaration(ctx context.Context, credential *pc.Credential) (*plugin_entities.PluginDeclaration, error) {
	pluginIdentifier, err := uc.installedPluginUsecase.GetIdentifierByVersionAndPluginID(ctx, credential.PluginID, credential.PluginVersion)
	if err != nil {
		return nil, err
	}

	pluginDeclaration, err := uc.installedPluginUsecase.GetPluginDeclarationsByIdentifier(ctx, pluginIdentifier)
	if err != nil {
		return nil, err
	}

	return pluginDeclaration, nil
}

func (uc *CredentialTenantJoinUsecase) DeleteCredentialTenantJoinsCheckUsage(ctx context.Context, ids []string) ([]*DeleteCredentialCheckUsageResult, error) {
	result := make([]*DeleteCredentialCheckUsageResult, 0)

	if len(ids) == 0 {
		return result, nil
	}

	joins, err := uc.credentialTenantJoinUsecase.ListByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}

	joinMap := make(map[string]*pc.CredentialTenantJoin, len(joins))
	credentialIDs := make(map[string]struct{}, len(joins))
	for _, join := range joins {
		joinMap[join.ID] = join
		credentialIDs[join.CredentialID] = struct{}{}
	}

	credIDList := make([]string, 0, len(credentialIDs))
	for id := range credentialIDs {
		credIDList = append(credIDList, id)
	}

	credentialMap := map[string]*pc.Credential{}
	if len(credIDList) > 0 {
		credentials, err := uc.credentialUsecase.List(ctx, pc.CredentialSelector{
			CredentialIDs: credIDList,
			Type:          v1.CredentialType_CREDENTIAL_TYPE_ALL,
		})
		if err != nil {
			return nil, err
		}
		credentialMap = make(map[string]*pc.Credential, len(credentials))
		for _, cred := range credentials {
			credentialMap[cred.ID] = cred
		}
	}

	var mu sync.Mutex
	group := workerpool.New(grpcWorkerLimit(uc.serverConf))
	for _, id := range ids {
		credentialTenantJoin, ok := joinMap[id]
		if !ok {
			continue
		}
		join := credentialTenantJoin
		group.Go(func() error {
			ws, err := uc.workspaceUsecase.Get(ctx, join.AllocatedTenant)
			if err != nil {
				return err
			}

			credential, ok := credentialMap[join.CredentialID]
			if !ok {
				return fmt.Errorf("credential %s not found", join.CredentialID)
			}

			// Get handler for this credential type
			handler, err := uc.handlerRegistry.GetHandler(credential)
			if err != nil {
				return err
			}

			difyCredentialID := join.DifyCredentialId
			tenantID := join.AllocatedTenant

			// Use polymorphic handler call
			usageResult, err := handler.CheckUsage(ctx, difyCredentialID, tenantID)
			if err != nil {
				return err
			}

			if usageResult.InUse {
				mu.Lock()
				result = append(result, &DeleteCredentialCheckUsageResult{
					CredentialTenantJoin: join,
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

func (uc *CredentialTenantJoinUsecase) BatchCreateCredentialTenantJoinsAll(ctx context.Context, credentialId string) error {
	credential, err := uc.credentialUsecase.Get(ctx, credentialId)
	if err != nil {
		return err
	}
	workspaces, err := uc.workspaceUsecase.List(ctx, workspace.Selector{})
	if err != nil {
		return err
	}

	builders := make([]*pc.CredentialTenantJoin, 0, len(workspaces))
	for _, workspace := range workspaces {
		builders = append(builders, &pc.CredentialTenantJoin{
			CredentialID:    credentialId,
			AllocatedTenant: workspace.ID,
			DisplayName:     credential.DisplayName,
		})
	}

	if err := uc.BatchCreateCredentialTenantJoins(ctx, builders); err != nil {
		return err
	}

	if !credential.IsAllTenant {
		credential.IsAllTenant = true
		if err := uc.credentialUsecase.Update(ctx, credential); err != nil {
			return err
		}
	}

	return nil
}

func (uc *CredentialTenantJoinUsecase) Run(ctx context.Context) error {
	// Sync on startup
	if err := uc.SyncAllCredentialsToMq(ctx, time.Now()); err != nil {
		uc.logger.Error("failed to sync all credentials to mq", "error", err)
	}

	// Start scheduler to periodically sync
	cronSchedule, err := scheduler.ParseCronString(uc.serverConf.PluginManager.CredentialSyncCron)
	if err != nil {
		return err
	}
	scheduler := &scheduler.Scheduler{
		Name:             "SyncAllCredentials",
		LockKey:          "enterprise:plugin_manager:sync_all_credentials_lock",
		DifyRedis:        uc.redis,
		Logger:           uc.logger,
		Schedule:         cronSchedule,
		OperationTimeout: uc.serverConf.PluginManager.CredentialSyncTimeout.AsDuration(),
		Processor:        uc.SyncAllCredentialsToMq,
	}
	if err := scheduler.Start(ctx); err != nil {
		uc.logger.Error("failed to start scheduler", "error", err)
	}

	return nil
}

const (
	SyncAllCredentialsLock = "plugin_manager:sync_all_credentials_lock"
)

func (uc *CredentialTenantJoinUsecase) SyncAllCredentialsToMq(ctx context.Context, _ time.Time) error {
	// Sync all credentials
	err := uc.mcm.ClearAllCredentials(ctx)
	if err != nil {
		return err
	}

	mqCtx, cancel := context.WithTimeout(ctx, uc.serverConf.PluginManager.CredentialSyncTimeout.AsDuration())
	defer cancel()

	batchSize := 100
	totalCount, err := uc.credentialTenantJoinUsecase.CountAll(ctx)
	if err != nil {
		return err
	}
	numBatches := (totalCount + batchSize - 1) / batchSize
	for i := range numBatches {
		uc.logger.Debug("Syncing batch of credentials", "batch", i+1, "total_batches", numBatches)
		joins, err := uc.credentialTenantJoinUsecase.ListPaginated(ctx, pc.CredentialTenantJoinListOption{
			PageOption: pagination.NormalizePageOption(pagination.PageOption{
				PageNumber:    int32(i + 1),
				ResultPerPage: int32(batchSize),
			}, 10),
		})
		if err != nil {
			return err
		}
		credentialIds := slice.Filter(slice.Map(joins, func(join *pc.CredentialTenantJoin) string {
			return join.DifyCredentialId
		}), func(id string) bool {
			return id != ""
		})
		if err := uc.mcm.BatchSetCredentials(mqCtx, credentialIds); err != nil {
			return fmt.Errorf("failed to sync batch %d: %w", i+1, err)
		}
	}
	return nil
}

func (uc *CredentialTenantJoinUsecase) SyncCredentialForNewWorkspace(ctx context.Context, workspaceId string) error {
	credentials, err := uc.credentialUsecase.GetIsAllTenantCredentials(ctx)
	if err != nil {
		return err
	}
	builders := make([]*pc.CredentialTenantJoin, 0, len(credentials))

	for _, credential := range credentials {
		builders = append(builders, &pc.CredentialTenantJoin{
			CredentialID:    credential.ID,
			AllocatedTenant: workspaceId,
			DisplayName:     credential.DisplayName,
		})
	}

	err = uc.BatchCreateCredentialTenantJoins(ctx, builders)
	if err != nil {
		return err
	}

	return nil
}

func (uc *CredentialTenantJoinUsecase) DeleteAllCredentialForWorkspace(ctx context.Context, workspaceId string) error {
	joins, err := uc.credentialTenantJoinUsecase.ListWithoutPagination(ctx, pc.CredentialTenantJoinSelector{
		TenantID: workspaceId,
	})
	if err != nil {
		return err
	}

	ids := make([]string, 0, len(joins))
	for _, join := range joins {
		ids = append(ids, join.ID)
	}

	err = uc.BatchDeleteCredentialTenantJoins(ctx, ids)
	if err != nil {
		return err
	}

	return nil
}

func (uc *CredentialTenantJoinUsecase) UpdateCredentialIsAll(ctx context.Context, credentialId string, isAll bool) error {
	credential, err := uc.credentialUsecase.Get(ctx, credentialId)
	if err != nil {
		return err
	}
	credential.IsAllTenant = isAll
	return uc.credentialUsecase.Update(ctx, credential)
}
