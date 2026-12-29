package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	common "github.com/langgenius/dify-enterprise/pkg/apis/common"
	paginationpb "github.com/langgenius/dify-enterprise/pkg/apis/pagination"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient/types"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/lock"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/credential"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/biz"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/utils"
	"github.com/langgenius/dify-enterprise/pkg/plugin/dr"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd"
	"github.com/langgenius/dify-enterprise/pkg/util"
	"github.com/langgenius/dify-enterprise/pkg/util/converters"
	"github.com/langgenius/dify-enterprise/pkg/util/slice"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
	"github.com/langgenius/dify-plugin-daemon/pkg/plugin_packager/decoder"
	"google.golang.org/protobuf/types/known/emptypb"
)

const (
	PluginPackageFileField = "dify_plugin"
)

var (
	pluginTypeConverter = converters.BiConverterFunc[*plugin.PluginType, map[string]*plugincrdv1.DifyPlugin, *v1.PluginTypeItem](
		func(pc *plugin.PluginType, dpMap map[string]*plugincrdv1.DifyPlugin) *v1.PluginTypeItem {
			plugins := []*v1.PluginItem{}
			for _, plugin := range pc.Plugins {
				plugins = append(plugins, pluginAggretateConverter(plugin, dpMap))
			}

			// this trick is for ui
			// if there are multiple versions of different categories
			// we simply show the first non-extension category
			category := plugin.CategoryExtension
			for _, p := range plugins {
				if p.Category != plugin.CategoryExtension {
					category = p.Category
					break
				}
			}

			// Use the plugin ID as the summary item ID
			return &v1.PluginTypeItem{
				PluginId: pc.PluginID,
				Category: category,
				Plugins:  plugins,
			}
		},
	)
)

type pluginGlobalReferencer interface {
	GetOrCreate(ctx context.Context, pluginUniqueIdentifier string) (*plugin.PluginGlobalReference, error)
	EnsureGlobalReferenced(ctx context.Context, pluginUniqueIdentifier string) error
}

type PluginService interface {
	v1.PluginManagerPluginServer
	UploadPluginPackage(ctx context.Context, req *http.Request, w http.ResponseWriter) error
	DownloadCheckDeletion(ctx context.Context, req *http.Request, w http.ResponseWriter) error
}

type k8sApiGroup struct {
	serverlessRuntimeUsecase plugin.ServerlessRuntimeUsecase
	rm                       plugincrd.PluginResourceManager
}

// PluginService is responsible for managing plugin instances, including deployment, scaling and configurations.
type pluginService struct {
	conf                     *conf.Server
	configRepo               plugin.PluginInstanceConfigRepository
	pluginAggregationUsecase plugin.PluginAggregationUsecase
	logger                   *slog.Logger
	k8sApiGroup              *k8sApiGroup
	pluginInstallUsecase     plugin.PluginInstallUsecase
	globalReferenceUsecase   pluginGlobalReferencer
	workflowUsecase          workflow.WorkflowUsecase
	serverlessRuntimeUsecase plugin.ServerlessRuntimeUsecase
	lock                     lock.DLock
	wsuc                     *workspace.WorkspaceCommonUsecase
	drCoordinator            *dr.Coordinator
	credentialUsecase        *biz.CredentialUsecase
	allWorkspaceUc           *biz.AllWorkspacePluginUsecase
	allWorkspacePolicyRepo   plugin.AllWorkspacePolicyRepository
	v1.UnimplementedPluginManagerPluginServer
}

