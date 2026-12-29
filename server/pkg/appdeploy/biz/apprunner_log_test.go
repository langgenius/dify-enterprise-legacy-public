package biz_test

import (
	"bytes"
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
)

// appRunnerLogTestRetentionDays reaches back further than any fixture
// in this package, so the retention edge is never what a test here measures.
const appRunnerLogTestRetentionDays = 36500

func appRunnerLogTestLookback(t *testing.T) biz.AppRunnerLogLookback {
	t.Helper()
	retention, err := biz.NewAppRunnerLogRetention(appRunnerLogTestRetentionDays)
	require.NoError(t, err)
	return biz.NewAppRunnerLogLookback(retention)
}

// appRunnerLogNameStoreStub keeps these tests about paging and merging; the
// name store answers for itself in apprunner_log_name_reader_test.go.
type appRunnerLogNameStoreStub struct{}

func (appRunnerLogNameStoreStub) Names(
	context.Context,
	biz.AppRunnerLogNameKind,
	[]uuid.UUID,
) (map[uuid.UUID]string, error) {
	return map[uuid.UUID]string{}, nil
}

func (appRunnerLogNameStoreStub) AccountNames(
	context.Context,
	[]uuid.UUID,
) (map[uuid.UUID]string, error) {
	return map[uuid.UUID]string{}, nil
}

func (appRunnerLogNameStoreStub) EndUserNames(
	context.Context,
	[]uuid.UUID,
) (map[uuid.UUID]string, error) {
	return map[uuid.UUID]string{}, nil
}

type appRunnerLogFixture struct {
	repos   *queryTestRepos
	client  *enterprise_ent.Client
	dify    *dify_ent.Client
	usecase *biz.AppRunnerLogUsecase
}

func newAppRunnerLogFixture(t *testing.T) *appRunnerLogFixture {
	t.Helper()
	repos := newQueryTestRepos(t)
	dify := newDifyInteractionTestClient(t)
	repo := data.NewAppRunnerLogRepo(repos.enterprise)
	builtIn := data.NewBuiltInAppRunnerLogRepo(dify)
	reader := biz.NewAppRunnerLogNameReader(appRunnerLogNameStoreStub{})
	versions := biz.NewAppRunnerLogVersionReader(repos.revisions, repos.operations)
	return &appRunnerLogFixture{
		repos:   repos,
		client:  (*enterprise_ent.Client)(repos.enterprise),
		dify:    (*dify_ent.Client)(dify),
		usecase: biz.NewAppRunnerLogUsecase(repo, builtIn, reader, versions, appRunnerLogTestLookback(t)),
	}
}

func (f *appRunnerLogFixture) seed(t *testing.T, id uuid.UUID, timestamp time.Time) {
	t.Helper()
	require.NoError(t, f.client.AppRunnerLog.Create().
		SetID(id).
		SetTimestamp(timestamp).
		SetAppID(uuid.New()).
		SetInvokeFrom("web-app").
		Exec(t.Context()))
}

// seedBuiltIn writes the Dify row shape the built-in source reads: an app-run
// workflow run whose end user names the channel it arrived on.
func (f *appRunnerLogFixture) seedBuiltIn(
	t *testing.T,
	id uuid.UUID,
	createdAt time.Time,
	createdFrom string,
) uuid.UUID {
	t.Helper()
	endUserID := uuid.New()
	require.NoError(t, f.dify.DifyEndUser.Create().
		SetID(endUserID).
		SetTenantID(uuid.NewString()).
		SetAppID(uuid.NewString()).
		SetType("browser").
		SetName(endUserID.String()).
		SetExternalUserID(endUserID.String()).
		SetIsAnonymous(true).
		SetSessionID(endUserID.String()).
		SetCreatedAt(createdAt).
		SetUpdatedAt(createdAt).
		Exec(t.Context()))
	workflowID := f.seedBuiltInRun(t, id, createdAt, endUserID, biz.AppRunnerLogCreatedByRoleEndUser)
	require.NoError(t, f.dify.WorkflowAppLog.Create().
		SetTenantID(uuid.New()).
		SetAppID(uuid.New()).
		SetWorkflowID(workflowID).
		SetWorkflowRunID(id).
		SetCreatedFrom(createdFrom).
		SetCreatedByRole(string(biz.AppRunnerLogCreatedByRoleEndUser)).
		SetCreatedBy(endUserID).
		SetCreatedAt(createdAt).
		Exec(t.Context()))
	return workflowID
}

