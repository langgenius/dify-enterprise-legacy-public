package service

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

// appRunnerLogTestRetentionDays keeps the lookback clamp out of the
// way of tests that are about something else; the clamp has its own tests.
const appRunnerLogTestRetentionDays = 36500

type appRunnerLogAppUsecaseStub struct {
	query app.SearchQuery
	apps  []*app.App
	total int32
}

func (s *appRunnerLogAppUsecaseStub) Search(
	_ context.Context,
	query app.SearchQuery,
) ([]*app.App, int32, error) {
	s.query = query
	return s.apps, s.total, nil
}

type appRunnerLogRepoStub struct {
	rows []*biz.AppRunnerLogEntry

	query     biz.AppRunnerLogPageQuery
	listCalls int
	// The service counts totals and failures at the same time, so the record of
	// what was asked is written from two goroutines.
	countMu             sync.Mutex
	countedFor          []biz.AppRunnerLogSelector
	total               int64
	failedTotal         int64
	perEnvCounts        map[string]int64
	perDeploymentCounts map[string]int64
}

func (r *appRunnerLogRepoStub) recordCount(selector biz.AppRunnerLogSelector) {
	r.countMu.Lock()
	defer r.countMu.Unlock()
	r.countedFor = append(r.countedFor, selector)
}

func (r *appRunnerLogRepoStub) ListKeyset(
	_ context.Context,
	query biz.AppRunnerLogPageQuery,
) ([]*biz.AppRunnerLogEntry, error) {
	r.query = query
	r.listCalls++
	return r.rows, nil
}

func (r *appRunnerLogRepoStub) Count(
	_ context.Context,
	selector biz.AppRunnerLogSelector,
) (int64, error) {
	r.recordCount(selector)
	if slices.Contains(selector.StatusIn, biz.AppRunnerLogStatusFailed) {
		return r.failedTotal, nil
	}
	return r.total, nil
}

func (r *appRunnerLogRepoStub) CountByEnvironment(
	_ context.Context,
	selector biz.AppRunnerLogSelector,
) (map[string]int64, error) {
	r.recordCount(selector)
	return r.perEnvCounts, nil
}

func (r *appRunnerLogRepoStub) CountByDeployment(
	_ context.Context,
	selector biz.AppRunnerLogSelector,
) (map[string]int64, error) {
	r.recordCount(selector)
	return r.perDeploymentCounts, nil
}

func (r *appRunnerLogRepoStub) CountByAppEnvironment(
	context.Context,
	biz.AppRunnerLogSelector,
) (map[uuid.UUID]map[string]int64, error) {
	return nil, nil
}

func (r *appRunnerLogRepoStub) LatestByEnvironment(
	context.Context,
	biz.AppRunnerLogSelector,
) (map[string]time.Time, error) {
	return nil, nil
}

type appRunnerLogBuiltInStub struct {
	rows     []*biz.AppRunnerLogEntry
	versions map[string]biz.AppRunnerLogVersion
	total    int64

	query      biz.AppRunnerLogPageQuery
	countMu    sync.Mutex
	countedFor []biz.AppRunnerLogSelector
}

func (r *appRunnerLogBuiltInStub) ListKeyset(
	_ context.Context,
	query biz.AppRunnerLogPageQuery,
) ([]*biz.AppRunnerLogEntry, error) {
	r.query = query
	return r.rows, nil
}

func (r *appRunnerLogBuiltInStub) Count(
	_ context.Context,
	selector biz.AppRunnerLogSelector,
) (int64, error) {
	r.countMu.Lock()
	defer r.countMu.Unlock()
	r.countedFor = append(r.countedFor, selector)
	return r.total, nil
}

func (r *appRunnerLogBuiltInStub) Versions(
	context.Context,
	[]*biz.AppRunnerLogEntry,
) (map[string]biz.AppRunnerLogVersion, error) {
	return r.versions, nil
}

type appRunnerLogRevisionRepoStub struct {
	biz.DeploymentRevisionRepo
	revisions []*biz.DeploymentRevision
}

func (r *appRunnerLogRevisionRepoStub) ListByIDs(
	context.Context,
	[]uuid.UUID,
) ([]*biz.DeploymentRevision, error) {
	return r.revisions, nil
}

type appRunnerLogOperationRepoStub struct {
	biz.DeploymentOperationRepo
	operations map[uuid.UUID]*biz.DeploymentOperation
}

func (r *appRunnerLogOperationRepoStub) ListByIDs(
	context.Context,
	[]uuid.UUID,
) (map[uuid.UUID]*biz.DeploymentOperation, error) {
	return r.operations, nil
}

