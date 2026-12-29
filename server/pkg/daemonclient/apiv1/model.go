package apiv1

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	daemonclientErrors "github.com/langgenius/dify-enterprise/pkg/daemonclient/errors"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient/types"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient/utils"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
)

// ModelClient implements the ModelInterface.
type ModelClient struct {
	Client *Client
}

// AIModelWithDeclaration represents the combined AI model installation with its declaration
// This matches the structure returned by daemon's ListModels service
type AIModelWithDeclaration struct {
	ID                     string                                    `json:"id"`
	CreatedAt              string                                    `json:"created_at"`
	UpdatedAt              string                                    `json:"updated_at"`
	Provider               string                                    `json:"provider"`
	TenantID               string                                    `json:"tenant_id"`
	PluginUniqueIdentifier string                                    `json:"plugin_unique_identifier"`
	PluginID               string                                    `json:"plugin_id"`
	Declaration            *plugin_entities.ModelProviderDeclaration `json:"declaration"`
}

// FetchModelProviders fetches all model providers for the given tenant.
func (c *ModelClient) FetchModelProviders(ctx context.Context, tenantID string) ([]*AIModelWithDeclaration, error) {
	path := fmt.Sprintf("/plugin/%s/management/models", url.PathEscape(tenantID))
	params := map[string]string{
		"page":      "1",
		"page_size": "256",
	}

	var result entities.Response
	if err := c.Client.httpClient.GET().Path(path).Params(params).Do(ctx).Into(&result); err != nil {
		return nil, err
	}

	// Parse the data field as array of PluginModelProviderEntity (matching daemon's ListModels response)
	dataBytes, err := json.Marshal(result.Data)
	if err != nil {
		return nil, daemonclientErrors.NewInternalError(fmt.Errorf("failed to marshal response data: %w", err))
	}

	var modelProviders []*AIModelWithDeclaration
	if err := json.Unmarshal(dataBytes, &modelProviders); err != nil {
		return nil, daemonclientErrors.NewInternalError(fmt.Errorf("failed to unmarshal model providers: %w", err))
	}

	return modelProviders, nil
}

// GetModelSchema gets the schema for a specific model.
func (c *ModelClient) GetModelSchema(ctx context.Context, tenantID, userID, pluginID, provider, modelType, model string, credentials map[string]any) (*plugin_entities.ModelDeclaration, error) {
	path := fmt.Sprintf("/plugin/%s/dispatch/model/schema", url.PathEscape(tenantID))

	// First, get the model providers to find the mode for this specific model
	providers, err := c.FetchModelProviders(ctx, tenantID)
	if err != nil {
		return nil, err
	}

	// Find the mode for the specific model
	mode := "chat" // default fallback
	for _, p := range providers {
		if p.Provider == provider {
			if p.Declaration != nil {
				for _, m := range p.Declaration.Models {
					if m.Model == model {
						if modeValue, exists := m.ModelProperties["mode"]; exists {
							if modeStr, ok := modeValue.(string); ok {
								mode = modeStr
							}
						}
						break
					}
				}
			}
			break
		}
	}

	req := map[string]any{
		"user_id": userID,
		"data": map[string]any{
			"provider":    provider,
			"model_type":  modelType,
			"model":       model,
			"mode":        mode,
			"credentials": credentials,
		},
	}

	headers := map[string]string{
		"X-Plugin-ID": pluginID,
	}

	postReq := c.Client.httpClient.POST().Path(path).Body(req)
	for k, v := range headers {
		postReq.Header(k, v)
	}
	respBody, err := postReq.Do(ctx).Raw()
	if err != nil {
		return nil, err
	}

	// Parse the daemon response wrapper
	var daemonResp modelSchemaResponse
	if err := parseSSEResponse(respBody, &daemonResp); err != nil {
		return nil, err
	}
	return daemonResp.Data.ModelSchema, nil
}

// ValidateModelProviderCredentials validates the credentials of the provider.
func (c *ModelClient) ValidateModelProviderCredentials(ctx context.Context, tenantID, userID, pluginID, provider string, credentials map[string]any) (*types.ValidateCredentialsResult, error) {
	path := fmt.Sprintf("/plugin/%s/dispatch/model/validate_provider_credentials", url.PathEscape(tenantID))

	req := map[string]any{
		"user_id": userID,
		"data": map[string]any{
			"provider":    provider,
			"credentials": credentials,
		},
	}

	headers := map[string]string{
		"X-Plugin-ID": pluginID,
	}

	postReq := c.Client.httpClient.POST().Path(path).Body(req)
	for k, v := range headers {
		postReq.Header(k, v)
	}
	return readCredentialValidationResult(postReq.Do(ctx))
}