func NewPluginService(
	conf *conf.Server,
	configRepo plugin.PluginInstanceConfigRepository,
	pluginAggregationUsecase plugin.PluginAggregationUsecase,
	logger *slog.Logger,
	features *common.Environment,
	serverlessRuntimeUsecase plugin.ServerlessRuntimeUsecase,
	rm plugincrd.PluginResourceManager,
	pluginInstallUsecase plugin.PluginInstallUsecase,
	workflowUsecase workflow.WorkflowUsecase,
	lock lock.DLock,
	globalReferenceUsecase *plugin.PluginGlobalReferenceUsecase,
	wsuc *workspace.WorkspaceCommonUsecase,
	drCoordinator *dr.Coordinator,
	credentialUsecase *biz.CredentialUsecase,
	allWorkspaceUc *biz.AllWorkspacePluginUsecase,
	allWorkspacePolicyRepo plugin.AllWorkspacePolicyRepository,
) PluginService {
	var kg *k8sApiGroup
	if features.K8S.Enabled {
		kg = &k8sApiGroup{
			serverlessRuntimeUsecase: serverlessRuntimeUsecase,
			rm:                       rm,
		}
	}
	return &pluginService{
		conf:                     conf,
		configRepo:               configRepo,
		pluginAggregationUsecase: pluginAggregationUsecase,
		logger:                   logger,
		k8sApiGroup:              kg,
		pluginInstallUsecase:     pluginInstallUsecase,
		workflowUsecase:          workflowUsecase,
		lock:                     lock,
		globalReferenceUsecase:   globalReferenceUsecase,
		serverlessRuntimeUsecase: serverlessRuntimeUsecase,
		wsuc:                     wsuc,
		drCoordinator:            drCoordinator,
		credentialUsecase:        credentialUsecase,
		allWorkspaceUc:           allWorkspaceUc,
		allWorkspacePolicyRepo:   allWorkspacePolicyRepo,
	}
}

func (s *pluginService) listLatestDps(ctx context.Context) (map[string]*plugincrdv1.DifyPlugin, error) {
	if s.k8sApiGroup == nil {
		return map[string]*plugincrdv1.DifyPlugin{}, nil
	}
	allDps, err := s.k8sApiGroup.rm.ListAllDifyPlugins()
	if err != nil {
		return nil, err
	}
	dpMap := make(map[string]struct{})
	latestDpMap := make(map[string]*plugincrdv1.DifyPlugin)
	for _, dp := range allDps {
		dpMap[dp.Annotations[plugincrd.AnnoKeyPluginUniqueIdentifier]] = struct{}{}
	}
	for pluginUniqueIdentifier := range dpMap {
		latest, err := s.k8sApiGroup.serverlessRuntimeUsecase.GetFunctionName(ctx, pluginUniqueIdentifier)
		if err != nil {
			continue
		}
		dp, err := s.k8sApiGroup.rm.GetPlugin(ctx, s.conf.PluginManager.Namespace, latest)
		if err != nil {
			continue
		}
		latestDpMap[pluginUniqueIdentifier] = dp
	}
	return latestDpMap, nil
}

func (s *pluginService) ListPluginIds(ctx context.Context, req *v1.ListPluginIdsRequest) (*v1.ListPluginIdsReply, error) {
	limit := req.ResultsPerPage
	offset := (req.PageNumber - 1) * req.ResultsPerPage
	pluginTypes, total, err :=
		s.pluginAggregationUsecase.ListPluginTypes(
			ctx,
			req.Category,
			req.Keyword,
			int(limit),
			int(offset),
		)
	if err != nil {
		return nil, err
	}
	items := []*v1.PluginTypeItem{}
	latestDpMap, err := s.listLatestDps(ctx)
	if err != nil {
		return nil, err
	}

	policyPluginIDs, err := s.allWorkspacePolicyPluginIDs(ctx)
	if err != nil {
		return nil, err
	}

	for _, pluginType := range pluginTypes {
		item := pluginTypeConverter(pluginType, latestDpMap)
		_, hasPolicy := policyPluginIDs[item.PluginId]
		item.AllWorkspacePolicyEnabled = hasPolicy
		items = append(items, item)
	}
	return &v1.ListPluginIdsReply{
		Data: items,
		Pagination: &paginationpb.Pagination{
			TotalCount:  int32(total),
			PerPage:     req.ResultsPerPage,
			CurrentPage: req.PageNumber,
			TotalPages:  int32(total)/req.ResultsPerPage + util.IfElse[int32](int32(total)%req.ResultsPerPage > 0, 1, 0),
		},
	}, nil
}

