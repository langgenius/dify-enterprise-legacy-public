package data

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
)

func newAppRunnerLogRepoFixture(t *testing.T) (biz.AppRunnerLogRepo, *testData) {
	t.Helper()
	td, _ := newTestData(t)
	return NewAppRunnerLogRepo(td.EnterpriseClient()), td
}

func seedAppRunnerLog(t *testing.T, d *testData, tenant, env, revisionID, status string, ts time.Time) uuid.UUID {
	t.Helper()
	row, err := (*ent.Client)(d.EnterpriseClient()).AppRunnerLog.Create().
		SetTimestamp(ts).
		SetAppID(uuid.New()).
		SetTenantID(tenant).
		SetEnvironmentID(env).
		SetRevisionID(revisionID).
		SetWorkflowStatus(status).
		SetInvokeFrom("web-app").
		Save(t.Context())
	require.NoError(t, err)
	return row.ID
}

func appRunnerLogIDs(rows []*biz.AppRunnerLogEntry) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids
}

// The app runner writes "abandoned" for a run whose worker returned no verdict.
// It is outside graphon's vocabulary and the console gives it no word of its
// own, so it reads as failed and explains itself in its error message.
func TestAppRunnerLogRepo_ListKeysetClassifiesTheStatusColumn(t *testing.T) {
	repo, data := newAppRunnerLogRepoFixture(t)
	now := time.Date(2026, 5, 27, 12, 0, 0, 0, time.UTC)
	seedAppRunnerLog(t, data, "ws", "env", "r", "partial-succeeded", now.Add(-time.Hour))
	seedAppRunnerLog(t, data, "ws", "env", "r", appdeploy.WorkflowStatusAbandoned, now.Add(-2*time.Hour))
	seedAppRunnerLog(t, data, "ws", "env", "r", "not-a-status", now.Add(-3*time.Hour))

	got, err := repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
		Selector: biz.AppRunnerLogSelector{Since: now.Add(-24 * time.Hour), Until: now},
		Limit:    10,
	})

	require.NoError(t, err)
	require.Len(t, got, 3)
	require.Equal(t, biz.AppRunnerLogStatusPartialSucceeded, got[0].WorkflowStatus)
	require.Equal(t, biz.AppRunnerLogStatusFailed, got[1].WorkflowStatus)
	require.Empty(t, got[2].WorkflowStatus, "a word nothing writes still reads as no status")
}

// Reading and filtering share one table, so a run the console shows as failed
// is a run a filter on failed returns. They drifted apart once already.
func TestAppRunnerLogRepo_FilteringFailedReturnsWhatItDisplaysAsFailed(t *testing.T) {
	repo, data := newAppRunnerLogRepoFixture(t)
	now := time.Date(2026, 5, 27, 12, 0, 0, 0, time.UTC)
	seedAppRunnerLog(t, data, "ws", "env", "r", "failed", now.Add(-time.Hour))
	seedAppRunnerLog(t, data, "ws", "env", "r", appdeploy.WorkflowStatusAbandoned, now.Add(-2*time.Hour))
	seedAppRunnerLog(t, data, "ws", "env", "r", "succeeded", now.Add(-3*time.Hour))

	got, err := repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
		Selector: biz.AppRunnerLogSelector{
			Since:    now.Add(-24 * time.Hour),
			Until:    now,
			StatusIn: []biz.AppRunnerLogStatus{biz.AppRunnerLogStatusFailed},
		},
		Limit: 10,
	})

	require.NoError(t, err)
	require.Len(t, got, 2, "the abandoned run displays as failed, so it must filter as failed")
	for _, row := range got {
		require.Equal(t, biz.AppRunnerLogStatusFailed, row.WorkflowStatus)
	}
}

