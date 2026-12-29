package biz

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
)

// fakeCatalogSource holds every app Dify would match, already in Dify's order,
// and pages it the way the inner API does.
type fakeCatalogSource struct {
	rows     []*AppCatalogRow
	err      error
	received []AppCatalogSourceQuery
	detail   *AppCatalogSourceDetail
	getErr   error
	got      []uuid.UUID
}

func (f *fakeCatalogSource) List(_ context.Context, query AppCatalogSourceQuery) (AppCatalogSourcePage, error) {
	f.received = append(f.received, query)
	if f.err != nil {
		return AppCatalogSourcePage{}, f.err
	}
	start := min(pagination.CalcOffset(query.Page.PageNumber, query.Page.ResultPerPage), len(f.rows))
	end := min(start+int(query.Page.ResultPerPage), len(f.rows))
	return AppCatalogSourcePage{Rows: f.rows[start:end], Total: int32(len(f.rows))}, nil
}

func (f *fakeCatalogSource) Get(_ context.Context, appID uuid.UUID) (*AppCatalogSourceDetail, error) {
	f.got = append(f.got, appID)
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.detail == nil {
		return nil, ErrAppNotFound
	}
	return f.detail, nil
}

type fakeInvocationReader struct {
	invocations AppInvocations
	err         error
	received    []AppInvocationQuery
	activity    AppActivity
	activityErr error
}

func (f *fakeInvocationReader) ManagedAppInvocations(_ context.Context, query AppInvocationQuery) (AppInvocations, error) {
	f.received = append(f.received, query)
	return f.invocations, f.err
}

func (f *fakeInvocationReader) ManagedAppActivity(context.Context, uuid.UUID) (AppActivity, error) {
	return f.activity, f.activityErr
}

type fakeWebAppSettingReader struct {
	settings []*EnvironmentWebAppSetting
}

func (f *fakeWebAppSettingReader) ListByApp(context.Context, uuid.UUID, uuid.UUID) ([]*EnvironmentWebAppSetting, error) {
	return f.settings, nil
}

type fakeAPISettingReader struct {
	settings []*EnvironmentAPISetting
}

func (f *fakeAPISettingReader) ListByApp(context.Context, uuid.UUID, uuid.UUID) ([]*EnvironmentAPISetting, error) {
	return f.settings, nil
}

type fakeAppVersionReader struct {
	called   bool
	versions []*workflow.DifyWorkflow
	err      error
}

func (f *fakeAppVersionReader) ListByApp(_ context.Context, _, _ uuid.UUID) ([]*workflow.DifyWorkflow, error) {
	f.called = true
	return f.versions, f.err
}

type fakeAppDeploymentReader struct {
	called    bool
	listedAll bool
	tenantIDs []uuid.UUID
	appIDs    []uuid.UUID
	states    []DeploymentState
	err       error
}

func (f *fakeAppDeploymentReader) ListByApps(
	_ context.Context,
	tenantIDs, appIDs []uuid.UUID,
) ([]DeploymentState, error) {
	f.called = true
	f.tenantIDs = tenantIDs
	f.appIDs = appIDs
	return f.states, f.err
}

func (f *fakeAppDeploymentReader) ListAll(_ context.Context) ([]DeploymentState, error) {
	f.listedAll = true
	return f.states, f.err
}

type fakeAppEnvironmentReader struct {
	called       bool
	received     ListEnvironmentsFilter
	environments []*Environment
	err          error
}

func (f *fakeAppEnvironmentReader) List(_ context.Context, filter ListEnvironmentsFilter) ([]*Environment, error) {
	f.called = true
	f.received = filter
	return f.environments, f.err
}

type fakeInstanceResolver struct {
	states map[uuid.UUID]appdeploy.InstanceState
	err    error
}

func (f *fakeInstanceResolver) Resolve(
	_ context.Context,
	_ []DeploymentState,
	_ []*Environment,
) (map[uuid.UUID]appdeploy.InstanceState, error) {
	return f.states, f.err
}

func newAppCatalogForTest(source *fakeCatalogSource) *AppCatalogUsecase {
	return &AppCatalogUsecase{
		source:       source,
		deployments:  &fakeAppDeploymentReader{},
		environments: &fakeAppEnvironmentReader{},
		instances:    &fakeInstanceResolver{},
		versions:     &fakeAppVersionReader{},
		webApps:      &fakeWebAppSettingReader{},
		apis:         &fakeAPISettingReader{},
		invocations:  &fakeInvocationReader{},
	}
}

type appCatalogLedger struct {
	tenant       uuid.UUID
	deployments  *fakeAppDeploymentReader
	environments *fakeAppEnvironmentReader
	instances    *fakeInstanceResolver
}