func (f *appRunnerLogFixture) seedBuiltInRun(
	t *testing.T,
	id uuid.UUID,
	createdAt time.Time,
	createdBy uuid.UUID,
	role biz.AppRunnerLogCreatedByRole,
) uuid.UUID {
	t.Helper()
	workflowID := uuid.New()
	require.NoError(t, f.dify.WorkflowRun.Create().
		SetID(id).
		SetTenantID(uuid.New()).
		SetAppID(uuid.New()).
		SetWorkflowID(workflowID).
		SetType("workflow").
		SetTriggeredFrom("app-run").
		SetStatus("succeeded").
		SetCreatedByRole(string(role)).
		SetCreatedBy(createdBy).
		SetCreatedAt(createdAt).
		Exec(t.Context()))
	return workflowID
}

func appRunnerLogPageIDs(page biz.AppRunnerLogPage) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(page.Rows))
	for _, row := range page.Rows {
		ids = append(ids, row.ID)
	}
	return ids
}

func appRunnerLogWindow() biz.AppRunnerLogSelector {
	return biz.AppRunnerLogSelector{
		Scope: biz.AppRunnerLogScopeAll,
		Since: time.Date(2026, 4, 20, 0, 0, 0, 0, time.UTC),
		Until: time.Date(2026, 5, 28, 0, 0, 0, 0, time.UTC),
	}
}

func TestAppRunnerLogUsecase_Page_QueriesAnyValidRange(t *testing.T) {
	f := newAppRunnerLogFixture(t)
	id := uuid.New()
	f.seed(t, id, time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC))

	page, err := f.usecase.Page(context.Background(), biz.AppRunnerLogPageQuery{
		Selector: appRunnerLogWindow(), Limit: 10,
	})

	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{id}, appRunnerLogPageIDs(page))
	require.False(t, page.HasNewer)
	require.False(t, page.HasOlder)
	require.Equal(t, id, page.Newest.ID)
	require.Equal(t, id, page.Oldest.ID)
}

func TestAppRunnerLogNameReader_UsesManagedServiceAPIUserAsDisplayName(t *testing.T) {
	reader := biz.NewAppRunnerLogNameReader(appRunnerLogNameStoreStub{})
	names, err := reader.Names(t.Context(), []*biz.AppRunnerLogEntry{{
		CreatedBy: "svc-riskgw", CreatedByRole: biz.AppRunnerLogCreatedByRoleEndUser,
		EnvironmentID: uuid.NewString(), Source: biz.AppRunnerLogSourceServiceAPI,
	}})

	require.NoError(t, err)
	require.Equal(t, "svc-riskgw", names.EndUser["svc-riskgw"])
}

func TestAppRunnerLogUsecase_Page_RequiresSinceBeforeUntil(t *testing.T) {
	f := newAppRunnerLogFixture(t)
	now := time.Date(2026, 5, 27, 12, 0, 0, 0, time.UTC)

	_, err := f.usecase.Page(context.Background(), biz.AppRunnerLogPageQuery{
		Selector: biz.AppRunnerLogSelector{
			Scope: biz.AppRunnerLogScopeAll, Since: now, Until: now,
		},
		Limit: 10,
	})

	require.ErrorIs(t, err, biz.ErrInvalidArgument)
}