func TestAppRunnerLogRepo_ListKeysetDefaultsToCrossWorkspace(t *testing.T) {
	repo, data := newAppRunnerLogRepoFixture(t)
	now := time.Date(2026, 5, 27, 12, 0, 0, 0, time.UTC)
	seedAppRunnerLog(t, data, "ws-a", "env1", "b1", "succeeded", now.Add(-1*time.Hour))
	seedAppRunnerLog(t, data, "ws-b", "env2", "b2", "succeeded", now.Add(-2*time.Hour))

	got, err := repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
		Selector: biz.AppRunnerLogSelector{Since: now.Add(-24 * time.Hour), Until: now},
		Limit:    10,
	})

	require.NoError(t, err)
	require.Len(t, got, 2, "admin should see both workspaces by default")
}

func TestAppRunnerLogRepo_ListKeysetFiltersByWorkspace(t *testing.T) {
	repo, data := newAppRunnerLogRepoFixture(t)
	now := time.Date(2026, 5, 27, 12, 0, 0, 0, time.UTC)
	seedAppRunnerLog(t, data, "ws-a", "env1", "b1", "succeeded", now.Add(-1*time.Hour))
	seedAppRunnerLog(t, data, "ws-b", "env2", "b2", "succeeded", now.Add(-2*time.Hour))

	got, err := repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
		Selector: biz.AppRunnerLogSelector{
			Since: now.Add(-24 * time.Hour), Until: now, WorkspaceIDIn: []string{"ws-a"},
		},
		Limit: 10,
	})

	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, "ws-a", got[0].TenantID)
}

// Colliding timestamps are what makes the id half of the cursor load-bearing:
// walking either way has to step over the rows already seen, no more and no
// fewer.
func TestAppRunnerLogRepo_ListKeysetWalksTiedTimestampsBothWays(t *testing.T) {
	repo, data := newAppRunnerLogRepoFixture(t)
	client := (*ent.Client)(data.EnterpriseClient())
	tied := time.Date(2026, 5, 27, 12, 0, 0, 0, time.UTC)
	ids := []uuid.UUID{
		uuid.MustParse("00000000-0000-0000-0000-000000000001"),
		uuid.MustParse("00000000-0000-0000-0000-000000000002"),
		uuid.MustParse("00000000-0000-0000-0000-000000000003"),
	}
	for _, id := range ids {
		require.NoError(t, client.AppRunnerLog.Create().SetID(id).SetTimestamp(tied).SetAppID(uuid.New()).SetInvokeFrom("web-app").Exec(t.Context()))
	}
	selector := biz.AppRunnerLogSelector{Since: tied.Add(-time.Hour), Until: tied.Add(time.Hour)}

	newest, err := repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
		Selector: selector, Direction: biz.AppRunnerLogNewestFirst, Limit: 2,
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{ids[2], ids[1]}, appRunnerLogIDs(newest))

	older, err := repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
		Selector:  selector,
		Direction: biz.AppRunnerLogNewestFirst,
		Cursor:    &biz.AppRunnerLogCursor{Timestamp: tied, ID: ids[1]},
		Limit:     2,
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{ids[0]}, appRunnerLogIDs(older))

	newer, err := repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
		Selector:  selector,
		Direction: biz.AppRunnerLogOldestFirst,
		Cursor:    &biz.AppRunnerLogCursor{Timestamp: tied, ID: ids[0]},
		Limit:     2,
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{ids[1], ids[2]}, appRunnerLogIDs(newer))
}

func TestAppRunnerLogRepo_ListKeysetRejectsNonPositiveLimit(t *testing.T) {
	repo, _ := newAppRunnerLogRepoFixture(t)

	rows, err := repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{})

	require.ErrorIs(t, err, biz.ErrInvalidArgument)
	require.Nil(t, rows)
}