// ListPlugins implements v1.PluginManagerPluginHTTPServer.
func (s *pluginService) ListPlugins(ctx context.Context, req *v1.ListPluginsRequest) (*v1.ListPluginsReply, error) {
	limit := req.ResultsPerPage
	offset := (req.PageNumber - 1) * req.ResultsPerPage

	aggregatedPlugins, total, err := s.pluginAggregationUsecase.ListPluginAggregations(
		ctx, req.Category, req.Keyword, int(limit), int(offset))
	if err != nil {
		return nil, err
	}

	latestDpMap, err := s.listLatestDps(ctx)
	if err != nil {
		return nil, err
	}

	items := []*v1.PluginItem{}
	for _, aggregatedPlugin := range aggregatedPlugins {
		items = append(items, pluginAggretateConverter(aggregatedPlugin, latestDpMap))
	}
	return &v1.ListPluginsReply{
		Data: items,
		Pagination: &paginationpb.Pagination{
			TotalCount:  int32(total),
			PerPage:     req.ResultsPerPage,
			CurrentPage: req.PageNumber,
			TotalPages:  int32(total)/req.ResultsPerPage + util.IfElse[int32](int32(total)%req.ResultsPerPage > 0, 1, 0),
		},
	}, nil
}

func (s *pluginService) InstallPlugin(ctx context.Context, req *v1.InstallPluginRequest) (*v1.InstallPluginReply, error) {
	toInstall := []string{}
	toUpgrade := []*v1.PluginUpgradeItem{}

	globalReference, err := s.globalReferenceUsecase.GetOrCreate(ctx, req.PluginUniqueIdentifier)
	if err != nil {
		return nil, err
	}
	toInstall = append(toInstall, globalReference.GlobalTenantId)

	source := types.PluginSource(req.Source)

	taskIds, err := s.doInstallAndUpgrade(
		ctx,
		req.PluginUniqueIdentifier,
		toInstall,
		toUpgrade,
		source)
	if err != nil {
		return nil, err
	}
	return &v1.InstallPluginReply{TaskIds: taskIds}, nil
}

func (s *pluginService) doInstallAndUpgrade(ctx context.Context, pluginUniqueIdentifier string, toInstall []string, toUpgrade []*v1.PluginUpgradeItem, source types.PluginSource) ([]string, error) {
	taskIds := []string{}

	lock := lock.
		NewSpinningDLock(s.lock).
		Lock(ctx, plugin.InstallLockKey(pluginUniqueIdentifier), 5*time.Minute, 5*time.Second)
	defer func() {
		if err := lock.Unlock(ctx); err != nil {
			s.logger.Error("failed to unlock lock", "error", err)
		}
	}()

	if !lock.IsLocked() {
		return nil, biz.ErrorLockNotAcquired
	}

	for _, tenantId := range toInstall {
		taskId, err := s.pluginInstallUsecase.InstallPluginToTenant(ctx, tenantId, pluginUniqueIdentifier, source)
		if err != nil {
			return taskIds, err
		}
		taskIds = append(taskIds, taskId)
	}
	for i := range toUpgrade {
		originalPluginUniqueIdentifier := toUpgrade[i].OriginalPluginUniqueIdentifier
		tenantId := toUpgrade[i].TenantId
		taskId, err := s.pluginInstallUsecase.UpgradePluginForTenant(ctx, tenantId, originalPluginUniqueIdentifier, pluginUniqueIdentifier, source)
		if err != nil {
			return taskIds, err
		}
		taskIds = append(taskIds, taskId)
	}
	return taskIds, nil
}

func (s *pluginService) cleanUpCredentialsIfRequired(ctx context.Context, pluginUniqueIdentifier string) error {
	parsedPluginUniqueIdentifier, err := plugin_entities.NewPluginUniqueIdentifier(pluginUniqueIdentifier)
	if err != nil {
		return err
	}
	pluginType, err := s.pluginAggregationUsecase.GetPluginType(ctx, parsedPluginUniqueIdentifier.PluginID())
	if err != nil {
		return err
	}
	for _, plugin := range pluginType.Plugins {
		if plugin.Version == parsedPluginUniqueIdentifier.Version().String() {
			s.logger.Info("plugin with same type and version still exists, skipping cleanup", "plugin_unique_identifier", pluginUniqueIdentifier)
			return nil
		}
	}

	pluginCredentials, err := s.credentialUsecase.ListAllWithoutPagination(ctx, credential.Selector{
		PluginIDs:      []string{parsedPluginUniqueIdentifier.PluginID()},
		PluginVersions: []string{parsedPluginUniqueIdentifier.Version().String()},
		Type:           v1.CredentialType_CREDENTIAL_TYPE_PLUGIN,
	})
	if err != nil {
		return err
	}
	s.logger.Info("cleaning up credentials", "plugin_unique_identifier", pluginUniqueIdentifier, "count", len(pluginCredentials))

	var errs []error
	for _, pluginCredential := range pluginCredentials {
		for _, credential := range pluginCredential.Credentials {
			err = s.credentialUsecase.DeleteCredential(ctx, credential.ID)
			if err != nil {
				s.logger.Error("failed to delete credential", "error", err)
				errs = append(errs, err)
				continue
			}
		}
	}
	return errors.Join(errs...)
}