func newAppCatalogLedger(environments ...*Environment) *appCatalogLedger {
	return &appCatalogLedger{
		tenant:       uuid.New(),
		deployments:  &fakeAppDeploymentReader{},
		environments: &fakeAppEnvironmentReader{environments: environments},
		instances:    &fakeInstanceResolver{states: map[uuid.UUID]appdeploy.InstanceState{}},
	}
}

func (l *appCatalogLedger) deploy(
	appID uuid.UUID,
	environment *Environment,
	instance appdeploy.InstanceState,
	latest *DeploymentOperation,
) {
	l.record(appID, environment, instance, DeploymentState{LatestOperation: latest})
}

func (l *appCatalogLedger) record(
	appID uuid.UUID,
	environment *Environment,
	instance appdeploy.InstanceState,
	state DeploymentState,
) {
	state.Deployment = &Deployment{
		ID:            uuid.New(),
		TenantID:      l.tenant,
		AppID:         appID,
		EnvironmentID: environment.ID,
	}
	l.deployments.states = append(l.deployments.states, state)
	l.instances.states[state.Deployment.ID] = instance
}

func (l *appCatalogLedger) usecase(source *fakeCatalogSource) *AppCatalogUsecase {
	uc := newAppCatalogForTest(source)
	uc.deployments = l.deployments
	uc.environments = l.environments
	uc.instances = l.instances
	return uc
}

func (l *appCatalogLedger) row(id uuid.UUID, name string, published bool) *AppCatalogRow {
	return &AppCatalogRow{ID: id, WorkspaceID: l.tenant, Name: name, BuiltIn: AppCatalogBuiltInSummary{Published: published}}
}

func catalogEnvironment(name string, createdAt time.Time) *Environment {
	return &Environment{ID: uuid.New(), Name: name, CreatedAt: createdAt}
}

type environmentSummary struct {
	name   string
	status AppDeploymentStatus
}

func summarize(item *AppCatalogItem) []environmentSummary {
	out := make([]environmentSummary, 0, len(item.Environments))
	for _, deployed := range item.Environments {
		name := "built-in"
		if !deployed.BuiltIn() {
			name = deployed.Environment.Name
		}
		out = append(out, environmentSummary{name: name, status: deployed.Status})
	}
	return out
}

func itemNames(page AppCatalogPage) []string {
	names := make([]string, 0, len(page.Items))
	for _, item := range page.Items {
		names = append(names, item.Name)
	}
	return names
}

func TestAppCatalogDefaultsToNewestFirst(t *testing.T) {
	source := &fakeCatalogSource{}
	_, err := newAppCatalogForTest(source).List(t.Context(), AppCatalogQuery{})
	require.NoError(t, err)
	require.Len(t, source.received, 1)
	require.Equal(t, AppCatalogSortByCreatedAt, source.received[0].SortBy)
	require.Equal(t, AppCatalogSortOrderDescending, source.received[0].SortOrder)
	require.Equal(t, pagination.PageOption{PageNumber: 1, ResultPerPage: appCatalogDefaultPageSize}, source.received[0].Page)
}

func TestAppCatalogPassesFiltersAndAnExplicitSortThrough(t *testing.T) {
	source := &fakeCatalogSource{}
	workspaceID := uuid.New()
	_, err := newAppCatalogForTest(source).List(t.Context(), AppCatalogQuery{
		Search:       "bot",
		WorkspaceIDs: []uuid.UUID{workspaceID},
		Modes:        []string{"workflow"},
		SortBy:       AppCatalogSortByName,
		SortOrder:    AppCatalogSortOrderAscending,
		Page:         pagination.PageOption{PageNumber: 3, ResultPerPage: 10},
	})
	require.NoError(t, err)
	require.Equal(t, AppCatalogSourceQuery{
		Search:       "bot",
		WorkspaceIDs: []uuid.UUID{workspaceID},
		Modes:        []string{"workflow"},
		SortBy:       AppCatalogSortByName,
		SortOrder:    AppCatalogSortOrderAscending,
		Page:         pagination.PageOption{PageNumber: 3, ResultPerPage: 10},
	}, source.received[0])
}

