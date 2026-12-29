package types

import (
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
	"github.com/langgenius/dify-plugin-daemon/pkg/plugin_packager/decoder"
)

type PluginSource string

const (
	PluginSourceMarketplace PluginSource = "marketplace"
	PluginSourcePackage     PluginSource = "package"
)

// PluginInstallation represents a plugin installation record from daemon service
type PluginInstallation struct {
	ID                     string                             `json:"id"`
	Name                   string                             `json:"name"`
	PluginID               string                             `json:"plugin_id"`
	TenantID               string                             `json:"tenant_id"`
	PluginUniqueIdentifier string                             `json:"plugin_unique_identifier"`
	EndpointsActive        int                                `json:"endpoints_active"`
	EndpointsSetups        int                                `json:"endpoints_setups"`
	InstallationID         string                             `json:"installation_id"`
	Declaration            *plugin_entities.PluginDeclaration `json:"declaration"`
	CreatedAt              string                             `json:"created_at"`
	UpdatedAt              string                             `json:"updated_at"`
	Source                 string                             `json:"source"`
	Checksum               string                             `json:"checksum"`
	Meta                   map[string]any                     `json:"meta"`
}

// PluginListResponse represents the response structure for plugin list endpoint
type PluginListResponse struct {
	Data struct {
		List  []PluginInstallation `json:"list"`
		Total int64                `json:"total"`
	} `json:"data"`
}

// ToolInstallation represents a tool installation record from daemon service
type ToolInstallation struct {
	ID                     string                                   `json:"id"`
	TenantID               string                                   `json:"tenant_id"`
	PluginID               string                                   `json:"plugin_id"`
	PluginUniqueIdentifier string                                   `json:"plugin_unique_identifier"`
	Provider               string                                   `json:"provider"`
	Declaration            *plugin_entities.ToolProviderDeclaration `json:"declaration"`
	CreatedAt              string                                   `json:"created_at"`
	UpdatedAt              string                                   `json:"updated_at"`
}

// ToolProviderListResponse represents the response structure for tool provider list endpoint
type ToolProviderListResponse struct {
	Data []ToolInstallation `json:"data"`
}

// ToolProviderResponse represents the response structure for single tool provider endpoint
type ToolProviderResponse struct {
	Provider    string                                   `json:"provider"`
	Declaration *plugin_entities.ToolProviderDeclaration `json:"declaration"`
}

// Credential related types that are client-specific
type CredentialType string

const (
	APIKey       CredentialType = "api-key"
	OAuth2       CredentialType = "oauth2"
	OAuth2Client CredentialType = "oauth2-client"
)

func (a CredentialType) String() string {
	return string(a)
}

// CredentialsSchemaResponse represents the response containing credentials schema
type CredentialsSchemaResponse struct {
	CredentialsSchema []*plugin_entities.ProviderConfig `json:"credentials_schema"`
}

// OAuthAuthorizationURLResponse represents the response containing OAuth authorization URL
type OAuthAuthorizationURLResponse struct {
	AuthorizationURL string            `json:"authorization_url"`
	State            string            `json:"state,omitempty"`
	ClientID         string            `json:"client_id,omitempty"`
	Scope            string            `json:"scope,omitempty"`
	AdditionalParams map[string]string `json:"additional_params,omitempty"`
}

// GetApiKeyCredentialsSchema extracts API Key credentials schema from a tool provider response.
func GetApiKeyCredentialsSchema(response *ToolProviderResponse) *CredentialsSchemaResponse {
	if response == nil || response.Declaration == nil {
		return &CredentialsSchemaResponse{
			CredentialsSchema: []*plugin_entities.ProviderConfig{},
		}
	}

	result := &CredentialsSchemaResponse{
		CredentialsSchema: []*plugin_entities.ProviderConfig{},
	}

	// Extract credentials schema for API Key type
	for _, config := range response.Declaration.CredentialsSchema {
		result.CredentialsSchema = append(result.CredentialsSchema, &config)
	}

	return result
}

// GetOAuth2CredentialsSchema extracts OAuth2 credentials schema from a tool provider response.
func GetOAuth2CredentialsSchema(response *ToolProviderResponse) *CredentialsSchemaResponse {
	if response == nil || response.Declaration == nil {
		return &CredentialsSchemaResponse{
			CredentialsSchema: []*plugin_entities.ProviderConfig{},
		}
	}

	result := &CredentialsSchemaResponse{
		CredentialsSchema: []*plugin_entities.ProviderConfig{},
	}

	// Extract credentials schema from OAuth2 schema
	if response.Declaration.OAuthSchema != nil {
		for _, config := range response.Declaration.OAuthSchema.CredentialsSchema {
			result.CredentialsSchema = append(result.CredentialsSchema, &config)
		}
	}

	return result
}

// GetOAuth2ClientSchema extracts OAuth2 client schema from a tool provider response.
func GetOAuth2ClientSchema(response *ToolProviderResponse) *CredentialsSchemaResponse {
	if response == nil || response.Declaration == nil {
		return &CredentialsSchemaResponse{
			CredentialsSchema: []*plugin_entities.ProviderConfig{},
		}
	}

	result := &CredentialsSchemaResponse{
		CredentialsSchema: []*plugin_entities.ProviderConfig{},
	}

	// Extract client schema from OAuth2 schema
	if response.Declaration.OAuthSchema != nil {
		for _, config := range response.Declaration.OAuthSchema.ClientSchema {
			result.CredentialsSchema = append(result.CredentialsSchema, &config)
		}
	}

	return result
}

// StatusResponse is a generic response for endpoints that primarily indicate success via status code.
type StatusResponse struct {
	Status string `json:"status"`
}

type ValidateCredentialsResult struct {
	Result      bool           `json:"result"`
	Credentials map[string]any `json:"credentials"`
}

type PluginInstallResponse struct {
	TaskId       string `json:"task_id"`
	AllInstalled bool   `json:"all_installed"`
}

type PluginUploadResponse struct {
	PluginUniqueIdentifier string                             `json:"unique_identifier"`
	Manifest               *plugin_entities.PluginDeclaration `json:"manifest"`
	Verfication            *decoder.Verification              `json:"verfication"`
}
