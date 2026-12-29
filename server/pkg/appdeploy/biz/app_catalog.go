package biz

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
)

const appCatalogDefaultPageSize = 20

// The largest page Dify's inner API hands out.
const appCatalogSourceMaxPageSize = 100

type AppCatalogQuery struct {
	Search       string
	WorkspaceIDs []uuid.UUID
	Modes        []string
	Statuses     []AppDeploymentStatus
	SortBy       AppCatalogSortBy
	SortOrder    AppCatalogSortOrder
	Page         pagination.PageOption
}

type AppCatalogSortBy string

const (
	AppCatalogSortByName        AppCatalogSortBy = "name"
	AppCatalogSortByCreatedAt   AppCatalogSortBy = "created_at"
	AppCatalogSortByInvocations AppCatalogSortBy = "invocations"
)

type AppCatalogSortOrder string

const (
	AppCatalogSortOrderAscending  AppCatalogSortOrder = "ascending"
	AppCatalogSortOrderDescending AppCatalogSortOrder = "descending"
)

// These go empty when the records are gone; a lookup that could not run fails
// the whole listing instead.
type AppCatalogItem struct {
	AppID          uuid.UUID
	Name           string
	Mode           string
	IconType       string
	Icon           string
	IconBackground string
	WorkspaceID    uuid.UUID
	WorkspaceName  string
	Creator        *AppCatalogCreator
	CreatedAt      time.Time
	Environments   []AppCatalogEnvironment
	Invocations    *AppCatalogInvocations
}

type AppCatalogEnvironment struct {
	Environment *Environment
	Status      AppDeploymentStatus
	state       *DeploymentState
}

func (e AppCatalogEnvironment) BuiltIn() bool { return e.Environment == nil }

type AppCatalogCreator struct {
	ID    uuid.UUID
	Name  string
	Email string
}

type AppCatalogPage struct {
	Items          []*AppCatalogItem
	Total          int32
	InvocationsErr error
}

type appCatalogDeploymentReader interface {
	ListByApps(ctx context.Context, tenantIDs, appIDs []uuid.UUID) ([]DeploymentState, error)
	ListAll(ctx context.Context) ([]DeploymentState, error)
}

type appCatalogEnvironmentReader interface {
	List(ctx context.Context, filter ListEnvironmentsFilter) ([]*Environment, error)
}

type appCatalogVersionReader interface {
	ListByApp(ctx context.Context, tenantID, appID uuid.UUID) ([]*workflow.DifyWorkflow, error)
}

type appCatalogWebAppSettingReader interface {
	ListByApp(ctx context.Context, tenantID, appID uuid.UUID) ([]*EnvironmentWebAppSetting, error)
}

type appCatalogAPISettingReader interface {
	ListByApp(ctx context.Context, tenantID, appID uuid.UUID) ([]*EnvironmentAPISetting, error)
}

type appCatalogInvocationReader interface {
	ManagedAppInvocations(ctx context.Context, query AppInvocationQuery) (AppInvocations, error)
	ManagedAppActivity(ctx context.Context, appID uuid.UUID) (AppActivity, error)
}

type appCatalogInstanceResolver interface {
	Resolve(ctx context.Context, states []DeploymentState, environments []*Environment) (map[uuid.UUID]appdeploy.InstanceState, error)
}

// Paged from Dify's app list rather than the deployment ledger, which has no
// row at all for an app that was never deployed.
type AppCatalogUsecase struct {
	source       AppCatalogSource
	deployments  appCatalogDeploymentReader
	environments appCatalogEnvironmentReader
	instances    appCatalogInstanceResolver
	versions     appCatalogVersionReader
	webApps      appCatalogWebAppSettingReader
	apis         appCatalogAPISettingReader
	invocations  appCatalogInvocationReader
}

