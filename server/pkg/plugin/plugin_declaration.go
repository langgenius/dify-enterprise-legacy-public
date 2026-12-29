package plugin

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/aimodelinstallation"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/plugindeclaration"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/plugininstallations"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/toolinstallation"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
	"github.com/pkg/errors"
)

// InstalledModelData represents the data returned for installed models
type InstalledModelData struct {
	PluginID string
}

// InstalledToolData represents the data returned for installed tools
type InstalledToolData struct {
	PluginID string
}

// ListInstalledModelsResult represents the result for installed models queries
type ListInstalledModelsResult struct {
	Data       []*InstalledModelData
	TotalCount int
}

// ListInstalledToolsResult represents the result for installed tools queries
type ListInstalledToolsResult struct {
	Data       []*InstalledToolData
	TotalCount int
}

// PluginDeclarationUsecase provides access to plugin declarations and installation metadata.
type PluginDeclarationUsecase struct {
	pluginClient data.PluginClient
	logger       *slog.Logger
}

// NewPluginDeclarationUsecase creates a new PluginDeclarationUsecase
func NewPluginDeclarationUsecase(pluginClient data.PluginClient, logger *slog.Logger) *PluginDeclarationUsecase {
	return &PluginDeclarationUsecase{
		pluginClient: pluginClient,
		logger:       logger,
	}
}

// parseDeclaration parses ent.PluginDeclaration to plugin_entities.PluginDeclaration
func (u *PluginDeclarationUsecase) parseDeclaration(entDecl *ent.PluginDeclaration) *plugin_entities.PluginDeclaration {
	if entDecl == nil {
		return &plugin_entities.PluginDeclaration{}
	}

	var pluginDecl plugin_entities.PluginDeclaration
	if entDecl.Declaration != "" {
		if err := json.Unmarshal([]byte(entDecl.Declaration), &pluginDecl); err != nil {
			u.logger.Warn("Failed to parse declaration for plugin", "plugin_id", entDecl.PluginID, "error", err)
			return &plugin_entities.PluginDeclaration{}
		}
	}

	return &pluginDecl
}

// GetPluginDeclarationsByIdentifiers retrieves multiple plugin declarations by identifiers
func (u *PluginDeclarationUsecase) GetPluginDeclarationsByIdentifiers(ctx context.Context, identifiers []string) (map[string]*plugin_entities.PluginDeclaration, error) {
	if len(identifiers) == 0 {
		return make(map[string]*plugin_entities.PluginDeclaration), nil
	}

	declarations, err := u.pluginClient.PluginDeclaration.Query().
		Where(plugindeclaration.PluginUniqueIdentifierIn(identifiers...)).
		All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to batch query plugin declarations")
	}

	// Convert to map for easy lookup with parsing
	result := make(map[string]*plugin_entities.PluginDeclaration)
	for _, declaration := range declarations {
		pluginDecl := u.parseDeclaration(declaration)
		result[declaration.PluginUniqueIdentifier] = pluginDecl
	}

	return result, nil
}

// GetPluginDeclarationsByPluginId retrieves plugin declarations by plugin_id (all versions)
func (u *PluginDeclarationUsecase) GetPluginDeclarationsByPluginId(ctx context.Context, pluginId string) ([]*plugin_entities.PluginDeclaration, error) {
	declarations, err := u.pluginClient.PluginDeclaration.Query().
		Where(plugindeclaration.PluginID(pluginId)).
		All(ctx)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get plugin declarations for plugin_id %s", pluginId)
	}

	// Convert to domain model
	result := make([]*plugin_entities.PluginDeclaration, len(declarations))
	for i, declaration := range declarations {
		result[i] = u.parseDeclaration(declaration)
	}

	return result, nil
}

// GetPluginDeclarationsByPluginIds retrieves plugin declarations for multiple plugin_ids (latest version for each)
func (u *PluginDeclarationUsecase) GetPluginDeclarationsByPluginIds(ctx context.Context, pluginIds []string) (map[string]*plugin_entities.PluginDeclaration, error) {
	if len(pluginIds) == 0 {
		return make(map[string]*plugin_entities.PluginDeclaration), nil
	}

	u.logger.Debug("Batch querying declarations for plugin_ids", "count", len(pluginIds))

	// Query all declarations for the given plugin_ids
	declarations, err := u.pluginClient.PluginDeclaration.Query().
		Where(plugindeclaration.PluginIDIn(pluginIds...)).
		All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to batch query plugin declarations")
	}

	// Group by plugin_id and find the latest version for each using semantic version comparison
	pluginGroups := make(map[string][]*ent.PluginDeclaration)
	for _, declaration := range declarations {
		pluginGroups[declaration.PluginID] = append(pluginGroups[declaration.PluginID], declaration)
	}

	result := make(map[string]*plugin_entities.PluginDeclaration)
	for pluginID, declarations := range pluginGroups {
		var latestDeclaration *ent.PluginDeclaration
		var latestVersion string

		// Find the declaration with the latest version
		for _, declaration := range declarations {
			pluginDecl := u.parseDeclaration(declaration)
			version := string(pluginDecl.Version)

			if latestDeclaration == nil || CompareVersions(version, latestVersion) > 0 {
				latestDeclaration = declaration
				latestVersion = version
			}
		}

		// Parse and store the latest declaration
		if latestDeclaration != nil {
			pluginDecl := u.parseDeclaration(latestDeclaration)
			result[pluginID] = pluginDecl
		}
	}

	u.logger.Debug("Successfully retrieved latest declarations for requested plugin_ids", "retrieved", len(result), "requested", len(pluginIds))
	return result, nil
}

