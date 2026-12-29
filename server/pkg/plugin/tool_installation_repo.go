package plugin

import (
	"context"

	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/toolinstallation"
	"github.com/pkg/errors"
)

type ToolInstallationRepo struct {
	pluginClient data.PluginClient
}

func NewToolInstallationRepo(pluginClient data.PluginClient) *ToolInstallationRepo {
	return &ToolInstallationRepo{pluginClient: pluginClient}
}

func (r *ToolInstallationRepo) GetByPluginID(ctx context.Context, pluginID string) (tenantID, provider string, err error) {
	installation, err := r.pluginClient.ToolInstallation.Query().
		Where(toolinstallation.PluginID(pluginID)).
		First(ctx)
	if err != nil {
		return "", "", errors.Wrapf(err, "failed to get tool installation for plugin_id %s", pluginID)
	}
	tenantID = installation.TenantID.String()
	provider = installation.Provider
	if provider == "" {
		provider = pluginID
	}
	return tenantID, provider, nil
}

func (r *ToolInstallationRepo) GetByIdentifier(ctx context.Context, identifier string) (tenantID, provider string, err error) {
	installation, err := r.pluginClient.ToolInstallation.Query().
		Where(toolinstallation.PluginUniqueIdentifier(identifier)).
		First(ctx)
	if err != nil {
		return "", "", errors.Wrapf(err, "failed to get tool installation for identifier %s", identifier)
	}
	tenantID = installation.TenantID.String()
	provider = installation.Provider
	if provider == "" {
		provider = installation.PluginID
	}
	return tenantID, provider, nil
}
