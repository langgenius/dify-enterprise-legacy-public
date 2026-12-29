package daemonclient

import (
	"time"
)

// Config represents the configuration for the daemon client
type Config struct {
	// Endpoint is the daemon server endpoint (e.g., "http://localhost:5002")
	Endpoint string

	// ServerKey is the authentication key for daemon server
	ServerKey string

	// Timeout is the request timeout duration
	Timeout time.Duration

	// RetryCount is the number of retries for failed requests
	RetryCount int

	// AdminApiKey is the admin api key for daemon server
	AdminApiKey string
}

// DefaultConfig returns a default configuration
func DefaultConfig() *Config {
	return &Config{
		Endpoint:   "http://localhost:5002",
		Timeout:    30 * time.Second,
		RetryCount: 3,
	}
}

// Validate validates the configuration
func (c *Config) Validate() error {
	if c.Endpoint == "" {
		return &ConfigError{
			Field:   "Endpoint",
			Message: "daemon endpoint cannot be empty",
		}
	}

	if c.ServerKey == "" {
		return &ConfigError{
			Field:   "ServerKey",
			Message: "server key cannot be empty",
		}
	}

	if c.Timeout <= 0 {
		c.Timeout = 30 * time.Second
	}

	if c.RetryCount < 0 {
		c.RetryCount = 0
	}

	return nil
}

// ConfigError represents a configuration error
type ConfigError struct {
	Field   string
	Message string
}

// Error implements the error interface
func (e *ConfigError) Error() string {
	return "config error in field '" + e.Field + "': " + e.Message
}

// ConfigFromEnv creates a configuration from environment variables
type EnvConfig struct {
	DaemonEndpoint string `env:"DIFY_DAEMON_ENDPOINT" envDefault:"http://localhost:5002"`
	ServerKey      string `env:"DIFY_DAEMON_SERVER_KEY" envDefault:""`
	Timeout        string `env:"DIFY_DAEMON_TIMEOUT" envDefault:"30s"`
	RetryCount     int    `env:"DIFY_DAEMON_RETRY_COUNT" envDefault:"3"`
	UserAgent      string `env:"DIFY_DAEMON_USER_AGENT" envDefault:"dify-daemon-client/1.0"`
	AdminApiKey    string `env:"DIFY_DAEMON_ADMIN_API_KEY" envDefault:""`
}

// ToConfig converts EnvConfig to Config
func (e *EnvConfig) ToConfig() (*Config, error) {
	timeout, err := time.ParseDuration(e.Timeout)
	if err != nil {
		return nil, &ConfigError{
			Field:   "Timeout",
			Message: "invalid timeout duration: " + err.Error(),
		}
	}

	config := &Config{
		Endpoint:    e.DaemonEndpoint,
		ServerKey:   e.ServerKey,
		Timeout:     timeout,
		RetryCount:  e.RetryCount,
		AdminApiKey: e.AdminApiKey,
	}

	return config, config.Validate()
}