func TestAppRunnerLogRepo_CountsTotalAndPerEnvironment(t *testing.T) {
	repo, data := newAppRunnerLogRepoFixture(t)
	now := time.Date(2026, 5, 27, 12, 0, 0, 0, time.UTC)
	seedAppRunnerLog(t, data, "ws", "env-a", "r", "succeeded", now.Add(-time.Hour))
	seedAppRunnerLog(t, data, "ws", "env-a", "r", "failed", now.Add(-2*time.Hour))
	seedAppRunnerLog(t, data, "ws", "env-b", "r", "failed", now.Add(-3*time.Hour))
	seedAppRunnerLog(t, data, "ws", "env-b", "r", "failed", now.AddDate(0, 0, -3))
	selector := biz.AppRunnerLogSelector{Since: now.Add(-24 * time.Hour), Until: now}

	total, err := repo.Count(t.Context(), selector)
	require.NoError(t, err)
	require.Equal(t, int64(3), total)

	byEnvironment, err := repo.CountByEnvironment(t.Context(), selector)
	require.NoError(t, err)
	require.Equal(t, map[string]int64{"env-a": 2, "env-b": 1}, byEnvironment)

	selector.StatusIn = []biz.AppRunnerLogStatus{biz.AppRunnerLogStatusFailed}
	failed, err := repo.CountByEnvironment(t.Context(), selector)
	require.NoError(t, err)
	require.Equal(t, map[string]int64{"env-a": 1, "env-b": 1}, failed)
}

func TestAppRunnerLogRepo_LatestByEnvironmentReadsTheNewestMatchingRun(t *testing.T) {
	repo, data := newAppRunnerLogRepoFixture(t)
	now := time.Date(2026, 5, 27, 12, 0, 0, 0, time.UTC)
	seedAppRunnerLog(t, data, "ws", "env-a", "r", "succeeded", now.Add(-3*time.Hour))
	seedAppRunnerLog(t, data, "ws", "env-a", "r", "succeeded", now.Add(-time.Hour+500*time.Millisecond))
	seedAppRunnerLog(t, data, "ws", "env-a", "r", "succeeded", now.Add(time.Hour))
	seedAppRunnerLog(t, data, "ws", "env-b", "r", "failed", now.Add(-2*time.Hour))
	seedAppRunnerLog(t, data, "ws-other", "env-c", "r", "failed", now.Add(-time.Hour))

	latest, err := repo.LatestByEnvironment(t.Context(), biz.AppRunnerLogSelector{
		Since:         now.Add(-24 * time.Hour),
		Until:         now,
		WorkspaceIDIn: []string{"ws"},
	})

	require.NoError(t, err)
	require.Equal(t, map[string]time.Time{
		"env-a": now.Add(-time.Hour + 500*time.Millisecond),
		"env-b": now.Add(-2 * time.Hour),
	}, latest)
}

func TestAppRunnerLogRepo_CountsPerDeploymentWithinOneEnvironment(t *testing.T) {
	repo, testData := newAppRunnerLogRepoFixture(t)
	now := time.Date(2026, 5, 27, 12, 0, 0, 0, time.UTC)
	seed := func(environmentID, deploymentID string, ts time.Time) {
		t.Helper()
		require.NoError(t, (*ent.Client)(testData.EnterpriseClient()).AppRunnerLog.Create().
			SetTimestamp(ts).
			SetAppID(uuid.New()).
			SetEnvironmentID(environmentID).
			SetDeploymentID(deploymentID).
			Exec(t.Context()))
	}
	seed("env-a", "deployment-1", now.Add(-time.Hour))
	seed("env-a", "deployment-1", now.Add(-2*time.Hour))
	seed("env-a", "deployment-2", now.Add(-3*time.Hour))
	seed("env-a", "deployment-1", now.Add(-30*time.Hour))
	seed("env-b", "deployment-3", now.Add(-time.Hour))

	counts, err := repo.CountByDeployment(t.Context(), biz.AppRunnerLogSelector{
		EnvironmentIDIn: []string{"env-a"},
		Since:           now.Add(-24 * time.Hour),
		Until:           now,
	})

	require.NoError(t, err)
	require.Equal(t, map[string]int64{"deployment-1": 2, "deployment-2": 1}, counts)
}

