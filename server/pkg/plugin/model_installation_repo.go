package plugin

import (
	"context"

	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/aimodelinstallation"
	"github.com/pkg/errors"
)

type ModelInstallationRepo struct {
	pluginClient data.PluginClient
}

func NewModelInstallationRepo(pluginClient data.PluginClient) *ModelInstallationRepo {
	return &ModelInstallationRepo{pluginClient: pluginClient}
}

func (r *ModelInstallationRepo) GetByPluginID(ctx context.Context, pluginID string) (tenantID, provider string, err error) {
	installation, err := r.pluginClient.AIModelInstallation.Query().
		Where(aimodelinstallation.PluginID(pluginID)).
		First(ctx)
	if err != nil {
		return "", "", errors.Wrapf(err, "failed to get model installation for plugin_id %s", pluginID)
	}
	return installation.TenantID.String(), installation.Provider, nil
}

func (r *ModelInstallationRepo) GetByIdentifier(ctx context.Context, identifier string) (tenantID, provider string, err error) {
	installation, err := r.pluginClient.AIModelInstallation.Query().
		Where(aimodelinstallation.PluginUniqueIdentifier(identifier)).
		First(ctx)
	if err != nil {
		return "", "", errors.Wrapf(err, "failed to get model installation for identifier %s", identifier)
	}
	return installation.TenantID.String(), installation.Provider, nil
}
