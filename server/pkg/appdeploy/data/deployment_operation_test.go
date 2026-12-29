package data

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

func TestDeploymentOperationRepo_PersistsLifecycleAndQueriesLatestByRef(t *testing.T) {
	testData, _ := newTestData(t)
	repo := NewDeploymentOperationRepo(testData.enterprise)
	requestedAt := time.Date(2026, 8, 2, 1, 2, 3, 4000, time.UTC)
	operation := newProcessingDeploymentOperation(requestedAt)

	require.NoError(t, repo.CreateProcessing(t.Context(), operation))
	environmentName := "production"
	version := "3"
	versionName := "stable"
	snapshot := biz.DeploymentOperationSnapshot{
		EnvironmentName:   &environmentName,
		SourceVersion:     &version,
		SourceVersionName: &versionName,
	}
	startedAt := requestedAt.Add(time.Second)
	require.NoError(t, repo.MarkDeploying(t.Context(), biz.MarkDeploymentOperationDeployingCmd{
		ID:        operation.ID,
		Snapshot:  snapshot,
		StartedAt: startedAt,
	}))
	finalizedAt := startedAt.Add(2 * time.Second)
	require.NoError(t, succeedDeploymentOperationInTx(t.Context(), repo, biz.FinalizeDeploymentOperationCmd{
		ID:          operation.ID,
		Snapshot:    snapshot,
		FinalizedAt: finalizedAt,
	}))

	got, err := repo.Get(t.Context(), operation.ID)
	require.NoError(t, err)
	require.Equal(t, biz.DeploymentOperationStatusSucceeded, got.Status)
	require.Equal(t, &environmentName, got.EnvironmentName)
	require.Equal(t, &version, got.SourceVersion)
	require.Equal(t, &versionName, got.SourceVersionName)
	require.NotNil(t, got.StartedAt)
	require.True(t, got.StartedAt.Equal(startedAt))
	require.NotNil(t, got.FinalizedAt)
	require.True(t, got.FinalizedAt.Equal(finalizedAt))

	rows, total, err := repo.ListPage(t.Context(), biz.DeploymentOperationSelector{
		TenantIDs:      []uuid.UUID{operation.TenantID},
		EnvironmentIDs: []uuid.UUID{operation.EnvironmentID},
		Statuses:       []biz.DeploymentOperationStatus{biz.DeploymentOperationStatusSucceeded},
	}, pagination.PageOption{PageNumber: 1, ResultPerPage: 20})
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Len(t, rows, 1)
	require.Equal(t, operation.ID, rows[0].ID)

	ref := biz.DeploymentRef{
		TenantID:      operation.TenantID,
		AppID:         operation.AppID,
		EnvironmentID: operation.EnvironmentID,
	}
	latest, err := repo.ListLatestByRefs(t.Context(), []biz.DeploymentRef{ref})
	require.NoError(t, err)
	require.Equal(t, operation.ID, latest[ref].ID)
}

func TestDeploymentOperationRepo_ReadsTheNewestOperationOfEveryRefAtOnce(t *testing.T) {
	testData, _ := newTestData(t)
	repo := NewDeploymentOperationRepo(testData.enterprise)
	base := time.Date(2026, 8, 2, 1, 0, 0, 0, time.UTC)

	first := newProcessingDeploymentOperation(base)
	elsewhere := newProcessingDeploymentOperation(base.Add(time.Hour))
	elsewhere.TenantID, elsewhere.AppID = first.TenantID, first.AppID
	superseded := newProcessingDeploymentOperation(base.Add(time.Minute))
	superseded.TenantID, superseded.AppID, superseded.EnvironmentID = first.TenantID, first.AppID, first.EnvironmentID
	crossed := newProcessingDeploymentOperation(base.Add(2 * time.Hour))
	crossed.TenantID, crossed.EnvironmentID = first.TenantID, elsewhere.EnvironmentID
	for _, operation := range []*biz.DeploymentOperation{first, elsewhere, superseded, crossed} {
		require.NoError(t, repo.CreateProcessing(t.Context(), operation))
	}

	refOf := func(operation *biz.DeploymentOperation) biz.DeploymentRef {
		return biz.DeploymentRef{
			TenantID:      operation.TenantID,
			AppID:         operation.AppID,
			EnvironmentID: operation.EnvironmentID,
		}
	}
	unused := refOf(newProcessingDeploymentOperation(base))
	latest, err := repo.ListLatestByRefs(t.Context(), []biz.DeploymentRef{
		refOf(first),
		refOf(elsewhere),
		refOf(first),
		unused,
	})
	require.NoError(t, err)
	require.Len(t, latest, 2)
	require.Equal(t, superseded.ID, latest[refOf(first)].ID)
	require.Equal(t, elsewhere.ID, latest[refOf(elsewhere)].ID)
	require.NotContains(t, latest, refOf(crossed))
	require.NotContains(t, latest, unused)
}

