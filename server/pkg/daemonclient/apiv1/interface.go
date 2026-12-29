package apiv1

import (
	"context"

	"github.com/langgenius/dify-enterprise/pkg/daemonclient/types"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient/utils"
	utilhttp "github.com/langgenius/dify-enterprise/pkg/util/http"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
)

// Client is the base client for the apiv1 package. It holds the http client
// and provides access to the different API groups.
type Client struct {
	httpClient *utils.HTTPClient
}

// NewBaseClient creates a new apiv1 base client.
func NewBaseClient(httpClient *utils.HTTPClient) *Client {
	return &Client{
		httpClient: httpClient,
	}
}

// PluginInterface defines the interface for generic plugin operations.
type PluginInterface interface {
	ListPlugins(ctx context.Context, tenantID string, page, pageSize int) (*types.PluginListResponse, error)
	GetPluginManifest(ctx context.Context, tenantID string, pluginID string) (*plugin_entities.PluginDeclaration, error)
	GetPluginIcon(ctx context.Context, iconFileName string) (iconData []byte, mimetype string, err error)
	InstallFromIdentifier(ctx context.Context, tenantID string, pluginUniqueIdentifier string, source types.PluginSource, metas []map[string]any) (*entities.GenericResponse[types.PluginInstallResponse], error)
	UpgradeFromIdentifier(ctx context.Context, tenantID string, originalPluginUniqueIdentifier string, newPluginUniqueIdentifier string, source types.PluginSource, meta map[string]any) (*entities.GenericResponse[types.PluginInstallResponse], error)
	Uninstall(ctx context.Context, tenantID string, pluginInstallationID string) (*entities.GenericResponse[any], error)
	Reinstall(ctx context.Context, pluginInstallationID string) (*utilhttp.SSEStream, error)
	SwitchServerlessEndpoint(ctx context.Context, pluginUniqueIdentifier string, functionName string, functionUrl string) error
	UploadPackage(ctx context.Context, tenantID string, packageData []byte) (*entities.GenericResponse[types.PluginUploadResponse], error)
	DecodePluginFromIdentifier(ctx context.Context, tenantID string, pluginUniqueIdentifier string) (*entities.GenericResponse[types.PluginUploadResponse], error)
}

// ToolInterface defines the interface for tool-related operations.
type ToolInterface interface {
	FetchToolProviders(ctx context.Context, tenantID string) (*types.ToolProviderListResponse, error)
	GetToolProvider(ctx context.Context, tenantID, provider, pluginID string) (*types.ToolProviderResponse, error)
	GetCredentialsSchema(ctx context.Context, tenantID, provider string, credentialType types.CredentialType) (*types.CredentialsSchemaResponse, error)
	GetApiKeyCredentialsSchema(ctx context.Context, tenantID, provider string) (*types.CredentialsSchemaResponse, error)
	GetOAuth2CredentialsSchema(ctx context.Context, tenantID, provider string) (*types.CredentialsSchemaResponse, error)
	GetOAuth2ClientSchema(ctx context.Context, tenantID, provider string) (*types.CredentialsSchemaResponse, error)
	ValidateToolProviderCredentials(ctx context.Context, tenantID, userID, provider string, pluginID string, credentials map[string]any) (bool, error)
}

// ModelInterface defines the interface for model-related operations.
type ModelInterface interface {
	FetchModelProviders(ctx context.Context, tenantID string) ([]*AIModelWithDeclaration, error)
	GetModelSchema(ctx context.Context, tenantID, userID, pluginID, provider, modelType, model string, credentials map[string]any) (*plugin_entities.ModelDeclaration, error)
	ValidateModelProviderCredentials(ctx context.Context, tenantID, userID, pluginID, provider string, credentials map[string]any) (*types.ValidateCredentialsResult, error)
	ValidateModelCredentials(ctx context.Context, tenantID, userID, pluginID, provider, modelType, model string, credentials map[string]any) (*types.ValidateCredentialsResult, error)
}