func TestAppCatalogTakesWorkspacesAndCreatorsFromDify(t *testing.T) {
	workspaceID := uuid.New()
	creator := &AppCatalogCreator{ID: uuid.New(), Name: "Ada", Email: "ada@example.com"}
	createdAt := time.Date(2026, 5, 4, 3, 2, 1, 0, time.UTC)
	source := &fakeCatalogSource{rows: []*AppCatalogRow{
		{
			ID: uuid.New(), WorkspaceID: workspaceID, WorkspaceName: "Customer Support", Creator: creator,
			Name: "support-bot", Mode: "advanced-chat", CreatedAt: createdAt,
		},
		{ID: uuid.New(), WorkspaceID: workspaceID, Name: "orphan"},
	}}

	page, err := newAppCatalogForTest(source).List(t.Context(), AppCatalogQuery{})
	require.NoError(t, err)
	require.EqualValues(t, 2, page.Total)
	first := page.Items[0]
	require.Equal(t, "Customer Support", first.WorkspaceName)
	require.Equal(t, workspaceID, first.WorkspaceID)
	require.Equal(t, createdAt, first.CreatedAt)
	require.Same(t, creator, first.Creator)
	require.Empty(t, page.Items[1].WorkspaceName)
	require.Nil(t, page.Items[1].Creator, "an absent creator is absent, not an empty name")
}

func TestAppCatalogFailsWhenDifyCannotList(t *testing.T) {
	listFailed := errors.New("connection refused")
	_, err := newAppCatalogForTest(&fakeCatalogSource{err: listFailed}).List(t.Context(), AppCatalogQuery{})
	require.ErrorIs(t, err, listFailed)

	_, err = newAppCatalogForTest(&fakeCatalogSource{err: listFailed}).List(t.Context(), AppCatalogQuery{
		Statuses: []AppDeploymentStatus{AppDeploymentStatusRunning},
	})
	require.ErrorIs(t, err, listFailed)
}

func TestAppCatalogReportsAnEmptyEstateAsAnEmptyPage(t *testing.T) {
	ledger := newAppCatalogLedger()
	invocations := &fakeInvocationReader{}
	uc := ledger.usecase(&fakeCatalogSource{})
	uc.invocations = invocations

	page, err := uc.List(t.Context(), AppCatalogQuery{})
	require.NoError(t, err)
	require.Empty(t, page.Items)
	require.EqualValues(t, 0, page.Total)
	require.False(t, ledger.deployments.called, "nothing to place means no ledger read")
	require.Empty(t, invocations.received)
}

func TestAppCatalogReturnsOneRowPerAppWithEveryEnvironmentItRunsIn(t *testing.T) {
	day := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	prod := catalogEnvironment("prod", day.Add(time.Hour))
	staging := catalogEnvironment("staging", day)
	appID := uuid.New()
	ledger := newAppCatalogLedger(prod, staging)
	ledger.deploy(appID, prod, appdeploy.InstanceStateUndeployed, failedDeploy())
	ledger.deploy(appID, staging, appdeploy.InstanceStateRunning, nil)
	source := &fakeCatalogSource{rows: []*AppCatalogRow{ledger.row(appID, "support-bot", true)}}

	page, err := ledger.usecase(source).List(t.Context(), AppCatalogQuery{})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, []environmentSummary{
		{name: "built-in", status: AppDeploymentStatusRunning},
		{name: "staging", status: AppDeploymentStatusRunning},
		{name: "prod", status: AppDeploymentStatusFailed},
	}, summarize(page.Items[0]))
}

func TestAppCatalogTellsANeverDeployedAppFromOneThatOnlyFailed(t *testing.T) {
	prod := catalogEnvironment("prod", time.Now())
	neverDeployed, onlyFailed := uuid.New(), uuid.New()
	ledger := newAppCatalogLedger(prod)
	ledger.deploy(onlyFailed, prod, appdeploy.InstanceStateUndeployed, failedDeploy())
	source := &fakeCatalogSource{rows: []*AppCatalogRow{
		ledger.row(neverDeployed, "draft-only", false),
		ledger.row(onlyFailed, "broken", false),
	}}

	page, err := ledger.usecase(source).List(t.Context(), AppCatalogQuery{})
	require.NoError(t, err)
	require.Empty(t, page.Items[0].Environments)
	require.Equal(t, []environmentSummary{{name: "prod", status: AppDeploymentStatusFailed}}, summarize(page.Items[1]))
}

func TestAppCatalogLeavesOutEnvironmentsTheAppNoLongerRunsIn(t *testing.T) {
	prod := catalogEnvironment("prod", time.Now())
	gone := catalogEnvironment("gone", time.Now())
	appID := uuid.New()
	ledger := newAppCatalogLedger(prod)
	ledger.deploy(appID, prod, appdeploy.InstanceStateUndeployed, &DeploymentOperation{
		Type:   DeploymentOperationTypeUndeploy,
		Status: DeploymentOperationStatusSucceeded,
	})
	ledger.deploy(appID, gone, appdeploy.InstanceStateRunning, nil)
	source := &fakeCatalogSource{rows: []*AppCatalogRow{ledger.row(appID, "retired", true)}}

	page, err := ledger.usecase(source).List(t.Context(), AppCatalogQuery{})
	require.NoError(t, err)
	require.Equal(t, []environmentSummary{{name: "built-in", status: AppDeploymentStatusRunning}}, summarize(page.Items[0]))
	require.True(t, ledger.environments.received.ExcludeDeleting)
}