func TestDeploymentOperationRepo_FailsActiveOperationsWithDistinctOutcomes(t *testing.T) {
	testData, _ := newTestData(t)
	repo := NewDeploymentOperationRepo(testData.enterprise)
	requestedAt := time.Date(2026, 8, 2, 1, 2, 3, 0, time.UTC)
	processing := newProcessingDeploymentOperation(requestedAt)
	deploying := newProcessingDeploymentOperation(requestedAt.Add(time.Second))
	deploying.EnvironmentID = processing.EnvironmentID
	require.NoError(t, repo.CreateProcessing(t.Context(), processing))
	require.NoError(t, repo.CreateProcessing(t.Context(), deploying))
	require.NoError(t, repo.MarkDeploying(t.Context(), biz.MarkDeploymentOperationDeployingCmd{
		ID:        deploying.ID,
		StartedAt: requestedAt.Add(2 * time.Second),
	}))

	affected, err := failActiveDeploymentOperationsByEnvironmentInTx(t.Context(), repo, biz.FailDeploymentOperationsByEnvironmentCmd{
		EnvironmentID: processing.EnvironmentID,
		FinalizedAt:   requestedAt.Add(3 * time.Second),
	})
	require.NoError(t, err)
	require.Equal(t, 2, affected)

	refused, err := repo.Get(t.Context(), processing.ID)
	require.NoError(t, err)
	require.Equal(t, biz.DeploymentOperationStatusFailed, refused.Status)
	require.Equal(t, biz.DeploymentOperationFailureCodeTargetEnvironmentRemoved, *refused.FailureCode)
	failed, err := repo.Get(t.Context(), deploying.ID)
	require.NoError(t, err)
	require.Equal(t, biz.DeploymentOperationStatusFailed, failed.Status)
	require.Equal(t, biz.DeploymentOperationFailureCodeTargetEnvironmentRemoved, *failed.FailureCode)
}

// The column bounds bytes and the writer truncates runes, so a message of
// multi-byte characters is several times longer than the limit it was cut to.
// A rejected write here fails the whole transition, which for a runner-reported
// failure means the result is never confirmed and comes back every reconcile.
func TestDeploymentOperationRepo_StoresAMessageOfWidestRunes(t *testing.T) {
	testData, _ := newTestData(t)
	repo := NewDeploymentOperationRepo(testData.enterprise)
	requestedAt := time.Date(2026, 8, 2, 1, 2, 3, 0, time.UTC)
	operation := newProcessingDeploymentOperation(requestedAt)
	require.NoError(t, repo.CreateProcessing(t.Context(), operation))
	widest := appdeploy.TruncateFailureMessage(strings.Repeat("🙈", 2*appdeploy.FailureMessageLimit))
	require.Len(t, []rune(widest), appdeploy.FailureMessageLimit)

	require.NoError(t, repo.FailProcessing(t.Context(), biz.FinalizeDeploymentOperationCmd{
		ID: operation.ID,
		Failure: &biz.DeploymentOperationFailure{
			Code:    biz.DeploymentOperationFailureCodeInternalError,
			Message: widest,
		},
		FinalizedAt: requestedAt.Add(time.Second),
	}))

	got, err := repo.Get(t.Context(), operation.ID)
	require.NoError(t, err)
	require.Equal(t, widest, *got.FailureMessage)
}

