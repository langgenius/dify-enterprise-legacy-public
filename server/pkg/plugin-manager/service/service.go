package service

import (
	"github.com/google/wire"
	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
)

func NewMarketplaceConfig(c *conf.Data) *common.MarketplaceConfigs {
	return &common.MarketplaceConfigs{
		Url:     c.Marketplace.Url,
		Enabled: c.Marketplace.Enabled,
	}
}

// ProviderSet is service providers.
var ProviderSet = wire.NewSet(
	NewCredentialService,
	NewModelCredentialService,
	NewTelemetryService,
	NewCredentialTenantJoinService,
	NewCredentialPolicyService,
	NewInstalledPluginService,
	NewMetricsService,
	NewMetricOptions,
	NewPluginService,
	NewInnerService,
	NewTaskLogsService,
	NewPluginInstanceService,
	NewFeaturesService,
	NewMarketplaceConfig,
)
