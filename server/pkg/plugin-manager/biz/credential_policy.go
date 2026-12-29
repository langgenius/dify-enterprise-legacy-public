package biz

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/credentialregistry"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/policy"
	"github.com/langgenius/dify-enterprise/pkg/util/csvsafe"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/util/scheduler"
)

type GetCredentialPolicyReply struct {
	ID                        string
	AllowToolsUseCustomToken  bool
	ExceptToolPlugins         []*ExceptPlugin
	AllowModelsUseCustomToken bool
	ExceptModelPlugins        []*ExceptPlugin
	UpdatedAt                 time.Time
	CreatedAt                 time.Time
}

type ExceptPlugin struct {
	PluginID       string
	PluginName     string
	PluginIcon     string
	PluginIconDark string
}

type CredentialPolicyUsecase struct {
	logger            *slog.Logger
	mcm               *credentialregistry.CredentialManager
	serverConf        *conf.Server
	redis             *redisutil.DifyRedis
	credentialUsecase *CredentialUsecase
	// Enterprise DB usecases
	credentialPolicyCommonUsecase pc.CredentialPolicyCommonUsecase
	credentialCommonUsecase       pc.CredentialCommonUsecase
	// Policy managers registry
	policyRegistry *policy.Registry
	// Declaration usecase for GetCredentialPolicyWithPluginDeclaration
	declarationUsecase *plugin.PluginDeclarationUsecase
}

func NewCredentialPolicyUsecase(
	serverConf *conf.Server,
	redis *redisutil.DifyRedis,
	declarationUsecase *plugin.PluginDeclarationUsecase,
	credentialUsecase *CredentialUsecase,
	logger *slog.Logger,
	credentialPolicyCommonUsecase pc.CredentialPolicyCommonUsecase,
	credentialCommonUsecase pc.CredentialCommonUsecase,
	policyRegistry *policy.Registry,
) *CredentialPolicyUsecase {
	mcm := credentialregistry.NewCredentialManager(redis)
	return &CredentialPolicyUsecase{
		mcm:                           mcm,
		declarationUsecase:            declarationUsecase,
		credentialUsecase:             credentialUsecase,
		logger:                        logger,
		serverConf:                    serverConf,
		redis:                         redis,
		credentialPolicyCommonUsecase: credentialPolicyCommonUsecase,
		credentialCommonUsecase:       credentialCommonUsecase,
		policyRegistry:                policyRegistry,
	}
}

func (uc *CredentialPolicyUsecase) GetPolicyRegistry() *policy.Registry {
	return uc.policyRegistry
}

// validatePluginIds checks that all plugin IDs in the policy exist in the declaration table.
func (uc *CredentialPolicyUsecase) validatePluginIds(ctx context.Context, policy *pc.CredentialPolicy) error {
	allIds := make([]string, 0, len(policy.ExceptToolPlugins)+len(policy.ExceptModelPlugins))
	allIds = append(allIds, policy.ExceptToolPlugins...)
	allIds = append(allIds, policy.ExceptModelPlugins...)
	if len(allIds) == 0 {
		return nil
	}

	found, err := uc.declarationUsecase.GetPluginDeclarationsByPluginIds(ctx, allIds)
	if err != nil {
		return fmt.Errorf("failed to validate plugin IDs: %w", err)
	}

	for _, id := range allIds {
		if _, ok := found[id]; !ok {
			return fmt.Errorf("invalid plugin_id %q: no declarations found", id)
		}
	}
	return nil
}

func (uc *CredentialPolicyUsecase) CreateCredentialPolicy(ctx context.Context, policy *pc.CredentialPolicy) error {
	if err := uc.validatePluginIds(ctx, policy); err != nil {
		return err
	}
	err := uc.credentialPolicyCommonUsecase.Create(ctx, policy)
	if err != nil {
		return err
	}
	if err := uc.SyncCredentialPolicy(ctx, policy); err != nil {
		uc.logger.Error("failed to sync credential policy", "error", err)
	}
	return nil
}

func (uc *CredentialPolicyUsecase) IsProviderAllowCustomCredentials(ctx context.Context, providerName string, credentialType v1.CredentialType) (bool, error) {
	policy, err := uc.credentialPolicyCommonUsecase.Get(ctx, "")
	if err != nil {
		return false, err
	}

	manager, err := uc.policyRegistry.GetManager(credentialType)
	if err != nil {
		return false, err
	}

	return manager.IsProviderAllowedCustomCredentials(policy, providerName), nil
}

