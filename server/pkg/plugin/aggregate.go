package plugin

import (
	"context"
	"encoding/json"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/daemonclient/types"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/installtasks"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/plugin"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/plugindeclaration"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/plugininstallations"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/predicate"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
	"github.com/pkg/errors"
)

type PluginAggregationUsecase interface {
	ListPluginAggregations(
		ctx context.Context,
		category *string,
		keyword *string,
		limit, offset int,
	) ([]*PluginAggregation, int, error)
	ListPluginTypes(
		ctx context.Context,
		category *string,
		keyword *string,
		limit, offset int,
	) ([]*PluginType, int, error)
	GetPluginAggregation(ctx context.Context, pluginUniqueIdentifier string) (*PluginAggregation, error)
	GetPluginType(ctx context.Context, pluginId string) (*PluginType, error)
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
}

type pluginAggregateUsecase struct {
	db                  *ent.Client
	logger              *slog.Logger
	categoryIndex       *map[string][]string
	lock                sync.RWMutex
	globalReferenceRepo PluginGlobalReferenceRepository
}

func (p *pluginAggregateUsecase) Start(ctx context.Context) error {
	// index categories
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				pluginDeclarations, err := p.db.PluginDeclaration.Query().All(ctx)
				if err != nil {
					p.logger.Error("failed to query plugin declarations", "error", err)
					continue
				}
				m := make(map[string][]string)
				for _, pluginDeclaration := range pluginDeclarations {
					declaration, err := parseDeclaration(pluginDeclaration)
					if err != nil {
						continue
					}
					m[string(declaration.Category())] = append(m[string(declaration.Category())], pluginDeclaration.PluginUniqueIdentifier)
				}
				p.lock.Lock()
				p.categoryIndex = &m
				p.lock.Unlock()
			}
		}
	}()
	return nil
}
func (p *pluginAggregateUsecase) Stop(ctx context.Context) error {
	return nil
}

func (p *pluginAggregateUsecase) getPluginUniqueIdentifiersByCategory(category string) []string {
	p.lock.RLock()
	defer p.lock.RUnlock()
	pluginUniqueIdentifiers := (*p.categoryIndex)[category]
	return pluginUniqueIdentifiers
}

// GetPluginType implements biz.PluginAggregationUsecase.
func (p *pluginAggregateUsecase) GetPluginType(ctx context.Context, pluginId string) (*PluginType, error) {
	plugins, err := p.db.Plugin.Query().Where(plugin.PluginID(pluginId)).All(ctx)
	if err != nil {
		return nil, err
	}
	pluginUniqueIdentifiers := p.extractPluginUniqueIdentifiers(plugins)
	declarationMap, installationMap, installTasksMap, err := p.fetchRelatedData(ctx, pluginUniqueIdentifiers)
	if err != nil {
		return nil, err
	}
	pluginTypeMap := make(map[string][]*PluginAggregation)
	for _, plugin := range plugins {
		aggregation := p.buildPluginAggregation(plugin, declarationMap, installationMap, installTasksMap)
		if aggregation != nil {
			pluginTypeMap[plugin.PluginID] = append(pluginTypeMap[plugin.PluginID], aggregation)
		}
	}

	return &PluginType{
		PluginID: pluginId,
		Plugins:  pluginTypeMap[pluginId],
	}, nil
}

// GetPluginAggregation implements biz.PluginAggregationUsecase.
func (p *pluginAggregateUsecase) GetPluginAggregation(ctx context.Context, pluginUniqueIdentifier string) (*PluginAggregation, error) {
	plugin, err := p.db.Plugin.Query().Where(plugin.PluginUniqueIdentifier(pluginUniqueIdentifier)).First(ctx)
	if err != nil {
		return nil, err
	}
	declarationMap, installationMap, installTasksMap, err := p.fetchRelatedData(ctx, []string{pluginUniqueIdentifier})
	if err != nil {
		return nil, err
	}
	return p.buildPluginAggregation(plugin, declarationMap, installationMap, installTasksMap), nil
}

func parseDeclaration(entDecl *ent.PluginDeclaration) (*plugin_entities.PluginDeclaration, error) {
	decl := plugin_entities.PluginDeclaration{}
	if err := json.Unmarshal([]byte(entDecl.Declaration), &decl); err != nil {
		return nil, err
	}
	return &decl, nil
}

// buildPluginPredicates creates common predicates for plugin queries based on filters
func (p *pluginAggregateUsecase) buildPluginPredicates(category *string, keyword *string) []predicate.Plugin {
	conds := []predicate.Plugin{}
	if category != nil {
		pluginUniqueIdentifiers := p.getPluginUniqueIdentifiersByCategory(*category)
		conds = append(conds, plugin.PluginUniqueIdentifierIn(pluginUniqueIdentifiers...))
	}
	if keyword != nil {
		conds = append(conds, plugin.PluginUniqueIdentifierContainsFold(*keyword))
	}
	return conds
}