func TestDeploymentOperationRepo_TerminalTransitionIsIdempotentAfterEnvironmentRemoval(t *testing.T) {
	testData, _ := newTestData(t)
	repo := NewDeploymentOperationRepo(testData.enterprise)
	requestedAt := time.Date(2026, 8, 2, 1, 2, 3, 0, time.UTC)
	operation := newProcessingDeploymentOperation(requestedAt)
	require.NoError(t, repo.CreateProcessing(t.Context(), operation))

	removedAt := requestedAt.Add(time.Second)
	affected, err := failActiveDeploymentOperationsByEnvironmentInTx(t.Context(), repo, biz.FailDeploymentOperationsByEnvironmentCmd{
		EnvironmentID: operation.EnvironmentID,
		FinalizedAt:   removedAt,
	})
	require.NoError(t, err)
	require.Equal(t, 1, affected)

	environmentName := "production"
	failure := biz.DeploymentOperationFailure{Code: biz.DeploymentOperationFailureCodeTargetEnvironmentRemoved}
	require.NoError(t, repo.FailProcessing(t.Context(), biz.FinalizeDeploymentOperationCmd{
		ID: operation.ID,
		Snapshot: biz.DeploymentOperationSnapshot{
			EnvironmentName: &environmentName,
		},
		Failure:     &failure,
		FinalizedAt: removedAt.Add(time.Second),
	}))

	got, err := repo.Get(t.Context(), operation.ID)
	require.NoError(t, err)
	require.Equal(t, biz.DeploymentOperationStatusFailed, got.Status)
	require.Equal(t, failure.Code, *got.FailureCode)
	require.Nil(t, got.EnvironmentName)
	require.NotNil(t, got.FinalizedAt)
	require.True(t, got.FinalizedAt.Equal(removedAt))
}

func newProcessingDeploymentOperation(requestedAt time.Time) *biz.DeploymentOperation {
	operatorID := uuid.New()
	return &biz.DeploymentOperation{
		ID:              uuid.New(),
		TenantID:        uuid.New(),
		TenantName:      "Workspace",
		OperatorType:    biz.DeploymentOperatorTypeAccount,
		OperatorID:      &operatorID,
		AppID:           uuid.New(),
		AppName:         "App",
		EnvironmentID:   uuid.New(),
		SourceVersionID: uuid.New(),
		Type:            biz.DeploymentOperationTypeDeploy,
		Status:          biz.DeploymentOperationStatusProcessing,
		RequestedAt:     requestedAt,
	}
}