// ValidateModelCredentials validates the credentials for a specific model.
func (c *ModelClient) ValidateModelCredentials(ctx context.Context, tenantID, userID, pluginID, provider, modelType, model string, credentials map[string]any) (*types.ValidateCredentialsResult, error) {
	path := fmt.Sprintf("/plugin/%s/dispatch/model/validate_model_credentials", url.PathEscape(tenantID))

	req := map[string]any{
		"user_id": userID,
		"data": map[string]any{
			"provider":    provider,
			"model":       model,
			"model_type":  modelType,
			"credentials": credentials,
		},
	}

	headers := map[string]string{
		"X-Plugin-ID": pluginID,
	}

	postReq := c.Client.httpClient.POST().Path(path).Body(req)
	for k, v := range headers {
		postReq.Header(k, v)
	}
	return readCredentialValidationResult(postReq.Do(ctx))
}

// sseDaemonResponse defines a common interface for daemon responses.
type sseDaemonResponse interface {
	GetCode() int
	GetMessage() string
}

// validationResponse wraps daemon's ValidateCredentialsResult.
type validationResponse struct {
	Code    int                              `json:"code"`
	Message string                           `json:"message"`
	Data    *types.ValidateCredentialsResult `json:"data"`
}

func (r *validationResponse) result() (*types.ValidateCredentialsResult, error) {
	if r.Data == nil {
		return nil, daemonclientErrors.NewInternalError(fmt.Errorf("daemon returned no validation result"))
	}
	return r.Data, nil
}

func readCredentialValidationResult(result *utils.Result) (*types.ValidateCredentialsResult, error) {
	body, err := result.Raw()
	status, _ := result.StatusCode()
	if err != nil && (status != http.StatusOK || result.ErrorCode() != -500) {
		return nil, err
	}
	// The shared HTTP client reports a negative SSE business code as an
	// error even on HTTP 200. Read the plugin error envelope before relying
	// on that generic error, while keeping transport errors separate.
	return parseCredentialValidationResponse(body)
}

func parseCredentialValidationResponse(body []byte) (*types.ValidateCredentialsResult, error) {
	var response validationResponse
	if err := decodeSSEData(body, &response); err != nil {
		return nil, daemonclientErrors.NewInternalError(fmt.Errorf("invalid model credential validation response"))
	}
	if response.Code != 0 {
		if response.Code == -500 && modelCredentialAuthorizationRejected(response.Message) {
			return nil, daemonclientErrors.ErrModelCredentialUnauthorized
		}
		// Daemon and upstream error text can contain credential values.
		return nil, daemonclientErrors.NewInternalError(fmt.Errorf("model credential validation failed (daemon code %d)", response.Code))
	}
	return response.result()
}

type pluginInvocationError struct {
	Type    string `json:"error_type"`
	Message string `json:"message"`
}

func modelCredentialAuthorizationRejected(message string) bool {
	var daemonError, invokeError pluginInvocationError
	if json.Unmarshal([]byte(message), &daemonError) != nil || daemonError.Type != "PluginInvokeError" {
		return false
	}
	if json.Unmarshal([]byte(daemonError.Message), &invokeError) != nil {
		return false
	}
	switch invokeError.Type {
	case "InvokeAuthorizationError":
		return true
	case "CredentialsValidateFailedError":
		// Validation can wrap either the OpenAI-compatible Dify SDK or the
		// OpenAI client's upstream HTTP status. Match only the status prefix.
		message := strings.TrimSpace(invokeError.Message)
		return strings.HasPrefix(message, "Credentials validation failed with status code 401 and response body ") ||
			strings.HasPrefix(message, "Error code: 401 - ")
	default:
		return false
	}
}

// modelSchemaResponse wraps daemon's ModelDeclaration response.
type modelSchemaResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		ModelSchema *plugin_entities.ModelDeclaration `json:"model_schema"`
	} `json:"data"`
}

func (r *modelSchemaResponse) GetCode() int {
	return r.Code
}
func (r *modelSchemaResponse) GetMessage() string {
	return r.Message
}

// parseSSEResponse handles the common logic for parsing SSE data from the daemon.
func parseSSEResponse(body []byte, v sseDaemonResponse) error {
	if err := decodeSSEData(body, v); err != nil {
		if daemonclientErrors.IsInvalid(err) {
			return err
		}
		return daemonclientErrors.NewInternalError(err)
	}
	if v.GetCode() != 0 {
		return daemonclientErrors.NewInternalError(fmt.Errorf("daemon returned error (code %d): %s", v.GetCode(), v.GetMessage()))
	}
	return nil
}

func decodeSSEData(body []byte, destination any) error {
	data, ok := strings.CutPrefix(string(body), "data: ")
	if !ok {
		return daemonclientErrors.NewInvalid("expected SSE data from the plugin daemon")
	}
	return json.Unmarshal([]byte(strings.TrimSpace(data)), destination)
}