func (uc *CredentialPolicyUsecase) GetCredentialPolicyWithPluginDeclaration(ctx context.Context, id string) (*GetCredentialPolicyReply, error) {
	policy, err := uc.credentialPolicyCommonUsecase.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	reply := &GetCredentialPolicyReply{
		ID:                        policy.ID,
		AllowToolsUseCustomToken:  policy.AllowToolsUseCustomToken,
		ExceptToolPlugins:         []*ExceptPlugin{},
		AllowModelsUseCustomToken: policy.AllowModelsUseCustomToken,
		ExceptModelPlugins:        []*ExceptPlugin{},
	}
	for _, pluginId := range policy.ExceptToolPlugins {
		pluginDeclaration, err := uc.declarationUsecase.GetLatestPluginDeclarationByPluginId(ctx, pluginId)
		if err != nil {
			uc.logger.Warn("skipping except tool plugin with missing declaration", "plugin_id", pluginId, "error", err)
			reply.ExceptToolPlugins = append(reply.ExceptToolPlugins, &ExceptPlugin{
				PluginID: pluginId,
			})
			continue
		}
		reply.ExceptToolPlugins = append(reply.ExceptToolPlugins, &ExceptPlugin{
			PluginID:       pluginId,
			PluginName:     pluginDeclaration.Name,
			PluginIcon:     pluginDeclaration.Icon,
			PluginIconDark: pluginDeclaration.IconDark,
		})
	}
	for _, pluginId := range policy.ExceptModelPlugins {
		pluginDeclaration, err := uc.declarationUsecase.GetLatestPluginDeclarationByPluginId(ctx, pluginId)
		if err != nil {
			uc.logger.Warn("skipping except model plugin with missing declaration", "plugin_id", pluginId, "error", err)
			reply.ExceptModelPlugins = append(reply.ExceptModelPlugins, &ExceptPlugin{
				PluginID: pluginId,
			})
			continue
		}
		reply.ExceptModelPlugins = append(reply.ExceptModelPlugins, &ExceptPlugin{
			PluginID:       pluginId,
			PluginName:     pluginDeclaration.Name,
			PluginIcon:     pluginDeclaration.Icon,
			PluginIconDark: pluginDeclaration.IconDark,
		})
	}
	return reply, nil
}

func (uc *CredentialPolicyUsecase) UpdateCredentialPolicy(ctx context.Context, policy *pc.CredentialPolicy) error {
	err := uc.credentialPolicyCommonUsecase.Update(ctx, policy)
	if err != nil {
		return err
	}
	if err := uc.SyncCredentialPolicy(ctx, policy); err != nil {
		uc.logger.Error("failed to sync credential policy", "error", err)
	}
	return nil
}

// UpdatePolicyFromRequest updates policy from a request, extracting values using the policy registry.
func (uc *CredentialPolicyUsecase) UpdatePolicyFromRequest(ctx context.Context, req *v1.UpdateCredentialPolicyRequest) (*pc.CredentialPolicy, error) {
	manager := uc.policyRegistry.Get(req.Type)
	if manager == nil {
		return nil, fmt.Errorf("unsupported credential type: %v", req.Type)
	}
	allowCustomToken, exceptPlugins := manager.ExtractFromRequest(req)
	return uc.UpdatePolicyByType(ctx, req.Type, allowCustomToken, exceptPlugins)
}

// UpdatePolicyByType updates policy settings for a specific credential type while preserving other type settings.
func (uc *CredentialPolicyUsecase) UpdatePolicyByType(ctx context.Context, credentialType v1.CredentialType, allowCustomToken bool, exceptPlugins []string) (*pc.CredentialPolicy, error) {
	manager := uc.policyRegistry.Get(credentialType)
	if manager == nil {
		return nil, fmt.Errorf("unsupported credential type: %v", credentialType)
	}

	// Get existing policy to preserve other type settings
	existingPolicy, err := uc.GetCredentialPolicyWithPluginDeclaration(ctx, "")
	if err != nil {
		return nil, err
	}

	// Build policy preserving all existing values, then update requested type
	existing := replyToCredentialPolicy(existingPolicy)
	p := &pc.CredentialPolicy{}
	for _, m := range uc.policyRegistry.All() {
		allow, except := m.Get(existing)
		m.Set(p, allow, except)
	}
	manager.Set(p, allowCustomToken, exceptPlugins)

	if err := uc.validatePluginIds(ctx, p); err != nil {
		return nil, err
	}

	if err := uc.UpdateCredentialPolicy(ctx, p); err != nil {
		return nil, err
	}

	return p, nil
}

