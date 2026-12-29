package usage

import (
	"context"

	"github.com/langgenius/dify-enterprise/pkg/app"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify"
	appmodelconfig "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/app_model_config"
	usagetypes "github.com/langgenius/dify-enterprise/pkg/plugin-credential/usage/types"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
)

type ToolCredentialUsageChecker struct {
	workflowUsecase            workflow.WorkflowUsecase
	appRepo                    app.DifyAppRepo
	appModelConfigUsecase      appmodelconfig.CommonUsecase
	builtinToolProviderUsecase pc.BuiltinToolProviderCommonUsecase
}

func NewToolCredentialUsageChecker(
	workflowUsecase workflow.WorkflowUsecase,
	appRepo app.DifyAppRepo,
	appModelConfigUsecase appmodelconfig.CommonUsecase,
	builtinToolProviderUsecase pc.BuiltinToolProviderCommonUsecase,
) *ToolCredentialUsageChecker {
	return &ToolCredentialUsageChecker{
		workflowUsecase:            workflowUsecase,
		appRepo:                    appRepo,
		appModelConfigUsecase:      appModelConfigUsecase,
		builtinToolProviderUsecase: builtinToolProviderUsecase,
	}
}

func (c *ToolCredentialUsageChecker) CheckUsage(ctx context.Context, difyCredentialID, tenantID string) (*UsageResult, error) {
	if difyCredentialID == "" || tenantID == "" {
		return &UsageResult{InUse: false}, nil
	}

	credInfo, err := c.getCredentialInfo(ctx, difyCredentialID, tenantID)
	if err != nil {
		return nil, err
	}

	isDefault := credInfo != nil && credInfo.IsDefault

	workflows, err := c.getWorkflowUsage(ctx, difyCredentialID, tenantID)
	if err != nil {
		return nil, err
	}

	return &UsageResult{
		InUse:     isDefault || len(workflows) > 0,
		Workflows: workflows,
		IsDefault: isDefault,
	}, nil
}

type credentialInfo struct {
	Provider  string
	IsDefault bool
}

func (c *ToolCredentialUsageChecker) getCredentialInfo(ctx context.Context, credentialID, tenantID string) (*credentialInfo, error) {
	credential, err := c.builtinToolProviderUsecase.Get(ctx, &dify.BuiltinToolProviderSelector{
		ID:       &credentialID,
		TenantID: &tenantID,
	})
	if err != nil {
		return nil, err
	}
	if credential == nil {
		return nil, nil
	}

	isDefault, err := c.isEffectiveDefault(ctx, credential, tenantID)
	if err != nil {
		return nil, err
	}

	return &credentialInfo{
		Provider:  credential.Provider,
		IsDefault: isDefault,
	}, nil
}

func (c *ToolCredentialUsageChecker) isEffectiveDefault(ctx context.Context, credential *dify.BuiltinToolProvider, tenantID string) (bool, error) {
	if credential.IsDefault {
		return true, nil
	}

	trueVal := true
	defaultCredentials, err := c.builtinToolProviderUsecase.List(ctx, &dify.BuiltinToolProviderSelector{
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

	allCredentials, err := c.builtinToolProviderUsecase.List(ctx, &dify.BuiltinToolProviderSelector{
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
	for _, cred := range allCredentials[1:] {
		if cred.CreatedAt.Before(oldest.CreatedAt) {
			oldest = cred
		}
	}

	return oldest.ID == credential.ID, nil
}

func (c *ToolCredentialUsageChecker) getWorkflowUsage(ctx context.Context, credentialID, tenantID string) ([]*usagetypes.WorkflowUsageInfo, error) {
	appsWithWorkflow, err := c.appRepo.ListPublishedWorkflow(ctx, tenantID)
	if err != nil {
		return nil, err
	}

	appsWithModelConfig, err := c.appRepo.ListPublishedAgent(ctx, tenantID)
	if err != nil {
		return nil, err
	}

	workflowIDs := make([]string, 0, len(appsWithWorkflow))
	for _, app := range appsWithWorkflow {
		if app.WorkflowID != "" {
			workflowIDs = append(workflowIDs, app.WorkflowID)
		}
	}

	appModelConfigIDs := make([]string, 0, len(appsWithModelConfig))
	for _, app := range appsWithModelConfig {
		if app.AppModelConfigID != "" {
			appModelConfigIDs = append(appModelConfigIDs, app.AppModelConfigID)
		}
	}

	result := make([]*usagetypes.WorkflowUsageInfo, 0)

	if len(workflowIDs) > 0 {
		selector := &workflow.DifyWorkflowSelector{
			IDIn:         workflowIDs,
			TenantID:     tenantID,
			CredentialID: credentialID,
			VersionNot:   "draft",
		}

		workflows, err := c.workflowUsecase.GetWorkflowsByCredentialID(ctx, selector)
		if err != nil {
			return nil, err
		}

		for _, wf := range workflows {
			result = append(result, &usagetypes.WorkflowUsageInfo{
				ID:                wf.ID,
				AppID:             wf.AppID,
				AppIcon:           wf.AppIcon,
				AppName:           wf.AppName,
				AppIconBackground: wf.AppIconBackground,
			})
		}
	}

	if len(appModelConfigIDs) > 0 {
		configs, err := c.appModelConfigUsecase.List(ctx, &dify.AppModelConfigSelector{
			IDIn:              appModelConfigIDs,
			AgentModeContains: credentialID,
		})
		if err != nil {
			return nil, err
		}

		for _, config := range configs {
			if config == nil {
				continue
			}
			result = append(result, &usagetypes.WorkflowUsageInfo{
				ID:                config.ID,
				AppID:             config.AppID,
				AppIcon:           config.AppIcon,
				AppName:           config.AppName,
				AppIconBackground: config.AppIconBackground,
			})
		}
	}

	return usagetypes.DeduplicateWorkflows(result), nil
}
