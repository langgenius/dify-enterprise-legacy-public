package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	common "github.com/langgenius/dify-enterprise/pkg/apis/common"
	paginationpb "github.com/langgenius/dify-enterprise/pkg/apis/pagination"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/kube"
	"github.com/langgenius/dify-enterprise/pkg/kube/podlogs"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/biz"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd"
	"github.com/langgenius/dify-enterprise/pkg/util"
	"github.com/langgenius/dify-enterprise/pkg/util/converters"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
)

var (
	installTaskConverter = converters.ConverterFunc[*plugin.InstallTask, *v1.ListInstallTasksItem](
		func(task *plugin.InstallTask) *v1.ListInstallTasksItem {
			var plugins []*v1.InstallTaskPluginItem
			for _, plugin := range task.Plugins {
				parsedPluginUniqueIdentifier, err := plugin_entities.NewPluginUniqueIdentifier(plugin.PluginUniqueIdentifier)
				if err != nil {
					continue
				}
				plugins = append(plugins, &v1.InstallTaskPluginItem{
					PluginUniqueIdentifier: plugin.PluginUniqueIdentifier,
					Status:                 plugin.Status,
					Icon:                   plugin.Icon,
					Message:                plugin.Message,
					Labels:                 plugin.Labels,
					PluginId:               parsedPluginUniqueIdentifier.PluginID(),
					IconDark:               plugin.IconDark,
					Version:                string(parsedPluginUniqueIdentifier.Version()),
				})
			}
			return &v1.ListInstallTasksItem{
				Id:           task.ID,
				Status:       task.Status,
				Plugins:      plugins,
				TotalPlugins: int32(len(task.Plugins)),
				CreatedAt:    timestamppb.New(task.CreatedAt),
				UpdatedAt:    timestamppb.New(task.UpdatedAt),
			}
		},
	)
)

type TaskLogsService interface {
	v1.PluginInstallTaskServer
}

func NewTaskLogsService(
	installTaskRepo plugin.InstallTaskRepo,
	rm plugincrd.PluginResourceManager,
	podLogUsecase *podlogs.PodLogUsecase,
	env *common.Environment,
) TaskLogsService {
	return &taskLogsService{
		installTaskRepo: installTaskRepo,
		rm:              rm,
		podLogUsecase:   podLogUsecase,
		k8sEnabled:      env.K8S.Enabled,
	}
}

type taskLogsService struct {
	v1.UnimplementedPluginInstallTaskServer
	installTaskRepo plugin.InstallTaskRepo
	rm              plugincrd.PluginResourceManager
	podLogUsecase   *podlogs.PodLogUsecase
	k8sEnabled      bool
}

func (s *taskLogsService) GetPluginInstallTaskLogs(ctx context.Context, req *v1.GetInstallTaskLogsRequest) (*v1.GetInstallTaskLogsReply, error) {
	if !s.k8sEnabled {
		return &v1.GetInstallTaskLogsReply{
			Logs: "",
		}, nil
	}
	task, err := s.installTaskRepo.GetTask(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	if len(task.Plugins) == 0 {
		return &v1.GetInstallTaskLogsReply{
			Logs: "",
		}, nil
	}
	pluginUniqueIdentifier := task.Plugins[0].PluginUniqueIdentifier
	dps, err := s.rm.ListDifyPlugins(pluginUniqueIdentifier)
	if err != nil {
		return nil, err
	}
	dp, err := plugincrd.FindLatest(dps)
	if err != nil {
		slog.Error("failed to find latest plugin instance", "error", err)
		return &v1.GetInstallTaskLogsReply{
			Logs: "",
		}, nil
	}

	builderPods, err := s.rm.ListBuilderPods(dp)
	if err != nil {
		return nil, err
	}

	var allLogs strings.Builder
	for _, pod := range builderPods {
		if !kube.PodHasLogs(pod) {
			return nil, biz.ErrorLogUnavailable(pod.Name, string(pod.Status.Phase))
		}
		logs, err := s.podLogUsecase.LogPod(ctx, pod.Namespace, pod.Name, "", podlogs.PodLogOptions{
			Previous: false,
		})
		if err != nil {
			if k8serrors.IsNotFound(err) {
				continue
			}
			return nil, err
		}
		allLogs.WriteString(fmt.Sprintf("========== %s ==========\n%s", pod.Name, logs))
	}

	return &v1.GetInstallTaskLogsReply{
		Logs: allLogs.String(),
	}, nil
}

func (s *taskLogsService) ListPluginInstallTasks(ctx context.Context, req *v1.ListInstallTasksRequest) (*v1.ListInstallTasksReply, error) {
	limit := req.ResultsPerPage
	offset := (req.PageNumber - 1) * req.ResultsPerPage
	tasks, err := s.installTaskRepo.ListTasks(ctx, int(limit), int(offset))
	if err != nil {
		return nil, err
	}
	total, err := s.installTaskRepo.Count(ctx)
	if err != nil {
		return nil, err
	}
	var data []*v1.ListInstallTasksItem
	for _, task := range tasks {
		data = append(data, installTaskConverter(task))
	}
	return &v1.ListInstallTasksReply{
		Data: data,
		Pagination: &paginationpb.Pagination{
			TotalCount:  int32(total),
			PerPage:     req.ResultsPerPage,
			CurrentPage: req.PageNumber,
			TotalPages:  int32(total)/req.ResultsPerPage + util.IfElse[int32](int32(total)%req.ResultsPerPage > 0, 1, 0),
		},
	}, nil
}

func (s *taskLogsService) CleanUpPluginInstallTask(ctx context.Context, req *emptypb.Empty) (*emptypb.Empty, error) {
	err := s.installTaskRepo.DeleteNonRunningTasks(ctx)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *taskLogsService) DeleteInstallTask(ctx context.Context, req *v1.DeleteInstallTaskRequest) (*emptypb.Empty, error) {
	err := s.installTaskRepo.DeleteTask(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
