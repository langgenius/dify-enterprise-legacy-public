package apprunnerlog

import "go.opentelemetry.io/collector/component"

type Config struct {
	Enabled bool `mapstructure:"enabled"`
}

func createDefaultConfig() component.Config {
	return &Config{
		Enabled: true,
	}
}
