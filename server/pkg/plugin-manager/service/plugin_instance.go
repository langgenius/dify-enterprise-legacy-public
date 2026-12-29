package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	common "github.com/langgenius/dify-enterprise/pkg/apis/common"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	"github.com/langgenius/dify-enterprise/pkg/plugin/dr"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/biz"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/metrics"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd"
	"github.com/langgenius/dify-enterprise/pkg/util/converters"
	"github.com/langgenius/dify-enterprise/pkg/util/slice"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

// converters
var (
	pluginInstanceStatusConverter = converters.ConverterFunc[plugincrdv1.PluginState, v1.PluginInstanceStatus](
		func(state plugincrdv1.PluginState) v1.PluginInstanceStatus {
			switch state {
			case plugincrdv1.PluginStateInit:
				return v1.PluginInstanceStatus_PLUGIN_INSTANCE_STATUS_INIT
			case plugincrdv1.PluginStateBuilding:
				return v1.PluginInstanceStatus_PLUGIN_INSTANCE_STATUS_BUILDING
			case plugincrdv1.PluginStateBuildFailed:
				return v1.PluginInstanceStatus_PLUGIN_INSTANCE_STATUS_BUILD_FAILED
			case plugincrdv1.PluginStateRunning:
				return v1.PluginInstanceStatus_PLUGIN_INSTANCE_STATUS_RUNNING
			case plugincrdv1.PluginStateUnhealthy:
				return v1.PluginInstanceStatus_PLUGIN_INSTANCE_STATUS_UNHEALTHY
			case plugincrdv1.PluginStateUpgrading:
				return v1.PluginInstanceStatus_PLUGIN_INSTANCE_STATUS_UPGRADING
			case plugincrdv1.PluginStateScaling:
				return v1.PluginInstanceStatus_PLUGIN_INSTANCE_STATUS_SCALING
			case plugincrdv1.PluginStateBuildCompleted:
				return v1.PluginInstanceStatus_PLUGIN_INSTANCE_STATUS_BUILD_COMPLETED
			case plugincrdv1.PluginStateWaitingImage:
				return v1.PluginInstanceStatus_PLUGIN_INSTANCE_STATUS_INIT
			}
			return v1.PluginInstanceStatus_PLUGIN_INSTANCE_STATUS_UNKNOWN
		},
	)

	podStatusConverter = converters.ConverterFunc[corev1.PodStatus, v1.PodStatus](
		func(status corev1.PodStatus) v1.PodStatus {
			switch status.Phase {
			case corev1.PodPending:
				return v1.PodStatus_POD_STATUS_PENDING
			case corev1.PodRunning:
				return v1.PodStatus_POD_STATUS_RUNNING
			case corev1.PodSucceeded:
				return v1.PodStatus_POD_STATUS_SUCCEEDED
			case corev1.PodFailed:
				return v1.PodStatus_POD_STATUS_FAILED
			}
			return v1.PodStatus_POD_STATUS_UNKNOWN
		},
	)

	pluginInstanceConverter = converters.ConverterFunc[*plugincrdv1.DifyPlugin, *v1.PluginInstanceItem](
		func(dp *plugincrdv1.DifyPlugin) *v1.PluginInstanceItem {
			return &v1.PluginInstanceItem{
				Id:        dp.Name,
				CreatedAt: timestamppb.New(dp.CreationTimestamp.Time),
				Replicas:  int32(dp.Spec.Runner.K8sPod.Replica),
				Status:    pluginInstanceStatusConverter(dp.Status.State),
			}
		},
	)

	pluginConfigConverter = converters.ConverterFunc[*plugincrdv1.DifyPlugin, *v1.GetPluginInstanceConfigReply](
		func(dp *plugincrdv1.DifyPlugin) *v1.GetPluginInstanceConfigReply {
			resourceConfig := &v1.ResourceConfig{
				CpuLimit:    dp.Spec.Resources.Limits.Cpu().AsApproximateFloat64(),
				MemoryLimit: dp.Spec.Resources.Limits.Memory().AsApproximateFloat64(),
			}

			envConfig := &v1.Env{
				Items: []*v1.EnvItem{},
			}
			for _, env := range dp.Spec.Runner.K8sPod.Env {
				envConfig.Items = append(envConfig.Items, &v1.EnvItem{
					Name:  env.Name,
					Value: env.Value,
				})
			}

			return &v1.GetPluginInstanceConfigReply{
				ResourceConfig: resourceConfig,
				Env:            envConfig,
				Replicas:       int32(dp.Spec.Runner.K8sPod.Replica),
			}
		},
	)

	pluginPodConverter = converters.BiConverterFunc[*corev1.Pod, *podUsage, *v1.PluginInstancePodItem](
		func(pod *corev1.Pod, usage *podUsage) *v1.PluginInstancePodItem {
			return &v1.PluginInstancePodItem{
				Id:                    pod.Name,
				Namespace:             pod.Namespace,
				Name:                  pod.Name,
				Status:                podStatusConverter(pod.Status),
				CpuUsagePercentage:    usage.CPUUsagePercentage,
				MemoryUsagePercentage: usage.MemoryUsagePercentage,
				NetworkTx:             usage.NetworkTx,
				NetworkRx:             usage.NetworkRx,
				CreatedAt:             timestamppb.New(pod.CreationTimestamp.Time),
			}
		},
	)

	pluginAggretateConverter = converters.BiConverterFunc[*plugin.PluginAggregation, map[string]*plugincrdv1.DifyPlugin, *v1.PluginItem](
		func(pa *plugin.PluginAggregation, dpMap map[string]*plugincrdv1.DifyPlugin) *v1.PluginItem {
			installations := []*v1.InstallationItem{}
			for _, installation := range pa.Installations {
				installations = append(installations, &v1.InstallationItem{
					TenantId: installation.TenantId,
					Source:   installation.Source,
				})
			}
			dp, ok := dpMap[pa.PluginUniqueIdentifier]
			var pluginInstance *v1.PluginInstanceItem
			if !ok {
				pluginInstance = nil
			} else {
				pluginInstance = pluginInstanceConverter(dp)
			}
			return &v1.PluginItem{
				Version:                pa.Version,
				Checksum:               pa.Checksum,
				PluginUniqueIdentifier: pa.PluginUniqueIdentifier,
				PluginIcon:             pa.Declaration.Icon,
				PluginIconDark:         pa.Declaration.IconDark,
				Installations:          installations,
				ActiveInstance:         pluginInstance,
				Category:               pa.Declaration.Category,
				PluginName:             pa.Declaration.Name,
				Label:                  pa.Declaration.Label,
			}
		},
	)
)

