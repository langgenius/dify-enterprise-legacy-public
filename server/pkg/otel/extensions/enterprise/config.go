package enterprise

import (
	"github.com/langgenius/dify-enterprise/pkg/otel/common"
	"go.opentelemetry.io/collector/component"
)

type config struct {
	RedisDsn     string            `mapstructure:"redis_dsn"`
	EndpointType common.SignalType `mapstructure:"endpoint_type"`
}

func createDefaultConfig() component.Config {
	return &config{}
}
