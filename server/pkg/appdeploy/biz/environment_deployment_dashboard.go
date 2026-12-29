package biz

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

type EnvironmentDeploymentNames struct {
	WorkspaceByID map[uuid.UUID]string
	AppByID       map[uuid.UUID]string
}

type SourceVersionBacklogRepo interface {
	CountNewerPublished(ctx context.Context, sourceVersionIDs []uuid.UUID) (map[uuid.UUID]int32, error)
}

// RecentActivityWindow is what "recent" means everywhere the console reports
// activity, so a deployed app's call count and its environment's cover the same
// stretch of time.
const RecentActivityWindow = 24 * time.Hour

type EnvironmentDeployedAppQuery struct {
	WorkspaceIDs  []uuid.UUID
	AppIDs        []uuid.UUID
	RuntimeStates []appdeploy.InstanceState
	Search        string
	SortBy        EnvironmentDeployedAppSortBy
	SortOrder     EnvironmentDeployedAppSortOrder
	Page          pagination.PageOption
}

type EnvironmentDeployedAppSortBy string

const (
	EnvironmentDeployedAppSortByRecentInvocationCount EnvironmentDeployedAppSortBy = "recent_invocation_count"
	EnvironmentDeployedAppSortByCPU                   EnvironmentDeployedAppSortBy = "cpu"
)

type EnvironmentDeployedAppSortOrder string

const (
	EnvironmentDeployedAppSortOrderAscending  EnvironmentDeployedAppSortOrder = "ascending"
	EnvironmentDeployedAppSortOrderDescending EnvironmentDeployedAppSortOrder = "descending"
)

type EnvironmentDeployedApp struct {
	Deployment       *Deployment
	RuntimeState     appdeploy.InstanceState
	WorkspaceName    string
	AppName          string
	ServingRevision  *DeploymentRevision
	ServingOperation *DeploymentOperation
	LatestOperation  *DeploymentOperation
	DeployedAt       *time.Time
	// OccupiesPool mirrors the predicate the pool sum uses. RuntimeState cannot
	// stand in for it: a failed row may still be serving the revision it had before.
	OccupiesPool          bool
	RecentInvocationCount int64
	// VersionsBehind is nil when the serving version cannot be placed against
	// its app's history, which is not the same as being up to date.
	VersionsBehind *int32
}

type EnvironmentDeployedAppWorkspace struct {
	ID   uuid.UUID
	Name string
}

type EnvironmentDeployedAppPage struct {
	Apps       []*EnvironmentDeployedApp
	Workspaces []EnvironmentDeployedAppWorkspace
	Total      int
}

type EnvironmentDeploymentDashboardUsecase struct {
	states      *DeploymentStateQueryUsecase
	instances   *InstanceStateResolver
	deployments DeploymentRepo
	logs        AppRunnerLogRepo
	backlog     SourceVersionBacklogRepo
}

func NewEnvironmentDeploymentDashboardUsecase(
	states *DeploymentStateQueryUsecase,
	instances *InstanceStateResolver,
	deployments DeploymentRepo,
	logs AppRunnerLogRepo,
	backlog SourceVersionBacklogRepo,
) *EnvironmentDeploymentDashboardUsecase {
	return &EnvironmentDeploymentDashboardUsecase{
		states:      states,
		instances:   instances,
		deployments: deployments,
		logs:        logs,
		backlog:     backlog,
	}
}

func (uc *EnvironmentDeploymentDashboardUsecase) List(
	ctx context.Context,
	environment *Environment,
	query EnvironmentDeployedAppQuery,
) (EnvironmentDeployedAppPage, error) {
	states, err := uc.states.ListByEnvironment(ctx, environment.ID)
	if err != nil {
		return EnvironmentDeployedAppPage{}, err
	}
	instanceStates, err := uc.instances.Resolve(ctx, states, []*Environment{environment})
	if err != nil {
		return EnvironmentDeployedAppPage{}, err
	}
	workspaceIDs := make([]uuid.UUID, 0, len(states))
	appIDs := make([]uuid.UUID, 0, len(states))
	for _, state := range states {
		workspaceIDs = append(workspaceIDs, state.Deployment.TenantID)
		appIDs = append(appIDs, state.Deployment.AppID)
	}
	names, err := uc.deployments.Names(ctx, workspaceIDs, appIDs)
	if err != nil {
		return EnvironmentDeployedAppPage{}, err
	}
	items := buildEnvironmentDeployedApps(states, names, instanceStates)
	workspaces := environmentDeployedAppWorkspaces(items)
	items = filterEnvironmentDeployedApps(items, query)
	if query.SortBy == EnvironmentDeployedAppSortByRecentInvocationCount {
		if err := uc.readRecentInvocations(ctx, environment.ID, items); err != nil {
			return EnvironmentDeployedAppPage{}, err
		}
	}
	sortEnvironmentDeployedApps(items, query.SortBy, query.SortOrder)
	total := len(items)
	page := pagination.NormalizePageOption(query.Page, 20)
	start, end := pagination.SliceWindow(page.PageNumber, page.ResultPerPage, int64(total))
	shown := items[start:end]
	if query.SortBy != EnvironmentDeployedAppSortByRecentInvocationCount {
		if err := uc.readRecentInvocations(ctx, environment.ID, shown); err != nil {
			return EnvironmentDeployedAppPage{}, err
		}
	}
	if err := uc.readVersionBacklog(ctx, shown); err != nil {
		return EnvironmentDeployedAppPage{}, err
	}
	return EnvironmentDeployedAppPage{
		Apps:       shown,
		Workspaces: workspaces,
		Total:      total,
	}, nil
}