func NewAppCatalogUsecase(
	source AppCatalogSource,
	deployments *DeploymentStateQueryUsecase,
	environments *EnvironmentQueryUsecase,
	instances *InstanceStateResolver,
	versions workflow.WorkflowUsecase,
	webApps *EnvironmentWebAppSettingUsecase,
	apis *EnvironmentAPISettingUsecase,
	invocations *AppRunnerLogUsecase,
) *AppCatalogUsecase {
	return &AppCatalogUsecase{
		source:       source,
		deployments:  deployments,
		environments: environments,
		instances:    instances,
		versions:     versions,
		webApps:      webApps,
		apis:         apis,
		invocations:  invocations,
	}
}

// Statuses match an app when any of its environments reads one of them; None
// matches an app that no environment runs.
func (uc *AppCatalogUsecase) List(
	ctx context.Context,
	query AppCatalogQuery,
) (AppCatalogPage, error) {
	sourceQuery := AppCatalogSourceQuery{
		Search:       query.Search,
		WorkspaceIDs: query.WorkspaceIDs,
		Modes:        query.Modes,
		SortBy:       appCatalogSourceSortBy(query.SortBy),
		SortOrder:    appCatalogSourceSortOrder(query.SortOrder),
		Page:         pagination.NormalizePageOption(query.Page, appCatalogDefaultPageSize),
	}
	if len(query.Statuses) == 0 && query.SortBy != AppCatalogSortByInvocations {
		return uc.listPage(ctx, sourceQuery)
	}
	return uc.listClassified(ctx, query, sourceQuery)
}

func (uc *AppCatalogUsecase) listPage(ctx context.Context, sourceQuery AppCatalogSourceQuery) (AppCatalogPage, error) {
	page, err := uc.source.List(ctx, sourceQuery)
	if err != nil {
		return AppCatalogPage{}, fmt.Errorf("app catalog: list apps: %w", err)
	}
	deployed, err := uc.readDeployments(ctx, page.Rows)
	if err != nil {
		return AppCatalogPage{}, err
	}
	items := appCatalogItems(page.Rows, deployed)
	var invocationsErr error
	if len(page.Rows) > 0 {
		appIDs := distinctIDs(page.Rows, func(row *AppCatalogRow) uuid.UUID { return row.ID })
		var invocations AppInvocations
		if invocations, invocationsErr = uc.invocations.ManagedAppInvocations(ctx, AppInvocationQuery{AppIDs: appIDs}); invocationsErr == nil {
			invocationsErr = uc.attachInvocations(ctx, items, withBuiltInInvocations(invocations, page.Rows))
		}
	}
	return AppCatalogPage{Items: items, Total: page.Total, InvocationsErr: invocationsErr}, nil
}

// The ledger sits in another system, so a status filter or an invocation
// ranking can only page once every matching app is classified.
func (uc *AppCatalogUsecase) listClassified(
	ctx context.Context,
	query AppCatalogQuery,
	sourceQuery AppCatalogSourceQuery,
) (AppCatalogPage, error) {
	byInvocations := query.SortBy == AppCatalogSortByInvocations
	if byInvocations {
		// Also the order a failed ranking falls back to.
		sourceQuery.SortBy, sourceQuery.SortOrder = AppCatalogSortByCreatedAt, AppCatalogSortOrderDescending
	}
	rows, err := uc.listAll(ctx, sourceQuery)
	if err != nil {
		return AppCatalogPage{}, err
	}
	states, err := uc.deployments.ListAll(ctx)
	if err != nil {
		return AppCatalogPage{}, fmt.Errorf("app catalog: read deployments: %w", err)
	}
	deployed, err := uc.classify(ctx, states)
	if err != nil {
		return AppCatalogPage{}, err
	}
	if len(query.Statuses) > 0 {
		rows = appCatalogMatchingStatuses(rows, query.Statuses, deployed)
	}

	var invocations AppInvocations
	var invocationsErr error
	if byInvocations {
		invocations, invocationsErr = uc.invocations.ManagedAppInvocations(ctx, AppInvocationQuery{WorkspaceIDs: query.WorkspaceIDs})
		if invocationsErr == nil {
			invocations = withBuiltInInvocations(invocations, rows)
			rows = rankAppsByInvocations(rows, deployed, invocations, query.SortOrder)
		}
	}
	total := len(rows)
	start := min(pagination.CalcOffset(sourceQuery.Page.PageNumber, sourceQuery.Page.ResultPerPage), total)
	rows = rows[start:min(start+int(sourceQuery.Page.ResultPerPage), total)]
	items := appCatalogItems(rows, deployed)
	if !byInvocations && len(rows) > 0 {
		appIDs := distinctIDs(rows, func(row *AppCatalogRow) uuid.UUID { return row.ID })
		if invocations, invocationsErr = uc.invocations.ManagedAppInvocations(ctx, AppInvocationQuery{AppIDs: appIDs}); invocationsErr == nil {
			invocations = withBuiltInInvocations(invocations, rows)
		}
	}
	if invocationsErr == nil {
		invocationsErr = uc.attachInvocations(ctx, items, invocations)
	}
	return AppCatalogPage{Items: items, Total: int32(total), InvocationsErr: invocationsErr}, nil
}

