package policy

import (
	"context"
	"log/slog"
	"strings"
	"sync"

	"github.com/langgenius/dify-enterprise/pkg/account"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/credentialregistry"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	"github.com/langgenius/dify-enterprise/pkg/util/workerpool"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
)

// ToolManager handles policy and CRUD operations for tool credentials.
type ToolManager struct {
	// Declaration and policy
	declarationUsecase                *plugin.PluginDeclarationUsecase
	workspaceUsecase                  *workspace.WorkspaceCommonUsecase
	credentialTenantJoinCommonUsecase pc.CredentialTenantJoinCommonUsecase
	serverConf                        *conf.Server
	logger                            *slog.Logger

	// Policy-specific dependencies
	builtinToolProviderUsecase pc.BuiltinToolProviderCommonUsecase
	difyAppUsecase             app.DifyAppCommonUsecase
	difyWorkflowUsecase        workflow.WorkflowUsecase
	difyAppModelConfigUsecase  pc.DifyAppModelConfigCommonUsecase

	// CRUD dependencies
	builtinToolProviderRepo pc.BuiltinToolProviderRepo
	declarationHelper       *pc.DeclarationHelper
	encryptionHelper        *pc.EncryptionHelper
	syncHelper              *pc.CredentialSyncHelper
}

func NewToolManager(
	declarationUsecase *plugin.PluginDeclarationUsecase,
	builtinToolProviderUsecase pc.BuiltinToolProviderCommonUsecase,
	difyAppUsecase app.DifyAppCommonUsecase,
	difyWorkflowUsecase workflow.WorkflowUsecase,
	difyAppModelConfigUsecase pc.DifyAppModelConfigCommonUsecase,
	workspaceUsecase *workspace.WorkspaceCommonUsecase,
	credentialTenantJoinCommonUsecase pc.CredentialTenantJoinCommonUsecase,
	builtinToolProviderRepo pc.BuiltinToolProviderRepo,
	declarationHelper *pc.DeclarationHelper,
	encryptionHelper *pc.EncryptionHelper,
	syncHelper *pc.CredentialSyncHelper,
	serverConf *conf.Server,
	logger *slog.Logger,
) *ToolManager {
	return &ToolManager{
		declarationUsecase:                declarationUsecase,
		workspaceUsecase:                  workspaceUsecase,
		credentialTenantJoinCommonUsecase: credentialTenantJoinCommonUsecase,
		serverConf:                        serverConf,
		logger:                            logger,
		builtinToolProviderUsecase:        builtinToolProviderUsecase,
		difyAppUsecase:                    difyAppUsecase,
		difyWorkflowUsecase:               difyWorkflowUsecase,
		difyAppModelConfigUsecase:         difyAppModelConfigUsecase,
		builtinToolProviderRepo:           builtinToolProviderRepo,
		declarationHelper:                 declarationHelper,
		encryptionHelper:                  encryptionHelper,
		syncHelper:                        syncHelper,
	}
}

func (m *ToolManager) CredentialType() v1.CredentialType {
	return v1.CredentialType_CREDENTIAL_TYPE_PLUGIN
}

func (m *ToolManager) InstallationType() string {
	return pc.InstallationTypeTool
}

func (m *ToolManager) Get(policy *pc.CredentialPolicy) (bool, []string) {
	return policy.AllowToolsUseCustomToken, policy.ExceptToolPlugins
}

func (m *ToolManager) Set(policy *pc.CredentialPolicy, allow bool, except []string) {
	policy.AllowToolsUseCustomToken, policy.ExceptToolPlugins = allow, except
}

func (m *ToolManager) IsProviderAllowedCustomCredentials(policy *pc.CredentialPolicy, providerName string) bool {
	allow, except := m.Get(policy)
	return allowedByAllowExcept(allow, except, providerName)
}

func (m *ToolManager) ExtractFromRequest(req *v1.UpdateCredentialPolicyRequest) (bool, []string) {
	return req.AllowToolsUseCustomToken, req.ExceptToolPlugins
}

func (m *ToolManager) PatternType() credentialregistry.PatternType {
	return credentialregistry.PatternTypeToolProvider
}