func TestDeploymentOperationRepo_ListsAppsFromTheLedger(t *testing.T) {
	testData, _ := newTestData(t)
	repo := NewDeploymentOperationRepo(testData.enterprise)
	base := time.Date(2026, 8, 2, 1, 0, 0, 0, time.UTC)
	workspace, otherWorkspace := uuid.New(), uuid.New()
	environment, otherEnvironment := uuid.New(), uuid.New()
	contract, review, audit, ledger := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	seedDeploymentOperationApp(t, repo, workspace, contract, environment, "Contract Draft", base)
	seedDeploymentOperationApp(t, repo, workspace, review, environment, "Review", base.Add(time.Minute))
	seedDeploymentOperationApp(t, repo, workspace, contract, environment, "Contract Review", base.Add(2*time.Minute))
	seedDeploymentOperationApp(t, repo, otherWorkspace, audit, environment, "Audit", base.Add(3*time.Minute))
	seedDeploymentOperationApp(t, repo, workspace, ledger, otherEnvironment, "Ledger", base.Add(4*time.Minute))

	t.Run("names an app after its most recent operation, once", func(t *testing.T) {
		apps, total, err := repo.ListApps(t.Context(), biz.DeploymentOperationAppQuery{
			Page: pagination.PageOption{PageNumber: 1, ResultPerPage: 10},
		})

		require.NoError(t, err)
		require.Equal(t, 4, total)
		require.Equal(t,
			[]string{"Ledger", "Audit", "Contract Review", "Review"},
			deploymentOperationAppNames(apps))
		require.Equal(t, contract, apps[2].AppID)
		require.Equal(t, workspace, apps[2].TenantID)
	})

	t.Run("filters by environment", func(t *testing.T) {
		apps, total, err := repo.ListApps(t.Context(), biz.DeploymentOperationAppQuery{
			EnvironmentID: otherEnvironment,
			Page:          pagination.PageOption{PageNumber: 1, ResultPerPage: 10},
		})

		require.NoError(t, err)
		require.Equal(t, 1, total)
		require.Equal(t, []string{"Ledger"}, deploymentOperationAppNames(apps))
	})

	t.Run("filters by workspace", func(t *testing.T) {
		apps, total, err := repo.ListApps(t.Context(), biz.DeploymentOperationAppQuery{
			TenantID: workspace,
			Page:     pagination.PageOption{PageNumber: 1, ResultPerPage: 10},
		})

		require.NoError(t, err)
		require.Equal(t, 3, total)
		require.Equal(t,
			[]string{"Ledger", "Contract Review", "Review"},
			deploymentOperationAppNames(apps))
	})

	t.Run("matches a name the app no longer carries", func(t *testing.T) {
		apps, total, err := repo.ListApps(t.Context(), biz.DeploymentOperationAppQuery{
			Search: " draft ",
			Page:   pagination.PageOption{PageNumber: 1, ResultPerPage: 10},
		})

		require.NoError(t, err)
		require.Equal(t, 1, total)
		require.Equal(t, []string{"Contract Draft"}, deploymentOperationAppNames(apps))
		require.Equal(t, contract, apps[0].AppID)
	})

	t.Run("paginates the deduplicated apps", func(t *testing.T) {
		apps, total, err := repo.ListApps(t.Context(), biz.DeploymentOperationAppQuery{
			Page: pagination.PageOption{PageNumber: 2, ResultPerPage: 3},
		})

		require.NoError(t, err)
		require.Equal(t, 4, total)
		require.Equal(t, []string{"Review"}, deploymentOperationAppNames(apps))
	})
}

func TestDeploymentOperationRepo_ListsAppsOfOneInstantByAppID(t *testing.T) {
	testData, _ := newTestData(t)
	repo := NewDeploymentOperationRepo(testData.enterprise)
	requestedAt := time.Date(2026, 8, 2, 1, 0, 0, 0, time.UTC)
	workspace := uuid.New()
	first, second := uuid.New(), uuid.New()
	if second.String() < first.String() {
		first, second = second, first
	}
	seedDeploymentOperationApp(t, repo, workspace, second, uuid.New(), "Second", requestedAt)
	seedDeploymentOperationApp(t, repo, workspace, first, uuid.New(), "First", requestedAt)

	apps, total, err := repo.ListApps(t.Context(), biz.DeploymentOperationAppQuery{
		Page: pagination.PageOption{PageNumber: 1, ResultPerPage: 10},
	})

	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Equal(t, []string{"First", "Second"}, deploymentOperationAppNames(apps))
}

func seedDeploymentOperationApp(
	t *testing.T,
	repo biz.DeploymentOperationRepo,
	tenantID, appID, environmentID uuid.UUID,
	appName string,
	requestedAt time.Time,
) {
	t.Helper()
	operation := newProcessingDeploymentOperation(requestedAt)
	operation.TenantID = tenantID
	operation.AppID = appID
	operation.AppName = appName
	operation.EnvironmentID = environmentID
	require.NoError(t, repo.CreateProcessing(t.Context(), operation))
}

func deploymentOperationAppNames(apps []*biz.DeploymentOperationApp) []string {
	names := make([]string, 0, len(apps))
	for _, app := range apps {
		names = append(names, app.AppName)
	}
	return names
}