// replyToCredentialPolicy converts GetCredentialPolicyReply to CredentialPolicy
func replyToCredentialPolicy(reply *GetCredentialPolicyReply) *pc.CredentialPolicy {
	return &pc.CredentialPolicy{
		AllowToolsUseCustomToken:  reply.AllowToolsUseCustomToken,
		ExceptToolPlugins:         extractPluginIDs(reply.ExceptToolPlugins),
		AllowModelsUseCustomToken: reply.AllowModelsUseCustomToken,
		ExceptModelPlugins:        extractPluginIDs(reply.ExceptModelPlugins),
	}
}

// extractPluginIDs extracts plugin IDs from ExceptPlugin slice
func extractPluginIDs(plugins []*ExceptPlugin) []string {
	ids := make([]string, 0, len(plugins))
	for _, plugin := range plugins {
		ids = append(ids, plugin.PluginID)
	}
	return ids
}

func (uc *CredentialPolicyUsecase) DeleteCredentialPolicy(ctx context.Context, id string) error {
	err := uc.credentialPolicyCommonUsecase.Delete(ctx, id)
	if err != nil {
		return err
	}
	policy, err := uc.credentialPolicyCommonUsecase.Get(ctx, "")
	if err != nil {
		return err
	}
	if err := uc.SyncCredentialPolicy(ctx, policy); err != nil {
		uc.logger.Error("failed to sync credential policy", "error", err)
	}

	return nil
}

func (uc *CredentialPolicyUsecase) CheckCredentialPolicy(ctx context.Context, newPolicy *pc.CredentialPolicy) ([]string, error) {
	results := []string{}

	for _, manager := range uc.policyRegistry.All() {
		allow, except := manager.Get(newPolicy)
		selector := pc.CredentialSelector{Type: manager.CredentialType()}
		if allow {
			selector.PluginIDs = except
		} else {
			selector.NotPluginIDs = except
		}

		credentials, err := uc.credentialCommonUsecase.List(ctx, selector)
		if err != nil {
			return nil, err
		}
		for _, c := range credentials {
			results = append(results, c.ID)
		}
	}

	return results, nil
}

func (uc *CredentialPolicyUsecase) SyncCredentialPolicy(ctx context.Context, newPolicy *pc.CredentialPolicy) error {
	if newPolicy == nil {
		return fmt.Errorf("cannot sync nil credential policy")
	}

	for _, manager := range uc.policyRegistry.All() {
		allow, except := manager.Get(newPolicy)
		patternType := manager.PatternType()
		err := uc.mcm.UpdateCredentialPolicy(ctx, patternType, &credentialregistry.CredentialPolicy{
			PatternType:            patternType,
			GlobalAllowCustomToken: allow,
			ExceptPlugins:          except,
		})
		if err != nil {
			uc.logger.Error("failed to sync credential policy", "patternType", patternType, "error", err)
			return fmt.Errorf("failed to sync credential policy for %v: %w", patternType, err)
		}
	}

	return nil
}

func (uc *CredentialPolicyUsecase) DownloadCheckCredentialPolicy(ctx context.Context, r *http.Request, w http.ResponseWriter, newPolicy *pc.CredentialPolicy, credentialType v1.CredentialType) error {

	uc.logger.Debug("starting credential policy download")

	// create a CSV writer and prepare the response
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Transfer-Encoding", "chunked")
	w.Header().Set("Content-Disposition", "attachment; filename="+uc.getDownloadFileName())
	w.WriteHeader(http.StatusOK)

	manager, err := uc.policyRegistry.GetManager(credentialType)
	if err != nil {
		return err
	}

	items, err := manager.CheckPolicyUsage(ctx, newPolicy)
	if err != nil {
		return err
	}

	writer := csv.NewWriter(w)
	flusher, ok := w.(http.Flusher)
	if !ok {
		return errors.New("response writer does not support flushing")
	}
	flusher.Flush()
	defer func() {
		if r := recover(); r != nil {
			uc.logger.Error("panic while writing CSV", "error", r)
		}
		writer.Flush()
		flusher.Flush()
	}()

	if err := writer.Write(uc.getCsvHeader(credentialType)); err != nil {
		return fmt.Errorf("failed to write CSV header: %w", err)
	}

	if err := uc.handleDownload(writer, flusher, items, credentialType); err != nil {
		return err
	}

	return nil
}

func (uc *CredentialPolicyUsecase) getDownloadFileName() string {

	exportTime := time.Now().In(time.Now().Location()).Format("20060102150405")

	// Construct filename
	filename := fmt.Sprintf("CredentialPolicy_%s.csv",
		exportTime)

	return filename
}

