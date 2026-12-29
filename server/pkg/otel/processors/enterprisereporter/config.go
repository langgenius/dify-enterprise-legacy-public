package enterprisereporter

import (
	"go.opentelemetry.io/collector/component"
)

// Config defines configuration for the enterprise reporter processor
type Config struct {
}

func createDefaultConfig() component.Config {
	return &Config{}
}