type podUsage struct {
	CPUUsagePercentage    float64
	MemoryUsagePercentage float64
	NetworkTx             float64
	NetworkRx             float64
}

type PluginInstanceService interface {
	v1.PluginInstanceServer
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
}

type pluginInstanceService struct {
	v1.UnimplementedPluginInstanceServer
	pluginInstallUsecase     plugin.PluginInstallUsecase
	rm                       plugincrd.PluginResourceManager
	conf                     *conf.Server
	configRepo               plugin.PluginInstanceConfigRepository
	pluginAggregationUsecase plugin.PluginAggregationUsecase
	logger                   *slog.Logger
	serverlessRuntimeUsecase plugin.ServerlessRuntimeUsecase
	daemonClient             *daemonclient.DaemonClientset
	metricsQuerier           metrics.MetricQuerier
	data                     *conf.Data
	configUsecase            *plugin.PluginInstanceConfigUsecase
	drCoordinator            *dr.Coordinator
}

func NewPluginInstanceService(
	rm plugincrd.PluginResourceManager,
	conf *conf.Server,
	configRepo plugin.PluginInstanceConfigRepository,
	pluginAggregationUsecase plugin.PluginAggregationUsecase,
	daemonClient *daemonclient.DaemonClientset,
	serverlessRuntimeUsecase plugin.ServerlessRuntimeUsecase,
	metricsQuerier metrics.MetricQuerier,
	logger *slog.Logger,
	env *common.Environment,
	pluginInstallUsecase plugin.PluginInstallUsecase,
	data *conf.Data,
	configUsecase *plugin.PluginInstanceConfigUsecase,
	drCoordinator *dr.Coordinator,
) PluginInstanceService {
	if !env.K8S.Enabled {
		return &noopPluginInstanceService{}
	}
	return &pluginInstanceService{
		rm:                       rm,
		conf:                     conf,
		configRepo:               configRepo,
		pluginAggregationUsecase: pluginAggregationUsecase,
		metricsQuerier:           metricsQuerier,
		logger:                   logger,
		serverlessRuntimeUsecase: serverlessRuntimeUsecase,
		daemonClient:             daemonClient,
		pluginInstallUsecase:     pluginInstallUsecase,
		data:                     data,
		configUsecase:            configUsecase,
		drCoordinator:            drCoordinator,
	}
}