// GetIdentifierByVersionAndPluginID retrieves the unique identifier for a specific plugin version
func (u *PluginDeclarationUsecase) GetIdentifierByVersionAndPluginID(ctx context.Context, pluginId, version string) (string, error) {
	u.logger.Debug("Querying identifier for plugin", "plugin_id", pluginId, "version", version)

	// identifier format: "langgenius/openai:0.0.22@fa668d0ec3b434270453ede311196acaad0531ad9e3d5561cd622e6508cd3254"
	expectedPrefix := pluginId + ":" + version + "@"

	// Use prefix query with index on PluginUniqueIdentifier for better performance
	declaration, err := u.pluginClient.PluginDeclaration.Query().
		Where(plugindeclaration.PluginUniqueIdentifierHasPrefix(expectedPrefix)).
		First(ctx)
	if err != nil {
		return "", errors.Wrapf(err, "failed to get plugin declaration for plugin_id %s and version %s", pluginId, version)
	}

	u.logger.Debug("Successfully retrieved identifier for plugin", "identifier", declaration.PluginUniqueIdentifier, "plugin_id", pluginId, "version", version)
	return declaration.PluginUniqueIdentifier, nil
}

// GetLatestPluginDeclarationByPluginId retrieves the latest plugin declaration for a specific plugin_id
func (u *PluginDeclarationUsecase) GetLatestPluginDeclarationByPluginId(ctx context.Context, pluginId string) (*plugin_entities.PluginDeclaration, error) {
	u.logger.Debug("Querying latest declaration for plugin", "plugin_id", pluginId)

	// Query all declarations for this plugin_id
	declarations, err := u.pluginClient.PluginDeclaration.Query().
		Where(plugindeclaration.PluginID(pluginId)).
		All(ctx)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get plugin declarations for plugin_id %s", pluginId)
	}

	if len(declarations) == 0 {
		return nil, errors.Errorf("no declarations found for plugin_id %s", pluginId)
	}

	// Find the declaration with the latest version using semantic version comparison
	var latestDeclaration *ent.PluginDeclaration
	var latestVersion string

	for _, declaration := range declarations {
		// Parse the declaration to get version info
		pluginDecl := u.parseDeclaration(declaration)
		version := string(pluginDecl.Version)

		if latestDeclaration == nil || CompareVersions(version, latestVersion) > 0 {
			latestDeclaration = declaration
			latestVersion = version
		}
	}

	// Parse and return the latest declaration
	pluginDecl := u.parseDeclaration(latestDeclaration)
	u.logger.Debug("Successfully retrieved latest declaration for plugin", "plugin_id", pluginId, "version", latestVersion)
	return pluginDecl, nil
}

// =============================================================================
// Additional methods for plugin declaration operations
// =============================================================================

// ListInstalledModels lists installed model plugins with pagination and filtering
func (u *PluginDeclarationUsecase) ListInstalledModels(ctx context.Context, keyword string, limit, offset int) (*ListInstalledModelsResult, error) {
	query := u.pluginClient.AIModelInstallation.Query()

	if keyword != "" {
		query = query.Where(
			aimodelinstallation.Or(
				aimodelinstallation.PluginUniqueIdentifierContainsFold(keyword),
				aimodelinstallation.ProviderContainsFold(keyword),
				aimodelinstallation.PluginIDContainsFold(keyword),
			),
		)
	}

	var allDistinctPluginIDs []string
	err := query.Clone().
		Select(aimodelinstallation.FieldPluginID).
		GroupBy(aimodelinstallation.FieldPluginID).
		Scan(ctx, &allDistinctPluginIDs)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get distinct plugin IDs")
	}

	totalCount := len(allDistinctPluginIDs)

	var paginatedPluginIDs []string
	start := offset
	end := min(offset+limit, totalCount)
	if start < totalCount && start >= 0 {
		paginatedPluginIDs = allDistinctPluginIDs[start:end]
	}

	items := make([]*InstalledModelData, len(paginatedPluginIDs))
	for i, pluginID := range paginatedPluginIDs {
		items[i] = &InstalledModelData{
			PluginID: pluginID,
		}
	}

	return &ListInstalledModelsResult{
		Data:       items,
		TotalCount: totalCount,
	}, nil
}

