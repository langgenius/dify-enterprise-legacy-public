package pluginmanagerclient

import "time"

type Config struct {
	Endpoint string
	APIKey   string
	Timeout  time.Duration
}