func (s *pluginService) UninstallPlugin(ctx context.Context, req *v1.PluginSimpleRequest) (*emptypb.Empty, error) {
	// Soft-delete desired state before uninstall (log-only: DR errors must not block cleanup).
	if drErr := s.drCoordinator.Uninstall(ctx, req.PluginUniqueIdentifier); drErr != nil {
		s.logger.Error("dr uninstall failed", "plugin_uid", req.PluginUniqueIdentifier, "error", drErr)
	}

	err := s.pluginInstallUsecase.UninstallPlugin(ctx, req.PluginUniqueIdentifier)
	if err != nil {
		return nil, err
	}
	// clean up k8s resources
	if s.k8sApiGroup != nil {
		err = s.k8sApiGroup.rm.DeleteDifyPlugins(ctx, req.PluginUniqueIdentifier)
		if err != nil {
			return nil, err
		}
		err = s.serverlessRuntimeUsecase.DeleteServerlessRuntime(ctx, req.PluginUniqueIdentifier)
		if err != nil {
			return nil, err
		}
	}

	err = s.configRepo.DeleteAllByPluginUniqueIdentifier(ctx, req.PluginUniqueIdentifier)
	if err != nil {
		return nil, err
	}

	if err = s.cleanUpCredentialsIfRequired(ctx, req.PluginUniqueIdentifier); err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, nil
}

func (s *pluginService) getWorkspaceMap(ctx context.Context, tenantIds []string) (map[string]*workspace.Workspace, error) {
	if len(tenantIds) == 0 {
		return make(map[string]*workspace.Workspace), nil
	}
	workspaceIDs := make([]uuid.UUID, len(tenantIds))
	for i, tenantId := range tenantIds {
		workspaceIDs[i] = uuid.MustParse(tenantId)
	}
	workspaces, err := s.wsuc.List(ctx, workspace.Selector{
		WorkspaceIDs: workspaceIDs,
	})
	if err != nil {
		return nil, err
	}
	var workspaceMap = make(map[string]*workspace.Workspace)
	for _, workspace := range workspaces {
		workspaceMap[workspace.ID] = workspace
	}
	return workspaceMap, nil
}

func (s *pluginService) ListInstalledWorkspaces(ctx context.Context, req *v1.PluginSimpleRequest) (*v1.ListInstalledWorkspacesReply, error) {
	aggregate, err := s.pluginAggregationUsecase.GetPluginAggregation(ctx, req.PluginUniqueIdentifier)
	if err != nil {
		if data.IsNotFound(err) {
			return &v1.ListInstalledWorkspacesReply{Data: []*v1.ListInstalledWorkspaceItem{}}, nil
		}
		return nil, err
	}
	installations := aggregate.Installations
	items := []*v1.ListInstalledWorkspaceItem{}
	tenantIds := slice.Map(installations, func(installation *plugin.Installation) string {
		return installation.TenantId
	})

	workspaceMap, err := s.getWorkspaceMap(ctx, tenantIds)
	if err != nil {
		return nil, err
	}
	puid, err := plugin_entities.NewPluginUniqueIdentifier(req.PluginUniqueIdentifier)
	if err != nil {
		return nil, err
	}

	for _, installation := range installations {
		ws, ok := workspaceMap[installation.TenantId]
		if !ok {
			continue
		}
		var owner *v1.WorkspaceOwner
		if ws.Owner != nil {
			owner = &v1.WorkspaceOwner{
				Id:    ws.Owner.ID,
				Email: ws.Owner.Email,
				Name:  ws.Owner.Name,
			}
		}
		items = append(items, &v1.ListInstalledWorkspaceItem{
			Id:               installation.TenantId,
			Name:             ws.Name,
			Owner:            owner,
			InstalledVersion: puid.Version().String(),
		})
	}
	return &v1.ListInstalledWorkspacesReply{Data: items}, nil
}

