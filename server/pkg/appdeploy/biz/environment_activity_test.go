package biz_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
)

func seedEnvironmentActivityRun(
	t *testing.T,
	client *enterprise_ent.Client,
	environmentID uuid.UUID,
	status string,
	timestamp time.Time,
) {
	t.Helper()
	require.NoError(t, client.AppRunnerLog.Create().
		SetTimestamp(timestamp).
		SetAppID(uuid.New()).
		SetEnvironmentID(environmentID.String()).
		SetWorkflowStatus(status).
		Exec(t.Context()))
}

func TestEnvironmentActivityUsecase_ReportsNumeratorAndDenominatorPerEnvironment(t *testing.T) {
	repos := newQueryTestRepos(t)
	client := (*enterprise_ent.Client)(repos.enterprise)
	usecase := biz.NewEnvironmentActivityUsecase(
		data.NewAppRunnerLogRepo(repos.enterprise), repos.operations, repos.deployments, appRunnerLogTestLookback(t))
	until := time.Now().UTC()
	since := until.Add(-24 * time.Hour)
	busy, quiet := uuid.New(), uuid.New()
	tenantID, appID := uuid.New(), uuid.New()

	seedEnvironmentActivityRun(t, client, busy, "succeeded", until.Add(-time.Hour))
	seedEnvironmentActivityRun(t, client, busy, "failed", until.Add(-2*time.Hour))
	seedEnvironmentActivityRun(t, client, busy, "failed", until.Add(-3*time.Hour))
	seedEnvironmentActivityRun(t, client, busy, "failed", until.Add(-48*time.Hour))
	repos.seedOperation(t, newQueryOperation(
		uuid.New(), tenantID, appID, busy, biz.DeploymentOperationStatusFailed, until.Add(-time.Hour)))
	repos.seedOperation(t, newQueryOperation(
		uuid.New(), tenantID, appID, busy, biz.DeploymentOperationStatusSucceeded, until.Add(-time.Hour)))

	activity, err := usecase.List(t.Context(), biz.EnvironmentActivityQuery{
		EnvironmentIDs: []uuid.UUID{busy, quiet},
		Since:          since,
		Until:          until,
	})

	require.NoError(t, err)
	require.Equal(t, []biz.EnvironmentActivity{
		{
			EnvironmentID:         busy,
			InvocationCount:       3,
			FailedInvocationCount: 2,
			FailedDeploymentCount: 1,
		},
		{EnvironmentID: quiet},
	}, activity, "an environment nothing called must read as zero of zero, not be dropped")
}

func TestEnvironmentActivityUsecase_CountsEveryTallyOverTheClampedWindow(t *testing.T) {
	repos := newQueryTestRepos(t)
	client := (*enterprise_ent.Client)(repos.enterprise)
	retention, err := biz.NewAppRunnerLogRetention(1)
	require.NoError(t, err)
	lookback := biz.NewAppRunnerLogLookback(retention)
	usecase := biz.NewEnvironmentActivityUsecase(
		data.NewAppRunnerLogRepo(repos.enterprise), repos.operations, repos.deployments, lookback)
	until := time.Now().UTC()
	environmentID, tenantID, appID := uuid.New(), uuid.New(), uuid.New()
	reachable, retired := until.Add(-time.Hour), until.Add(-72*time.Hour)

	seedEnvironmentActivityRun(t, client, environmentID, "failed", reachable)
	seedEnvironmentActivityRun(t, client, environmentID, "failed", retired)
	repos.seedOperation(t, newQueryOperation(
		uuid.New(), tenantID, appID, environmentID, biz.DeploymentOperationStatusFailed, reachable))
	repos.seedOperation(t, newQueryOperation(
		uuid.New(), tenantID, appID, environmentID, biz.DeploymentOperationStatusFailed, retired))

	activity, err := usecase.List(t.Context(), biz.EnvironmentActivityQuery{
		EnvironmentIDs: []uuid.UUID{environmentID},
		Since:          until.Add(-96 * time.Hour),
		Until:          until,
	})

	require.NoError(t, err)
	require.Equal(t, []biz.EnvironmentActivity{{
		EnvironmentID:         environmentID,
		InvocationCount:       1,
		FailedInvocationCount: 1,
		FailedDeploymentCount: 1,
	}}, activity, "every tally on one row must count the same window the lookback left reachable")
}

func TestEnvironmentActivityUsecase_UnfilteredRequestNamesOnlyEnvironmentsWithActivity(t *testing.T) {
	repos := newQueryTestRepos(t)
	client := (*enterprise_ent.Client)(repos.enterprise)
	usecase := biz.NewEnvironmentActivityUsecase(
		data.NewAppRunnerLogRepo(repos.enterprise), repos.operations, repos.deployments, appRunnerLogTestLookback(t))
	until := time.Now().UTC()
	environmentID := uuid.New()
	seedEnvironmentActivityRun(t, client, environmentID, "succeeded", until.Add(-time.Hour))

	activity, err := usecase.List(t.Context(), biz.EnvironmentActivityQuery{
		Since: until.Add(-24 * time.Hour),
		Until: until,
	})

	require.NoError(t, err)
	require.Equal(t, []biz.EnvironmentActivity{
		{EnvironmentID: environmentID, InvocationCount: 1},
	}, activity)
}

func TestEnvironmentActivityUsecase_CountsDeployedAppsWithoutAPoolShare(t *testing.T) {
	repos := newQueryTestRepos(t)
	usecase := biz.NewEnvironmentActivityUsecase(
		data.NewAppRunnerLogRepo(repos.enterprise), repos.operations, repos.deployments, appRunnerLogTestLookback(t))
	until := time.Now().UTC()
	environmentID, tenantID := uuid.New(), uuid.New()

	for range 2 {
		servingID := uuid.New()
		deployment := biz.NewDeployment(biz.DeploymentRef{
			TenantID: tenantID, AppID: uuid.New(), EnvironmentID: environmentID,
		}, until.Add(-time.Hour))
		deployment.ServingRevisionID = &servingID
		repos.seedDeployment(t, deployment)
	}

	activity, err := usecase.List(t.Context(), biz.EnvironmentActivityQuery{
		EnvironmentIDs: []uuid.UUID{environmentID},
		Since:          until.Add(-24 * time.Hour),
		Until:          until,
	})

	require.NoError(t, err)
	require.Equal(t, []biz.EnvironmentActivity{
		{EnvironmentID: environmentID, DeployedAppCount: 2},
	}, activity, "a shared environment divides no pool, so its apps must still be counted")
}