func (s *pluginInstanceService) migratePlugin(ctx context.Context, fromVer string, dp *plugincrdv1.DifyPlugin) error {
	// try to find plugin unique identifier (in a hacky way)
	pluginId := dp.Labels[plugincrd.LabelKeyPluginId]
	s.logger.Info("plugin instance has no plugin unique identifier, trying to migrate", "name", dp.Name, "fromVersion", fromVer)
	serverless, err := s.serverlessRuntimeUsecase.GetByFunctionName(ctx, pluginId)
	if err != nil {
		if data.IsNotFound(err) {
			s.logger.Info("unable to infer plugin unique identifier for plugin instance, skipping", "name", dp.Name)
			return s.rm.AnnotatePlugin(ctx, dp, plugincrd.AnnoKeyMetaVersion, plugincrd.DifyPluginMetaVersion)
		}
		return err
	}
	err = s.rm.AnnotatePlugin(ctx, dp, plugincrd.AnnoKeyPluginUniqueIdentifier, serverless.PluginUniqueIdentifier)
	if err != nil {
		return err
	}
	err = s.rm.AnnotatePlugin(ctx, dp, plugincrd.AnnoKeyMetaVersion, plugincrd.DifyPluginMetaVersion)
	if err != nil {
		return err
	}
	return nil
}
func (s *pluginInstanceService) Start(ctx context.Context) error {
	// data migration
	dps, err := s.rm.ListAllDifyPlugins()
	if err != nil {
		return err
	}
	for _, dp := range dps {
		metaVersion := dp.Annotations[plugincrd.AnnoKeyMetaVersion]
		if metaVersion == plugincrd.DifyPluginMetaVersion {
			continue
		}
		err := s.migratePlugin(ctx, metaVersion, dp)
		if err != nil {
			s.logger.Error("failed to migrate plugin", "error", err)
		}
	}
	return nil
}

func (s *pluginInstanceService) Stop(ctx context.Context) error {
	return nil
}

func (s *pluginInstanceService) ListPluginInstances(ctx context.Context, req *v1.ListPluginInstancesRequest) (*v1.ListPluginInstancesReply, error) {
	dps, err := s.rm.ListDifyPlugins(req.PluginUniqueIdentifier)
	if err != nil {
		return nil, err
	}
	if len(dps) == 0 {
		return &v1.ListPluginInstancesReply{
			Data: []*v1.PluginInstanceItem{},
		}, nil
	}
	data := []*v1.PluginInstanceItem{}
	for _, dp := range dps {
		data = append(data, pluginInstanceConverter(dp))
	}
	latest, err := s.getActiveInstance(ctx, req.PluginUniqueIdentifier)
	if err != nil {
		// should not block
		s.logger.Error("failed to get active instance", "error", err)
	}
	for _, inst := range data {
		if latest != nil && inst.Id == latest.Name {
			inst.Active = true
		}
	}
	return &v1.ListPluginInstancesReply{
		Data: data,
	}, nil
}

// can be nil if the plugin is not built.
func (s *pluginInstanceService) getActiveInstance(ctx context.Context, pluginUniqueIdentifier string) (*plugincrdv1.DifyPlugin, error) {
	functionName, err := s.serverlessRuntimeUsecase.GetFunctionName(ctx, pluginUniqueIdentifier)
	if err != nil {
		return nil, err
	}
	dp, err := s.rm.GetPlugin(ctx, s.conf.PluginManager.Namespace, functionName)
	if err != nil {
		return nil, err
	}
	return dp, nil
}

func (s *pluginInstanceService) GetActivePluginInstance(ctx context.Context, req *v1.GetActivePluginInstanceRequest) (*v1.GetActivePluginInstanceReply, error) {
	activeInstance, err := s.getActiveInstance(ctx, req.PluginUniqueIdentifier)
	if err != nil {
		return nil, err
	}
	if activeInstance == nil {
		return &v1.GetActivePluginInstanceReply{
			Id:                     "",
			PluginUniqueIdentifier: req.PluginUniqueIdentifier,
			Status:                 v1.PluginInstanceStatus_PLUGIN_INSTANCE_STATUS_UNKNOWN,
		}, nil
	}
	return &v1.GetActivePluginInstanceReply{
		Id:                     activeInstance.Name,
		PluginUniqueIdentifier: activeInstance.Annotations[plugincrd.AnnoKeyPluginUniqueIdentifier],
		Status:                 pluginInstanceStatusConverter(activeInstance.Status.State),
		CreatedAt:              timestamppb.New(activeInstance.CreationTimestamp.Time),
	}, nil
}