type appRunnerLogNameStoreStub struct {
	names        map[biz.AppRunnerLogNameKind]map[uuid.UUID]string
	accountNames map[uuid.UUID]string
	endUserNames map[uuid.UUID]string
}

func (s *appRunnerLogNameStoreStub) EndUserNames(
	_ context.Context,
	ids []uuid.UUID,
) (map[uuid.UUID]string, error) {
	out := make(map[uuid.UUID]string, len(ids))
	for _, id := range ids {
		if name, ok := s.endUserNames[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

func (s *appRunnerLogNameStoreStub) AccountNames(
	_ context.Context,
	ids []uuid.UUID,
) (map[uuid.UUID]string, error) {
	out := make(map[uuid.UUID]string, len(ids))
	for _, id := range ids {
		if name, ok := s.accountNames[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

func (s *appRunnerLogNameStoreStub) Names(
	_ context.Context,
	kind biz.AppRunnerLogNameKind,
	ids []uuid.UUID,
) (map[uuid.UUID]string, error) {
	out := make(map[uuid.UUID]string, len(ids))
	for _, id := range ids {
		if name, ok := s.names[kind][id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

func testAppRunnerLogLookback(t *testing.T, retentionDays int) biz.AppRunnerLogLookback {
	t.Helper()
	retention, err := biz.NewAppRunnerLogRetention(retentionDays)
	require.NoError(t, err)
	return biz.NewAppRunnerLogLookback(retention)
}

func newDashboardAppRunnerLogService(
	t *testing.T,
	repo biz.AppRunnerLogRepo,
	store biz.AppRunnerLogNameStore,
) *DashboardAppRunnerLogService {
	t.Helper()
	return dashboardAppRunnerLogService(
		t, repo, store,
		&appRunnerLogRevisionRepoStub{},
		&appRunnerLogOperationRepoStub{},
		appRunnerLogTestRetentionDays,
	)
}

func newDashboardAppRunnerLogServiceRetaining(
	t *testing.T,
	repo biz.AppRunnerLogRepo,
	retentionDays int,
) *DashboardAppRunnerLogService {
	t.Helper()
	return dashboardAppRunnerLogService(
		t, repo, &appRunnerLogNameStoreStub{},
		&appRunnerLogRevisionRepoStub{},
		&appRunnerLogOperationRepoStub{},
		retentionDays,
	)
}

func dashboardAppRunnerLogService(
	t *testing.T,
	repo biz.AppRunnerLogRepo,
	store biz.AppRunnerLogNameStore,
	revisions biz.DeploymentRevisionRepo,
	operations biz.DeploymentOperationRepo,
	retentionDays int,
) *DashboardAppRunnerLogService {
	t.Helper()
	lookback := testAppRunnerLogLookback(t, retentionDays)
	return &DashboardAppRunnerLogService{
		logs: biz.NewAppRunnerLogUsecase(
			repo,
			&appRunnerLogBuiltInStub{},
			biz.NewAppRunnerLogNameReader(store),
			biz.NewAppRunnerLogVersionReader(revisions, operations),
			lookback,
		),
		lookback: lookback,
	}
}

func appRunnerLogFilter(since, until time.Time) *v1.AppRunnerLogFilter {
	return &v1.AppRunnerLogFilter{
		Since: timestamppb.New(since),
		Until: timestamppb.New(until),
	}
}

func TestDashboardAppRunnerLogService_ListAppRunnerLogAppsMapsQueryAndPage(t *testing.T) {
	workspaceID := uuid.New()
	appID := uuid.New()
	appUsecase := &appRunnerLogAppUsecaseStub{
		apps:  []*app.App{{ID: appID.String(), Name: "Built-in only"}},
		total: 21,
	}
	service := &DashboardAppRunnerLogService{apps: appUsecase}
	workspaceIDString := workspaceID.String()
	search := "Built-in"

	response, err := service.ListAppRunnerLogApps(t.Context(), &v1.ListAppRunnerLogAppsRequest{
		WorkspaceId:    &workspaceIDString,
		Search:         &search,
		PageNumber:     2,
		ResultsPerPage: 20,
	})
	require.NoError(t, err)
	require.Equal(t, app.SearchQuery{
		Name:        "Built-in",
		WorkspaceID: workspaceID.String(),
		Page:        2,
		Limit:       20,
	}, appUsecase.query)
	require.Equal(t, []*v1.NamedRef{{Id: appID.String(), DisplayName: "Built-in only"}}, response.Data)
	require.EqualValues(t, 2, response.Pagination.CurrentPage)
	require.EqualValues(t, 2, response.Pagination.TotalPages)
}

func TestDashboardAppRunnerLogService_ListAppRunnerLogAppsRejectsInvalidWorkspace(t *testing.T) {
	service := &DashboardAppRunnerLogService{apps: &appRunnerLogAppUsecaseStub{}}
	invalid := "not-a-uuid"

	_, err := service.ListAppRunnerLogApps(t.Context(), &v1.ListAppRunnerLogAppsRequest{
		WorkspaceId: &invalid,
	})
	require.Error(t, err)
	require.Equal(
		t,
		v1.ErrorReason_APPDEPLOY_INVALID_TENANT_ID.String(),
		kratoserrors.Reason(err),
	)
}

func TestOperatorFromEntry_MapsAccountWithResolvedName(t *testing.T) {
	accountID := uuid.NewString()
	operator := operatorFromEntry(&biz.AppRunnerLogEntry{
		CreatedBy: accountID, CreatedByRole: biz.AppRunnerLogCreatedByRoleAccount,
	}, biz.AppRunnerLogNames{Account: map[string]string{accountID: "Ada"}})

	require.Equal(t, accountID, operator.GetId())
	require.Equal(t, "Ada", operator.GetDisplayName())
}

func TestDashboardAppRunnerLogService_ListMapsFiltersAndNames(t *testing.T) {
	since := time.Date(2026, 7, 18, 1, 0, 0, 0, time.UTC)
	until := since.Add(time.Hour)
	workspaceID := uuid.New()
	environmentID := uuid.New()
	appID := uuid.New()
	rowID := uuid.New()
	endUser := uuid.NewString()
	appName := "support"
	wantSelector := biz.AppRunnerLogSelector{
		Scope:           biz.AppRunnerLogScopeManaged,
		WorkspaceIDIn:   []string{workspaceID.String()},
		EnvironmentIDIn: []string{environmentID.String()},
		AppIDIn:         []uuid.UUID{appID},
		AppNameContains: appName,
		StatusIn:        []biz.AppRunnerLogStatus{biz.AppRunnerLogStatusSucceeded},
		SourceIn:        []biz.AppRunnerLogSource{biz.AppRunnerLogSourceWebApp},
		Since:           since,
		Until:           until,
		CreatedByEquals: endUser,
	}
	row := &biz.AppRunnerLogEntry{
		ID: rowID, Timestamp: since.Add(30 * time.Minute),
		WorkflowStatus: "succeeded", WorkflowDurationSeconds: 1.25, WorkflowTotalTokens: 42,
		TenantID: workspaceID.String(), EnvironmentID: environmentID.String(), AppID: appID,
		RevisionID: "deployment-version", CreatedBy: endUser, CreatedByRole: biz.AppRunnerLogCreatedByRoleEndUser,
		Source:  biz.AppRunnerLogSourceWebApp,
		TraceID: "trace",
	}
	repo := &appRunnerLogRepoStub{rows: []*biz.AppRunnerLogEntry{row}}
	store := &appRunnerLogNameStoreStub{names: map[biz.AppRunnerLogNameKind]map[uuid.UUID]string{
		biz.AppRunnerLogKindWorkspace:   {workspaceID: "Workspace"},
		biz.AppRunnerLogKindEnvironment: {environmentID: "Environment"},
		biz.AppRunnerLogKindApp:         {appID: "App"},
	}, endUserNames: map[uuid.UUID]string{uuid.MustParse(endUser): "u_8f2c"}}
	service := newDashboardAppRunnerLogService(t, repo, store)

	response, err := service.ListAppRunnerLogs(t.Context(), &v1.ListAppRunnerLogsRequest{
		Filter: &v1.AppRunnerLogFilter{
			Since:            timestamppb.New(since),
			Until:            timestamppb.New(until),
			EnvironmentScope: v1.EnvironmentScope_ENVIRONMENT_SCOPE_MANAGED,
			WorkspaceIds:     []string{workspaceID.String()},
			EnvironmentIds:   []string{environmentID.String()},
			AppIds:           []string{appID.String()},
			AppName:          &appName,
			Statuses: []v1.AppRunnerLogStatus{
				v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_SUCCEEDED,
			},
			Sources: []v1.AppRunnerLogSource{
				v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_WEB_APP,
			},
			CreatedBy: &endUser,
		},
		PageSize: 10,
	})

	require.NoError(t, err)
	require.Equal(t, wantSelector, repo.query.Selector)
	require.Equal(t, 11, repo.query.Limit, "the usecase probes one row past the page")
	require.Len(t, response.GetData(), 1)
	interaction := response.GetData()[0]
	require.Equal(t, rowID.String(), interaction.GetId())
	require.Equal(t, "Workspace", interaction.GetWorkspace().GetDisplayName())
	require.Equal(t, "Environment", interaction.GetEnvironment().GetDisplayName())
	require.Equal(t, "App", interaction.GetApp().GetDisplayName())
	require.Equal(t, v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_SUCCEEDED, interaction.GetStatus())
	require.Equal(t, v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_WEB_APP, interaction.GetSource())
	require.Equal(t, "u_8f2c", interaction.GetOperator().GetDisplayName())
	require.Equal(t, "trace", interaction.GetTraceId())
	require.Nil(t, interaction.GetVersion(), "an unresolved revision leaves the version absent")
	require.Empty(t, response.GetNextPageToken())
	require.Empty(t, response.GetPreviousPageToken())
}

func TestDashboardAppRunnerLogService_ListDefaultsPageSize(t *testing.T) {
	since := time.Date(2026, 7, 18, 1, 0, 0, 0, time.UTC)
	repo := &appRunnerLogRepoStub{}
	service := newDashboardAppRunnerLogService(t, repo, &appRunnerLogNameStoreStub{})

	_, err := service.ListAppRunnerLogs(t.Context(), &v1.ListAppRunnerLogsRequest{
		Filter: appRunnerLogFilter(since, since.Add(time.Hour)),
	})

	require.NoError(t, err)
	require.Equal(t, appRunnerLogDefaultPageSize+1, repo.query.Limit)
	require.Equal(t, biz.AppRunnerLogNewestFirst, repo.query.Direction)
}

// The page token is opaque to a client but has to survive a round trip through
// one, including a timestamp with nanoseconds the database can return.
func TestDashboardAppRunnerLogService_ListPageTokensRoundTrip(t *testing.T) {
	since := time.Date(2026, 7, 18, 1, 0, 0, 0, time.UTC)
	first := &biz.AppRunnerLogEntry{ID: uuid.New(), Timestamp: since.Add(30*time.Minute + 123456789)}
	second := &biz.AppRunnerLogEntry{ID: uuid.New(), Timestamp: since.Add(20 * time.Minute)}
	third := &biz.AppRunnerLogEntry{ID: uuid.New(), Timestamp: since.Add(10 * time.Minute)}
	repo := &appRunnerLogRepoStub{rows: []*biz.AppRunnerLogEntry{first, second, third}}
	service := newDashboardAppRunnerLogService(t, repo, &appRunnerLogNameStoreStub{})

	response, err := service.ListAppRunnerLogs(t.Context(), &v1.ListAppRunnerLogsRequest{
		Filter:   appRunnerLogFilter(since, since.Add(time.Hour)),
		PageSize: 2,
	})
	require.NoError(t, err)
	require.Len(t, response.GetData(), 2)
	require.NotEmpty(t, response.GetNextPageToken(), "a third row is waiting below the page")
	require.Empty(t, response.GetPreviousPageToken())
	require.LessOrEqual(t, len(response.GetNextPageToken()), 128, "the token must fit the request bound")

	_, err = service.ListAppRunnerLogs(t.Context(), &v1.ListAppRunnerLogsRequest{
		Filter:    appRunnerLogFilter(since, since.Add(time.Hour)),
		PageSize:  2,
		PageToken: response.GetNextPageToken(),
	})
	require.NoError(t, err)
	require.Equal(t, &biz.AppRunnerLogCursor{Timestamp: second.Timestamp, ID: second.ID}, repo.query.Cursor)
}

func TestDashboardAppRunnerLogService_ListRejectsUnreadablePageToken(t *testing.T) {
	since := time.Date(2026, 7, 18, 1, 0, 0, 0, time.UTC)
	repo := &appRunnerLogRepoStub{}
	service := newDashboardAppRunnerLogService(t, repo, &appRunnerLogNameStoreStub{})

	_, err := service.ListAppRunnerLogs(t.Context(), &v1.ListAppRunnerLogsRequest{
		Filter:    appRunnerLogFilter(since, since.Add(time.Hour)),
		PageToken: "not-a-cursor",
	})

	require.Equal(t, 400, kratoserrors.Code(err))
	require.Equal(t, v1.ErrorReason_APPDEPLOY_APP_LOG_INVALID_CURSOR.String(), kratoserrors.Reason(err))
	require.Zero(t, repo.listCalls)
}

func TestDashboardAppRunnerLogService_ListResolvesVersionFromRevision(t *testing.T) {
	since := time.Date(2026, 7, 18, 1, 0, 0, 0, time.UTC)
	revisionID, operationID, sourceVersionID := uuid.New(), uuid.New(), uuid.New()
	markedName, versionNumber := "candidate", int32(3)
	repo := &appRunnerLogRepoStub{rows: []*biz.AppRunnerLogEntry{{
		ID: uuid.New(), Timestamp: since.Add(time.Minute), RevisionID: revisionID.String(),
	}}}
	service := dashboardAppRunnerLogService(
		t, repo, &appRunnerLogNameStoreStub{},
		&appRunnerLogRevisionRepoStub{revisions: []*biz.DeploymentRevision{
			{ID: revisionID, OperationID: operationID},
		}},
		&appRunnerLogOperationRepoStub{operations: map[uuid.UUID]*biz.DeploymentOperation{
			operationID: {
				ID:                  operationID,
				SourceVersionID:     sourceVersionID,
				SourceVersionName:   &markedName,
				SourceVersionNumber: &versionNumber,
			},
		}},
		appRunnerLogTestRetentionDays,
	)

	response, err := service.ListAppRunnerLogs(t.Context(), &v1.ListAppRunnerLogsRequest{
		Filter: appRunnerLogFilter(since, since.Add(time.Hour)),
	})

	require.NoError(t, err)
	version := response.GetData()[0].GetVersion()
	require.Equal(t, sourceVersionID.String(), version.GetId())
	require.Equal(t, markedName, version.GetMarkedName())
	require.Equal(t, versionNumber, version.GetVersionNumber())
}

func TestDashboardAppRunnerLogService_ListCarriesRunnerError(t *testing.T) {
	since := time.Date(2026, 7, 18, 1, 0, 0, 0, time.UTC)
	newRow := func(offset time.Duration, status biz.AppRunnerLogStatus, workflowError string) *biz.AppRunnerLogEntry {
		return &biz.AppRunnerLogEntry{
			ID: uuid.New(), Timestamp: since.Add(offset), WorkflowStatus: status,
			WorkflowError: workflowError,
		}
	}
	repo := &appRunnerLogRepoStub{rows: []*biz.AppRunnerLogEntry{
		newRow(2*time.Minute, "failed", "node llm failed: rate limited"),
		newRow(time.Minute, "succeeded", ""),
	}}
	service := newDashboardAppRunnerLogService(t, repo, &appRunnerLogNameStoreStub{})

	response, err := service.ListAppRunnerLogs(t.Context(), &v1.ListAppRunnerLogsRequest{
		Filter: appRunnerLogFilter(since, since.Add(time.Hour)),
	})

	require.NoError(t, err)
	require.Len(t, response.GetData(), 2)
	require.Equal(t, "node llm failed: rate limited", response.GetData()[0].GetError())
	require.Equal(t, "", response.GetData()[1].GetError())
}

func TestDashboardAppRunnerLogService_ListRejectsInvalidFilter(t *testing.T) {
	now := time.Date(2026, 7, 18, 1, 0, 0, 0, time.UTC)
	environmentID := uuid.NewString()
	tests := map[string]struct {
		filter *v1.AppRunnerLogFilter
		reason v1.ErrorReason
	}{
		"missing filter": {
			reason: v1.ErrorReason_APPDEPLOY_APP_LOG_TIME_RANGE_REQUIRED,
		},
		"reversed range": {
			filter: appRunnerLogFilter(now, now.Add(-time.Minute)),
			reason: v1.ErrorReason_APPDEPLOY_APP_LOG_INVALID_TIME_RANGE,
		},
		"empty range": {
			filter: appRunnerLogFilter(now, now),
			reason: v1.ErrorReason_APPDEPLOY_APP_LOG_INVALID_TIME_RANGE,
		},
		"invalid app id": {
			filter: &v1.AppRunnerLogFilter{
				Since:  timestamppb.New(now),
				Until:  timestamppb.New(now.Add(time.Hour)),
				AppIds: []string{"not-a-uuid"},
			},
			reason: v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT,
		},
		"environment ids outside the managed scope": {
			filter: &v1.AppRunnerLogFilter{
				Since:            timestamppb.New(now),
				Until:            timestamppb.New(now.Add(time.Hour)),
				EnvironmentScope: v1.EnvironmentScope_ENVIRONMENT_SCOPE_BUILT_IN,
				EnvironmentIds:   []string{environmentID},
			},
			reason: v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT,
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			repo := &appRunnerLogRepoStub{}
			service := newDashboardAppRunnerLogService(t, repo, &appRunnerLogNameStoreStub{})

			_, err := service.ListAppRunnerLogs(t.Context(), &v1.ListAppRunnerLogsRequest{
				Filter: tt.filter,
			})

			require.Equal(t, 400, kratoserrors.Code(err))
			require.Equal(t, tt.reason.String(), kratoserrors.Reason(err))
			require.Zero(t, repo.listCalls)
		})
	}
}

// The built-in runtime is the other data source; the managed store must not be
// asked about it.
func TestDashboardAppRunnerLogService_ListBuiltInScopeSkipsTheManagedStore(t *testing.T) {
	since := time.Date(2026, 7, 18, 1, 0, 0, 0, time.UTC)
	repo := &appRunnerLogRepoStub{rows: []*biz.AppRunnerLogEntry{{ID: uuid.New(), Timestamp: since}}}
	service := newDashboardAppRunnerLogService(t, repo, &appRunnerLogNameStoreStub{})

	response, err := service.ListAppRunnerLogs(t.Context(), &v1.ListAppRunnerLogsRequest{
		Filter: &v1.AppRunnerLogFilter{
			Since:            timestamppb.New(since),
			Until:            timestamppb.New(since.Add(time.Hour)),
			EnvironmentScope: v1.EnvironmentScope_ENVIRONMENT_SCOPE_BUILT_IN,
		},
	})

	require.NoError(t, err)
	require.Empty(t, response.GetData())
	require.Zero(t, repo.listCalls)
}

func TestDashboardAppRunnerLogService_SummaryCountsTotalAndFailed(t *testing.T) {
	since := time.Date(2026, 7, 18, 1, 0, 0, 0, time.UTC)
	repo := &appRunnerLogRepoStub{total: 42, failedTotal: 7}
	service := newDashboardAppRunnerLogService(t, repo, &appRunnerLogNameStoreStub{})

	response, err := service.GetAppRunnerLogSummary(t.Context(), &v1.GetAppRunnerLogSummaryRequest{
		Filter: appRunnerLogFilter(since, since.Add(time.Hour)),
	})

	require.NoError(t, err)
	require.Equal(t, int64(42), response.GetTotalCount())
	require.Equal(t, int64(7), response.GetFailedCount())
	require.Len(t, repo.countedFor, 2)
	narrowedToFailed := 0
	for _, selector := range repo.countedFor {
		if slices.Equal(selector.StatusIn, []biz.AppRunnerLogStatus{
			biz.AppRunnerLogStatusFailed,
		}) {
			narrowedToFailed++
			continue
		}
		require.Empty(t, selector.StatusIn)
	}
	require.Equal(t, 1, narrowedToFailed, "exactly one count asks for failures only")
}

// A filter that excludes failure cannot report any, and asking the database
// with an empty status list would have counted everything instead.
func TestDashboardAppRunnerLogService_SummaryReportsNoFailuresWhenTheFilterExcludesThem(t *testing.T) {
	since := time.Date(2026, 7, 18, 1, 0, 0, 0, time.UTC)
	repo := &appRunnerLogRepoStub{total: 42, failedTotal: 7}
	service := newDashboardAppRunnerLogService(t, repo, &appRunnerLogNameStoreStub{})
	filter := appRunnerLogFilter(since, since.Add(time.Hour))
	filter.Statuses = []v1.AppRunnerLogStatus{
		v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_SUCCEEDED,
	}

	response, err := service.GetAppRunnerLogSummary(t.Context(), &v1.GetAppRunnerLogSummaryRequest{
		Filter: filter,
	})

	require.NoError(t, err)
	require.Equal(t, int64(42), response.GetTotalCount())
	require.Zero(t, response.GetFailedCount())
	require.Len(t, repo.countedFor, 1)
}

func TestDashboardAppRunnerLogService_ClampsSinceToTheLookbackWindow(t *testing.T) {
	repo := &appRunnerLogRepoStub{total: 3}
	service := newDashboardAppRunnerLogServiceRetaining(t, repo, 30)
	now := time.Now().UTC()

	response, err := service.GetAppRunnerLogSummary(t.Context(), &v1.GetAppRunnerLogSummaryRequest{
		Filter: appRunnerLogFilter(now.AddDate(0, 0, -365), now),
	})

	require.NoError(t, err)
	wantStart := service.lookback.Start(now)
	require.WithinDuration(t, wantStart, response.GetLookbackStart().AsTime(), time.Second)
	require.WithinDuration(t, wantStart, repo.countedFor[0].Since, time.Second)
}

func TestDashboardAppRunnerLogService_ClampsListAndSummaryForBothStores(t *testing.T) {
	managed := &appRunnerLogRepoStub{total: 3}
	builtIn := &appRunnerLogBuiltInStub{total: 2}
	names := biz.NewAppRunnerLogNameReader(&appRunnerLogNameStoreStub{})
	lookback := testAppRunnerLogLookback(t, 30)
	service := &DashboardAppRunnerLogService{
		logs: biz.NewAppRunnerLogUsecase(
			managed, builtIn, names,
			biz.NewAppRunnerLogVersionReader(
				&appRunnerLogRevisionRepoStub{},
				&appRunnerLogOperationRepoStub{},
			),
			lookback,
		),
		lookback: lookback,
	}
	now := time.Now().UTC()
	filter := appRunnerLogFilter(now.AddDate(0, 0, -365), now)
	wantSince := service.lookback.Start(now)

	summary, err := service.GetAppRunnerLogSummary(t.Context(),
		&v1.GetAppRunnerLogSummaryRequest{Filter: filter})
	require.NoError(t, err)
	require.Equal(t, int64(5), summary.GetTotalCount(), "the total adds both stores")
	require.WithinDuration(t, wantSince, managed.countedFor[0].Since, time.Second)
	require.WithinDuration(t, wantSince, builtIn.countedFor[0].Since, time.Second)

	_, err = service.ListAppRunnerLogs(t.Context(),
		&v1.ListAppRunnerLogsRequest{Filter: filter})
	require.NoError(t, err)
	require.WithinDuration(t, wantSince, managed.query.Selector.Since, time.Second)
	require.WithinDuration(t, wantSince, builtIn.query.Selector.Since, time.Second)
}

// Naming an environment settles which stores answer, whichever way the client
// spelled a request that admits every store: a built-in run belongs to no
// environment, so the three spellings have to reach the same stores rather than
// one failing and one quietly dropping half the answer.
func TestDashboardAppRunnerLogService_EnvironmentIDsNarrowToTheManagedStore(t *testing.T) {
	environmentID := uuid.NewString()
	scopes := map[string]v1.EnvironmentScope{
		"left at its zero value": v1.EnvironmentScope_ENVIRONMENT_SCOPE_UNSPECIFIED,
		"spelled out as all":     v1.EnvironmentScope_ENVIRONMENT_SCOPE_ALL,
		"spelled out as managed": v1.EnvironmentScope_ENVIRONMENT_SCOPE_MANAGED,
	}
	for name, scope := range scopes {
		t.Run(name, func(t *testing.T) {
			managed := &appRunnerLogRepoStub{total: 3}
			builtIn := &appRunnerLogBuiltInStub{total: 2}
			lookback := testAppRunnerLogLookback(t, appRunnerLogTestRetentionDays)
			service := &DashboardAppRunnerLogService{
				logs: biz.NewAppRunnerLogUsecase(
					managed, builtIn,
					biz.NewAppRunnerLogNameReader(&appRunnerLogNameStoreStub{}),
					biz.NewAppRunnerLogVersionReader(
						&appRunnerLogRevisionRepoStub{},
						&appRunnerLogOperationRepoStub{},
					),
					lookback,
				),
				lookback: lookback,
			}
			now := time.Now().UTC()
			filter := appRunnerLogFilter(now.Add(-time.Hour), now)
			filter.EnvironmentScope = scope
			filter.EnvironmentIds = []string{environmentID}

			summary, err := service.GetAppRunnerLogSummary(t.Context(),
				&v1.GetAppRunnerLogSummaryRequest{Filter: filter})

			require.NoError(t, err)
			require.Equal(t, int64(3), summary.GetTotalCount(), "only the managed store is counted")
			require.Empty(t, builtIn.countedFor)
		})
	}
}

func TestDashboardAppRunnerLogService_BuiltInScopeRejectsEnvironmentIDs(t *testing.T) {
	service := newDashboardAppRunnerLogService(
		t, &appRunnerLogRepoStub{}, &appRunnerLogNameStoreStub{})
	now := time.Now().UTC()
	filter := appRunnerLogFilter(now.Add(-time.Hour), now)
	filter.EnvironmentScope = v1.EnvironmentScope_ENVIRONMENT_SCOPE_BUILT_IN
	filter.EnvironmentIds = []string{uuid.NewString()}

	_, err := service.GetAppRunnerLogSummary(t.Context(),
		&v1.GetAppRunnerLogSummaryRequest{Filter: filter})

	require.Error(t, err)
	require.Equal(t, int32(400), kratoserrors.FromError(err).GetCode())
}

// A built-in run has no environment row. The empty id is the whole signal: the
// console picks the label so it can translate it.
func TestDashboardAppRunnerLogService_LeavesTheBuiltInEnvironmentUnnamed(t *testing.T) {
	since := time.Date(2026, 7, 18, 1, 0, 0, 0, time.UTC)
	workflowID := uuid.New()
	repo := &appRunnerLogRepoStub{}
	builtIn := &appRunnerLogBuiltInStub{
		rows: []*biz.AppRunnerLogEntry{{
			ID: uuid.New(), Timestamp: since.Add(time.Minute), WorkflowID: workflowID.String(),
		}},
		versions: map[string]biz.AppRunnerLogVersion{
			workflowID.String(): {ID: workflowID, MarkedName: "appdeploy-e2e"},
		},
	}
	lookback := testAppRunnerLogLookback(t, appRunnerLogTestRetentionDays)
	service := &DashboardAppRunnerLogService{
		logs: biz.NewAppRunnerLogUsecase(
			repo, builtIn,
			biz.NewAppRunnerLogNameReader(&appRunnerLogNameStoreStub{}),
			biz.NewAppRunnerLogVersionReader(
				&appRunnerLogRevisionRepoStub{},
				&appRunnerLogOperationRepoStub{},
			),
			lookback,
		),
		lookback: lookback,
	}

	response, err := service.ListAppRunnerLogs(t.Context(),
		&v1.ListAppRunnerLogsRequest{Filter: appRunnerLogFilter(since, since.Add(time.Hour))})

	require.NoError(t, err)
	require.Len(t, response.GetData(), 1)
	require.Empty(t, response.GetData()[0].GetEnvironment().GetId())
	require.Empty(t, response.GetData()[0].GetEnvironment().GetDisplayName(),
		"the console names the built-in runtime, in its own language; a name minted here could not be translated")
	require.Equal(t, "appdeploy-e2e", response.GetData()[0].GetVersion().GetMarkedName(),
		"a built-in run names its version through the workflow it served")
}

// A window that closes before the console can reach answers empty rather than
// failing, and lookback_start is what says why.
func TestDashboardAppRunnerLogService_WindowOlderThanTheLookbackAnswersEmpty(t *testing.T) {
	repo := &appRunnerLogRepoStub{total: 3, rows: []*biz.AppRunnerLogEntry{{ID: uuid.New()}}}
	service := newDashboardAppRunnerLogServiceRetaining(t, repo, 30)
	now := time.Now().UTC()
	filter := appRunnerLogFilter(now.AddDate(0, 0, -365), now.AddDate(0, 0, -300))

	summary, err := service.GetAppRunnerLogSummary(t.Context(), &v1.GetAppRunnerLogSummaryRequest{
		Filter: filter,
	})
	require.NoError(t, err)
	require.Zero(t, summary.GetTotalCount())
	require.WithinDuration(t, service.lookback.Start(now), summary.GetLookbackStart().AsTime(), time.Second)

	list, err := service.ListAppRunnerLogs(t.Context(), &v1.ListAppRunnerLogsRequest{
		Filter: filter,
	})
	require.NoError(t, err)
	require.Empty(t, list.GetData())
	require.Empty(t, repo.countedFor)
	require.Zero(t, repo.listCalls)
}

func TestAppRunnerLogStatusMapping_RoundTripsEveryDefinedStatus(t *testing.T) {
	statuses := []v1.AppRunnerLogStatus{
		v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_RUNNING,
		v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_SUCCEEDED,
		v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_FAILED,
		v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_PARTIAL_SUCCEEDED,
		v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_STOPPED,
	}
	for _, status := range statuses {
		t.Run(status.String(), func(t *testing.T) {
			require.Equal(t, status, appRunnerLogStatusToProto(appRunnerLogStatusFromProto(status)))
		})
	}
	require.Empty(t, appRunnerLogStatusFromProto(
		v1.AppRunnerLogStatus_APP_RUNNER_LOG_STATUS_UNSPECIFIED))
}

func TestAppRunnerLogSourceMapping_RoundTripsEveryDefinedSource(t *testing.T) {
	sources := []v1.AppRunnerLogSource{
		v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_WEB_APP,
		v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_SERVICE_API,
		v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_TRIGGER,
		v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_EXPLORE,
		v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_DEBUGGER,
		v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_VALIDATION,
		v1.AppRunnerLogSource_APP_RUNNER_LOG_SOURCE_OPENAPI,
	}
	for _, source := range sources {
		converted, err := appRunnerLogSourcesFromProto([]v1.AppRunnerLogSource{source})
		require.NoError(t, err)
		require.Equal(t, source, appRunnerLogSourceToProto(converted[0]))
	}
}
