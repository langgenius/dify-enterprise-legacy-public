package service

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	common "github.com/langgenius/dify-enterprise/pkg/apis/common"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/biz"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/utils"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
	"google.golang.org/protobuf/types/known/emptypb"
)

const pluginListBatchSize = 1000

type InnerService struct {
	v1.UnimplementedPluginManagerInnerServer
	uc                      *biz.CredentialUsecase
	cpUc                    *biz.CredentialPolicyUsecase
	ctjUc                   *biz.CredentialTenantJoinUsecase
	logger                  *slog.Logger
	rm                      plugincrd.PluginResourceManager
	pluginRepository        plugin.PluginRepository
	installTaskRepo         plugin.InstallTaskRepo
	env                     *common.Environment
	pluginGlobalReferenceUc *plugin.PluginGlobalReferenceUsecase
	installedPluginUc       *biz.InstalledPluginUsecase
}

func NewInnerService(
	uc *biz.CredentialUsecase,
	cpUc *biz.CredentialPolicyUsecase,
	ctjUc *biz.CredentialTenantJoinUsecase,
	logger *slog.Logger,
	rm plugincrd.PluginResourceManager,
	pluginRepository plugin.PluginRepository,
	installTaskRepo plugin.InstallTaskRepo,
	env *common.Environment,
	pluginGlobalReferenceUc *plugin.PluginGlobalReferenceUsecase,
	installedPluginUc *biz.InstalledPluginUsecase,
) *InnerService {
	return &InnerService{
		uc:                      uc,
		cpUc:                    cpUc,
		ctjUc:                   ctjUc,
		logger:                  logger,
		rm:                      rm,
		pluginRepository:        pluginRepository,
		installTaskRepo:         installTaskRepo,
		env:                     env,
		pluginGlobalReferenceUc: pluginGlobalReferenceUc,
		installedPluginUc:       installedPluginUc,
	}
}

func (s *InnerService) GetInstalledModelForTenant(ctx context.Context, req *v1.GetInstalledModelForTenantRequest) (*v1.GetInstalledModelReply, error) {
	tenantID, err := uuid.Parse(req.TenantId)
	if err != nil {
		return nil, err
	}
	return s.installedPluginUc.GetInstalledModelForTenant(ctx, tenantID, req.PluginId)
}

func (s *InnerService) GetInstalledToolForTenant(ctx context.Context, req *v1.GetInstalledToolForTenantRequest) (*v1.GetInstalledToolReply, error) {
	tenantID, err := uuid.Parse(req.TenantId)
	if err != nil {
		return nil, err
	}
	return s.installedPluginUc.GetInstalledToolForTenant(ctx, tenantID, req.PluginId)
}

func (s *InnerService) CheckCredentialPolicyCompliance(ctx context.Context, req *v1.CheckCredentialPolicyComplianceRequest) (*v1.CheckCredentialPolicyComplianceReply, error) {
	allocated, err := s.ctjUc.HasCredentialTenantJoin(ctx, req.DifyCredentialId)
	if err != nil {
		return nil, err
	}
	isCustomCredential := !allocated

	// check if the credential is following the policy
	providerName, err := utils.NormalizeProviderName(req.Provider)
	if err != nil {
		return nil, err
	}

	allowCustomCredential, err := s.cpUc.IsProviderAllowCustomCredentials(ctx, providerName, req.CredentialType)
	if err != nil {
		return nil, err
	}

	ok := allowCustomCredential || (!allowCustomCredential && !isCustomCredential)

	return &v1.CheckCredentialPolicyComplianceReply{
		Result: ok,
	}, nil
}

func (s *InnerService) CheckStaleInstances(ctx context.Context, _ *emptypb.Empty) (*v1.CheckStaleInstancesReply, error) {
	if !s.env.K8S.Enabled {
		return &v1.CheckStaleInstancesReply{}, nil
	}

	dps, err := s.rm.ListAllDifyPlugins()
	if err != nil {
		return nil, err
	}

	daemonIdentifiers, err := s.collectDaemonPluginIdentifiers(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("collect daemon plugin identifiers: %w", err)
	}

	var staleDps []*plugincrdv1.DifyPlugin
	for _, dp := range dps {
		uid, ok := dp.Annotations[plugincrd.AnnoKeyPluginUniqueIdentifier]
		if !ok {
			continue
		}
		if _, found := daemonIdentifiers[uid]; !found {
			staleDps = append(staleDps, dp)
		}
	}

	ids := make([]string, 0, len(staleDps))
	for _, dp := range staleDps {
		ids = append(ids, dp.Name)
	}
	return &v1.CheckStaleInstancesReply{Items: ids}, nil
}

// PreUninstallPlugin ensures the plugin is globally referenced (record + installed to global tenant)
// before uninstalling. This prevents the plugin daemon from garbage collecting the plugin.
func (s *InnerService) PreUninstallPlugin(ctx context.Context, req *v1.PreUninstallPluginRequest) (*emptypb.Empty, error) {
	if _, err := plugin_entities.NewPluginUniqueIdentifier(req.PluginUniqueIdentifier); err != nil {
		return nil, biz.ErrorBadPluginUniqueIdentifier(err)
	}
	if err := s.pluginGlobalReferenceUc.EnsureGlobalReferenced(ctx, req.PluginUniqueIdentifier); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *InnerService) collectDaemonPluginIdentifiers(ctx context.Context, tenantID string) (map[string]struct{}, error) {
	plugins, err := s.pluginRepository.ListAllPlugins(ctx)
	if err != nil {
		return nil, err
	}
	pluginIdentifiers := make(map[string]struct{})
	for _, plugin := range plugins {
		pluginIdentifiers[plugin.PluginUniqueIdentifier] = struct{}{}
	}
	// Include plugins that are currently installing (in-progress install tasks)
	// to prevent them from being marked as stale.
	inProgress, err := s.installTaskRepo.ListPluginUniqueIdentifiersInProgress(ctx)
	if err != nil {
		return nil, err
	}
	for _, uid := range inProgress {
		pluginIdentifiers[uid] = struct{}{}
	}
	return pluginIdentifiers, nil
}