func TestAppCatalogReadsThePageLedgerInOneBatch(t *testing.T) {
	tenantID := uuid.New()
	first, second := uuid.New(), uuid.New()
	ledger := newAppCatalogLedger()
	source := &fakeCatalogSource{rows: []*AppCatalogRow{
		{ID: first, WorkspaceID: tenantID, Name: "a"},
		{ID: second, WorkspaceID: tenantID, Name: "b"},
	}}

	_, err := ledger.usecase(source).List(t.Context(), AppCatalogQuery{})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{tenantID}, ledger.deployments.tenantIDs)
	require.Equal(t, []uuid.UUID{first, second}, ledger.deployments.appIDs)
	require.False(t, ledger.deployments.listedAll)
	require.False(t, ledger.environments.called, "an empty ledger has no environment to name")
}

func TestAppCatalogLeavesOutADeploymentBelongingToAnotherWorkspace(t *testing.T) {
	prod := catalogEnvironment("prod", time.Now())
	mine, foreign := uuid.New(), uuid.New()
	ledger := newAppCatalogLedger(prod)
	ledger.deploy(mine, prod, appdeploy.InstanceStateRunning, nil)
	ledger.deploy(foreign, prod, appdeploy.InstanceStateRunning, nil)
	source := &fakeCatalogSource{rows: []*AppCatalogRow{
		ledger.row(mine, "mine", false),
		{ID: foreign, WorkspaceID: uuid.New(), Name: "elsewhere"},
	}}

	page, err := ledger.usecase(source).List(t.Context(), AppCatalogQuery{})
	require.NoError(t, err)
	require.Equal(t, []environmentSummary{{name: "prod", status: AppDeploymentStatusRunning}}, summarize(page.Items[0]))
	require.Empty(t, page.Items[1].Environments, "the ledger row belongs to another workspace's app")
}

func TestAppCatalogFailsWhenTheLedgerCannotBeRead(t *testing.T) {
	readFailed := errors.New("connection refused")
	prod := catalogEnvironment("prod", time.Now())
	appID := uuid.New()
	deployed := func() (*appCatalogLedger, *fakeCatalogSource) {
		ledger := newAppCatalogLedger(prod)
		ledger.deploy(appID, prod, appdeploy.InstanceStateRunning, nil)
		return ledger, &fakeCatalogSource{rows: []*AppCatalogRow{ledger.row(appID, "app", false)}}
	}

	t.Run("deployments", func(t *testing.T) {
		ledger, source := deployed()
		ledger.deployments.err = readFailed
		_, err := ledger.usecase(source).List(t.Context(), AppCatalogQuery{})
		require.ErrorIs(t, err, readFailed)
	})
	t.Run("environments", func(t *testing.T) {
		ledger, source := deployed()
		ledger.environments.err = readFailed
		_, err := ledger.usecase(source).List(t.Context(), AppCatalogQuery{})
		require.ErrorIs(t, err, readFailed)
	})
	t.Run("instance states", func(t *testing.T) {
		ledger, source := deployed()
		ledger.instances.err = readFailed
		_, err := ledger.usecase(source).List(t.Context(), AppCatalogQuery{})
		require.ErrorIs(t, err, readFailed)
	})
	t.Run("whole ledger for a status filter", func(t *testing.T) {
		ledger, source := deployed()
		ledger.deployments.err = readFailed
		_, err := ledger.usecase(source).List(t.Context(), AppCatalogQuery{
			Statuses: []AppDeploymentStatus{AppDeploymentStatusRunning},
		})
		require.ErrorIs(t, err, readFailed)
	})
}

