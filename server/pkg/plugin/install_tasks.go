package plugin

import (
	"context"
	"encoding/json"

	"entgo.io/ent/dialect/sql"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/installtasks"
	"github.com/langgenius/dify-enterprise/pkg/util/converters"
)

const (
	StatusSuccess = "success"
	StatusFailed  = "failed"
)

var (
	convertInstallTask converters.ConverterFunc[*ent.InstallTasks, *InstallTask] = func(v *ent.InstallTasks) *InstallTask {
		plugins := []InstallTaskPluginItem{}
		if err := json.Unmarshal([]byte(v.Plugins), &plugins); err != nil {
			return nil
		}

		return &InstallTask{
			ID:        v.ID,
			CreatedAt: v.CreatedAt,
			UpdatedAt: v.UpdatedAt,
			Status:    v.Status,
			Plugins:   plugins,
			TenantID:  v.TenantID,
		}
	}
)

type InstallTaskRepo interface {
	ListTasks(ctx context.Context, limit int, offset int) ([]*InstallTask, error)
	Count(ctx context.Context) (int, error)
	GetTask(ctx context.Context, id string) (*InstallTask, error)
	DeleteNonRunningTasks(ctx context.Context) error
	DeleteTask(ctx context.Context, id string) error
	// ListPluginUniqueIdentifiersInProgress returns plugin unique identifiers from install tasks
	// that are not yet completed (status not in failed, success).
	ListPluginUniqueIdentifiersInProgress(ctx context.Context) ([]string, error)
}

type installTaskRepo struct {
	client *ent.Client
}

// ListTasks implements biz.InstallTaskRepo.
func (i *installTaskRepo) ListTasks(ctx context.Context, limit int, offset int) ([]*InstallTask, error) {
	tasks, err := i.client.InstallTasks.
		Query().
		Limit(limit).
		Offset(offset).
		Order(installtasks.ByCreatedAt(sql.OrderDesc())).
		All(ctx)
	if err != nil {
		return nil, err
	}
	var ret []*InstallTask
	for _, task := range tasks {
		ret = append(ret, convertInstallTask(task))
	}
	return ret, nil
}

func (i *installTaskRepo) Count(ctx context.Context) (int, error) {
	count, err := i.client.InstallTasks.Query().Count(ctx)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (i *installTaskRepo) GetTask(ctx context.Context, id string) (*InstallTask, error) {
	task, err := i.client.InstallTasks.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return convertInstallTask(task), nil
}

func (i *installTaskRepo) DeleteNonRunningTasks(ctx context.Context) error {
	_, err := i.client.InstallTasks.Delete().Where(installtasks.StatusIn(
		StatusSuccess, StatusFailed,
	)).Exec(ctx)
	if err != nil {
		return err
	}
	return nil
}

func (i *installTaskRepo) DeleteTask(ctx context.Context, id string) error {
	_, err := i.client.InstallTasks.Delete().Where(installtasks.ID(id)).Exec(ctx)
	if err != nil {
		return err
	}
	return nil
}

func (i *installTaskRepo) ListPluginUniqueIdentifiersInProgress(ctx context.Context) ([]string, error) {
	tasks, err := i.client.InstallTasks.Query().
		Where(installtasks.StatusNotIn(StatusFailed, StatusSuccess)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	var identifiers []string
	for _, task := range tasks {
		it := convertInstallTask(task)
		if it == nil {
			continue
		}
		for _, plg := range it.Plugins {
			if plg.PluginUniqueIdentifier != "" {
				if _, ok := seen[plg.PluginUniqueIdentifier]; !ok {
					seen[plg.PluginUniqueIdentifier] = struct{}{}
					identifiers = append(identifiers, plg.PluginUniqueIdentifier)
				}
			}
		}
	}
	return identifiers, nil
}

func NewInstallTaskRepo(client data.PluginClient) InstallTaskRepo {
	return &installTaskRepo{client: client}
}