func (s *pluginService) ListInstalledWorkspacesByPluginId(ctx context.Context, req *v1.PluginTypeSimpleRequest) (*v1.ListInstalledWorkspacesReply, error) {
	pluginType, err := s.pluginAggregationUsecase.GetPluginType(ctx, req.PluginId)
	if err != nil {
		if data.IsNotFound(err) {
			return &v1.ListInstalledWorkspacesReply{Data: []*v1.ListInstalledWorkspaceItem{}}, nil
		}
		return nil, err
	}
	items := []*v1.ListInstalledWorkspaceItem{}
	tenantIds := map[string]string{}
	for _, plugin := range pluginType.Plugins {
		for _, installation := range plugin.Installations {
			tenantIds[installation.TenantId] = plugin.PluginUniqueIdentifier
		}
	}

	workspaceMap, err := s.getWorkspaceMap(ctx, slice.Keys(tenantIds))
	if err != nil {
		return nil, err
	}
	for tenantId, puid := range tenantIds {
		ws, ok := workspaceMap[tenantId]
		if !ok {
			continue
		}
		puid, err := plugin_entities.NewPluginUniqueIdentifier(puid)
		if err != nil {
			s.logger.Error("failed to parse plugin unique identifier", "error", err)
			continue
		}
		var owner *v1.WorkspaceOwner
		if ws.Owner != nil {
			owner = &v1.WorkspaceOwner{
				Id:    ws.Owner.ID,
				Email: ws.Owner.Email,
				Name:  ws.Owner.Name,
			}
		}
		items = append(items, &v1.ListInstalledWorkspaceItem{
			Id:                              tenantId,
			Name:                            ws.Name,
			Owner:                           owner,
			InstalledVersion:                puid.Version().String(),
			InstalledPluginUniqueIdentifier: puid.String(),
		})
	}
	return &v1.ListInstalledWorkspacesReply{Data: items}, nil
}

func (s *pluginService) ListInstalledWorkspacesAndWorkflows(ctx context.Context, req *v1.PluginSimpleRequest) (*v1.PluginWorkspaceAndWorkflowsReply, error) {
	aggregate, err := s.pluginAggregationUsecase.GetPluginAggregation(ctx, req.PluginUniqueIdentifier)
	if err != nil {
		return nil, err
	}
	tenantIds := slice.Map(aggregate.Installations, func(installation *plugin.Installation) string {
		return installation.TenantId
	})
	workspaceMap, err := s.getWorkspaceMap(ctx, tenantIds)
	if err != nil {
		return nil, err
	}
	items := []*v1.PluginWorkspaceAndWorkflowItem{}
	for _, installation := range aggregate.Installations {

		ws, ok := workspaceMap[installation.TenantId]
		if !ok {
			continue
		}
		parsedPluginUniqueIdentifier, err := plugin_entities.NewPluginUniqueIdentifier(req.PluginUniqueIdentifier)
		if err != nil {
			s.logger.Error("failed to parse plugin unique identifier", "error", err)
			continue
		}
		workflows, err := s.workflowUsecase.ListWorkflowsByPluginId(ctx, installation.TenantId, parsedPluginUniqueIdentifier.PluginID())
		if err != nil {
			s.logger.Error("failed to list workflows by plugin id", "error", err)
		}
		workflowsRes := []*v1.Workflow{}
		for _, wf := range workflows {
			workflowsRes = append(workflowsRes, &v1.Workflow{
				AppId:             wf.AppID,
				AppIcon:           wf.AppIcon,
				AppName:           wf.AppName,
				AppIconBackground: wf.AppIconBackground,
				Type:              wf.AppType,
			})
		}
		var owner *v1.WorkspaceOwner
		if ws.Owner != nil {
			owner = &v1.WorkspaceOwner{
				Id:    ws.Owner.ID,
				Email: ws.Owner.Email,
				Name:  ws.Owner.Name,
			}
		}
		items = append(items, &v1.PluginWorkspaceAndWorkflowItem{
			Workspace: &v1.Workspace{
				Id:    installation.TenantId,
				Name:  ws.Name,
				Owner: owner,
			},
			Workflows: workflowsRes,
		})
	}

	return &v1.PluginWorkspaceAndWorkflowsReply{Data: items}, nil
}