// ListInstalledTools lists installed tool plugins with pagination and filtering
func (u *PluginDeclarationUsecase) ListInstalledTools(ctx context.Context, keyword string, limit, offset int) (*ListInstalledToolsResult, error) {
	query := u.pluginClient.ToolInstallation.Query()

	if keyword != "" {
		query = query.Where(
			toolinstallation.Or(
				toolinstallation.PluginUniqueIdentifierContainsFold(keyword),
				toolinstallation.ProviderContainsFold(keyword),
				toolinstallation.PluginIDContainsFold(keyword),
			),
		)
	}

	var allDistinctPluginIDs []string
	err := query.Clone().
		Select(toolinstallation.FieldPluginID).
		GroupBy(toolinstallation.FieldPluginID).
		Scan(ctx, &allDistinctPluginIDs)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get distinct plugin IDs")
	}

	totalCount := len(allDistinctPluginIDs)

	var paginatedPluginIDs []string
	start := offset
	end := min(offset+limit, totalCount)
	if start < totalCount && start >= 0 {
		paginatedPluginIDs = allDistinctPluginIDs[start:end]
	}

	items := make([]*InstalledToolData, len(paginatedPluginIDs))
	for i, pluginID := range paginatedPluginIDs {
		items[i] = &InstalledToolData{
			PluginID: pluginID,
		}
	}

	return &ListInstalledToolsResult{
		Data:       items,
		TotalCount: totalCount,
	}, nil
}

// GetInstalledToolIdentifiersByPluginID returns all installed tool identifiers for a plugin ID.
func (u *PluginDeclarationUsecase) GetInstalledToolIdentifiersByPluginID(ctx context.Context, pluginID string) ([]string, error) {
	all, err := u.pluginClient.ToolInstallation.Query().
		Where(toolinstallation.PluginID(pluginID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	identifiers := make([]string, 0, len(all))
	for _, plugin := range all {
		identifiers = append(identifiers, plugin.PluginUniqueIdentifier)
	}
	return identifiers, nil
}

func (u *PluginDeclarationUsecase) GetInstalledToolIdentifiersForTenant(ctx context.Context, tenantID uuid.UUID, pluginID string) ([]string, error) {
	all, err := u.pluginClient.ToolInstallation.Query().
		Where(toolinstallation.TenantID(tenantID), toolinstallation.PluginID(pluginID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	identifiers := make([]string, 0, len(all))
	for _, plugin := range all {
		identifiers = append(identifiers, plugin.PluginUniqueIdentifier)
	}
	return identifiers, nil
}

// GetInstalledModelIdentifiersByPluginID returns all installed model identifiers for a plugin ID.
func (u *PluginDeclarationUsecase) GetInstalledModelIdentifiersByPluginID(ctx context.Context, pluginID string) ([]string, error) {
	all, err := u.pluginClient.AIModelInstallation.Query().
		Where(aimodelinstallation.PluginID(pluginID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	identifiers := make([]string, 0, len(all))
	for _, plugin := range all {
		identifiers = append(identifiers, plugin.PluginUniqueIdentifier)
	}
	return identifiers, nil
}

func (u *PluginDeclarationUsecase) GetInstalledModelIdentifiersForTenant(ctx context.Context, tenantID uuid.UUID, pluginID string) ([]string, error) {
	all, err := u.pluginClient.AIModelInstallation.Query().
		Where(aimodelinstallation.TenantID(tenantID), aimodelinstallation.PluginID(pluginID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	identifiers := make([]string, 0, len(all))
	for _, plugin := range all {
		identifiers = append(identifiers, plugin.PluginUniqueIdentifier)
	}
	return identifiers, nil
}

// IsPluginInstalledForTenant checks if a plugin exists for a specific tenant
func (u *PluginDeclarationUsecase) IsPluginInstalledForTenant(ctx context.Context, tenantID, pluginID string) (bool, error) {
	tenantUUID, err := uuid.Parse(tenantID)
	if err != nil {
		return false, errors.Wrapf(err, "invalid tenant ID format: %s", tenantID)
	}

	exists, err := u.pluginClient.PluginInstallations.Query().
		Where(
			plugininstallations.TenantID(tenantUUID),
			plugininstallations.PluginID(pluginID),
		).
		Exist(ctx)
	if err != nil {
		return false, err
	}

	return exists, nil
}

// ListInstalledModelVersions lists distinct installed packages independently of
// the number of workspaces that have installed them.
func (u *PluginDeclarationUsecase) ListInstalledModelVersions(ctx context.Context, pluginID, version, keyword string, offset, limit int) ([]string, int, error) {
	query := u.pluginClient.AIModelInstallation.Query()
	if pluginID != "" {
		query.Where(aimodelinstallation.PluginIDEQ(pluginID))
	}
	if version != "" {
		query.Where(aimodelinstallation.PluginUniqueIdentifierContains(":" + version + "@"))
	}
	if keyword != "" {
		query.Where(aimodelinstallation.Or(
			aimodelinstallation.PluginIDContainsFold(keyword), aimodelinstallation.ProviderContainsFold(keyword),
		))
	}
	total, err := query.Clone().Unique(true).Select(aimodelinstallation.FieldPluginUniqueIdentifier).Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	identifiers, err := query.Order(ent.Asc(aimodelinstallation.FieldPluginUniqueIdentifier)).
		Unique(true).Offset(offset).Limit(limit).Select(aimodelinstallation.FieldPluginUniqueIdentifier).Strings(ctx)
	return identifiers, total, err
}
