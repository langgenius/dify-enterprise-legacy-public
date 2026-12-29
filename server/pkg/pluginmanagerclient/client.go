package pluginmanagerclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	khttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/google/uuid"

	adminapi "github.com/langgenius/dify-enterprise/pkg/apis/adminapi/v1"
	pmv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
)

type Client struct {
	innerAPI         pmv1.PluginManagerInnerHTTPClient
	modelCredentials adminapi.ModelCredentialServiceHTTPClient
	cleanup          func()
}

func New(cfg Config) (*Client, error) {
	if cfg.Endpoint == "" {
		return nil, errors.New("pluginmanagerclient: endpoint is required")
	}
	if cfg.APIKey == "" {
		return nil, errors.New("pluginmanagerclient: API key is required")
	}
	if cfg.Timeout <= 0 {
		return nil, errors.New("pluginmanagerclient: timeout must be positive")
	}

	transport := &authTransport{
		apiKey: cfg.APIKey,
		base:   http.DefaultTransport,
	}
	client, err := khttp.NewClient(
		context.Background(),
		khttp.WithEndpoint(cfg.Endpoint),
		khttp.WithTimeout(cfg.Timeout),
		khttp.WithTransport(transport),
	)
	if err != nil {
		return nil, fmt.Errorf("pluginmanagerclient: create HTTP client: %w", err)
	}
	return &Client{
		innerAPI:         pmv1.NewPluginManagerInnerHTTPClient(client),
		modelCredentials: adminapi.NewModelCredentialServiceHTTPClient(client),
		cleanup: func() {
			_ = client.Close()
		},
	}, nil
}

func (c *Client) Close() {
	if c.cleanup != nil {
		c.cleanup()
	}
}

func (c *Client) Tool(ctx context.Context, tenantID uuid.UUID, pluginID string) (*pmv1.GetInstalledToolReply, error) {
	reply, err := c.innerAPI.GetInstalledToolForTenant(ctx, &pmv1.GetInstalledToolForTenantRequest{
		PluginId: pluginID,
		TenantId: tenantID.String(),
	})
	if err != nil {
		return nil, fmt.Errorf("get installed tool %q for tenant %s: %w", pluginID, tenantID, err)
	}
	return reply, nil
}

func (c *Client) Model(ctx context.Context, tenantID uuid.UUID, pluginID string) (*pmv1.GetInstalledModelReply, error) {
	reply, err := c.innerAPI.GetInstalledModelForTenant(ctx, &pmv1.GetInstalledModelForTenantRequest{
		PluginId: pluginID,
		TenantId: tenantID.String(),
	})
	if err != nil {
		return nil, fmt.Errorf("get installed model %q for tenant %s: %w", pluginID, tenantID, err)
	}
	return reply, nil
}

type credentialIdempotencyKey struct{}

func (c *Client) ModelCredentials() adminapi.ModelCredentialServiceHTTPClient {
	return c.modelCredentials
}

func (c *Client) SubmitModelCredentialJob(ctx context.Context, key string, req *adminapi.SubmitModelCredentialJobReq) (*adminapi.SubmitModelCredentialJobReply, error) {
	ctx = context.WithValue(ctx, credentialIdempotencyKey{}, key)
	return c.modelCredentials.SubmitModelCredentialJob(ctx, req)
}

func (c *Client) SubmitToolCredentialJob(ctx context.Context, key string, req *adminapi.SubmitToolCredentialJobReq) (*adminapi.SubmitModelCredentialJobReply, error) {
	ctx = context.WithValue(ctx, credentialIdempotencyKey{}, key)
	return c.modelCredentials.SubmitToolCredentialJob(ctx, req)
}
