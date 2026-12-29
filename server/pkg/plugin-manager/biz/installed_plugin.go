package biz

import (
	"context"
	"encoding/json"
	"log/slog"
	"sort"

	"github.com/google/uuid"
	commonpb "github.com/langgenius/dify-enterprise/pkg/apis/pagination"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/utils"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
	"google.golang.org/protobuf/types/known/structpb"
)

type InstalledPluginUsecase struct {
	declarationUsecase *plugin.PluginDeclarationUsecase
	credentialRepo     pc.CredentialRepo
	daemonClient       *daemonclient.DaemonClientset
	logger             *slog.Logger
}

func NewInstalledPluginUsecase(declarationUsecase *plugin.PluginDeclarationUsecase, crepo pc.CredentialRepo, daemonClient *daemonclient.DaemonClientset, logger *slog.Logger) *InstalledPluginUsecase {
	return &InstalledPluginUsecase{
		declarationUsecase: declarationUsecase,
		credentialRepo:     crepo,
		daemonClient:       daemonClient,
		logger:             logger,
	}
}

func (uc *InstalledPluginUsecase) ListInstalledModels(ctx context.Context, req *v1.ListInstalledModelsRequest) (*v1.ListInstalledModelsReply, error) {
	// Calculate pagination
	limit := int(req.ResultsPerPage)
	if limit <= 0 {
		limit = 10
	}
	page := int(req.PageNumber)
	if page <= 0 {
		page = 1
	}
	offset := (page - 1) * limit

	// Get data from repository using domain objects
	result, err := uc.declarationUsecase.ListInstalledModels(ctx, req.Keyword, limit, offset)
	if err != nil {
		return nil, err
	}

	// Data is already deduplicated in repository layer
	// Convert to protobuf response
	items := make([]*v1.ListInstalledPluginItem, len(result.Data))
	for i, data := range result.Data {
		items[i] = &v1.ListInstalledPluginItem{
			PluginId: data.PluginID,
		}
	}

	// Populate with declarations
	uc.populateListItemsWithDeclarations(ctx, items)

	// Calculate pagination based on repository total count
	totalCount := result.TotalCount
	totalPages := (totalCount + limit - 1) / limit

	return &v1.ListInstalledModelsReply{
		Data: items,
		Pagination: &commonpb.Pagination{
			TotalCount:  int32(totalCount),
			PerPage:     int32(limit),
			CurrentPage: int32(page),
			TotalPages:  int32(totalPages),
		},
	}, nil
}

func (uc *InstalledPluginUsecase) ListInstalledTools(ctx context.Context, req *v1.ListInstalledToolsRequest) (*v1.ListInstalledToolsReply, error) {
	// Calculate pagination
	limit := int(req.ResultsPerPage)
	if limit <= 0 {
		limit = 10
	}
	page := int(req.PageNumber)
	if page <= 0 {
		page = 1
	}
	offset := (page - 1) * limit

	// Get data from repository using domain objects
	result, err := uc.declarationUsecase.ListInstalledTools(ctx, req.Keyword, limit, offset)
	if err != nil {
		return nil, err
	}

	// Data is already deduplicated in repository layer
	// Convert to protobuf response
	items := make([]*v1.ListInstalledPluginItem, len(result.Data))
	for i, data := range result.Data {
		items[i] = &v1.ListInstalledPluginItem{
			PluginId: data.PluginID,
		}
	}

	// Populate with declarations
	uc.populateListItemsWithDeclarations(ctx, items)

	// Calculate pagination based on repository total count
	totalCount := result.TotalCount
	totalPages := (totalCount + limit - 1) / limit

	return &v1.ListInstalledToolsReply{
		Data: items,
		Pagination: &commonpb.Pagination{
			TotalCount:  int32(totalCount),
			PerPage:     int32(limit),
			CurrentPage: int32(page),
			TotalPages:  int32(totalPages),
		},
	}, nil
}

