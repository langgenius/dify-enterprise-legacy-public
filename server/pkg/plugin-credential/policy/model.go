package policy

import (
	"context"
	"log/slog"
	"sync"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/credentialregistry"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	"github.com/langgenius/dify-enterprise/pkg/util/workerpool"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
)

type ModelManager struct {
	declarationUsecase                *plugin.PluginDeclarationUsecase
	workspaceUsecase                  *workspace.WorkspaceCommonUsecase
	credentialTenantJoinCommonUsecase pc.CredentialTenantJoinCommonUsecase
	serverConf                        *conf.Server
	logger                            *slog.Logger

	providerModelCredentialUsecase pc.ProviderModelCredentialCommonUsecase
	providerModelUsecase           pc.ProviderModelCommonUsecase

	difyProviderCredentialRepo pc.DifyProviderCredentialRepo
	difyProviderRepo           pc.DifyProviderRepo
	declarationHelper          *pc.DeclarationHelper
	encryptionHelper           *pc.EncryptionHelper
	syncHelper                 *pc.CredentialSyncHelper
}

func NewModelManager(
	declarationUsecase *plugin.PluginDeclarationUsecase,
	providerModelCredentialUsecase pc.ProviderModelCredentialCommonUsecase,
	providerModelUsecase pc.ProviderModelCommonUsecase,
	workspaceUsecase *workspace.WorkspaceCommonUsecase,
	credentialTenantJoinCommonUsecase pc.CredentialTenantJoinCommonUsecase,
	difyProviderCredentialRepo pc.DifyProviderCredentialRepo,
	difyProviderRepo pc.DifyProviderRepo,
	declarationHelper *pc.DeclarationHelper,
	encryptionHelper *pc.EncryptionHelper,
	syncHelper *pc.CredentialSyncHelper,
	serverConf *conf.Server,
	logger *slog.Logger,
) *ModelManager {
	return &ModelManager{
		declarationUsecase:                declarationUsecase,
		workspaceUsecase:                  workspaceUsecase,
		credentialTenantJoinCommonUsecase: credentialTenantJoinCommonUsecase,
		serverConf:                        serverConf,
		logger:                            logger,
		providerModelCredentialUsecase:    providerModelCredentialUsecase,
		providerModelUsecase:              providerModelUsecase,
		difyProviderCredentialRepo:        difyProviderCredentialRepo,
		difyProviderRepo:                  difyProviderRepo,
		declarationHelper:                 declarationHelper,
		encryptionHelper:                  encryptionHelper,
		syncHelper:                        syncHelper,
	}
}

func (m *ModelManager) CredentialType() v1.CredentialType {
	return v1.CredentialType_CREDENTIAL_TYPE_MODEL
}

func (m *ModelManager) InstallationType() string {
	return pc.InstallationTypeModel
}

func (m *ModelManager) Get(policy *pc.CredentialPolicy) (bool, []string) {
	return policy.AllowModelsUseCustomToken, policy.ExceptModelPlugins
}

func (m *ModelManager) Set(policy *pc.CredentialPolicy, allow bool, except []string) {
	policy.AllowModelsUseCustomToken, policy.ExceptModelPlugins = allow, except
}

func (m *ModelManager) IsProviderAllowedCustomCredentials(policy *pc.CredentialPolicy, providerName string) bool {
	allow, except := m.Get(policy)
	return allowedByAllowExcept(allow, except, providerName)
}

func (m *ModelManager) ExtractFromRequest(req *v1.UpdateCredentialPolicyRequest) (bool, []string) {
	return req.AllowModelsUseCustomToken, req.ExceptModelPlugins
}

func (m *ModelManager) PatternType() credentialregistry.PatternType {
	return credentialregistry.PatternTypeModelProvider
}