func TestAppCatalogStatusFilterMatchesAnAppByAnyEnvironmentAndStillShowsThemAll(t *testing.T) {
	prod := catalogEnvironment("prod", time.Now())
	appID := uuid.New()
	ledger := newAppCatalogLedger(prod)
	ledger.deploy(appID, prod, appdeploy.InstanceStateUndeployed, failedDeploy())
	source := &fakeCatalogSource{rows: []*AppCatalogRow{
		ledger.row(appID, "support-bot", true),
		ledger.row(uuid.New(), "only-built-in", true),
	}}

	page, err := ledger.usecase(source).List(t.Context(), AppCatalogQuery{
		Statuses: []AppDeploymentStatus{AppDeploymentStatusFailed},
	})
	require.NoError(t, err)
	require.True(t, ledger.deployments.listedAll)
	require.False(t, ledger.deployments.called, "the whole ledger was already read")
	require.EqualValues(t, 1, page.Total)
	require.Equal(t, []environmentSummary{
		{name: "built-in", status: AppDeploymentStatusRunning},
		{name: "prod", status: AppDeploymentStatusFailed},
	}, summarize(page.Items[0]))
}

func TestAppCatalogNotDeployedLeavesOutAnAppThatOnlyFailedOrIsPublished(t *testing.T) {
	prod := catalogEnvironment("prod", time.Now())
	onlyFailed, undeployed := uuid.New(), uuid.New()
	ledger := newAppCatalogLedger(prod)
	ledger.deploy(onlyFailed, prod, appdeploy.InstanceStateUndeployed, failedDeploy())
	ledger.deploy(undeployed, prod, appdeploy.InstanceStateUndeployed, &DeploymentOperation{
		Type:   DeploymentOperationTypeUndeploy,
		Status: DeploymentOperationStatusSucceeded,
	})
	source := &fakeCatalogSource{rows: []*AppCatalogRow{
		ledger.row(onlyFailed, "broken", false),
		ledger.row(undeployed, "undeployed", false),
		ledger.row(uuid.New(), "published", true),
		ledger.row(uuid.New(), "draft", false),
	}}

	page, err := ledger.usecase(source).List(t.Context(), AppCatalogQuery{
		Statuses: []AppDeploymentStatus{AppDeploymentStatusNone},
	})
	require.NoError(t, err)
	require.Equal(t, []string{"undeployed", "draft"}, itemNames(page))
}

func TestAppCatalogStatusesUniteAndRunningTakesBuiltIn(t *testing.T) {
	prod := catalogEnvironment("prod", time.Now())
	failed, abnormal, running := uuid.New(), uuid.New(), uuid.New()
	ledger := newAppCatalogLedger(prod)
	ledger.deploy(failed, prod, appdeploy.InstanceStateUndeployed, failedDeploy())
	ledger.deploy(abnormal, prod, appdeploy.InstanceStateError, nil)
	ledger.deploy(running, prod, appdeploy.InstanceStateRunning, nil)
	source := &fakeCatalogSource{rows: []*AppCatalogRow{
		ledger.row(failed, "failed", false),
		ledger.row(abnormal, "abnormal", false),
		ledger.row(running, "running", false),
		ledger.row(uuid.New(), "built-in", true),
	}}

	page, err := ledger.usecase(source).List(t.Context(), AppCatalogQuery{
		Statuses: []AppDeploymentStatus{AppDeploymentStatusFailed, AppDeploymentStatusAbnormal},
	})
	require.NoError(t, err)
	require.Equal(t, []string{"failed", "abnormal"}, itemNames(page))

	page, err = ledger.usecase(source).List(t.Context(), AppCatalogQuery{
		Statuses: []AppDeploymentStatus{AppDeploymentStatusRunning},
	})
	require.NoError(t, err)
	require.Equal(t, []string{"running", "built-in"}, itemNames(page))
}

func TestAppCatalogStatusFilterReadsEveryDifyPageThenPagesItself(t *testing.T) {
	ledger := newAppCatalogLedger()
	source := &fakeCatalogSource{}
	for i := range 250 {
		source.rows = append(source.rows, ledger.row(uuid.New(), fmt.Sprintf("app-%03d", i), i%2 == 0))
	}

	page, err := ledger.usecase(source).List(t.Context(), AppCatalogQuery{
		Search:    "app",
		Statuses:  []AppDeploymentStatus{AppDeploymentStatusRunning},
		SortBy:    AppCatalogSortByName,
		SortOrder: AppCatalogSortOrderAscending,
		Page:      pagination.PageOption{PageNumber: 2, ResultPerPage: 10},
	})
	require.NoError(t, err)
	require.Len(t, source.received, 3)
	for i, query := range source.received {
		require.Equal(t, pagination.PageOption{PageNumber: int32(i + 1), ResultPerPage: appCatalogSourceMaxPageSize}, query.Page)
		require.Equal(t, "app", query.Search)
		require.Equal(t, AppCatalogSortByName, query.SortBy, "Dify keeps the order asked for")
	}
	require.EqualValues(t, 125, page.Total)
	require.Equal(t, "app-020", page.Items[0].Name)
	require.Len(t, page.Items, 10)
}
