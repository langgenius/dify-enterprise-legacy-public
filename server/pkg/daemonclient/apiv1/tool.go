package apiv1

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/go-kratos/kratos/v3/errors"
	daemonclientErrors "github.com/langgenius/dify-enterprise/pkg/daemonclient/errors"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient/types"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient/utils"
)

// ToolClient implements the ToolInterface.
type ToolClient struct {
	Client *Client
}

// FetchToolProviders fetches all tool providers for the given tenant.
func (c *ToolClient) FetchToolProviders(ctx context.Context, tenantID string) (*types.ToolProviderListResponse, error) {
	path := fmt.Sprintf("/plugin/%s/management/tools", url.PathEscape(tenantID))
	params := map[string]string{
		"page":      "1",
		"page_size": "256",
	}

	var result types.ToolProviderListResponse
	if err := c.Client.httpClient.GET().Path(path).Params(params).Do(ctx).Into(&result); err != nil {
		return nil, err
	}

	return &result, nil
}

// GetToolProvider retrieves complete tool provider information.
func (c *ToolClient) GetToolProvider(ctx context.Context, tenantID, provider, pluginID string) (*types.ToolProviderResponse, error) {
	path := fmt.Sprintf("/plugin/%s/management/tool", url.PathEscape(tenantID))
	params := map[string]string{
		"provider":  provider,
		"plugin_id": pluginID,
	}

	var wrapper struct {
		Data json.RawMessage `json:"data"`
	}
	if err := c.Client.httpClient.GET().Path(path).Params(params).Do(ctx).Into(&wrapper); err != nil {
		return nil, err
	}

	var result types.ToolProviderResponse
	if err := json.Unmarshal(wrapper.Data, &result); err != nil {
		return nil, daemonclientErrors.NewInternalError(fmt.Errorf("failed to unmarshal tool provider data: %w, data: %s", err, string(wrapper.Data)))
	}

	// Manually set the provider field as it's not in the nested data object.
	result.Provider = provider

	return &result, nil
}

// GetCredentialsSchema retrieves credentials schema for a tool provider with optional credential type filter.
func (c *ToolClient) GetCredentialsSchema(ctx context.Context, tenantID, provider string, credentialType types.CredentialType) (*types.CredentialsSchemaResponse, error) {
	// Use NewToolProviderID to get the correct plugin ID
	toolProviderID, err := utils.NewToolProviderID(provider, false)
	if err != nil {
		return nil, err
	}

	toolProvider, err := c.GetToolProvider(ctx, tenantID, provider, toolProviderID.PluginID())
	if err != nil {
		return nil, err
	}

	switch credentialType {
	case types.APIKey:
		return types.GetApiKeyCredentialsSchema(toolProvider), nil
	case types.OAuth2:
		return types.GetOAuth2CredentialsSchema(toolProvider), nil
	case types.OAuth2Client:
		return types.GetOAuth2ClientSchema(toolProvider), nil
	default:
		return types.GetApiKeyCredentialsSchema(toolProvider), nil
	}
}

// GetApiKeyCredentialsSchema retrieves the API Key credentials schema for a tool provider.
func (c *ToolClient) GetApiKeyCredentialsSchema(ctx context.Context, tenantID, provider string) (*types.CredentialsSchemaResponse, error) {
	// Use NewToolProviderID to get the correct plugin ID
	toolProviderID, err := utils.NewToolProviderID(provider, false)
	if err != nil {
		return nil, err
	}

	toolProvider, err := c.GetToolProvider(ctx, tenantID, provider, toolProviderID.PluginID())
	if err != nil {
		return nil, err
	}

	return types.GetApiKeyCredentialsSchema(toolProvider), nil
}

// GetOAuth2CredentialsSchema retrieves the OAuth2 credentials schema for a tool provider.
func (c *ToolClient) GetOAuth2CredentialsSchema(ctx context.Context, tenantID, provider string) (*types.CredentialsSchemaResponse, error) {
	// Use NewToolProviderID to get the correct plugin ID
	toolProviderID, err := utils.NewToolProviderID(provider, false)
	if err != nil {
		return nil, err
	}

	toolProvider, err := c.GetToolProvider(ctx, tenantID, provider, toolProviderID.PluginID())
	if err != nil {
		return nil, err
	}

	return types.GetOAuth2CredentialsSchema(toolProvider), nil
}

// GetOAuth2ClientSchema retrieves the OAuth2 client schema for a tool provider.
func (c *ToolClient) GetOAuth2ClientSchema(ctx context.Context, tenantID, provider string) (*types.CredentialsSchemaResponse, error) {
	// Use NewToolProviderID to get the correct plugin ID
	toolProviderID, err := utils.NewToolProviderID(provider, false)
	if err != nil {
		return nil, err
	}

	toolProvider, err := c.GetToolProvider(ctx, tenantID, provider, toolProviderID.PluginID())
	if err != nil {
		return nil, err
	}

	return types.GetOAuth2ClientSchema(toolProvider), nil
}

// validationResult is a generic response for validation endpoints.
type validationResult struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Result bool `json:"result"`
	} `json:"data"`
	ErrorType string `json:"error_type"`
}

// ValidateToolProviderCredentials validates the credentials of the provider.
func (c *ToolClient) ValidateToolProviderCredentials(ctx context.Context, tenantID, userID, provider string, pluginId string, credentials map[string]any) (bool, error) {
	path := fmt.Sprintf("/plugin/%s/dispatch/tool/validate_credentials", url.PathEscape(tenantID))

	req := map[string]any{
		"user_id": userID,
		"data": map[string]any{
			"provider":    provider,
			"credentials": credentials,
		},
	}

	headers := map[string]string{
		"X-Plugin-ID": pluginId,
	}

	postReq := c.Client.httpClient.POST().Path(path).Body(req)
	for k, v := range headers {
		postReq.Header(k, v)
	}

	var result validationResult
	resp, err := postReq.Do(ctx).Raw()
	if err != nil {
		if kratosErr, ok := err.(*errors.Error); ok {
			// If we get a kratos error, return it.
			return false, kratosErr
		}
		// Otherwise, wrap it as an internal error.
		return false, daemonclientErrors.NewInternalError(err)
	}

	// Handle response body that may have "data: " prefix
	respBody := string(resp)
	if after, ok := strings.CutPrefix(respBody, "data: "); ok {
		respBody = after
	}

	err = json.Unmarshal([]byte(respBody), &result)
	if err != nil {
		return false, daemonclientErrors.NewInternalError(fmt.Errorf("failed to unmarshal response: %w", err))
	}

	if !result.Data.Result && result.Message != "" {
		// This is a business logic failure, not an HTTP-level error.
		// We'll construct an Invalid error to represent it.
		return false, daemonclientErrors.NewInvalid(result.Message)
	}

	return result.Data.Result, nil
}