func TestAppRunnerLogRepo_ListKeysetMatchesSelectorSemantics(t *testing.T) {
	repo, data := newAppRunnerLogRepoFixture(t)
	client := (*ent.Client)(data.EnterpriseClient())
	since := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	until := since.Add(time.Hour)
	appA := uuid.MustParse("10000000-0000-0000-0000-000000000001")
	appB := uuid.MustParse("10000000-0000-0000-0000-000000000002")
	appC := uuid.MustParse("10000000-0000-0000-0000-000000000003")
	entries := []*biz.AppRunnerLogEntry{
		{
			ID: uuid.MustParse("00000000-0000-0000-0000-000000000001"), Timestamp: since,
			TenantID: "ws-a", EnvironmentID: "env-a", AppID: appA,
			WorkflowStatus: "failed", CreatedBy: "Alice", TraceID: "trace-alpha",
			Source: biz.AppRunnerLogSourceWebApp,
		},
		{
			ID: uuid.MustParse("00000000-0000-0000-0000-000000000002"), Timestamp: since.Add(time.Minute),
			TenantID: "ws-b", EnvironmentID: "env-b", AppID: appB,
			WorkflowStatus: "succeeded", CreatedBy: "Bob", TraceID: "trace-beta",
			Source: biz.AppRunnerLogSourceServiceAPI,
		},
		{
			ID: uuid.MustParse("00000000-0000-0000-0000-000000000003"), Timestamp: since.Add(2 * time.Minute),
			TenantID: "ws-a", EnvironmentID: "env-c", AppID: appC,
			WorkflowStatus: "failed", CreatedBy: "Carol", TraceID: "trace-gamma",
			Source: biz.AppRunnerLogSourceWebApp,
		},
		{
			ID: uuid.MustParse("00000000-0000-0000-0000-000000000004"), Timestamp: until,
			TenantID: "ws-a", EnvironmentID: "env-a", AppID: appA,
			WorkflowStatus: "failed", CreatedBy: "Alice", TraceID: "trace-delta",
			Source: biz.AppRunnerLogSourceWebApp,
		},
	}
	invokeFrom := map[uuid.UUID]string{
		entries[0].ID: "web-app",
		entries[1].ID: "service-api",
		entries[2].ID: "web-app",
		entries[3].ID: "web-app",
	}
	for _, entry := range entries {
		require.NoError(t, client.AppRunnerLog.Create().
			SetID(entry.ID).
			SetTimestamp(entry.Timestamp).
			SetTenantID(entry.TenantID).
			SetEnvironmentID(entry.EnvironmentID).
			SetAppID(entry.AppID).
			SetWorkflowStatus(string(entry.WorkflowStatus)).
			SetCreatedBy(entry.CreatedBy).
			SetTraceID(entry.TraceID).
			SetInvokeFrom(invokeFrom[entry.ID]).
			Exec(t.Context()))
	}

	base := biz.AppRunnerLogSelector{Since: since, Until: until}
	withSelector := func(mutate func(*biz.AppRunnerLogSelector)) biz.AppRunnerLogSelector {
		selector := base
		mutate(&selector)
		return selector
	}
	tests := map[string]struct {
		selector biz.AppRunnerLogSelector
		want     []uuid.UUID
	}{
		"time range is lower inclusive and upper exclusive": {
			selector: base,
			want:     []uuid.UUID{entries[0].ID, entries[1].ID, entries[2].ID},
		},
		"workspace filter": {
			selector: withSelector(func(s *biz.AppRunnerLogSelector) { s.WorkspaceIDIn = []string{"ws-a"} }),
			want:     []uuid.UUID{entries[0].ID, entries[2].ID},
		},
		"environment filter": {
			selector: withSelector(func(s *biz.AppRunnerLogSelector) { s.EnvironmentIDIn = []string{"env-b"} }),
			want:     []uuid.UUID{entries[1].ID},
		},
		"app filter": {
			selector: withSelector(func(s *biz.AppRunnerLogSelector) { s.AppIDIn = []uuid.UUID{appA} }),
			want:     []uuid.UUID{entries[0].ID},
		},
		"status filter": {
			selector: withSelector(func(s *biz.AppRunnerLogSelector) {
				s.StatusIn = []biz.AppRunnerLogStatus{biz.AppRunnerLogStatusFailed}
			}),
			want: []uuid.UUID{entries[0].ID, entries[2].ID},
		},
		"source filter names a channel": {
			selector: withSelector(func(s *biz.AppRunnerLogSelector) {
				s.SourceIn = []biz.AppRunnerLogSource{biz.AppRunnerLogSourceServiceAPI}
			}),
			want: []uuid.UUID{entries[1].ID},
		},
		"source filter web app": {
			selector: withSelector(func(s *biz.AppRunnerLogSelector) {
				s.SourceIn = []biz.AppRunnerLogSource{biz.AppRunnerLogSourceWebApp}
			}),
			want: []uuid.UUID{entries[0].ID, entries[2].ID},
		},
		"end user exact filter": {
			selector: withSelector(func(s *biz.AppRunnerLogSelector) { s.CreatedByEquals = "Alice" }),
			want:     []uuid.UUID{entries[0].ID},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			rows, err := repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
				Selector:  test.selector,
				Direction: biz.AppRunnerLogOldestFirst,
				Limit:     len(entries) + 1,
			})
			require.NoError(t, err)
			require.Equal(t, test.want, appRunnerLogIDs(rows))
		})
	}
}

