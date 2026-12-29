package enterpriseclient

import "time"

// Config holds all runtime parameters for the enterprise HTTP client.
// Caddy middleware populates this directly from its JSON/Caddyfile config.
type Config struct {
	// Endpoint is the base URL of the enterprise service, e.g. "http://enterprise:8082"
	Endpoint string
	// APIKey is sent as the "Enterprise-Api-Secret-Key" header on every request.
	APIKey string
	// Timeout is the per-request timeout. Default: 5s.
	Timeout time.Duration
	// RetryCount is the number of additional attempts on 5xx or network errors. Default: 0.
	RetryCount int
	// RetryInterval is the delay between retry attempts. Default: 100ms.
	RetryInterval time.Duration
	// MaxIdleConns is the maximum number of idle keep-alive connections. Default: 10.
	MaxIdleConns int
	// Keepalive is the TCP keepalive interval for persistent connections. Default: 30s.
	Keepalive time.Duration
	// InsecureSkipVerify disables TLS certificate verification. For dev/test only.
	InsecureSkipVerify bool
}

// AppDeployConfig configures AppDeployClient.
// Exactly one join-token source must be configured.
type AppDeployConfig struct {
	Endpoint      string
	JoinToken     string
	JoinTokenFile string
	Timeout       time.Duration
}

func defaultConfig() Config {
	return Config{
		Timeout:       5 * time.Second,
		RetryCount:    0,
		RetryInterval: 100 * time.Millisecond,
		MaxIdleConns:  10,
		Keepalive:     30 * time.Second,
	}
}