func (m *ModelManager) CheckPolicyUsage(ctx context.Context, policy *pc.CredentialPolicy) ([]*v1.CheckCredentialPolicyReplyItem, error) {
	// Resolve except plugin declarations once — these are workspace-independent.
	allow, except := m.Get(policy)
	var providerIn, providerNotIn []string
	for _, pluginId := range except {
		decl, err := m.declarationUsecase.GetLatestPluginDeclarationByPluginId(ctx, pluginId)
		if err != nil {
			return nil, err
		}
		name := pluginId + "/" + decl.Model.Provider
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
			difyCredentialIds, err := m.getAllDifyCredentialIds(ctx, ws.ID)
			if err != nil {
				return err
			}
			items, err := m.checkUsageItem(ctx, ws, providerIn, providerNotIn, difyCredentialIds)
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

func (m *ModelManager) getAllDifyCredentialIds(ctx context.Context, tenantId string) ([]string, error) {
	credentials, err := m.credentialTenantJoinCommonUsecase.ListByCredentialTypeAndTenantId(ctx, v1.CredentialType_CREDENTIAL_TYPE_MODEL, tenantId)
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

func (m *ModelManager) checkUsageItem(
	ctx context.Context,
	ws *workspace.Workspace,
	providerIn []string,
	providerNotIn []string,
	difyCredentialIds []string,
) ([]*v1.CheckCredentialPolicyReplyItem, error) {
	results := make([]*v1.CheckCredentialPolicyReplyItem, 0)

	var (
		customerCredentials []*pc.ProviderModelCredential
		generalCredentials  []*pc.DifyProviderCredential
		custErr, genErr     error
	)
	var phase1Wg sync.WaitGroup
	phase1Wg.Go(func() {
		customerCredentials, custErr = m.providerModelCredentialUsecase.List(ctx, &pc.ProviderModelCredentialSelector{
			TenantID:          &ws.ID,
			ProviderNameNotIn: providerNotIn,
			ProviderNameIn:    providerIn,
			IDNotIn:           difyCredentialIds,
		})
	})
	phase1Wg.Go(func() {
		generalCredentials, genErr = m.difyProviderCredentialRepo.ListWithoutPagination(ctx, &pc.DifyProviderCredentialSelector{
			TenantID:          &ws.ID,
			ProviderNameNotIn: providerNotIn,
			ProviderNameIn:    providerIn,
			IDNotIn:           difyCredentialIds,
		})
	})
	phase1Wg.Wait()
	if custErr != nil {
		return nil, custErr
	}
	if genErr != nil {
		return nil, genErr
	}

	customerModelIds := make([]string, 0, len(customerCredentials))
	credentialMap := make(map[string]string, len(customerCredentials))
	for _, c := range customerCredentials {
		customerModelIds = append(customerModelIds, c.ID)
		credentialMap[c.ID] = c.CredentialName
	}

	generalCredentialIDs := make([]string, 0, len(generalCredentials))
	generalCredentialMap := make(map[string]*pc.DifyProviderCredential, len(generalCredentials))
	for _, cred := range generalCredentials {
		generalCredentialIDs = append(generalCredentialIDs, cred.ID)
		generalCredentialMap[cred.ID] = cred
	}

	if len(customerModelIds) == 0 && len(generalCredentialIDs) == 0 {
		return results, nil
	}

	var (
		models          []*pc.ProviderModel
		providers       []*pc.DifyProvider
		modErr, provErr error
	)
	var phase2Wg sync.WaitGroup
	if len(customerModelIds) > 0 {
		phase2Wg.Go(func() {
			models, modErr = m.providerModelUsecase.List(ctx, &pc.ProviderModelSelector{
				TenantID:       &ws.ID,
				CredentialIDIn: customerModelIds,
			})
		})
	}
	if len(generalCredentialIDs) > 0 {
		phase2Wg.Go(func() {
			providers, provErr = m.difyProviderRepo.ListWithoutPagination(ctx, &pc.DifyProviderSelector{
				TenantID:       &ws.ID,
				CredentialIDIn: generalCredentialIDs,
			})
		})
	}
	phase2Wg.Wait()
	if modErr != nil {
		return nil, modErr
	}
	if provErr != nil {
		return nil, provErr
	}

	for _, model := range models {
		results = append(results, &v1.CheckCredentialPolicyReplyItem{
			Workspace: &v1.Workspace{
				Id:    ws.ID,
				Name:  ws.Name,
				Owner: buildWorkspaceOwner(ws.Owner),
			},
			CredentialId:      model.CredentialID,
			CredentialName:    credentialMap[model.CredentialID],
			ProviderName:      getProviderNameByProvider(model.ProviderName),
			ProviderId:        model.ProviderName,
			CustomerModelName: model.ModelName,
			GeneralModel:      v1.GeneralModel_GENERAL_MODEL_CUSTOMER,
		})
	}

	for _, provider := range providers {
		cred, ok := generalCredentialMap[provider.CredentialID]
		if !ok {
			continue
		}
		results = append(results, &v1.CheckCredentialPolicyReplyItem{
			Workspace: &v1.Workspace{
				Id:    ws.ID,
				Name:  ws.Name,
				Owner: buildWorkspaceOwner(ws.Owner),
			},
			CredentialId:   cred.ID,
			CredentialName: cred.CredentialName,
			ProviderName:   getProviderNameByProvider(provider.ProviderName),
			ProviderId:     provider.ProviderName,
			GeneralModel:   v1.GeneralModel_GENERAL_MODEL_GENERAL,
		})
	}

	return results, nil
}
