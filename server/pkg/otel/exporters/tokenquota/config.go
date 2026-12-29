package tokenquota

import "go.opentelemetry.io/collector/component"

type Config struct {
	RuntimeRedisDSN  string `mapstructure:"runtime_redis_dsn"`
	FlushIntervalSec int    `mapstructure:"flush_interval_sec"` // default: 20
	Enabled          bool   `mapstructure:"enabled"`
}

func createDefaultConfig() component.Config {
	return &Config{
		FlushIntervalSec: 20,
		Enabled:          true,
	}
}