// populateListItemsWithDeclarations fills list items with declaration data using batch query
func (uc *InstalledPluginUsecase) populateListItemsWithDeclarations(ctx context.Context, items []*v1.ListInstalledPluginItem) {
	if len(items) == 0 {
		return
	}

	// Extract unique plugin_ids
	pluginIdSet := make(map[string]bool)
	for _, item := range items {
		if item.PluginId != "" {
			pluginIdSet[item.PluginId] = true
		}
	}

	// Convert set to slice for batch query
	pluginIds := make([]string, 0, len(pluginIdSet))
	for pluginId := range pluginIdSet {
		pluginIds = append(pluginIds, pluginId)
	}

	// Use batch query to get all declarations in one database call
	declarationMap, err := uc.declarationUsecase.GetPluginDeclarationsByPluginIds(ctx, pluginIds)
	if err != nil {
		uc.logger.Error("Failed to batch query plugin declarations", "error", err)
		return
	}

	// Populate items with declaration data
	populatedCount := 0
	for _, item := range items {
		if declaration, exists := declarationMap[item.PluginId]; exists && declaration != nil {
			if err := uc.populateListItemFromDeclaration(item, declaration); err != nil {
				uc.logger.Error("Failed to populate item from declaration", "error", err)
			} else {
				populatedCount++
			}
		}
	}

}

// populateListItemFromDeclaration populates the ListInstalledPluginItem with data from declaration
func (uc *InstalledPluginUsecase) populateListItemFromDeclaration(item *v1.ListInstalledPluginItem, pluginDeclaration *plugin_entities.PluginDeclaration) error {

	// Extract and set author
	if pluginDeclaration.Author != "" {
		item.Author = pluginDeclaration.Author
	}

	// Extract and set name
	if pluginDeclaration.Name != "" {
		item.Name = pluginDeclaration.Name
	}

	// Extract and set label
	if pluginDeclaration.Label.EnUS != "" {
		// Convert Label to protobuf Struct for backward compatibility with ListInstalledPluginItem
		labelMap := map[string]any{
			"en_US":   pluginDeclaration.Label.EnUS,
			"zh_Hans": pluginDeclaration.Label.ZhHans,
			"pt_BR":   pluginDeclaration.Label.PtBr,
			"ja_JP":   pluginDeclaration.Label.JaJp,
		}
		if labelStruct, err := structpb.NewStruct(labelMap); err == nil {
			item.Label = labelStruct
		}
	}

	// Extract and set icon
	if pluginDeclaration.Icon != "" {
		item.Icon = pluginDeclaration.Icon
	}

	// Extract and set icon_dark (if available)
	if pluginDeclaration.IconDark != "" {
		item.IconDark = pluginDeclaration.IconDark
	}

	return nil
}

// GetInstalledModel returns all versions of a specific plugin along with schema information
func (uc *InstalledPluginUsecase) GetInstalledModel(ctx context.Context, req *v1.GetInstalledModelRequest) (*v1.GetInstalledModelReply, error) {
	identifiers, err := uc.declarationUsecase.GetInstalledModelIdentifiersByPluginID(ctx, req.PluginId)
	if err != nil {
		uc.logger.Error("Failed to get installed model identifiers", "plugin_id", req.PluginId, "error", err)
		return nil, err
	}
	return uc.getInstalledModel(ctx, req.PluginId, identifiers)
}

func (uc *InstalledPluginUsecase) GetInstalledModelForTenant(
	ctx context.Context,
	tenantID uuid.UUID,
	pluginID string,
) (*v1.GetInstalledModelReply, error) {
	identifiers, err := uc.declarationUsecase.GetInstalledModelIdentifiersForTenant(ctx, tenantID, pluginID)
	if err != nil {
		uc.logger.Error("Failed to get installed model identifiers", "plugin_id", pluginID, "error", err)
		return nil, err
	}
	return uc.getInstalledModel(ctx, pluginID, identifiers)
}