func TestAppRunnerLogUsecase_Page_RejectsUnknownScope(t *testing.T) {
	f := newAppRunnerLogFixture(t)
	selector := appRunnerLogWindow()
	selector.Scope = ""

	_, err := f.usecase.Page(context.Background(), biz.AppRunnerLogPageQuery{Selector: selector, Limit: 10})

	require.ErrorIs(t, err, biz.ErrInvalidArgument)
}

func TestAppRunnerLogUsecase_Page_EachScopeReadsItsOwnStores(t *testing.T) {
	moment := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	managedID, builtInID := uuid.New(), uuid.New()
	tests := map[string]struct {
		scope   biz.AppRunnerLogScope
		wantIDs []uuid.UUID
	}{
		"all reads both": {
			scope:   biz.AppRunnerLogScopeAll,
			wantIDs: []uuid.UUID{managedID, builtInID},
		},
		"managed reads the enterprise table only": {
			scope:   biz.AppRunnerLogScopeManaged,
			wantIDs: []uuid.UUID{managedID},
		},
		"built-in reads the Dify table only": {
			scope:   biz.AppRunnerLogScopeBuiltIn,
			wantIDs: []uuid.UUID{builtInID},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			f := newAppRunnerLogFixture(t)
			f.seed(t, managedID, moment)
			f.seedBuiltIn(t, builtInID, moment.Add(-time.Minute), "web-app")
			selector := appRunnerLogWindow()
			selector.Scope = test.scope

			page, err := f.usecase.Page(context.Background(), biz.AppRunnerLogPageQuery{
				Selector: selector, Limit: 10,
			})

			require.NoError(t, err)
			require.Equal(t, test.wantIDs, appRunnerLogPageIDs(page))

			total, err := f.usecase.Count(context.Background(), selector)
			require.NoError(t, err)
			require.Equal(t, int64(len(test.wantIDs)), total)
		})
	}
}

// A run the built-in runtime served belongs to no environment, so a query that
// names one has to leave that store unread whatever scope it admitted --
// otherwise the store answers with exactly the rows the filter excluded.
func TestAppRunnerLogUsecase_NamingAnEnvironmentLeavesTheBuiltInStoreUnread(t *testing.T) {
	f := newAppRunnerLogFixture(t)
	moment := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	managedID, environmentID := uuid.New(), uuid.New()
	require.NoError(t, f.client.AppRunnerLog.Create().
		SetID(managedID).
		SetTimestamp(moment).
		SetAppID(uuid.New()).
		SetEnvironmentID(environmentID.String()).
		SetInvokeFrom("web-app").
		Exec(t.Context()))
	f.seedBuiltIn(t, uuid.New(), moment.Add(-time.Minute), "web-app")
	selector := appRunnerLogWindow()
	selector.EnvironmentIDIn = []string{environmentID.String()}

	page, err := f.usecase.Page(context.Background(), biz.AppRunnerLogPageQuery{
		Selector: selector, Limit: 10,
	})

	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{managedID}, appRunnerLogPageIDs(page))

	total, err := f.usecase.Count(context.Background(), selector)
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
}

