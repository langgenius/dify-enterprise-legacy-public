package apiv1

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/url"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient/types"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient/utils"
	utilhttp "github.com/langgenius/dify-enterprise/pkg/util/http"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
)

// PluginClient implements the PluginInterface.
type PluginClient struct {
	Client *Client
}

// ListPlugins returns a list of installed plugins with pagination.
func (c *PluginClient) ListPlugins(ctx context.Context, tenantID string, page, pageSize int) (*types.PluginListResponse, error) {
	params := map[string]string{
		"page":      fmt.Sprintf("%d", page),
		"page_size": fmt.Sprintf("%d", pageSize),
	}

	path := fmt.Sprintf("/plugin/%s/management/list", url.PathEscape(tenantID))
	var result types.PluginListResponse
	err := c.Client.httpClient.GET().Path(path).Params(params).Do(ctx).Into(&result)
	if err != nil {
		return nil, err
	}

	return &result, nil
}

// GetPluginManifest returns the manifest/schema information for a specific plugin.
func (c *PluginClient) GetPluginManifest(ctx context.Context, tenantID string, identifier string) (*plugin_entities.PluginDeclaration, error) {
	params := map[string]string{
		"plugin_unique_identifier": identifier,
	}

	path := fmt.Sprintf("/plugin/%s/management/fetch/manifest", url.PathEscape(tenantID))

	var wrappedResp entities.GenericResponse[*plugin_entities.PluginDeclaration]

	if err := c.Client.httpClient.GET().Path(path).Params(params).Do(ctx).Into(&wrappedResp); err != nil {
		return nil, err
	}

	return wrappedResp.Data, nil
}

// GetPluginIcon retrieves the icon for a specific plugin.
func (c *PluginClient) GetPluginIcon(ctx context.Context, iconFileName string) (iconData []byte, mimetype string, err error) {
	// fetch the asset using the icon filename
	assetPath := fmt.Sprintf("/plugin/%s/asset/%s", uuid.Nil, url.PathEscape(iconFileName))
	assetRespBody, err := c.Client.httpClient.GET().Path(assetPath).Do(ctx).Raw()
	if err != nil {
		return nil, "", err
	}

	// Guess mimetype
	mimetype = mime.TypeByExtension(filepath.Ext(iconFileName))
	if mimetype == "" {
		mimetype = "image/png"
	}

	return assetRespBody, mimetype, nil
}

func (c *PluginClient) InstallFromIdentifier(ctx context.Context, tenantID string, pluginUniqueIdentifier string, source types.PluginSource, metas []map[string]any) (*entities.GenericResponse[types.PluginInstallResponse], error) {
	path := fmt.Sprintf("/plugin/%s/management/install/identifiers", url.PathEscape(tenantID))
	body := map[string]any{
		"plugin_unique_identifiers": []string{pluginUniqueIdentifier},
		"source":                    string(source),
		"metas":                     metas,
	}
	var result entities.GenericResponse[types.PluginInstallResponse]
	err := c.Client.httpClient.POST().Path(path).Body(body).Do(ctx).Into(&result)
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *PluginClient) UpgradeFromIdentifier(ctx context.Context, tenantID string, originalPluginUniqueIdentifier string, newPluginUniqueIdentifier string, source types.PluginSource, meta map[string]any) (*entities.GenericResponse[types.PluginInstallResponse], error) {
	path := fmt.Sprintf("/plugin/%s/management/install/upgrade", url.PathEscape(tenantID))
	body := map[string]any{
		"original_plugin_unique_identifier": originalPluginUniqueIdentifier,
		"new_plugin_unique_identifier":      newPluginUniqueIdentifier,
		"source":                            source,
		"meta":                              meta,
	}
	var result entities.GenericResponse[types.PluginInstallResponse]
	err := c.Client.httpClient.POST().Path(path).Body(body).Do(ctx).Into(&result)
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *PluginClient) Uninstall(ctx context.Context, tenantID string, pluginInstallationID string) (*entities.GenericResponse[any], error) {
	path := fmt.Sprintf("/plugin/%s/management/uninstall", url.PathEscape(tenantID))
	body := map[string]any{
		"plugin_installation_id": pluginInstallationID,
	}
	var result entities.GenericResponse[any]
	err := c.Client.httpClient.POST().Path(path).Body(body).Do(ctx).Into(&result)
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (c *PluginClient) Reinstall(ctx context.Context, pluginUniqueIdentifier string) (*utilhttp.SSEStream, error) {
	path := "/admin/plugin/serverless/reinstall"
	body := map[string]any{
		"plugin_unique_identifier": pluginUniqueIdentifier,
	}
	stream, err := c.Client.httpClient.POST().Path(path).Body(body).Stream(ctx)
	if err != nil {
		return nil, err
	}
	return stream, nil
}

func (c *PluginClient) SwitchServerlessEndpoint(ctx context.Context, pluginUniqueIdentifier string, functionName string, functionUrl string) error {
	path := "/admin/plugin/serverless/switch-endpoint"
	body := map[string]any{
		"plugin_unique_identifier": pluginUniqueIdentifier,
		"function_name":            functionName,
		"function_url":             functionUrl,
	}
	var result entities.GenericResponse[any]
	err := c.Client.httpClient.POST().Path(path).Body(body).Do(ctx).Into(&result)
	if err != nil {
		return err
	}
	return nil
}
func (c *PluginClient) UploadPackage(ctx context.Context, tenantID string, packageData []byte) (*entities.GenericResponse[types.PluginUploadResponse], error) {
	path := fmt.Sprintf("/plugin/%s/management/install/upload/package", url.PathEscape(tenantID))
	form := map[string][]string{
		"verify_signatuer": {"false"},
	}
	files := []utils.File{
		{Field: "dify_pkg", Filename: "dify_pkg", Data: packageData, ContentType: "application/octet-stream"},
	}
	var result entities.GenericResponse[types.PluginUploadResponse]
	err := c.Client.httpClient.POST().
		Path(path).
		Form(form).
		Files(files).
		Do(ctx).Into(&result)
	if err != nil {
		return nil, err
	}
	if result.Code != 0 {
		return nil, errors.New(result.Message)
	}
	return &result, nil
}

func (c *PluginClient) DecodePluginFromIdentifier(ctx context.Context, tenantID string, pluginUniqueIdentifier string) (*entities.GenericResponse[types.PluginUploadResponse], error) {
	path := fmt.Sprintf("/plugin/%s/management/decode/from_identifier", url.PathEscape(tenantID))
	form := map[string][]string{
		"plugin_unique_identifier": {pluginUniqueIdentifier},
	}
	var result entities.GenericResponse[types.PluginUploadResponse]
	// this is pretty unusual, but plugin daemon reads body in get apis.
	err := c.Client.httpClient.
		GET().
		Path(path).
		Form(form).
		Header("Content-Type", "application/json").
		Do(ctx).
		Into(&result)
	return &result, err
}