func (uc *InstalledPluginUsecase) getInstalledModel(
	ctx context.Context,
	pluginID string,
	identifiers []string,
) (*v1.GetInstalledModelReply, error) {
	declarations, err := uc.declarationUsecase.GetPluginDeclarationsByIdentifiers(ctx, identifiers)
	if err != nil {
		uc.logger.Error("Failed to get plugin declarations", "plugin_id", pluginID, "error", err)
		return nil, err
	}

	providerNames := make([]string, 0, len(declarations))
	for _, decl := range declarations {
		if decl.Model != nil && decl.Name != "" {
			providerNames = append(providerNames, decl.Name)
		}
	}

	modelsByProviderAndVersion := make(map[string][]*pc.Credential)
	if len(providerNames) > 0 {
		selector := pc.CredentialSelector{
			PluginNames:  providerNames,
			CustomModels: true,
		}
		allCustomModels, err := uc.credentialRepo.ListAllWithoutPagination(ctx, selector)
		if err != nil {
			uc.logger.Error("Failed to batch query custom models", "error", err)
		} else {
			for _, model := range allCustomModels {
				key := model.PluginName + ":" + model.PluginVersion
				modelsByProviderAndVersion[key] = append(modelsByProviderAndVersion[key], model)
			}
		}
	}

	reply := &v1.GetInstalledModelReply{
		Data: make([]*v1.GetInstalledModelItem, 0, len(declarations)),
	}

	for pluginUniqueIdentifier, pluginDeclaration := range declarations {
		item := &v1.GetInstalledModelItem{
			PluginId:               pluginID,
			PluginUniqueIdentifier: pluginUniqueIdentifier,
			Icon:                   pluginDeclaration.Icon,
			IconDark:               pluginDeclaration.IconDark,
		}

		// Extract basic info
		item.Version = string(pluginDeclaration.Version)

		// Extract Model plugin schemas if available
		if pluginDeclaration.Model != nil {
			// The provider name is the third segment of a model provider ID,
			// which may differ from the plugin's manifest name.
			item.ProviderName = pluginDeclaration.Model.Provider

			// Extract ProviderCredentialSchema
			if pluginDeclaration.Model.ProviderCredentialSchema != nil {
				if providerSchema, err := uc.convertToValue(pluginDeclaration.Model.ProviderCredentialSchema); err == nil {
					item.ProviderCredentialSchema = providerSchema
				} else {
					uc.logger.Error("Failed to convert provider_credential_schema", "plugin_id", pluginID, "error", err)
				}
			}

			// Extract ModelCredentialSchema
			if pluginDeclaration.Model.ModelCredentialSchema != nil {
				if modelSchema, err := uc.convertToValue(pluginDeclaration.Model.ModelCredentialSchema); err == nil {
					item.ModelCredentialSchema = modelSchema
				} else {
					uc.logger.Error("Failed to convert model_credential_schema", "plugin_id", pluginID, "error", err)
				}
			}

			// Extract Models - use batch queried data with version matching
			key := pluginDeclaration.Name + ":" + string(pluginDeclaration.Version)
			if customModels, exists := modelsByProviderAndVersion[key]; exists && len(customModels) > 0 {
				models := make([]map[string]string, 0, len(customModels))
				for _, customModel := range customModels {
					models = append(models,
						map[string]string{
							"model":      customModel.CustomerModelName,
							"model_type": string(customModel.CustomerModelType),
						})
				}
				if len(models) > 0 {
					if modelsValue, err := uc.convertToValue(models); err == nil {
						item.Models = modelsValue
					} else {
						uc.logger.Error("Failed to convert models", "plugin_id", pluginID, "error", err)
					}
				}
			}

			// Extract supported_model_types
			if len(pluginDeclaration.Model.SupportedModelTypes) > 0 {
				if supportedModelTypesValue, err := uc.convertToValue(pluginDeclaration.Model.SupportedModelTypes); err == nil {
					item.SupportedModelTypes = supportedModelTypesValue
				} else {
					uc.logger.Error("Failed to convert supported_model_types", "plugin_id", pluginID, "error", err)
				}
			}

			// Extract help
			if pluginDeclaration.Model.Help != nil {
				if help, err := uc.convertToValue(pluginDeclaration.Model.Help); err == nil {
					item.Help = help
				} else {
					uc.logger.Error("Failed to convert help", "plugin_id", pluginID, "error", err)
				}
			}
		} else {
			uc.logger.Warn("No model declaration found for model plugin", "plugin_id", pluginID)
		}

		reply.Data = append(reply.Data, item)
	}

	// Sort by version from high to low
	sort.Slice(reply.Data, func(i, j int) bool {
		return utils.CompareVersions(reply.Data[i].Version, reply.Data[j].Version) > 0
	})

	return reply, nil
}