func (uc *EnvironmentDeploymentDashboardUsecase) readRecentInvocations(
	ctx context.Context,
	environmentID uuid.UUID,
	items []*EnvironmentDeployedApp,
) error {
	if len(items) == 0 {
		return nil
	}
	now := timeNow()
	deploymentIDs := make([]string, 0, len(items))
	for _, item := range items {
		deploymentIDs = append(deploymentIDs, item.Deployment.ID.String())
	}
	invocations, err := uc.logs.CountByDeployment(ctx, AppRunnerLogSelector{
		Scope:           AppRunnerLogScopeManaged,
		EnvironmentIDIn: []string{environmentID.String()},
		DeploymentIDIn:  deploymentIDs,
		Since:           now.Add(-RecentActivityWindow),
		Until:           now,
	})
	if err != nil {
		return fmt.Errorf("environment deployed apps: count recent invocations: %w", err)
	}
	for _, item := range items {
		item.RecentInvocationCount = invocations[item.Deployment.ID.String()]
	}
	return nil
}

func (uc *EnvironmentDeploymentDashboardUsecase) readVersionBacklog(
	ctx context.Context,
	items []*EnvironmentDeployedApp,
) error {
	if len(items) == 0 {
		return nil
	}
	behind, err := uc.backlog.CountNewerPublished(ctx, servingSourceVersionIDs(items))
	if err != nil {
		return fmt.Errorf("environment deployed apps: count newer versions: %w", err)
	}
	for _, item := range items {
		sourceVersionID, ok := servingSourceVersionID(item)
		if !ok {
			continue
		}
		if count, found := behind[sourceVersionID]; found {
			item.VersionsBehind = &count
		}
	}
	return nil
}

func sortEnvironmentDeployedApps(
	items []*EnvironmentDeployedApp,
	sortBy EnvironmentDeployedAppSortBy,
	sortOrder EnvironmentDeployedAppSortOrder,
) {
	slices.SortStableFunc(items, func(a, b *EnvironmentDeployedApp) int {
		var compared int
		switch sortBy {
		case EnvironmentDeployedAppSortByRecentInvocationCount:
			compared = cmp.Compare(a.RecentInvocationCount, b.RecentInvocationCount)
		case EnvironmentDeployedAppSortByCPU:
			compared = cmp.Compare(a.Deployment.IsolatedCPU, b.Deployment.IsolatedCPU)
		}
		if sortOrder == EnvironmentDeployedAppSortOrderDescending {
			compared = -compared
		}
		if compared != 0 {
			return compared
		}
		if byName := strings.Compare(strings.ToLower(a.AppName), strings.ToLower(b.AppName)); byName != 0 {
			return byName
		}
		return strings.Compare(a.Deployment.AppID.String(), b.Deployment.AppID.String())
	})
}

func servingSourceVersionID(item *EnvironmentDeployedApp) (uuid.UUID, bool) {
	if item.ServingRevision == nil || item.ServingRevision.IsUndeploy() {
		return uuid.Nil, false
	}
	return item.ServingRevision.Target.SourceVersionID, true
}

func servingSourceVersionIDs(items []*EnvironmentDeployedApp) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		if id, ok := servingSourceVersionID(item); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

func buildEnvironmentDeployedApps(
	states []DeploymentState,
	names EnvironmentDeploymentNames,
	instanceStates map[uuid.UUID]appdeploy.InstanceState,
) []*EnvironmentDeployedApp {
	items := make([]*EnvironmentDeployedApp, 0, len(states))
	for _, state := range states {
		runtimeState := instanceStates[state.Deployment.ID]
		if runtimeState == appdeploy.InstanceStateUndeployed {
			continue
		}
		item := &EnvironmentDeployedApp{
			Deployment:      state.Deployment,
			OccupiesPool:    state.Deployment.OccupiesPool(),
			RuntimeState:    runtimeState,
			WorkspaceName:   names.WorkspaceByID[state.Deployment.TenantID],
			AppName:         names.AppByID[state.Deployment.AppID],
			LatestOperation: state.LatestOperation,
		}
		if state.ServingRevision != nil {
			item.ServingRevision = state.ServingRevision
			item.ServingOperation = state.ServingOperation
			item.DeployedAt = state.ServingRevision.FinalizedAt
		}
		if item.AppName == "" && state.LatestOperation != nil {
			item.AppName = state.LatestOperation.AppName
		}
		if item.WorkspaceName == "" && state.LatestOperation != nil {
			item.WorkspaceName = state.LatestOperation.TenantName
		}
		items = append(items, item)
	}
	return items
}