func (m *ToolManager) CheckPolicyUsage(ctx context.Context, policy *pc.CredentialPolicy) ([]*v1.CheckCredentialPolicyReplyItem, error) {
	// Resolve except plugin declarations once — these are workspace-independent.
	allow, except := m.Get(policy)
	var providerIn, providerNotIn []string
	for _, pluginId := range except {
		decl, err := m.declarationUsecase.GetLatestPluginDeclarationByPluginId(ctx, pluginId)
		if err != nil {
			return nil, err
		}
		name := pluginId + "/" + decl.Tool.Identity.Name
		if allow {
			providerIn = append(providerIn, name)
		} else {
			providerNotIn = append(providerNotIn, name)
		}
	}

	workspaces, err := m.workspaceUsecase.List(ctx, workspace.Selector{})
	if err != nil {
		return nil, err
	}
	results := make([]*v1.CheckCredentialPolicyReplyItem, 0)
	var mu sync.Mutex
	group := workerpool.New(grpcWorkerLimit(m.serverConf))
	for _, ws := range workspaces {
		if ws == nil {
			continue
		}
		group.Go(func() error {
			var (
				difyCredentialIds     []string
				appsWithWorkflow      []*app.DifyApp
				appsWithModelConfig   []*app.DifyApp
				difyErr, wfErr, agErr error
			)
			var prefetchWg sync.WaitGroup
			prefetchWg.Go(func() {
				difyCredentialIds, difyErr = m.getAllDifyCredentialIds(ctx, ws.ID)
			})
			prefetchWg.Go(func() {
				appsWithWorkflow, wfErr = m.difyAppUsecase.ListPublishedWorkflow(ctx, ws.ID)
			})
			prefetchWg.Go(func() {
				appsWithModelConfig, agErr = m.difyAppUsecase.ListPublishedAgent(ctx, ws.ID)
			})
			prefetchWg.Wait()
			if difyErr != nil {
				return difyErr
			}
			if wfErr != nil {
				return wfErr
			}
			if agErr != nil {
				return agErr
			}

			items, err := m.checkUsageItem(ctx, ws, providerIn, providerNotIn, difyCredentialIds, appsWithWorkflow, appsWithModelConfig)
			if err != nil {
				return err
			}
			if len(items) > 0 {
				mu.Lock()
				results = append(results, items...)
				mu.Unlock()
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	return results, nil
}

func (m *ToolManager) getAllDifyCredentialIds(ctx context.Context, tenantId string) ([]string, error) {
	credentials, err := m.credentialTenantJoinCommonUsecase.ListByCredentialTypeAndTenantId(ctx, v1.CredentialType_CREDENTIAL_TYPE_PLUGIN, tenantId)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0)
	for _, c := range credentials {
		if c.DifyCredentialId != "" {
			ids = append(ids, c.DifyCredentialId)
		}
	}
	return ids, nil
}

func (m *ToolManager) checkNonDefaultProvider(
	ctx context.Context,
	ws *workspace.Workspace,
	btp *pc.BuiltinToolProvider,
	workflowIds, appModelConfigIds []string,
) ([]*v1.CheckCredentialPolicyReplyItem, error) {
	var (
		workflows       []*workflow.DifyWorkflow
		appModelConfigs []*pc.DifyAppModelConfig
		wfErr, amcErr   error
	)
	var wg sync.WaitGroup
	wg.Go(func() {
		workflows, wfErr = m.difyWorkflowUsecase.GetWorkflowsByCredentialID(ctx, &workflow.DifyWorkflowSelector{
			CredentialID: btp.ID,
			IDIn:         workflowIds,
		})
	})
	wg.Go(func() {
		appModelConfigs, amcErr = m.difyAppModelConfigUsecase.List(ctx, &pc.DifyAppModelConfigSelector{
			IDIn:              appModelConfigIds,
			AgentModeContains: btp.ID,
		})
	})
	wg.Wait()
	if wfErr != nil {
		return nil, wfErr
	}
	if amcErr != nil {
		return nil, amcErr
	}

	if len(workflows) == 0 && len(appModelConfigs) == 0 {
		return nil, nil
	}

	workflowInfos := make([]*pc.WorkflowUsageInfo, 0, len(workflows)+len(appModelConfigs))
	for _, wf := range workflows {
		workflowInfos = append(workflowInfos, &pc.WorkflowUsageInfo{
			AppID:             wf.AppID,
			AppIcon:           wf.AppIcon,
			AppName:           wf.AppName,
			AppIconBackground: wf.AppIconBackground,
		})
	}
	for _, amc := range appModelConfigs {
		workflowInfos = append(workflowInfos, &pc.WorkflowUsageInfo{
			AppID:             amc.AppID,
			AppIcon:           amc.AppIcon,
			AppName:           amc.Model,
			AppIconBackground: amc.AppIconBackground,
		})
	}
	workflowInfos = pc.DeduplicateWorkflows(workflowInfos)

	results := make([]*v1.CheckCredentialPolicyReplyItem, 0, len(workflowInfos))
	for _, wf := range workflowInfos {
		results = append(results, &v1.CheckCredentialPolicyReplyItem{
			Workspace: &v1.Workspace{
				Id:    ws.ID,
				Name:  ws.Name,
				Owner: buildWorkspaceOwner(ws.Owner),
			},
			CredentialId:   btp.ID,
			CredentialName: btp.Name,
			ProviderName:   getProviderNameByProvider(btp.Provider),
			ProviderId:     btp.Provider,
			Workflow: &v1.Workflow{
				AppId:             wf.AppID,
				AppIcon:           wf.AppIcon,
				AppName:           wf.AppName,
				AppIconBackground: wf.AppIconBackground,
			},
		})
	}
	return results, nil
}

func (m *ToolManager) checkUsageItem(
	ctx context.Context,
	ws *workspace.Workspace,
	providerIn []string,
	providerNotIn []string,
	difyCredentialIds []string,
	appsWithWorkflow []*app.DifyApp,
	appsWithModelConfig []*app.DifyApp,
) ([]*v1.CheckCredentialPolicyReplyItem, error) {
	builtinToolProviders, err := m.builtinToolProviderUsecase.List(ctx, &pc.BuiltinToolProviderSelector{
		TenantID:      &ws.ID,
		ProviderNotIn: providerNotIn,
		ProviderIn:    providerIn,
		IDNotIn:       difyCredentialIds,
	})
	if err != nil {
		return nil, err
	}

	workflowIds := make([]string, 0, len(appsWithWorkflow))
	appModelConfigIds := make([]string, 0, len(appsWithModelConfig))
	for _, a := range appsWithWorkflow {
		workflowIds = append(workflowIds, a.WorkflowID)
	}
	for _, a := range appsWithModelConfig {
		appModelConfigIds = append(appModelConfigIds, a.AppModelConfigID)
	}

	type perProvResult struct {
		items []*v1.CheckCredentialPolicyReplyItem
		err   error
	}
	perProv := make([]perProvResult, len(builtinToolProviders))

	var provWg sync.WaitGroup
	for i, btp := range builtinToolProviders {
		if btp.IsDefault {
			perProv[i].items = []*v1.CheckCredentialPolicyReplyItem{{
				Workspace: &v1.Workspace{
					Id:    ws.ID,
					Name:  ws.Name,
					Owner: buildWorkspaceOwner(ws.Owner),
				},
				CredentialId:   btp.ID,
				CredentialName: btp.Name,
				ProviderName:   getProviderNameByProvider(btp.Provider),
				ProviderId:     btp.Provider,
				IsDefault:      true,
			}}
			continue
		}
		provWg.Add(1)
		go func(idx int, btp *pc.BuiltinToolProvider) {
			defer provWg.Done()
			items, err := m.checkNonDefaultProvider(ctx, ws, btp, workflowIds, appModelConfigIds)
			perProv[idx] = perProvResult{items: items, err: err}
		}(i, btp)
	}
	provWg.Wait()

	results := make([]*v1.CheckCredentialPolicyReplyItem, 0)
	for _, pr := range perProv {
		if pr.err != nil {
			return nil, pr.err
		}
		results = append(results, pr.items...)
	}
	return results, nil
}

// getProviderNameByProvider extracts the provider name from a full provider path
// e.g., "langgenius/github/github" -> "github"
func getProviderNameByProvider(provider string) string {
	parts := strings.Split(provider, "/")
	return parts[len(parts)-1]
}

// buildWorkspaceOwner safely constructs a WorkspaceOwner protobuf message from an account.Account
// Returns nil if owner is nil to handle workspaces without owners
func buildWorkspaceOwner(owner *account.Account) *v1.WorkspaceOwner {
	if owner == nil {
		return nil
	}
	return &v1.WorkspaceOwner{
		Id:    owner.ID,
		Email: owner.Email,
		Name:  owner.Name,
	}
}