// GetInstalledTool returns all versions of a specific plugin along with schema information
func (uc *InstalledPluginUsecase) GetInstalledTool(ctx context.Context, req *v1.GetInstalledToolRequest) (*v1.GetInstalledToolReply, error) {
	identifiers, err := uc.declarationUsecase.GetInstalledToolIdentifiersByPluginID(ctx, req.PluginId)
	if err != nil {
		uc.logger.Error("Failed to get installed tool identifiers", "plugin_id", req.PluginId, "error", err)
		return nil, err
	}
	return uc.getInstalledTool(ctx, req.PluginId, identifiers)
}

func (uc *InstalledPluginUsecase) GetInstalledToolForTenant(
	ctx context.Context,
	tenantID uuid.UUID,
	pluginID string,
) (*v1.GetInstalledToolReply, error) {
	identifiers, err := uc.declarationUsecase.GetInstalledToolIdentifiersForTenant(ctx, tenantID, pluginID)
	if err != nil {
		uc.logger.Error("Failed to get installed tool identifiers", "plugin_id", pluginID, "error", err)
		return nil, err
	}
	return uc.getInstalledTool(ctx, pluginID, identifiers)
}

func (uc *InstalledPluginUsecase) getInstalledTool(
	ctx context.Context,
	pluginID string,
	identifiers []string,
) (*v1.GetInstalledToolReply, error) {
	declarations, err := uc.declarationUsecase.GetPluginDeclarationsByIdentifiers(ctx, identifiers)
	if err != nil {
		uc.logger.Error("Failed to get plugin declarations", "plugin_id", pluginID, "error", err)
		return nil, err
	}

	reply := &v1.GetInstalledToolReply{
		Data: make([]*v1.GetInstalledToolItem, 0, len(declarations)),
	}

	for _, pluginDeclaration := range declarations {
		item := &v1.GetInstalledToolItem{
			PluginId: pluginID,
			Icon:     pluginDeclaration.Icon,
			IconDark: pluginDeclaration.IconDark,
		}

		// Extract basic info
		item.Version = string(pluginDeclaration.Version)

		// Extract Tool plugin schemas if available
		if pluginDeclaration.Tool != nil {
			// The provider name is the third segment of a tool provider ID,
			// which may differ from the plugin's manifest name.
			item.ProviderName = pluginDeclaration.Tool.Identity.Name

			// Extract CredentialsSchema
			if len(pluginDeclaration.Tool.CredentialsSchema) > 0 {
				if credentialsValue, err := uc.convertToValue(pluginDeclaration.Tool.CredentialsSchema); err == nil {
					item.CredentialsSchema = credentialsValue
				} else {
					uc.logger.Error("Failed to convert credentials_schema", "plugin_id", pluginID, "error", err)
				}
			}

			// Extract OAuthSchema
			if pluginDeclaration.Tool.OAuthSchema != nil {
				if oauthValue, err := uc.convertToValue(pluginDeclaration.Tool.OAuthSchema); err == nil {
					item.OauthSchema = oauthValue
				} else {
					uc.logger.Error("Failed to convert oauth_schema", "plugin_id", pluginID, "error", err)
				}
			}
		} else {
			uc.logger.Warn("No tool declaration found for tool plugin", "plugin_id", pluginID)
		}

		reply.Data = append(reply.Data, item)
	}

	// Sort by version from high to low
	sort.Slice(reply.Data, func(i, j int) bool {
		return utils.CompareVersions(reply.Data[i].Version, reply.Data[j].Version) > 0
	})

	return reply, nil
}