// Both stores order by (timestamp, id), so one cursor walks the merged list.
// A shared millisecond is the case that decides it: the id has to break the tie
// the same way on both sides or a row is skipped or served twice.
func TestAppRunnerLogUsecase_Page_MergedCursorWalksCollidingTimestamps(t *testing.T) {
	f := newAppRunnerLogFixture(t)
	moment := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	ids := make([]uuid.UUID, 6)
	for i := range ids {
		ids[i] = uuid.New()
		if i%2 == 0 {
			f.seed(t, ids[i], moment)
		} else {
			f.seedBuiltIn(t, ids[i], moment, "service-api")
		}
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(b[:], a[:]) })
	selector := appRunnerLogWindow()

	var walked []uuid.UUID
	var cursor *biz.AppRunnerLogCursor
	for {
		page, err := f.usecase.Page(context.Background(), biz.AppRunnerLogPageQuery{
			Selector: selector, Cursor: cursor, Limit: 2,
		})
		require.NoError(t, err)
		walked = append(walked, appRunnerLogPageIDs(page)...)
		if !page.HasOlder {
			break
		}
		cursor = page.Oldest
	}
	require.Equal(t, ids, walked, "forward walk must visit every row exactly once")

	var back []uuid.UUID
	cursor = &biz.AppRunnerLogCursor{Timestamp: moment, ID: ids[len(ids)-1]}
	for {
		page, err := f.usecase.Page(context.Background(), biz.AppRunnerLogPageQuery{
			Selector: selector, Cursor: cursor, Direction: biz.AppRunnerLogOldestFirst, Limit: 2,
		})
		require.NoError(t, err)
		back = append(appRunnerLogPageIDs(page), back...)
		if !page.HasNewer {
			break
		}
		cursor = page.Newest
	}
	require.Equal(t, ids[:len(ids)-1], back, "backward walk must retrace the same rows")
}