// fetchRelatedData fetches declarations and installations for given plugin unique identifiers
func (p *pluginAggregateUsecase) fetchRelatedData(
	ctx context.Context,
	pluginUniqueIdentifiers []string,
) (
	map[string]*ent.PluginDeclaration,
	map[string][]*ent.PluginInstallations,
	map[string][]*InstallTask,
	error,
) {
	declarations, err := p.db.PluginDeclaration.Query().Where(plugindeclaration.PluginUniqueIdentifierIn(pluginUniqueIdentifiers...)).All(ctx)
	if err != nil {
		return nil, nil, nil, err
	}

	installations, err := p.db.PluginInstallations.Query().Where(plugininstallations.PluginUniqueIdentifierIn(pluginUniqueIdentifiers...)).All(ctx)
	if err != nil {
		return nil, nil, nil, err
	}

	declarationMap := make(map[string]*ent.PluginDeclaration)
	for _, declaration := range declarations {
		declarationMap[declaration.PluginUniqueIdentifier] = declaration
	}

	installationMap := make(map[string][]*ent.PluginInstallations)
	globalReferences, err := p.globalReferenceRepo.GetByPluginUniqueIdentifiers(ctx, pluginUniqueIdentifiers)
	if err != nil {
		return nil, nil, nil, errors.Wrap(err, "failed to get global references")
	}
	for _, installation := range installations {
		globalReference, ok := globalReferences[installation.PluginUniqueIdentifier]
		if ok && globalReference.GlobalTenantId == installation.TenantID.String() {
			continue
		}
		installationMap[installation.PluginUniqueIdentifier] = append(installationMap[installation.PluginUniqueIdentifier], installation)
	}

	installTasks, err := p.db.InstallTasks.Query().
		Where(installtasks.StatusNotIn(StatusFailed, StatusSuccess)).
		All(ctx)
	if err != nil {
		return nil, nil, nil, err
	}

	installTasksMap := make(map[string][]*InstallTask)
	for _, installTaskEntity := range installTasks {
		installTask := convertInstallTask(installTaskEntity)
		for _, plg := range installTask.Plugins {
			installTasksMap[plg.PluginUniqueIdentifier] =
				append(installTasksMap[plg.PluginUniqueIdentifier], installTask)
		}
	}

	return declarationMap, installationMap, nil, nil
}

// extractPluginUniqueIdentifiers extracts unique identifiers from a list of plugins
func (p *pluginAggregateUsecase) extractPluginUniqueIdentifiers(plugins []*ent.Plugin) []string {
	pluginUniqueIdentifiers := make([]string, len(plugins))
	for i, plugin := range plugins {
		pluginUniqueIdentifiers[i] = plugin.PluginUniqueIdentifier
	}
	return pluginUniqueIdentifiers
}

// buildPluginAggregation creates a PluginAggregation from plugin entity and related data
func (p *pluginAggregateUsecase) buildPluginAggregation(
	plugin *ent.Plugin,
	declarationMap map[string]*ent.PluginDeclaration,
	installationMap map[string][]*ent.PluginInstallations,
	installTasksMap map[string][]*InstallTask,
) *PluginAggregation {
	pluginUniqueIdentifier := plugin_entities.PluginUniqueIdentifier(plugin.PluginUniqueIdentifier)
	declaration := declarationMap[plugin.PluginUniqueIdentifier]
	installation := installationMap[plugin.PluginUniqueIdentifier]

	installations := make([]*Installation, len(installation))
	for j, installation := range installation {
		installations[j] = &Installation{
			TenantId:               installation.TenantID.String(),
			Source:                 installation.Source,
			Id:                     installation.ID.String(),
			PluginUniqueIdentifier: installation.PluginUniqueIdentifier,
		}
	}

	var bizDeclaration *Declaration = &Declaration{}
	if declaration != nil {
		declarationParsed, err := parseDeclaration(declaration)
		if err == nil {
			bizDeclaration = &Declaration{
				Icon:     declarationParsed.Icon,
				IconDark: declarationParsed.IconDark,
				Category: string(declarationParsed.Category()),
				Name:     declarationParsed.Name,
				Label: map[string]string{
					"en_US":   declarationParsed.Label.EnUS,
					"zh_Hans": declarationParsed.Label.ZhHans,
					"pt_BR":   declarationParsed.Label.PtBr,
					"ja_JP":   declarationParsed.Label.JaJp,
				},
			}
		} else {
			p.logger.Error("failed to parse declaration", "error", err)
		}
	}
	source := string(types.PluginSourceMarketplace)
	if plugin.Source != "" {
		source = plugin.Source
	}
	installTasksInProgress := make([]*InstallTask, len(installTasksMap))
	installTasks := installTasksMap[plugin.PluginUniqueIdentifier]
	for _, installTask := range installTasks {
		installTasksInProgress = append(installTasksInProgress, installTask)
	}
	return &PluginAggregation{
		PluginUniqueIdentifier: plugin.PluginUniqueIdentifier,
		PluginID:               plugin.PluginID,
		Type:                   plugin.PluginID,
		Version:                pluginUniqueIdentifier.Version().String(),
		Checksum:               pluginUniqueIdentifier.Checksum(),
		Installations:          installations,
		Declaration:            bizDeclaration,
		Source:                 source,
		InstallTasksInProgress: installTasksInProgress,
	}
}