// convertToValue converts any interface{} to protobuf Value while preserving original structure
func (uc *InstalledPluginUsecase) convertToValue(data any) (*structpb.Value, error) {
	if data == nil {
		return structpb.NewNullValue(), nil
	}

	// Convert complex structs to JSON first, then to basic types for protobuf compatibility
	jsonBytes, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}

	// Unmarshal back to interface{} to get basic Go types
	var jsonData any
	if err := json.Unmarshal(jsonBytes, &jsonData); err != nil {
		uc.logger.Error("convertToValue: failed to unmarshal JSON to interface{}", "error", err)
		return nil, err
	}

	// Now convert to protobuf value
	value, err := structpb.NewValue(jsonData)
	if err != nil {
		uc.logger.Error("convertToValue: failed to convert basic types to protobuf value", "error", err)
		return nil, err
	}

	return value, nil
}

func (uc *InstalledPluginUsecase) GetInstalledPluginIcon(ctx context.Context, req *v1.GetInstalledPluginIconRequest) (iconData []byte, mimetype string, err error) {

	// Get icon data from daemon client
	iconData, mimeType, err := uc.daemonClient.Plugins().GetPluginIcon(ctx, req.Icon)
	if err != nil {
		uc.logger.Error("Failed to get plugin icon", "icon", req.Icon, "error", err)
		return nil, "", err
	}

	return iconData, mimeType, nil
}

func (uc *InstalledPluginUsecase) GetPluginDeclarationsByIdentifier(ctx context.Context, identifier string) (*plugin_entities.PluginDeclaration, error) {

	declarationMap, err := uc.declarationUsecase.GetPluginDeclarationsByIdentifiers(ctx, []string{identifier})
	if err != nil {
		uc.logger.Error("Failed to get plugin declaration for identifier", "identifier", identifier, "error", err)
		return nil, err
	}

	// Check if declaration exists for the identifier
	pluginDeclaration, exists := declarationMap[identifier]
	if !exists || pluginDeclaration == nil {
		uc.logger.Warn("No plugin declaration found for identifier", "identifier", identifier)
		return nil, nil
	}

	return pluginDeclaration, nil
}

// ValidateToolProviderCredentials validates the credentials of a tool provider
func (uc *InstalledPluginUsecase) ValidateToolProviderCredentials(ctx context.Context, tenantID, userID, provider string, pluginID string, credentials map[string]any) (bool, error) {

	result, err := uc.daemonClient.Tools().ValidateToolProviderCredentials(ctx, tenantID, userID, provider, pluginID, credentials)
	if err != nil {
		uc.logger.Error("Failed to validate tool provider credentials", "error", err)
		return false, err
	}

	return result, nil
}

// GetIdentifierByVersionAndPluginID retrieves the unique identifier for a specific plugin version
func (uc *InstalledPluginUsecase) GetIdentifierByVersionAndPluginID(ctx context.Context, pluginId, version string) (string, error) {

	identifier, err := uc.declarationUsecase.GetIdentifierByVersionAndPluginID(ctx, pluginId, version)
	if err != nil {
		uc.logger.Error("Failed to get identifier", "plugin_id", pluginId, "version", version, "error", err)
		return "", err
	}

	return identifier, nil
}