func (s *pluginService) ListUsedWorkflows(ctx context.Context, req *v1.ListUsedWorkflowsRequest) (*v1.ListUsedWorkflowsReply, error) {
	parsedPluginUniqueIdentifier, err := plugin_entities.NewPluginUniqueIdentifier(req.PluginUniqueIdentifier)
	if err != nil {
		return nil, err
	}
	workflows, err := s.workflowUsecase.ListWorkflowsByPluginId(ctx, req.TenantId, parsedPluginUniqueIdentifier.PluginID())
	if err != nil {
		return nil, err
	}
	workflowsRes := []*v1.Workflow{}
	for _, wf := range workflows {
		workflowsRes = append(workflowsRes, &v1.Workflow{
			AppId:             wf.AppID,
			AppIcon:           wf.AppIcon,
			AppName:           wf.AppName,
			AppIconBackground: wf.AppIconBackground,
			Type:              wf.AppType,
		})
	}
	return &v1.ListUsedWorkflowsReply{Data: workflowsRes}, nil
}

func (s *pluginService) ApplyPlugin(ctx context.Context, req *v1.ApplyPluginRequest) (*v1.ApplyPluginReply, error) {
	pluginAggregation, err := s.pluginAggregationUsecase.GetPluginAggregation(ctx, req.PluginUniqueIdentifier)
	if err != nil {
		return nil, err
	}
	err = s.globalReferenceUsecase.EnsureGlobalReferenced(ctx, pluginAggregation.PluginUniqueIdentifier)
	if err != nil {
		return nil, err
	}
	toInstallMap := map[string]struct{}{}
	toDelete := []string{}
	toUpgrade := []struct {
		fromIdentifier string
		tenantId       string
		source         string
	}{}

	for _, tenantId := range req.TenantIds {
		toInstallMap[tenantId] = struct{}{}
	}

	parsedPluginUniqueIdentifier, err := plugin_entities.NewPluginUniqueIdentifier(req.PluginUniqueIdentifier)
	if err != nil {
		return nil, err
	}

	pluginType, err := s.pluginAggregationUsecase.GetPluginType(ctx, parsedPluginUniqueIdentifier.PluginID())
	if err != nil {
		return nil, err
	}

	for _, plugin := range pluginType.Plugins {
		if plugin.PluginUniqueIdentifier == req.PluginUniqueIdentifier {
			for _, installation := range plugin.Installations {
				if !slice.Contains(req.TenantIds, installation.TenantId) {
					toDelete = append(toDelete, installation.TenantId)
				}
				delete(toInstallMap, installation.TenantId)
			}
		} else {
			for _, installation := range plugin.Installations {
				if slice.Contains(req.TenantIds, installation.TenantId) {
					toUpgrade = append(toUpgrade, struct {
						fromIdentifier string
						tenantId       string
						source         string
					}{
						fromIdentifier: installation.PluginUniqueIdentifier,
						tenantId:       installation.TenantId,
						source:         installation.Source,
					})
					delete(toInstallMap, installation.TenantId)
				}
			}
		}
	}
	toInstall := slice.Keys(toInstallMap)
	retTaskIds := []string{}

	var source types.PluginSource = types.PluginSource(pluginAggregation.Source)

	taskIds, err := s.doInstallAndUpgrade(
		ctx,
		req.PluginUniqueIdentifier,
		toInstall,
		[]*v1.PluginUpgradeItem{},
		source)
	if err != nil {
		return nil, err
	}
	retTaskIds = append(retTaskIds, taskIds...)
	for _, upgrade := range toUpgrade {
		taskIds, err := s.doInstallAndUpgrade(
			ctx,
			req.PluginUniqueIdentifier,
			[]string{},
			[]*v1.PluginUpgradeItem{{
				OriginalPluginUniqueIdentifier: upgrade.fromIdentifier,
				TenantId:                       upgrade.tenantId,
			}},
			types.PluginSource(upgrade.source))
		if err != nil {
			return nil, err
		}
		retTaskIds = append(retTaskIds, taskIds...)
	}

	if len(toUpgrade) > 0 {
		if err := s.credentialUsecase.SyncAllForPlugin(ctx, parsedPluginUniqueIdentifier.PluginID()); err != nil {
			s.logger.Error("failed to sync credentials after plugin upgrade",
				"error", err, "plugin_id", parsedPluginUniqueIdentifier.PluginID())
		}
	}

	for _, tenantId := range toDelete {
		err := s.pluginInstallUsecase.UninstallPluginFromTenant(ctx, tenantId, req.PluginUniqueIdentifier)
		if err != nil {
			return nil, err
		}
	}

	return &v1.ApplyPluginReply{
		TaskIds: retTaskIds,
	}, nil
}