func (uc *AppCatalogUsecase) listAll(ctx context.Context, query AppCatalogSourceQuery) ([]*AppCatalogRow, error) {
	var rows []*AppCatalogRow
	query.Page = pagination.PageOption{PageNumber: 1, ResultPerPage: appCatalogSourceMaxPageSize}
	for {
		page, err := uc.source.List(ctx, query)
		if err != nil {
			return nil, fmt.Errorf("app catalog: list apps: %w", err)
		}
		rows = append(rows, page.Rows...)
		if len(page.Rows) < appCatalogSourceMaxPageSize || len(rows) >= int(page.Total) {
			return rows, nil
		}
		query.Page.PageNumber++
	}
}

func appCatalogItems(rows []*AppCatalogRow, deployed map[uuid.UUID][]AppCatalogEnvironment) []*AppCatalogItem {
	items := make([]*AppCatalogItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, &AppCatalogItem{
			AppID:          row.ID,
			Name:           row.Name,
			Mode:           row.Mode,
			IconType:       row.IconType,
			Icon:           row.Icon,
			IconBackground: row.IconBackground,
			WorkspaceID:    row.WorkspaceID,
			WorkspaceName:  row.WorkspaceName,
			Creator:        row.Creator,
			CreatedAt:      row.CreatedAt,
			Environments:   appCatalogEnvironments(row, deployed[row.ID]),
		})
	}
	return items
}

func appCatalogMatchingStatuses(
	rows []*AppCatalogRow,
	statuses []AppDeploymentStatus,
	deployed map[uuid.UUID][]AppCatalogEnvironment,
) []*AppCatalogRow {
	wanted := make(map[AppDeploymentStatus]bool, len(statuses))
	for _, status := range statuses {
		wanted[status] = true
	}
	return slices.DeleteFunc(slices.Clone(rows), func(row *AppCatalogRow) bool {
		return !appCatalogMatchesStatus(row, wanted, deployed[row.ID])
	})
}

func appCatalogMatchesStatus(
	row *AppCatalogRow,
	wanted map[AppDeploymentStatus]bool,
	deployed []AppCatalogEnvironment,
) bool {
	if row.BuiltIn.Published {
		if wanted[AppDeploymentStatusRunning] {
			return true
		}
	} else if wanted[AppDeploymentStatusNone] && len(deployed) == 0 {
		return true
	}
	return slices.ContainsFunc(deployed, func(environment AppCatalogEnvironment) bool {
		return wanted[environment.Status]
	})
}