func (s *pluginInstanceService) GetPluginInstanceConfig(ctx context.Context, req *v1.PluginInstanceSimpleRequest) (*v1.GetPluginInstanceConfigReply, error) {
	dp, err := s.rm.GetPlugin(ctx, s.conf.PluginManager.Namespace, req.Id)
	if err != nil {
		return nil, err
	}
	dp = dp.DeepCopy()
	configs, err := s.configRepo.GetByPluginInstanceID(ctx, dp.Name)
	if err != nil {
		return nil, err
	}
	// we'll ignore globally deleted configs for display
	configs = slice.Filter(configs, func(config *plugin.PluginInstanceConfig) bool {
		return config.Value != plugin.ValueGloballyDeleted
	})
	// apply database configs to dp
	if err := plugin.ConfigSet(configs).ApplyTo(dp); err != nil {
		return nil, fmt.Errorf("failed to apply configs to plugin: %w", err)
	}

	pluginConfig := pluginConfigConverter(dp)
	for _, cfg := range configs {
		if cfg != nil && cfg.IsDirty {
			pluginConfig.Dirty = true
			break
		}
	}
	return pluginConfig, nil
}

func (s *pluginInstanceService) getPodUsage(ctx context.Context, pod *corev1.Pod) *podUsage {
	if s.data.Metrics.Source == common.MetricsSourceDisabled {
		return &podUsage{}
	}
	ret := &podUsage{}
	tryQuery := func(metric string) float64 {
		expr, ok := queryExprForPod(metric, pod.Name)
		if !ok {
			s.logger.Error("invalid metric name", "metric", metric)
			return 0
		}
		val, err := s.metricsQuerier.QueryLatest(ctx, expr)
		if err != nil {
			s.logger.Error("failed to query usage for pod", "metric", metric, "pod", pod.Name, "error", err)
		}
		return metrics.SumSamples(val).Value
	}
	var cpuLimit float64
	memoryLimit := 0
	for _, container := range pod.Spec.Containers {
		cpuLimit += container.Resources.Limits.Cpu().AsApproximateFloat64()
		memoryLimit += int(container.Resources.Limits.Memory().Value())
	}
	if cpuLimit == 0 {
		ret.CPUUsagePercentage = 1
	} else {
		ret.CPUUsagePercentage = tryQuery(metricNameCpu) / (float64(cpuLimit))
	}
	if memoryLimit == 0 {
		ret.MemoryUsagePercentage = 1
	} else {
		ret.MemoryUsagePercentage = tryQuery(metricNameMemory) / (float64(memoryLimit))
	}
	ret.NetworkTx = tryQuery(metricNameNetworkTx)
	ret.NetworkRx = tryQuery(metricNameNetworkRx)

	return ret
}

func (s *pluginInstanceService) ListPluginInstancePods(ctx context.Context, req *v1.PluginInstanceSimpleRequest) (*v1.ListPluginInstancePodsReply, error) {
	dp, err := s.rm.GetPlugin(ctx, s.conf.PluginManager.Namespace, req.Id)
	if err != nil {
		return nil, err
	}
	runnerPods, err := s.rm.ListRunnerPods(dp)
	if err != nil {
		return nil, err
	}
	builderPods, err := s.rm.ListBuilderPods(dp)
	if err != nil {
		return nil, err
	}
	runners := []*v1.PluginInstancePodItem{}
	builders := []*v1.PluginInstancePodItem{}
	for _, pod := range runnerPods {
		usage := s.getPodUsage(ctx, pod)
		runners = append(runners, pluginPodConverter(pod, usage))
	}
	for _, pod := range builderPods {
		usage := s.getPodUsage(ctx, pod)
		builders = append(builders, pluginPodConverter(pod, usage))
	}
	return &v1.ListPluginInstancePodsReply{
		Runners:  runners,
		Builders: builders,
		Replicas: int32(dp.Spec.Runner.K8sPod.Replica),
	}, nil
}