// A page whose two stores have wildly different densities still comes back in
// one order, and the walk goes on after the thinner store runs dry.
func TestAppRunnerLogUsecase_Page_MergesWhenOneStoreRunsOutFirst(t *testing.T) {
	f := newAppRunnerLogFixture(t)
	base := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	builtInID := uuid.New()
	f.seedBuiltIn(t, builtInID, base.Add(4*time.Minute), "web-app")
	managedIDs := make([]uuid.UUID, 4)
	for i := range managedIDs {
		managedIDs[i] = uuid.New()
		f.seed(t, managedIDs[i], base.Add(time.Duration(i)*time.Minute))
	}
	wantNewestFirst := []uuid.UUID{builtInID, managedIDs[3], managedIDs[2], managedIDs[1], managedIDs[0]}
	selector := appRunnerLogWindow()

	first, err := f.usecase.Page(context.Background(), biz.AppRunnerLogPageQuery{
		Selector: selector, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, wantNewestFirst[:2], appRunnerLogPageIDs(first))
	require.True(t, first.HasOlder)

	rest, err := f.usecase.Page(context.Background(), biz.AppRunnerLogPageQuery{
		Selector: selector, Cursor: first.Oldest, Limit: 10,
	})
	require.NoError(t, err)
	require.Equal(t, wantNewestFirst[2:], appRunnerLogPageIDs(rest),
		"the exhausted store must not stop the other one")
	require.False(t, rest.HasOlder)
}

func TestAppRunnerLogUsecase_Page_ResolvesBuiltInVersionFromTheWorkflowRow(t *testing.T) {
	f := newAppRunnerLogFixture(t)
	moment := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	runID := uuid.New()
	workflowID := f.seedBuiltIn(t, runID, moment, "web-app")
	versionNumber := int32(4)
	require.NoError(t, f.dify.Workflow.Create().
		SetID(workflowID).
		SetTenantID(uuid.New()).
		SetAppID(uuid.New()).
		SetType("workflow").
		SetVersion(moment.Format(time.DateTime)).
		SetVersionNumber(versionNumber).
		SetMarkedName("appdeploy-e2e").
		SetGraph("{}").
		SetCreatedBy(uuid.New()).
		SetCreatedAt(moment).
		SetUpdatedAt(moment).
		Exec(t.Context()))

	page, err := f.usecase.Page(context.Background(), biz.AppRunnerLogPageQuery{
		Selector: appRunnerLogWindow(), Limit: 10,
	})

	require.NoError(t, err)
	require.Len(t, page.Rows, 1)
	require.Equal(t, biz.AppRunnerLogVersion{
		ID:            workflowID,
		MarkedName:    "appdeploy-e2e",
		VersionNumber: &versionNumber,
	}, page.Versions[page.Rows[0].VersionKey()])
}

// A version published before Dify numbered them leaves version_number unset,
// which the console renders from the marked name instead.
func TestAppRunnerLogUsecase_Page_LeavesBuiltInVersionNumberUnsetWhenDifyHasNone(t *testing.T) {
	f := newAppRunnerLogFixture(t)
	moment := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	workflowID := f.seedBuiltIn(t, uuid.New(), moment, "web-app")
	require.NoError(t, f.dify.Workflow.Create().
		SetID(workflowID).
		SetTenantID(uuid.New()).
		SetAppID(uuid.New()).
		SetType("workflow").
		SetVersion(moment.Format(time.DateTime)).
		SetMarkedName("appdeploy-e2e").
		SetGraph("{}").
		SetCreatedBy(uuid.New()).
		SetCreatedAt(moment).
		SetUpdatedAt(moment).
		Exec(t.Context()))

	page, err := f.usecase.Page(context.Background(), biz.AppRunnerLogPageQuery{
		Selector: appRunnerLogWindow(), Limit: 10,
	})

	require.NoError(t, err)
	require.Len(t, page.Rows, 1)
	version := page.Versions[page.Rows[0].VersionKey()]
	require.Equal(t, "appdeploy-e2e", version.MarkedName)
	require.Nil(t, version.VersionNumber)
}

func TestAppRunnerLogUsecase_Page_ReadsTheBuiltInChannelFromWorkflowAppLog(t *testing.T) {
	tests := map[string]biz.AppRunnerLogSource{
		"web-app":       biz.AppRunnerLogSourceWebApp,
		"service-api":   biz.AppRunnerLogSourceServiceAPI,
		"installed-app": biz.AppRunnerLogSourceExplore,
		"openapi":       biz.AppRunnerLogSourceOpenAPI,
	}
	for endUserType, want := range tests {
		t.Run(endUserType, func(t *testing.T) {
			f := newAppRunnerLogFixture(t)
			moment := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
			f.seedBuiltIn(t, uuid.New(), moment, endUserType)
			selector := appRunnerLogWindow()
			selector.Scope = biz.AppRunnerLogScopeBuiltIn

			page, err := f.usecase.Page(context.Background(), biz.AppRunnerLogPageQuery{
				Selector: selector, Limit: 10,
			})
			require.NoError(t, err)
			require.Len(t, page.Rows, 1)
			require.Equal(t, want, page.Rows[0].Source)

			selector.SourceIn = []biz.AppRunnerLogSource{want}
			filtered, err := f.usecase.Count(context.Background(), selector)
			require.NoError(t, err)
			require.Equal(t, int64(1), filtered, "the same channel must be filterable in SQL")
		})
	}
}

func TestAppRunnerLogUsecase_Count_ExcludesAppRunsWithoutWorkflowAppLog(t *testing.T) {
	f := newAppRunnerLogFixture(t)
	moment := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	f.seedBuiltInRun(t, uuid.New(), moment, uuid.New(), biz.AppRunnerLogCreatedByRoleAccount)
	selector := appRunnerLogWindow()
	selector.Scope = biz.AppRunnerLogScopeBuiltIn

	got, err := f.usecase.Count(context.Background(), selector)
	require.NoError(t, err)
	require.Zero(t, got)
}

func TestAppRunnerLogUsecase_Page_WalksBothDirectionsAndAlwaysReadsNewestFirst(t *testing.T) {
	f := newAppRunnerLogFixture(t)
	base := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	ids := make([]uuid.UUID, 5)
	for i := range ids {
		ids[i] = uuid.New()
		f.seed(t, ids[i], base.Add(time.Duration(i)*time.Minute))
	}
	newestFirst := []uuid.UUID{ids[4], ids[3], ids[2], ids[1], ids[0]}
	selector := appRunnerLogWindow()

	first, err := f.usecase.Page(context.Background(), biz.AppRunnerLogPageQuery{
		Selector: selector, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, newestFirst[:2], appRunnerLogPageIDs(first))
	require.True(t, first.HasOlder)
	require.False(t, first.HasNewer, "the newest page has nothing above it")

	second, err := f.usecase.Page(context.Background(), biz.AppRunnerLogPageQuery{
		Selector: selector, Cursor: first.Oldest, Direction: biz.AppRunnerLogNewestFirst, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, newestFirst[2:4], appRunnerLogPageIDs(second))
	require.True(t, second.HasOlder)
	require.True(t, second.HasNewer)

	last, err := f.usecase.Page(context.Background(), biz.AppRunnerLogPageQuery{
		Selector: selector, Cursor: second.Oldest, Direction: biz.AppRunnerLogNewestFirst, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, newestFirst[4:], appRunnerLogPageIDs(last))
	require.False(t, last.HasOlder, "the oldest page has nothing below it")

	back, err := f.usecase.Page(context.Background(), biz.AppRunnerLogPageQuery{
		Selector: selector, Cursor: last.Newest, Direction: biz.AppRunnerLogOldestFirst, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, newestFirst[2:4], appRunnerLogPageIDs(back),
		"walking back must return the page just left, still newest first")
	require.True(t, back.HasNewer)
	require.True(t, back.HasOlder)
}

// An empty page token with OLDEST_FIRST asks for the last page.
func TestAppRunnerLogUsecase_Page_OldestFirstWithoutCursorIsTheLastPage(t *testing.T) {
	f := newAppRunnerLogFixture(t)
	base := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	ids := make([]uuid.UUID, 3)
	for i := range ids {
		ids[i] = uuid.New()
		f.seed(t, ids[i], base.Add(time.Duration(i)*time.Minute))
	}

	page, err := f.usecase.Page(context.Background(), biz.AppRunnerLogPageQuery{
		Selector: appRunnerLogWindow(), Direction: biz.AppRunnerLogOldestFirst, Limit: 2,
	})

	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{ids[1], ids[0]}, appRunnerLogPageIDs(page))
	require.True(t, page.HasNewer)
	require.False(t, page.HasOlder)
}

func TestAppRunnerLogUsecase_Page_ResolvesVersionThroughRevisionAndOperation(t *testing.T) {
	f := newAppRunnerLogFixture(t)
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	tenantID, appID, environmentID := uuid.New(), uuid.New(), uuid.New()
	deploymentID, revisionID, operationID := uuid.New(), uuid.New(), uuid.New()
	sourceVersionID := uuid.New()
	markedName, versionNumber := "release candidate", int32(7)

	operation := newQueryOperation(
		operationID, tenantID, appID, environmentID,
		biz.DeploymentOperationStatusSucceeded, now,
	)
	operation.SourceVersionID = sourceVersionID
	operation.SourceVersionName = &markedName
	operation.SourceVersionNumber = &versionNumber
	f.repos.seedOperation(t, operation)
	deployment := biz.NewDeployment(biz.DeploymentRef{
		TenantID: tenantID, AppID: appID, EnvironmentID: environmentID,
	}, now)
	deployment.ID = deploymentID
	f.repos.seedDeployment(t, deployment)
	artifact := &appdeploy.Artifact{Kind: appdeploy.KindWorkflow, DSL: []byte("app:\n  name: versioned\n")}
	artifact.DSLHash = artifact.ComputeDSLHash()
	artifact.Digest = artifact.ComputeDigest()
	f.repos.seedRevision(t, &biz.DeploymentRevision{
		ID: revisionID, DeploymentID: deploymentID, OperationID: operationID,
		Status: appdeploy.RevisionStatusReady,
		Target: &biz.DeploymentTarget{
			ArtifactID:      createArtifactInTx(t, f.repos.artifacts, tenantID, appID, artifact),
			SourceVersionID: sourceVersionID,
			Kind:            appdeploy.KindWorkflow,
		},
		CreatedAt: now,
	})
	require.NoError(t, f.client.AppRunnerLog.Create().
		SetID(uuid.New()).
		SetTimestamp(now).
		SetAppID(appID).
		SetRevisionID(revisionID.String()).
		SetInvokeFrom("web-app").
		Exec(t.Context()))

	page, err := f.usecase.Page(context.Background(), biz.AppRunnerLogPageQuery{
		Selector: appRunnerLogWindow(), Limit: 10,
	})

	require.NoError(t, err)
	require.Len(t, page.Rows, 1)
	require.Equal(t, biz.AppRunnerLogVersion{
		ID:            sourceVersionID,
		MarkedName:    markedName,
		VersionNumber: &versionNumber,
	}, page.Versions[revisionID.String()])
}

func TestAppRunnerLogUsecase_Count_SkipsTheManagedStoreOutsideItsScope(t *testing.T) {
	f := newAppRunnerLogFixture(t)
	f.seed(t, uuid.New(), time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC))
	selector := appRunnerLogWindow()

	total, err := f.usecase.Count(context.Background(), selector)
	require.NoError(t, err)
	require.Equal(t, int64(1), total)

	selector.Scope = biz.AppRunnerLogScopeBuiltIn
	builtIn, err := f.usecase.Count(context.Background(), selector)
	require.NoError(t, err)
	require.Zero(t, builtIn)
}

func TestAppRunnerLogLookback_UsesRollingRetentionWindow(t *testing.T) {
	retention, err := biz.NewAppRunnerLogRetention(30)
	require.NoError(t, err)
	lookback := biz.NewAppRunnerLogLookback(retention)
	now := time.Date(2026, 8, 20, 15, 4, 5, 0, time.UTC)
	wantStart := time.Date(2026, 7, 21, 15, 4, 5, 0, time.UTC)

	require.Equal(t, wantStart, lookback.Start(now))
	require.Equal(t, wantStart, lookback.ClampSince(now.AddDate(0, 0, -90), now))

	inside := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	require.Equal(t, inside, lookback.ClampSince(inside, now))
}

func TestNewAppRunnerLogRetention_RejectsRetentionBelowOneDay(t *testing.T) {
	for _, days := range []int{0, -1} {
		_, err := biz.NewAppRunnerLogRetention(days)
		require.Error(t, err)
	}
}

func TestAppRunnerLogStatus_ValidAcceptsExactlyGraphonSpellings(t *testing.T) {
	graphon := []biz.AppRunnerLogStatus{
		"running", "succeeded", "failed", "partial-succeeded", "stopped", "paused",
	}
	require.Equal(t, graphon, []biz.AppRunnerLogStatus{
		biz.AppRunnerLogStatusRunning,
		biz.AppRunnerLogStatusSucceeded,
		biz.AppRunnerLogStatusFailed,
		biz.AppRunnerLogStatusPartialSucceeded,
		biz.AppRunnerLogStatusStopped,
		biz.AppRunnerLogStatusPaused,
	}, "the constants are graphon's WorkflowExecutionStatus values verbatim")
	for _, status := range graphon {
		require.True(t, status.Valid())
	}
	// Graphon declares "scheduled" and never writes it; "abandoned" is the app
	// runner's own word for a run whose worker returned no verdict.
	for _, unknown := range []biz.AppRunnerLogStatus{
		"", "partial_succeeded", "success", "failure", "scheduled", "abandoned",
	} {
		require.False(t, unknown.Valid(), "unknown spelling %q must not classify", unknown)
	}
}

func TestAppRunnerLogUsecase_ManagedAppActivityCountsEachEnvironmentLikeTheLog(t *testing.T) {
	f := newAppRunnerLogFixture(t)
	now := time.Now().UTC()
	appID := uuid.New()
	prod, staging, quiet := uuid.NewString(), uuid.NewString(), uuid.NewString()
	managed := func(environmentID, status string, at time.Time) {
		require.NoError(t, f.client.AppRunnerLog.Create().
			SetID(uuid.New()).
			SetTimestamp(at).
			SetAppID(appID).
			SetEnvironmentID(environmentID).
			SetWorkflowStatus(status).
			SetInvokeFrom("service-api").
			Exec(t.Context()))
	}
	managed(prod, "succeeded", now.Add(-time.Hour))
	managed(prod, "failed", now.Add(-2*time.Hour))
	managed(prod, "running", now.Add(-3*time.Hour))
	managed(prod, "stopped", now.Add(-4*time.Hour))
	managed(staging, "succeeded", now.Add(-30*time.Minute))
	managed(quiet, "succeeded", now.Add(-72*time.Hour))
	require.NoError(t, f.client.AppRunnerLog.Create().
		SetID(uuid.New()).SetTimestamp(now.Add(-time.Minute)).SetAppID(uuid.New()).
		SetEnvironmentID(prod).SetWorkflowStatus("failed").SetInvokeFrom("service-api").
		Exec(t.Context()))

	activity, err := f.usecase.ManagedAppActivity(t.Context(), appID)
	require.NoError(t, err)
	require.WithinDuration(t, now.Add(-24*time.Hour), activity.Since, time.Minute)
	byEnvironment := map[string]biz.AppEnvironmentActivity{}
	for _, environment := range activity.Environments {
		byEnvironment[environment.EnvironmentID] = environment
	}
	require.NotContains(t, byEnvironment, "", "Dify reports built-in")
	require.Equal(t, int64(4), byEnvironment[prod].InvocationCount)
	require.Equal(t, int64(2), byEnvironment[prod].ErrorCount, "failed and in-flight count, stopped does not")
	require.WithinDuration(t, now.Add(-time.Hour), *byEnvironment[prod].LastInvokedAt, time.Second)
	require.Equal(t, int64(1), byEnvironment[staging].InvocationCount)
	require.Zero(t, byEnvironment[staging].ErrorCount)
	require.Zero(t, byEnvironment[quiet].InvocationCount)
	require.WithinDuration(t, now.Add(-72*time.Hour), *byEnvironment[quiet].LastInvokedAt, time.Second,
		"a call outside the window is still the last one")
}

func TestAppRunnerLogUsecase_ManagedAppInvocationsSplitsEachAppByEnvironmentWithoutBuiltIn(t *testing.T) {
	f := newAppRunnerLogFixture(t)
	now := time.Now().UTC()
	runID := uuid.New()
	f.seedBuiltIn(t, runID, now.Add(-time.Hour), "web-app")
	run, err := f.dify.WorkflowRun.Get(t.Context(), runID)
	require.NoError(t, err)
	mixed, managedOnly := run.AppID, uuid.New()
	prod, staging := uuid.NewString(), uuid.NewString()
	managed := func(appID uuid.UUID, environmentID string, at time.Time) {
		require.NoError(t, f.client.AppRunnerLog.Create().
			SetID(uuid.New()).
			SetTimestamp(at).
			SetAppID(appID).
			SetEnvironmentID(environmentID).
			SetWorkflowStatus("succeeded").
			SetInvokeFrom("service-api").
			Exec(t.Context()))
	}
	managed(mixed, prod, now.Add(-time.Hour))
	managed(managedOnly, staging, now.Add(-time.Hour))
	managed(managedOnly, staging, now.Add(-2*time.Hour))
	managed(managedOnly, staging, now.Add(-30*time.Hour))

	every, err := f.usecase.ManagedAppInvocations(t.Context(), biz.AppInvocationQuery{})
	require.NoError(t, err)
	require.Equal(t, biz.AppInvocations{
		mixed:       {prod: 1},
		managedOnly: {staging: 2},
	}, every)

	narrowed, err := f.usecase.ManagedAppInvocations(t.Context(), biz.AppInvocationQuery{AppIDs: []uuid.UUID{managedOnly}})
	require.NoError(t, err)
	require.Equal(t, biz.AppInvocations{managedOnly: {staging: 2}}, narrowed)
}