func (uc *CredentialPolicyUsecase) getCsvHeader(credentialType v1.CredentialType) []string {
	switch credentialType {
	case v1.CredentialType_CREDENTIAL_TYPE_PLUGIN:
		ret := []string{
			"WorkspaceName",
			"AppName",
			"PluginName",
			"CredentialName",
			"IsDefault",
		}
		return ret
	case v1.CredentialType_CREDENTIAL_TYPE_MODEL:
		ret := []string{
			"WorkspaceName",
			"ModelName",
			"PluginName",
			"CredentialName",
			"IsDefault",
		}
		return ret
	default:
		return []string{}
	}

}

func (uc *CredentialPolicyUsecase) handleDownload(csvWriter *csv.Writer, flusher http.Flusher, items []*v1.CheckCredentialPolicyReplyItem, credentialType v1.CredentialType) error {

	for _, item := range items {
		records := uc.convertCheckCredentialPolicyReplyItemToCSVRow(item, credentialType)
		for _, record := range records {
			if err := csvWriter.Write(record); err != nil {
				return fmt.Errorf("failed to write record to CSV: %w", err)
			}
			if err := csvWriter.Error(); err != nil {
				return fmt.Errorf("failed to flush CSV writer: %w", err)
			}
			csvWriter.Flush()
			flusher.Flush()
		}
	}

	return nil
}

func (uc *CredentialPolicyUsecase) convertCheckCredentialPolicyReplyItemToCSVRow(item *v1.CheckCredentialPolicyReplyItem, credentialType v1.CredentialType) [][]string {

	records := make([][]string, 0)
	s := csvsafe.New()

	if credentialType == v1.CredentialType_CREDENTIAL_TYPE_PLUGIN {
		appName := ""
		if item.Workflow != nil {
			appName = item.Workflow.AppName
		}
		ret := []string{
			item.Workspace.Name,
			appName,
			item.ProviderName,
			item.CredentialName,
			fmt.Sprintf("%t", item.IsDefault),
		}
		ret = s.SanitizeSlice(ret)
		records = append(records, ret)

	} else {
		modelName := "Official Models"
		if item.GeneralModel == v1.GeneralModel_GENERAL_MODEL_CUSTOMER {
			modelName = item.CustomerModelName
		}

		ret := []string{
			item.Workspace.Name,
			modelName,
			item.ProviderName,
			item.CredentialName,
			fmt.Sprintf("%t", item.IsDefault),
		}
		ret = s.SanitizeSlice(ret)
		records = append(records, ret)
	}

	return records
}

func (uc *CredentialPolicyUsecase) Run(ctx context.Context) error {
	// sync all credential policies on startup
	policy, err := uc.credentialPolicyCommonUsecase.Get(ctx, "")
	if err != nil {
		uc.logger.Error("failed to get credential policy", "error", err)
		return err
	}
	if err := uc.SyncCredentialPolicy(ctx, policy); err != nil {
		uc.logger.Error("failed to sync credential policy", "error", err)
	}

	// Start scheduler to periodically sync
	cronSchedule, err := scheduler.ParseCronString(uc.serverConf.PluginManager.CredentialSyncCron)
	if err != nil {
		return err
	}
	scheduler := &scheduler.Scheduler{
		Name:             "SyncCredentialPolicy",
		DifyRedis:        uc.redis,
		LockKey:          "enterprise:plugin_manager:sync_all_credential_policy_lock",
		Logger:           uc.logger,
		Schedule:         cronSchedule,
		OperationTimeout: uc.serverConf.PluginManager.CredentialSyncTimeout.AsDuration(),
		Processor:        uc.SyncAllCredentialPolicy,
	}
	if err := scheduler.Start(ctx); err != nil {
		uc.logger.Error("failed to start scheduler", "error", err)
	}

	return nil
}

const (
	SyncAllCredentialPolicyLockKey = "plugin_manager:sync_all_credential_policy_lock"
)

func (uc *CredentialPolicyUsecase) SyncAllCredentialPolicy(ctx context.Context, t time.Time) error {
	lock := uc.redis.NewDistributedLock(SyncAllCredentialPolicyLockKey, credentialregistry.LOCK_TIMEOUT)
	if err := lock.Lock(ctx); err != nil {
		return err
	}
	defer lock.Unlock(ctx)

	policy, err := uc.credentialPolicyCommonUsecase.Get(ctx, "")
	if err != nil {
		return err
	}
	if err := uc.SyncCredentialPolicy(ctx, policy); err != nil {
		uc.logger.Error("failed to sync credential policy", "error", err)
	}
	return nil
}