func (uc *AppCatalogUsecase) readDeployments(
	ctx context.Context,
	rows []*AppCatalogRow,
) (map[uuid.UUID][]AppCatalogEnvironment, error) {
	appIDs := distinctIDs(rows, func(row *AppCatalogRow) uuid.UUID { return row.ID })
	if len(appIDs) == 0 {
		return nil, nil
	}
	tenantIDs := distinctIDs(rows, func(row *AppCatalogRow) uuid.UUID { return row.WorkspaceID })
	states, err := uc.deployments.ListByApps(ctx, tenantIDs, appIDs)
	if err != nil {
		return nil, fmt.Errorf("app catalog: read deployments: %w", err)
	}
	return uc.classify(ctx, ownedDeployments(rows, states))
}

// ListByApps matches every asked tenant against every asked app, so it also returns foreign pairings.
func ownedDeployments(rows []*AppCatalogRow, states []DeploymentState) []DeploymentState {
	tenantOf := make(map[uuid.UUID]uuid.UUID, len(rows))
	for _, row := range rows {
		tenantOf[row.ID] = row.WorkspaceID
	}
	owned := make([]DeploymentState, 0, len(states))
	for _, state := range states {
		if tenantOf[state.Deployment.AppID] == state.Deployment.TenantID {
			owned = append(owned, state)
		}
	}
	return owned
}

func (uc *AppCatalogUsecase) classify(
	ctx context.Context,
	states []DeploymentState,
) (map[uuid.UUID][]AppCatalogEnvironment, error) {
	if len(states) == 0 {
		return nil, nil
	}
	environments, err := uc.environments.List(ctx, ListEnvironmentsFilter{ExcludeDeleting: true})
	if err != nil {
		return nil, fmt.Errorf("app catalog: read environments: %w", err)
	}
	instanceStates, err := uc.instances.Resolve(ctx, states, environments)
	if err != nil {
		return nil, fmt.Errorf("app catalog: resolve instance states: %w", err)
	}
	environmentsByID := make(map[uuid.UUID]*Environment, len(environments))
	for _, environment := range environments {
		environmentsByID[environment.ID] = environment
	}
	byApp := make(map[uuid.UUID][]AppCatalogEnvironment)
	for _, state := range states {
		environment := environmentsByID[state.Deployment.EnvironmentID]
		if environment == nil {
			continue
		}
		status := ClassifyAppDeployment(instanceStates[state.Deployment.ID], state.LatestOperation)
		if status == AppDeploymentStatusNone {
			continue
		}
		appID := state.Deployment.AppID
		byApp[appID] = append(byApp[appID], AppCatalogEnvironment{Environment: environment, Status: status, state: &state})
	}
	for _, deployed := range byApp {
		slices.SortFunc(deployed, func(a, b AppCatalogEnvironment) int {
			if byTime := a.Environment.CreatedAt.Compare(b.Environment.CreatedAt); byTime != 0 {
				return byTime
			}
			return bytes.Compare(a.Environment.ID[:], b.Environment.ID[:])
		})
	}
	return byApp, nil
}

func appCatalogEnvironments(row *AppCatalogRow, deployed []AppCatalogEnvironment) []AppCatalogEnvironment {
	status := ClassifyBuiltInDeployment(row.BuiltIn.Published)
	if status == AppDeploymentStatusNone {
		return deployed
	}
	return append([]AppCatalogEnvironment{{Status: status}}, deployed...)
}

func distinctIDs(rows []*AppCatalogRow, of func(*AppCatalogRow) uuid.UUID) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(rows))
	seen := make(map[uuid.UUID]bool, len(rows))
	for _, row := range rows {
		id := of(row)
		if id == uuid.Nil || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}

func appCatalogSourceSortBy(sortBy AppCatalogSortBy) AppCatalogSortBy {
	if sortBy == AppCatalogSortByName {
		return AppCatalogSortByName
	}
	return AppCatalogSortByCreatedAt
}

func appCatalogSourceSortOrder(sortOrder AppCatalogSortOrder) AppCatalogSortOrder {
	if sortOrder == AppCatalogSortOrderAscending {
		return AppCatalogSortOrderAscending
	}
	return AppCatalogSortOrderDescending
}