func (s *pluginService) SetPluginAllWorkspacePolicy(
	ctx context.Context, req *v1.SetPluginAllWorkspacePolicyRequest,
) (*emptypb.Empty, error) {
	id, err := plugin_entities.NewPluginUniqueIdentifier(req.PluginUniqueIdentifier)
	if err != nil {
		return nil, biz.ErrorBadPluginUniqueIdentifier(err)
	}

	if !req.Enabled {
		return &emptypb.Empty{}, s.allWorkspaceUc.Disable(ctx, id.PluginID())
	}

	pluginAggregation, err := s.pluginAggregationUsecase.GetPluginAggregation(ctx, req.PluginUniqueIdentifier)
	if err != nil {
		return nil, err
	}

	if err := s.globalReferenceUsecase.EnsureGlobalReferenced(ctx, pluginAggregation.PluginUniqueIdentifier); err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, s.allWorkspaceUc.Enable(ctx, &plugin.AllWorkspacePolicy{
		PluginID:               id.PluginID(),
		PluginUniqueIdentifier: req.PluginUniqueIdentifier,
		Source:                 pluginAggregation.Source,
	})
}

func (s *pluginService) allWorkspacePolicyPluginIDs(ctx context.Context) (map[string]struct{}, error) {
	policies, err := s.allWorkspacePolicyRepo.List(ctx)
	if err != nil {
		return nil, err
	}
	ids := make(map[string]struct{}, len(policies))
	for _, p := range policies {
		ids[p.PluginID] = struct{}{}
	}
	return ids, nil
}

