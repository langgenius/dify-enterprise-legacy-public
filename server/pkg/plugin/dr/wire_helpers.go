package dr

import (
	"log/slog"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	plugin_ent "github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
)

// ProvideDREnabled extracts whether plugin DR is enabled from the plugin-manager config.
func ProvideDREnabled(c *conf.Server, logger *slog.Logger) bool {
	enabled := c.GetPluginManager().GetPluginDrEnabled()
	logger.Info("plugin DR configured", "enabled", enabled)
	return enabled
}

// ProvidePluginEntClient converts the wire-injected data.PluginClient (named type)
// to a *plugin_ent.Client for DR repos, and registers version-guard hooks.
func ProvidePluginEntClient(c data.PluginClient) *plugin_ent.Client {
	client := (*plugin_ent.Client)(c)
	RegisterHooks(client)
	return client
}