func environmentDeployedAppWorkspaces(items []*EnvironmentDeployedApp) []EnvironmentDeployedAppWorkspace {
	byID := make(map[uuid.UUID]string, len(items))
	for _, item := range items {
		byID[item.Deployment.TenantID] = item.WorkspaceName
	}
	workspaces := make([]EnvironmentDeployedAppWorkspace, 0, len(byID))
	for id, name := range byID {
		workspaces = append(workspaces, EnvironmentDeployedAppWorkspace{ID: id, Name: name})
	}
	slices.SortFunc(workspaces, func(a, b EnvironmentDeployedAppWorkspace) int {
		if byName := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); byName != 0 {
			return byName
		}
		return bytes.Compare(a.ID[:], b.ID[:])
	})
	return workspaces
}

func filterEnvironmentDeployedApps(
	items []*EnvironmentDeployedApp,
	query EnvironmentDeployedAppQuery,
) []*EnvironmentDeployedApp {
	workspaceSet := make(map[uuid.UUID]struct{}, len(query.WorkspaceIDs))
	for _, id := range query.WorkspaceIDs {
		workspaceSet[id] = struct{}{}
	}
	appSet := make(map[uuid.UUID]struct{}, len(query.AppIDs))
	for _, id := range query.AppIDs {
		appSet[id] = struct{}{}
	}
	runtimeStateSet := make(map[appdeploy.InstanceState]struct{}, len(query.RuntimeStates))
	for _, runtimeState := range query.RuntimeStates {
		runtimeStateSet[runtimeState] = struct{}{}
	}
	search := strings.ToLower(strings.TrimSpace(query.Search))
	filtered := make([]*EnvironmentDeployedApp, 0, len(items))
	for _, item := range items {
		if len(workspaceSet) > 0 {
			if _, ok := workspaceSet[item.Deployment.TenantID]; !ok {
				continue
			}
		}
		if len(appSet) > 0 {
			if _, ok := appSet[item.Deployment.AppID]; !ok {
				continue
			}
		}
		if len(runtimeStateSet) > 0 {
			if _, ok := runtimeStateSet[item.RuntimeState]; !ok {
				continue
			}
		}
		if search != "" && !strings.Contains(strings.ToLower(item.AppName), search) {
			continue
		}
		filtered = append(filtered, item)
	}
	return filtered
}

// PoolUsage answers a page of environments at once.
func (uc *EnvironmentDeploymentDashboardUsecase) PoolUsage(
	ctx context.Context,
	environmentIDs []uuid.UUID,
) (map[uuid.UUID]EnvironmentPoolUsage, error) {
	return uc.deployments.PoolUsageByEnvironment(ctx, environmentIDs)
}

// PoolComposition describes what fills one environment's pool: the largest few
// apps by name, and the remainder as one figure.
//
// The totals come from the same aggregate the environment list uses, so the bar
// and the row can never disagree, and only the named few are read as rows. It
// counts every occupying deployment rather than the page the apps table is
// showing, because the bar describes the environment and must not move when
// that table is filtered or paged.
func (uc *EnvironmentDeploymentDashboardUsecase) PoolComposition(
	ctx context.Context,
	environmentID uuid.UUID,
	named int,
) (EnvironmentPoolComposition, error) {
	usage, err := uc.deployments.PoolUsageByEnvironment(ctx, []uuid.UUID{environmentID})
	if err != nil {
		return EnvironmentPoolComposition{}, err
	}
	composition := EnvironmentPoolComposition{EnvironmentPoolUsage: usage[environmentID]}
	shares, err := uc.deployments.ListLargestPoolShares(ctx, environmentID, named)
	if err != nil {
		return EnvironmentPoolComposition{}, err
	}
	appIDs := make([]uuid.UUID, 0, len(shares))
	var namedCPU appdeploy.MilliCPU
	for _, share := range shares {
		appIDs = append(appIDs, share.AppID)
		namedCPU += share.IsolatedCPU
	}
	names, err := uc.deployments.Names(ctx, nil, appIDs)
	if err != nil {
		return EnvironmentPoolComposition{}, err
	}
	for i := range shares {
		shares[i].AppName = names.AppByID[shares[i].AppID]
	}
	// The totals and the named shares are two reads, so a deployment that starts
	// occupying between them can make the remainder negative. Clamping is enough:
	// no snapshot transaction; the bar tolerates a stale read.
	composition.TopApps = shares
	composition.OtherCPU = max(0, composition.OccupiedCPU-namedCPU)
	composition.OtherAppCount = max(0, composition.AppCount-len(shares))
	return composition, nil
}
