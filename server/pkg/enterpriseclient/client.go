package enterpriseclient

import (
	"context"
	"fmt"
	"time"

	khttp "github.com/go-kratos/kratos/v3/transport/http"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/enforcement"
)

// Client wraps the generated proto HTTP client for the enterprise inner API.
type Client struct {
	rgInner v1.ResourceGroupInnerHTTPClient
	timeout time.Duration
	cleanup func()
}

// New creates an enterprise HTTP client from the given Config.
func New(cfg Config) (*Client, error) {
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultConfig().Timeout
	}
	if cfg.MaxIdleConns <= 0 {
		cfg.MaxIdleConns = defaultConfig().MaxIdleConns
	}
	if cfg.Keepalive <= 0 {
		cfg.Keepalive = defaultConfig().Keepalive
	}
	if cfg.RetryInterval <= 0 {
		cfg.RetryInterval = defaultConfig().RetryInterval
	}

	transport := buildTransport(cfg)

	kc, err := khttp.NewClient(
		context.Background(),
		khttp.WithEndpoint(cfg.Endpoint),
		khttp.WithTransport(transport),
	)
	if err != nil {
		return nil, fmt.Errorf("create enterprise HTTP client: %w", err)
	}
	return &Client{
		rgInner: v1.NewResourceGroupInnerHTTPClient(kc),
		timeout: cfg.Timeout,
		cleanup: func() { _ = kc.Close() },
	}, nil
}

// Close releases the underlying HTTP client resources.
func (c *Client) Close() {
	if c.cleanup != nil {
		c.cleanup()
	}
}

var (
	_ interface {
		ReleaseAdmission(context.Context, *enforcement.RequestAdmission) error
	} = (*Client)(nil)
)