func (s *pluginInstanceService) RestartPluginInstance(ctx context.Context, req *v1.PluginInstanceSimpleRequest) (*emptypb.Empty, error) {
	dp, err := s.rm.GetPlugin(ctx, s.conf.PluginManager.Namespace, req.Id)
	if err != nil {
		return nil, err
	}
	configs, err := s.configRepo.GetByPluginInstanceID(ctx, dp.Name)
	if err != nil {
		return nil, err
	}
	globalConfigs, err := s.configRepo.ListGlobalEnv(ctx)
	if err != nil {
		return nil, err
	}

	if err := plugin.ConfigSet(globalConfigs).ApplyTo(dp); err != nil {
		return nil, fmt.Errorf("failed to apply global configs to plugin: %w", err)
	}
	// plugin level configs override global configs
	if err := plugin.ConfigSet(configs).ApplyTo(dp); err != nil {
		return nil, fmt.Errorf("failed to apply configs to plugin: %w", err)
	}

	if s.drCoordinator.Enabled() {
		// DR enabled: DB is the source of truth — write DB only and let
		// the connector reconciler sync changes to each cluster's CRDs.
		if err := s.configUsecase.Commit(ctx, dp.Name); err != nil {
			return nil, fmt.Errorf("failed to commit configs: %w", err)
		}
		drName := resolveDRName(dp)
		if err := s.drCoordinator.SyncConfig(ctx, drName,
			dr.EncodeEnvJSON(dp.Spec.Runner.K8sPod.Env),
			dr.EncodeResourceJSON(dp.Spec.Resources),
			dp.Spec.Runner.K8sPod.Replica,
		); err != nil {
			return nil, fmt.Errorf("dr sync config on restart failed: %w", err)
		}
		if err := s.drCoordinator.Restart(ctx, drName); err != nil {
			return nil, fmt.Errorf("dr restart failed: %w", err)
		}
		return &emptypb.Empty{}, nil
	}

	// DR disabled: directly modify CRD.
	err = s.rm.PatchPluginConfig(ctx, dp, plugincrd.PluginConfig{
		Resources: &dp.Spec.Resources,
		Replicas:  &dp.Spec.Runner.K8sPod.Replica,
		Env:       &dp.Spec.Runner.K8sPod.Env,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to restart plugin: %w", err)
	}
	err = s.rm.RestartPlugin(ctx, dp)
	if err != nil {
		return nil, fmt.Errorf("failed to restart plugin: %w", err)
	}
	if err := s.configUsecase.Commit(ctx, dp.Name); err != nil {
		return nil, fmt.Errorf("failed to commit configs: %w", err)
	}
	return &emptypb.Empty{}, nil
}

func validateResource(value string) error {
	_, err := resource.ParseQuantity(value)
	if err != nil {
		return err
	}
	return nil
}

func ensureLessThan(request string, limit string) error {
	requestQuantity, err := resource.ParseQuantity(request)
	if err != nil {
		return err
	}
	limitQuantity, err := resource.ParseQuantity(limit)
	if err != nil {
		return err
	}
	if requestQuantity.Cmp(limitQuantity) > 0 {
		return biz.ErrorResourceRequestGreaterThanLimit
	}
	return nil
}

func (s *pluginInstanceService) UpdatePluginInstanceResourceConfig(ctx context.Context, req *v1.UpdatePluginInstanceResourceConfigRequest) (*emptypb.Empty, error) {
	dp, err := s.rm.GetPlugin(ctx, s.conf.PluginManager.Namespace, req.Id)
	if err != nil {
		return nil, err
	}

	if err := validateResource(req.CpuLimit); err != nil {
		return nil, err
	}
	if err := validateResource(req.MemoryLimit); err != nil {
		return nil, err
	}

	cpuRequest := s.conf.PluginManager.PluginCpuRequest
	memoryRequest := s.conf.PluginManager.PluginMemoryRequest

	if err := ensureLessThan(cpuRequest, req.CpuLimit); err != nil {
		return nil, err
	}
	if err := ensureLessThan(memoryRequest, req.MemoryLimit); err != nil {
		return nil, err
	}

	err = s.configUsecase.SetCpuLimit(ctx, dp.Annotations[plugincrd.AnnoKeyPluginUniqueIdentifier], dp.Name, req.CpuLimit)
	if err != nil {
		return nil, err
	}
	err = s.configUsecase.SetMemoryLimit(ctx, dp.Annotations[plugincrd.AnnoKeyPluginUniqueIdentifier], dp.Name, req.MemoryLimit)
	if err != nil {
		return nil, err
	}
	err = s.configUsecase.SetCpuRequest(ctx, dp.Annotations[plugincrd.AnnoKeyPluginUniqueIdentifier], dp.Name, cpuRequest)
	if err != nil {
		return nil, err
	}
	err = s.configUsecase.SetMemoryRequest(ctx, dp.Annotations[plugincrd.AnnoKeyPluginUniqueIdentifier], dp.Name, memoryRequest)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *pluginInstanceService) GetPluginInstanceRequests(ctx context.Context, req *emptypb.Empty) (*v1.GetPluginInstanceRequestsReply, error) {
	cpuRequest, err := resource.ParseQuantity(s.conf.PluginManager.PluginCpuRequest)
	if err != nil {
		return nil, err
	}
	memoryRequest, err := resource.ParseQuantity(s.conf.PluginManager.PluginMemoryRequest)
	if err != nil {
		return nil, err
	}
	return &v1.GetPluginInstanceRequestsReply{
		CpuRequest:    float32(cpuRequest.AsApproximateFloat64()),
		MemoryRequest: memoryRequest.Value(),
	}, nil
}

func (s *pluginInstanceService) ScalePluginInstance(ctx context.Context, req *v1.PluginInstanceScaleRequest) (*emptypb.Empty, error) {
	dp, err := s.rm.GetPlugin(ctx, s.conf.PluginManager.Namespace, req.Id)
	if err != nil {
		return nil, err
	}

	if s.drCoordinator.Enabled() {
		// DR enabled: write DB only, reconciler syncs to CRDs.
		drName := resolveDRName(dp)
		if err := s.drCoordinator.UpdateReplica(ctx, drName, int(req.Replicas)); err != nil {
			return nil, fmt.Errorf("dr update replica failed: %w", err)
		}
		if err := s.drCoordinator.Restart(ctx, drName); err != nil {
			return nil, fmt.Errorf("dr restart on scale failed: %w", err)
		}
		return &emptypb.Empty{}, nil
	}

	// DR disabled: directly modify CRD.
	dp.Spec.Runner.K8sPod.Replica = int(req.Replicas)
	err = s.rm.PatchPluginConfig(ctx, dp, plugincrd.PluginConfig{
		Replicas: &dp.Spec.Runner.K8sPod.Replica,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to scale plugin: %w", err)
	}
	return &emptypb.Empty{}, nil
}

func (s *pluginInstanceService) RollbackPlugin(ctx context.Context, req *v1.PluginRollbackRequest) (*emptypb.Empty, error) {
	dp, err := s.rm.GetPlugin(ctx, s.conf.PluginManager.Namespace, req.InstanceId)
	if err != nil {
		return nil, err
	}
	if dp.Status.State != plugincrdv1.PluginStateRunning {
		return nil, errors.New("instance not ready")
	}
	pluginUniqueIdentifier, ok := dp.Annotations[plugincrd.AnnoKeyPluginUniqueIdentifier]
	if !ok {
		return nil, errors.New("plugin unique identifier not found in plugin instance")
	}
	err = s.daemonClient.Plugins().SwitchServerlessEndpoint(ctx, pluginUniqueIdentifier, dp.Name, dp.Status.Endpoint)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *pluginInstanceService) ReinstallPlugin(ctx context.Context, req *v1.PluginSimpleRequest) (*emptypb.Empty, error) {
	err := s.pluginInstallUsecase.ReinstallPlugin(ctx, req.PluginUniqueIdentifier)
	if err != nil {
		return nil, err
	}

	return &emptypb.Empty{}, nil
}

func (s *pluginInstanceService) getPluginUniqueIdentifier(ctx context.Context, pluginInstranceId string) (*plugin.PluginInstanceConfig, error) {
	dp, err := s.rm.GetPlugin(ctx, s.conf.PluginManager.Namespace, pluginInstranceId)
	if err != nil {
		return nil, err
	}
	uid, ok := dp.Annotations[plugincrd.AnnoKeyPluginUniqueIdentifier]
	if !ok {
		return nil, errors.New("plugin unique identifier not found in plugin instance")
	}
	return &plugin.PluginInstanceConfig{
		PluginInstanceID:       dp.Name,
		PluginUniqueIdentifier: uid,
	}, nil
}

func (s *pluginInstanceService) SavePluginInstanceEnv(ctx context.Context, req *v1.PluginInstanceEnvRequest) (*emptypb.Empty, error) {
	puid, err := s.getPluginUniqueIdentifier(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	err = s.configUsecase.SetEnv(ctx, puid.PluginUniqueIdentifier, puid.PluginInstanceID, req.Env.Name, req.Env.Value)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *pluginInstanceService) DeletePluginInstanceEnv(ctx context.Context, req *v1.DeletePluginInstanceEnvRequest) (*emptypb.Empty, error) {
	puid, err := s.getPluginUniqueIdentifier(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	err = s.configUsecase.DeleteEnv(ctx, puid.PluginUniqueIdentifier, puid.PluginInstanceID, req.Name)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *pluginInstanceService) AbortPluginInstanceEnvConfig(ctx context.Context, req *v1.PluginInstanceSimpleRequest) (*emptypb.Empty, error) {
	err := s.configUsecase.Abort(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *pluginInstanceService) AbortPluginInstanceResourceConfig(ctx context.Context, req *v1.PluginInstanceSimpleRequest) (*emptypb.Empty, error) {
	err := s.configRepo.DeleteByType(ctx, req.Id, plugin.ConfigTypeResource)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *pluginInstanceService) ListGlobalEnv(ctx context.Context, req *emptypb.Empty) (*v1.Env, error) {
	envs, err := s.configRepo.ListGlobalEnv(ctx)
	if err != nil {
		return nil, err
	}
	items := []*v1.EnvItem{}
	for _, env := range envs {
		items = append(items, &v1.EnvItem{
			Name:  env.Key,
			Value: env.Value,
		})
	}
	return &v1.Env{
		Items: items,
	}, nil
}

// CreateOrUpdateGlobalEnv persists a global env var. DR sync is deferred:
// the new value is picked up when individual instances are restarted via
// RestartPluginInstance, which merges global + instance env and calls
// drCoordinator.SyncConfig.
func (s *pluginInstanceService) CreateOrUpdateGlobalEnv(ctx context.Context, req *v1.PluginInstanceEnvRequest) (*emptypb.Empty, error) {
	err := s.configRepo.CreateOrUpdateGlobalEnv(ctx, req.Env.Name, req.Env.Value)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// DeleteGlobalEnv removes a global env var. DR sync follows the same
// deferred strategy as CreateOrUpdateGlobalEnv — applied on instance restart.
func (s *pluginInstanceService) DeleteGlobalEnv(ctx context.Context, req *v1.DeleteGlobalEnvRequest) (*emptypb.Empty, error) {
	err := s.configUsecase.DeleteGlobalEnv(ctx, req.Name)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *pluginInstanceService) GetPluginInstanceMetadata(ctx context.Context, req *v1.PluginInstanceSimpleRequest) (*v1.PluginInstanceMetadataReply, error) {
	dp, err := s.rm.GetPlugin(ctx, s.conf.PluginManager.Namespace, req.Id)
	if err != nil {
		return nil, err
	}
	var ok bool
	var pluginUniqueIdentifier string
	var pluginId string
	var version string
	pluginUniqueIdentifier, ok = dp.Annotations[plugincrd.AnnoKeyPluginUniqueIdentifier]
	if ok {
		parsed, err := plugin_entities.NewPluginUniqueIdentifier(pluginUniqueIdentifier)
		if err == nil {
			pluginId = parsed.PluginID()
			version = string(parsed.Version())
		}

	}

	return &v1.PluginInstanceMetadataReply{
		Id:                     req.Id,
		PluginUniqueIdentifier: pluginUniqueIdentifier,
		Status:                 pluginInstanceStatusConverter(dp.Status.State),
		CreatedAt:              timestamppb.New(dp.CreationTimestamp.Time),
		PluginId:               pluginId,
		Version:                version,
	}, nil
}

func (s *pluginInstanceService) DeletePluginInstance(ctx context.Context, req *v1.PluginInstanceSimpleRequest) (*emptypb.Empty, error) {
	dp, err := s.rm.GetPlugin(ctx, s.conf.PluginManager.Namespace, req.Id)
	if err != nil {
		return nil, err
	}
	pluginUniqueIdentifier, ok := dp.Annotations[plugincrd.AnnoKeyPluginUniqueIdentifier]
	if !ok {
		s.logger.Warn("plugin instance has no plugin unique identifier, will delete it without checking if it is active", "name", dp.Name)
	}

	functionName, err := s.serverlessRuntimeUsecase.GetFunctionName(ctx, pluginUniqueIdentifier)
	if err == nil {
		if functionName == dp.Name {
			return nil, biz.ErrorInstanceIsActive
		}
	}

	if s.drCoordinator.Enabled() {
		// DR enabled: soft-delete in DB, reconciler handles CRD deletion.
		drName := resolveDRName(dp)
		if err := s.drCoordinator.DeleteInstance(ctx, drName); err != nil {
			return nil, fmt.Errorf("dr delete instance failed: %w", err)
		}
	}

	err = s.rm.DeleteDifyPlugin(ctx, s.conf.PluginManager.Namespace, req.Id)
	if err != nil {
		return nil, err
	}
	err = s.configRepo.DeleteAll(ctx, req.Id)
	return &emptypb.Empty{}, nil
}

// resolveDRName returns the DR instance name from the CRD annotation,
// falling back to the CRD name for pre-DR instances.
func resolveDRName(dp *plugincrdv1.DifyPlugin) string {
	if name := dp.Annotations[plugincrd.AnnoKeyDRInstanceName]; name != "" {
		return name
	}
	return dp.Name
}


type noopPluginInstanceService struct {
	v1.UnimplementedPluginInstanceServer
}

func (n *noopPluginInstanceService) CreateOrUpdateGlobalEnv(context.Context, *v1.PluginInstanceEnvRequest) (*emptypb.Empty, error) {
	return &emptypb.Empty{}, nil
}

func (n *noopPluginInstanceService) DeletePluginInstanceEnv(context.Context, *v1.DeletePluginInstanceEnvRequest) (*emptypb.Empty, error) {
	return &emptypb.Empty{}, nil
}

func (n *noopPluginInstanceService) GetActivePluginInstance(context.Context, *v1.GetActivePluginInstanceRequest) (*v1.GetActivePluginInstanceReply, error) {
	return &v1.GetActivePluginInstanceReply{}, nil
}
func (n *noopPluginInstanceService) GetPluginInstanceConfig(context.Context, *v1.PluginInstanceSimpleRequest) (*v1.GetPluginInstanceConfigReply, error) {
	return &v1.GetPluginInstanceConfigReply{}, nil
}
func (n *noopPluginInstanceService) ListGlobalEnv(context.Context, *emptypb.Empty) (*v1.Env, error) {
	return &v1.Env{}, nil
}
func (n *noopPluginInstanceService) ListPluginInstancePods(context.Context, *v1.PluginInstanceSimpleRequest) (*v1.ListPluginInstancePodsReply, error) {
	return &v1.ListPluginInstancePodsReply{}, nil
}

func (n *noopPluginInstanceService) ListPluginInstances(context.Context, *v1.ListPluginInstancesRequest) (*v1.ListPluginInstancesReply, error) {
	return &v1.ListPluginInstancesReply{}, nil
}

func (n *noopPluginInstanceService) ReinstallPlugin(context.Context, *v1.PluginSimpleRequest) (*emptypb.Empty, error) {
	return &emptypb.Empty{}, nil
}

func (n *noopPluginInstanceService) RestartPluginInstance(context.Context, *v1.PluginInstanceSimpleRequest) (*emptypb.Empty, error) {
	return &emptypb.Empty{}, nil
}

func (n *noopPluginInstanceService) RollbackPlugin(context.Context, *v1.PluginRollbackRequest) (*emptypb.Empty, error) {
	return &emptypb.Empty{}, nil
}

func (n *noopPluginInstanceService) SavePluginInstanceEnv(context.Context, *v1.PluginInstanceEnvRequest) (*emptypb.Empty, error) {
	return &emptypb.Empty{}, nil
}

func (n *noopPluginInstanceService) ScalePluginInstance(context.Context, *v1.PluginInstanceScaleRequest) (*emptypb.Empty, error) {
	return &emptypb.Empty{}, nil
}

func (n *noopPluginInstanceService) Start(ctx context.Context) error {
	return nil
}

func (n *noopPluginInstanceService) Stop(ctx context.Context) error {
	return nil
}

func (n *noopPluginInstanceService) UpdatePluginInstanceResourceConfig(context.Context, *v1.UpdatePluginInstanceResourceConfigRequest) (*emptypb.Empty, error) {
	return &emptypb.Empty{}, nil
}