// ListPlugins implements biz.PluginAggregationUsecase.
func (p *pluginAggregateUsecase) ListPluginAggregations(
	ctx context.Context,
	category *string,
	keyword *string,
	limit int,
	offset int,
) ([]*PluginAggregation, int, error) {
	conds := p.buildPluginPredicates(category, keyword)
	plugins, err := p.db.Plugin.
		Query().
		Where(conds...).
		Offset(offset).
		Limit(limit).
		Order(ent.Desc(plugin.FieldPluginID)).
		All(ctx)

	if err != nil {
		return nil, 0, err
	}

	total, err := p.db.Plugin.Query().Where(conds...).Count(ctx)
	if err != nil {
		return nil, 0, err
	}

	pluginUniqueIdentifiers := p.extractPluginUniqueIdentifiers(plugins)

	declarationMap, installationMap, installTasksMap, err := p.fetchRelatedData(ctx, pluginUniqueIdentifiers)
	if err != nil {
		return nil, 0, err
	}

	// assemble and data conversions
	pluginAggregations := make([]*PluginAggregation, 0, len(plugins))
	for _, plugin := range plugins {
		aggregation := p.buildPluginAggregation(plugin, declarationMap, installationMap, installTasksMap)
		if aggregation != nil {
			pluginAggregations = append(pluginAggregations, aggregation)
		}
	}

	return pluginAggregations, total, nil
}

// ListPluginTypes implements biz.PluginAggregationUsecase.
func (p *pluginAggregateUsecase) ListPluginTypes(
	ctx context.Context, category *string, keyword *string, limit int, offset int,
) ([]*PluginType, int, error) {
	conds := p.buildPluginPredicates(category, keyword)

	// Get total count of distinct plugin IDs using aggregation
	var totalCountResult []struct {
		PluginID string `json:"plugin_id"`
		Count    int    `json:"count"`
	}
	err := p.db.Plugin.
		Query().
		Where(conds...).
		GroupBy(plugin.FieldPluginID).
		Aggregate(ent.Count()).
		Scan(ctx, &totalCountResult)
	if err != nil {
		return nil, 0, err
	}
	totalCount := len(totalCountResult)

	// Get distinct plugin IDs using GroupBy (without pagination first)
	pluginIDs, err := p.db.Plugin.
		Query().
		Where(conds...).
		GroupBy(plugin.FieldPluginID).
		Strings(ctx)
	if err != nil {
		return nil, 0, err
	}

	// Sort plugin IDs in descending order (simulating ORDER BY DESC)
	sort.Sort(sort.Reverse(sort.StringSlice(pluginIDs)))

	// Apply pagination to plugin IDs
	startIdx := offset
	endIdx := offset + limit
	if startIdx >= len(pluginIDs) {
		return []*PluginType{}, totalCount, nil
	}
	if endIdx > len(pluginIDs) {
		endIdx = len(pluginIDs)
	}

	paginatedPluginIDs := pluginIDs[startIdx:endIdx]

	if len(paginatedPluginIDs) == 0 {
		return []*PluginType{}, totalCount, nil
	}

	// Get all plugins for these plugin IDs
	plugins, err := p.db.Plugin.
		Query().
		Where(plugin.PluginIDIn(paginatedPluginIDs...)).
		Order(ent.Desc(plugin.FieldPluginUniqueIdentifier)).
		All(ctx)

	if err != nil {
		return nil, 0, err
	}

	// Get plugin unique identifiers for fetching related data
	pluginUniqueIdentifiers := p.extractPluginUniqueIdentifiers(plugins)

	declarationMap, installationMap, installTasksMap, err := p.fetchRelatedData(ctx, pluginUniqueIdentifiers)
	if err != nil {
		return nil, 0, err
	}

	pluginTypeMap := make(map[string][]*PluginAggregation)
	for _, plugin := range plugins {
		aggregation := p.buildPluginAggregation(plugin, declarationMap, installationMap, installTasksMap)
		if aggregation != nil {
			pluginTypeMap[plugin.PluginID] = append(pluginTypeMap[plugin.PluginID], aggregation)
		}
	}

	pluginTypes := make([]*PluginType, 0, len(paginatedPluginIDs))
	for _, pluginID := range paginatedPluginIDs {
		if pluginAggregations, exists := pluginTypeMap[pluginID]; exists {
			pluginTypes = append(pluginTypes, &PluginType{
				PluginID: pluginID,
				Plugins:  pluginAggregations,
			})
		}
	}

	return pluginTypes, totalCount, nil
}

func NewPluginAggregateUsecase(
	enterpriseClient data.EnterpriseClient,
	client data.PluginClient,
	logger *slog.Logger,
	globalReferenceRepo PluginGlobalReferenceRepository,
) PluginAggregationUsecase {
	return &pluginAggregateUsecase{
		db:                  client,
		logger:              logger,
		globalReferenceRepo: globalReferenceRepo,
		categoryIndex:       &map[string][]string{},
	}
}
