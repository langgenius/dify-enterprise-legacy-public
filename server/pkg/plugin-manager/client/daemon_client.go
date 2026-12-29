package client

import (
	"fmt"
	"log/slog"
	"time"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient"
)

// BuildDaemonClient creates a new daemon client with the given configuration
func BuildDaemonClient(c *conf.Data_DaemonClient, logger *slog.Logger) (*daemonclient.DaemonClientset, error) {
	if c == nil {
		return nil, fmt.Errorf("daemon client config is nil")
	}

	// Convert protobuf duration to time.Duration
	timeout := time.Duration(30) * time.Second // default timeout
	if c.Timeout != nil {
		timeout = c.Timeout.AsDuration()
	}

	// Set default retry count if not specified
	retryCount := int(c.RetryCount)
	if retryCount <= 0 {
		retryCount = 3
	}

	config := &daemonclient.Config{
		Endpoint:    c.Endpoint,
		ServerKey:   c.ServerKey,
		Timeout:     timeout,
		RetryCount:  retryCount,
		AdminApiKey: c.AdminApiKey,
	}

	logger.Info("Creating daemon client", "endpoint", c.Endpoint, "timeout", timeout, "retryCount", retryCount)

	clientset, err := daemonclient.NewDaemonClientset(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create daemon client: %w", err)
	}
	return clientset, nil
}

// NewDaemonClient is a wrapper that can be used with dependency injection
func NewDaemonClient(c *conf.Data, logger *slog.Logger) (*daemonclient.DaemonClientset, error) {
	if c == nil || c.DaemonClient == nil {
		return nil, fmt.Errorf("daemon client configuration is missing")
	}
	return BuildDaemonClient(c.DaemonClient, logger)
}
