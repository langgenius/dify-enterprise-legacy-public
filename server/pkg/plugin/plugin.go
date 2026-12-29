package plugin

import (
	"context"

	"github.com/google/wire"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
)

type PluginRepository interface {
	ListAllPlugins(ctx context.Context) ([]*Plugin, error)
}

type pluginRepository struct {
	db *ent.Client
}

func (p *pluginRepository) ListAllPlugins(ctx context.Context) ([]*Plugin, error) {
	plugins, err := p.db.Plugin.Query().All(ctx)
	if err != nil {
		return nil, err
	}
	var ret = make([]*Plugin, 0, len(plugins))
	for _, plugin := range plugins {
		ret = append(ret, &Plugin{
			PluginUniqueIdentifier: plugin.PluginUniqueIdentifier,
		})
	}
	return ret, nil
}

func NewPluginRepository(db *ent.Client) PluginRepository {
	return &pluginRepository{db: db}
}

var ProviderSet = wire.NewSet(
	NewPluginAggregateUsecase,
	NewInstallTaskRepo,
	NewPluginInstanceConfigRepository,
	NewServerlessRuntimeUsecase,
	NewPluginInstallUsecase,
	NewPluginGlobalReferenceRepository,
	NewAllWorkspacePolicyRepository,
	NewPluginInstanceConfigUsecase,
	NewPluginGlobalReferenceUsecase,
	NewPluginDeclarationUsecase,
	NewModelInstallationRepo,
	NewToolInstallationRepo,
	NewPluginRepository,
)