func TestAppRunnerLogRepo_FiltersByLatestApplicationName(t *testing.T) {
	repo, data := newAppRunnerLogRepoFixture(t)
	operations := NewDeploymentOperationRepo(data.enterprise)
	now := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	workspaceID, environmentID := uuid.New(), uuid.New()
	matchingAppID, otherAppID := uuid.New(), uuid.New()
	seedDeploymentOperationApp(t, operations, workspaceID, matchingAppID, environmentID, "Old Billing", now.Add(-time.Hour))
	seedDeploymentOperationApp(t, operations, workspaceID, matchingAppID, environmentID, "Customer Support", now)
	seedDeploymentOperationApp(t, operations, workspaceID, otherAppID, environmentID, "Billing", now)
	matchingLogID := seedAppRunnerLog(t, data, workspaceID.String(), environmentID.String(), "revision-a", "succeeded", now)
	require.NoError(t, (*ent.Client)(data.EnterpriseClient()).AppRunnerLog.UpdateOneID(matchingLogID).
		SetAppID(matchingAppID).Exec(t.Context()))
	otherLogID := seedAppRunnerLog(t, data, workspaceID.String(), environmentID.String(), "revision-b", "succeeded", now)
	require.NoError(t, (*ent.Client)(data.EnterpriseClient()).AppRunnerLog.UpdateOneID(otherLogID).
		SetAppID(otherAppID).Exec(t.Context()))

	rows, err := repo.ListKeyset(t.Context(), biz.AppRunnerLogPageQuery{
		Selector: biz.AppRunnerLogSelector{
			Since:           now.Add(-time.Minute),
			Until:           now.Add(time.Minute),
			AppNameContains: "support",
		},
		Limit: 10,
	})

	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{matchingLogID}, appRunnerLogIDs(rows))
}

func TestAppRunnerLogSourceOf_RejectsUnknownChannels(t *testing.T) {
	webApp, err := appRunnerLogSourceOf("web-app")
	require.NoError(t, err)
	require.Equal(t, biz.AppRunnerLogSourceWebApp, webApp)
	serviceAPI, err := appRunnerLogSourceOf("service-api")
	require.NoError(t, err)
	require.Equal(t, biz.AppRunnerLogSourceServiceAPI, serviceAPI)
	_, err = appRunnerLogSourceOf("")
	require.Error(t, err)
}
