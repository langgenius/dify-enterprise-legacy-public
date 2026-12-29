package daemonclient

import (
	"context"
	"fmt"

	"github.com/langgenius/dify-enterprise/pkg/daemonclient/apiv1"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient/types"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient/utils"
)

// DaemonClientset provides access to daemon API endpoints.
type DaemonClientset struct {
	config       *Config
	httpClient   *utils.HTTPClient
	pluginClient apiv1.PluginInterface
	toolClient   apiv1.ToolInterface
	modelClient  apiv1.ModelInterface
}

// NewDaemonClientset creates a new daemon clientset with the given configuration.
func NewDaemonClientset(config *Config) (*DaemonClientset, error) {
	if config == nil {
		config = DefaultConfig()
	}

	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("invalid configuration: %w", err)
	}

	httpClient, err := utils.NewHTTPClient(&utils.HTTPClientConfig{
		BaseURL:     config.Endpoint,
		ServerKey:   config.ServerKey,
		Timeout:     config.Timeout,
		RetryCount:  config.RetryCount,
		AdminApiKey: config.AdminApiKey,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create http client: %w", err)
	}

	// Create the base client for apiv1 package
	baseClient := apiv1.NewBaseClient(httpClient)

	return &DaemonClientset{
		config:       config,
		httpClient:   httpClient,
		pluginClient: &apiv1.PluginClient{Client: baseClient},
		toolClient:   &apiv1.ToolClient{Client: baseClient},
		modelClient:  &apiv1.ModelClient{Client: baseClient},
	}, nil
}

// Plugins returns the client for plugin operations.
func (c *DaemonClientset) Plugins() apiv1.PluginInterface {
	return c.pluginClient
}

// Tools returns the client for tool-related operations.
func (c *DaemonClientset) Tools() apiv1.ToolInterface {
	return c.toolClient
}

// Models returns the client for model-related operations.
func (c *DaemonClientset) Models() apiv1.ModelInterface {
	return c.modelClient
}

// Config returns the client configuration.
func (c *DaemonClientset) Config() *Config {
	return c.config
}

// Ping tests the connection to the daemon server.
func (c *DaemonClientset) Ping(ctx context.Context) error {
	var statusResponse types.StatusResponse
	result := c.httpClient.GET().Path("/health/check").Do(ctx)
	if err := result.Into(&statusResponse); err != nil {
		return fmt.Errorf("failed to ping daemon server: %w", err)
	}
	return nil
}

// Close closes the client and cleans up resources.
func (c *DaemonClientset) Close() error {
	// No-op for now.
	return nil
}