func (s *pluginService) hasAllWorkspacePolicy(ctx context.Context, pluginID string) (bool, error) {
	if _, err := s.allWorkspacePolicyRepo.Get(ctx, pluginID); err != nil {
		if errors.Is(err, plugin.ErrAllWorkspacePolicyNotFound) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (s *pluginService) UploadPluginPackage(ctx context.Context, r *http.Request, w http.ResponseWriter) error {

	// use snake_case to align with marketplace
	type UploadResponse struct {
		PluginUniqueIdentifier string `json:"pluginUniqueIdentifier"`
		// locale to name mapping
		Label        plugin_entities.I18nObject     `json:"label"`
		Description  plugin_entities.I18nObject     `json:"description"`
		Icon         string                         `json:"icon"`
		IconDark     string                         `json:"iconDark"`
		Category     plugin_entities.PluginCategory `json:"category"`
		Name         string                         `json:"name"`
		Author       string                         `json:"author"`
		Version      string                         `json:"version"`
		Verification *decoder.Verification          `json:"verification"`
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil { // 32 MB max
		return fmt.Errorf("failed to parse multipart form: %w", err)
	}

	tenantID := "00000000-0000-0000-0000-000000000000"

	file, _, err := r.FormFile(PluginPackageFileField)
	if err != nil {
		return fmt.Errorf("failed to get plugin package file: %w", err)
	}
	defer file.Close()

	packageData, err := io.ReadAll(file)
	if err != nil {
		return fmt.Errorf("failed to read plugin package file: %w", err)
	}

	resp, err := s.pluginInstallUsecase.UploadPluginPackage(ctx, tenantID, packageData)
	if err != nil {
		return fmt.Errorf("failed to upload plugin package: %w", err)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	response := UploadResponse{
		PluginUniqueIdentifier: resp.PluginUniqueIdentifier,
		Label:                  resp.Manifest.Label,
		Description:            resp.Manifest.Description,
		Icon:                   resp.Manifest.Icon,
		IconDark:               resp.Manifest.IconDark,
		Category:               resp.Manifest.Category(),
		Name:                   resp.Manifest.Name,
		Author:                 resp.Manifest.Author,
		Version:                resp.Manifest.Version.String(),
		Verification:           resp.Verfication,
	}

	if err := json.NewEncoder(w).Encode(response); err != nil {
		return fmt.Errorf("failed to encode response: %w", err)
	}

	return nil
}

func (s *pluginService) DownloadCheckDeletion(ctx context.Context, r *http.Request, w http.ResponseWriter) error {
	type Request struct {
		PluginUniqueIdentifier string `json:"pluginUniqueIdentifier"`
	}
	var req Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return fmt.Errorf("failed to decode request: %w", err)
	}

	plugin, err := s.pluginAggregationUsecase.GetPluginAggregation(ctx, req.PluginUniqueIdentifier)
	if err != nil {
		return fmt.Errorf("failed to get plugin aggregation: %w", err)
	}

	var csvData [][]string
	if plugin.Declaration.Category == string(plugin_entities.PLUGIN_CATEGORY_TOOL) {
		csvData = [][]string{
			{"WorkspaceName", "AppName", "AppType", "AppId"},
		}
		ret, err := s.ListInstalledWorkspacesAndWorkflows(ctx, &v1.PluginSimpleRequest{
			PluginUniqueIdentifier: req.PluginUniqueIdentifier,
		})
		if err != nil {
			return fmt.Errorf("failed to list installed workspaces and workflows: %w", err)
		}
		for _, item := range ret.Data {
			if len(item.Workflows) > 0 {
				for _, workflow := range item.Workflows {
					csvData = append(csvData, []string{item.Workspace.Name, workflow.AppName, workflow.Type, workflow.AppId})
				}
			} else {
				csvData = append(csvData, []string{item.Workspace.Name})
			}
		}
	} else {
		csvData = [][]string{
			{"WorkspaceName"},
		}
		ret, err := s.ListInstalledWorkspaces(ctx, &v1.PluginSimpleRequest{
			PluginUniqueIdentifier: req.PluginUniqueIdentifier,
		})
		if err != nil {
			return fmt.Errorf("failed to list installed workspaces: %w", err)
		}
		for _, item := range ret.Data {
			csvData = append(csvData, []string{item.Name})
		}
	}
	parsedPluginUniqueIdentifier, err := plugin_entities.NewPluginUniqueIdentifier(req.PluginUniqueIdentifier)
	if err != nil {
		return fmt.Errorf("failed to parse plugin unique identifier: %w", err)
	}
	filename := fmt.Sprintf(
		"usage-%s-%s",
		parsedPluginUniqueIdentifier.PluginID(),
		parsedPluginUniqueIdentifier.Version())
	filename = strings.ReplaceAll(filename, ".", "_")
	filename = strings.ReplaceAll(filename, "/", "_")
	return utils.DowloadCsv(ctx,
		filename+".csv",
		csvData,
		w)
}

func (s *pluginService) GetPluginId(ctx context.Context, req *v1.PluginIdSimpleRequest) (*v1.PluginTypeItem, error) {
	plugin, err := s.pluginAggregationUsecase.GetPluginType(ctx, req.PluginId)
	if err != nil {
		return nil, err
	}
	items := []*v1.PluginItem{}
	// we don't need to get the latest dp here
	// add if required
	latestDpMap := make(map[string]*plugincrdv1.DifyPlugin)
	for _, plugin := range plugin.Plugins {
		items = append(items, pluginAggretateConverter(plugin, latestDpMap))
	}
	item := pluginTypeConverter(plugin, latestDpMap)
	hasPolicy, err := s.hasAllWorkspacePolicy(ctx, req.PluginId)
	if err != nil {
		return nil, err
	}
	item.AllWorkspacePolicyEnabled = hasPolicy
	return item, nil
}

func (s *pluginService) UninstallAllPluginsForTenant(ctx context.Context, req *v1.UninstallAllPluginsForTenantRequest) (*emptypb.Empty, error) {
	err := s.pluginInstallUsecase.UninstallAllPluginsForTenant(ctx, req.TenantId)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
