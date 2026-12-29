package biz_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
)

type consoleQueryWorkflowUsecase struct {
	workflow.WorkflowUsecase
	versions []*workflow.DifyWorkflow
	err      error
}

func (u consoleQueryWorkflowUsecase) ListByApp(
	context.Context,
	uuid.UUID,
	uuid.UUID,
) ([]*workflow.DifyWorkflow, error) {
	if u.err != nil {
		return nil, u.err
	}
	return u.versions, nil
}

func newConsoleDeploymentQueryForTest(
	repos *queryTestRepos,
	workflows workflow.WorkflowUsecase,
) *biz.ConsoleDeploymentQueryUsecase {
	states := biz.NewDeploymentStateQueryUsecase(repos.deployments, repos.revisions, repos.operations)
	environments := biz.NewEnvironmentQueryUsecase(repos.environments, biz.EnvironmentPlacement{})
	return biz.NewConsoleDeploymentQueryUsecase(
		states,
		biz.NewEnvironmentWebAppSettingUsecase(repos.webAppSettings, repos.environments, nil),
		biz.NewEnvironmentAPISettingUsecase(repos.apiSettings, repos.environments, nil),
		environments,
		biz.NewInstanceStateResolver(repos.runners, repos.retirements, biz.DefaultInstanceStateThresholds()),
		workflows,
	)
}

func TestConsoleDeploymentQueryUsecaseListAppEnvironmentsOrdersReadyAndMarksServing(t *testing.T) {
	repos := newQueryTestRepos(t)
	tenantID, appID := uuid.New(), uuid.New()
	firstID := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	secondID := uuid.MustParse("22222222-2222-4222-8222-222222222222")
	failedID := uuid.New()
	createdAt := time.Date(2026, time.August, 1, 12, 0, 0, 0, time.UTC)
	repos.seedEnvironment(t, newQueryEnvironment(
		secondID, "second", appdeploy.EnvironmentStatusReady, createdAt,
	))
	repos.seedEnvironment(t, newQueryEnvironment(
		failedID, "failed", appdeploy.EnvironmentStatusFailed, createdAt.Add(-time.Hour),
	))
	repos.seedEnvironment(t, newQueryEnvironment(
		firstID, "first", appdeploy.EnvironmentStatusReady, createdAt,
	))

	deploymentID, servingID, operationID := uuid.New(), uuid.New(), uuid.New()
	deployment := biz.NewDeployment(biz.DeploymentRef{
		TenantID: tenantID, AppID: appID, EnvironmentID: secondID,
	}, createdAt)
	deployment.ID = deploymentID
	deployment.ServingRevisionID = &servingID
	repos.seedDeployment(t, deployment)
	finalizedAt := createdAt.Add(time.Second)
	repos.seedRevision(t, &biz.DeploymentRevision{
		ID: servingID, DeploymentID: deploymentID, OperationID: operationID,
		Status:                      appdeploy.RevisionStatusApplied,
		Target:                      repos.deploymentTarget(t, deploymentID, uuid.New()),
		ServingAssignmentGeneration: 1, CreatedAt: createdAt, FinalizedAt: &finalizedAt,
	})
	repos.seedOperation(t, newQueryOperation(
		operationID, tenantID, appID, secondID,
		biz.DeploymentOperationStatusSucceeded, createdAt,
	))

	query := newConsoleDeploymentQueryForTest(repos, consoleQueryWorkflowUsecase{})
	items, err := query.ListAppEnvironments(t.Context(), biz.ConsoleDeploymentScope{
		TenantID: tenantID,
		AppID:    appID,
	})
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, firstID, items[0].Environment.ID)
	require.False(t, items[0].InUse)
	require.Equal(t, secondID, items[1].Environment.ID)
	require.True(t, items[1].InUse)
}

func TestConsoleDeploymentQueryUsecaseGetEnvironmentDeploymentPreservesVisibilityAndScopedAccess(t *testing.T) {
	repos := newQueryTestRepos(t)
	tenantID, appID := uuid.New(), uuid.New()
	visibleEnvironmentID, historicalEnvironmentID := uuid.New(), uuid.New()
	now := time.Date(2026, time.August, 1, 13, 0, 0, 0, time.UTC)
	repos.seedEnvironment(t, newQueryEnvironment(
		visibleEnvironmentID, "visible", appdeploy.EnvironmentStatusReady, now,
	))
	repos.seedEnvironment(t, newQueryEnvironment(
		historicalEnvironmentID, "historical", appdeploy.EnvironmentStatusReady, now,
	))

	visibleDeploymentID, historicalDeploymentID := uuid.New(), uuid.New()
	visibleOperationID, historicalOperationID := uuid.New(), uuid.New()
	visibleDeployment := biz.NewDeployment(biz.DeploymentRef{
		TenantID: tenantID, AppID: appID, EnvironmentID: visibleEnvironmentID,
	}, now)
	visibleDeployment.ID = visibleDeploymentID
	repos.seedDeployment(t, visibleDeployment)
	historicalDeployment := biz.NewDeployment(biz.DeploymentRef{
		TenantID: tenantID, AppID: appID, EnvironmentID: historicalEnvironmentID,
	}, now)
	historicalDeployment.ID = historicalDeploymentID
	repos.seedDeployment(t, historicalDeployment)
	repos.seedOperation(t, newQueryOperation(
		visibleOperationID, tenantID, appID, visibleEnvironmentID,
		biz.DeploymentOperationStatusFailed, now,
	))
	repos.seedOperation(t, newQueryOperation(
		historicalOperationID, tenantID, appID, historicalEnvironmentID,
		biz.DeploymentOperationStatusSucceeded, now,
	))
	visibleRef := biz.DeploymentRef{
		TenantID: tenantID, AppID: appID, EnvironmentID: visibleEnvironmentID,
	}
	repos.enableWebApp(t, visibleRef)
	repos.enableAPI(t, visibleRef)
	foreignRef := biz.DeploymentRef{
		TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: historicalEnvironmentID,
	}
	repos.enableWebApp(t, foreignRef)
	repos.enableAPI(t, foreignRef)
	webAppSettings, err := repos.webAppSettings.ListByApp(t.Context(), tenantID, appID)
	require.NoError(t, err)
	require.Len(t, webAppSettings, 1)
	require.Equal(t, visibleRef, webAppSettings[0].DeploymentRef())
	apiSettings, err := repos.apiSettings.ListByApp(t.Context(), tenantID, appID)
	require.NoError(t, err)
	require.Len(t, apiSettings, 1)
	require.Equal(t, visibleEnvironmentID, apiSettings[0].EnvironmentID)

	query := newConsoleDeploymentQueryForTest(repos, consoleQueryWorkflowUsecase{})
	scope := biz.ConsoleDeploymentScope{TenantID: tenantID, AppID: appID}
	item, err := query.GetEnvironmentDeployment(t.Context(), scope, visibleEnvironmentID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.InstanceStateUndeployed, item.Deployment.RuntimeState)
	require.True(t, item.Access.SiteEnabled)
	require.True(t, item.Access.APIEnabled)
	require.Equal(t, visibleOperationID, item.Deployment.LatestOperation.ID)
	require.Equal(t, biz.DeploymentOperationStatusFailed, item.Deployment.LatestOperation.Status)

	_, err = query.GetEnvironmentDeployment(t.Context(), scope, historicalEnvironmentID)
	require.ErrorIs(t, err, biz.ErrEnvironmentNotFound)

	_, err = query.GetEnvironmentDeployment(t.Context(), scope, uuid.New())
	require.ErrorIs(t, err, biz.ErrEnvironmentNotFound)
}

func TestConsoleDeploymentQueryUsecaseMarksWorkflowListFailures(t *testing.T) {
	repos := newQueryTestRepos(t)
	workflowErr := errors.New("workflow unavailable")
	query := newConsoleDeploymentQueryForTest(repos, consoleQueryWorkflowUsecase{err: workflowErr})

	_, err := query.ListEnvironmentDeployments(t.Context(), biz.ConsoleDeploymentScope{
		TenantID: uuid.New(),
		AppID:    uuid.New(),
	})
	require.ErrorIs(t, err, biz.ErrConsoleDeploymentWorkflowList)
	require.ErrorIs(t, err, workflowErr)
}

func TestServingReloadFailureProjectsErrorUntilResidencyRecovers(t *testing.T) {
	repos := newQueryTestRepos(t)
	tenantID, appID := uuid.New(), uuid.New()
	environmentID := uuid.New()
	now := time.Date(2026, time.August, 21, 9, 0, 0, 0, time.UTC)
	repos.seedEnvironment(t, newQueryEnvironment(environmentID, "prod", appdeploy.EnvironmentStatusReady, now))

	deploymentID, servingID, operationID := uuid.New(), uuid.New(), uuid.New()
	deployment := biz.NewDeployment(biz.DeploymentRef{
		TenantID: tenantID, AppID: appID, EnvironmentID: environmentID,
	}, now)
	deployment.ID = deploymentID
	deployment.ServingRevisionID = &servingID
	deployment.Generation = 1
	deployment.ServingAssignmentRevision = 1
	repos.seedDeployment(t, deployment)
	finalizedAt := now.Add(time.Second)
	repos.seedRevision(t, &biz.DeploymentRevision{
		ID: servingID, DeploymentID: deploymentID, OperationID: operationID,
		Status:                      appdeploy.RevisionStatusApplied,
		Target:                      repos.deploymentTarget(t, deploymentID, uuid.New()),
		ServingAssignmentGeneration: 1, CreatedAt: now, FinalizedAt: &finalizedAt,
	})
	repos.seedOperation(t, newQueryOperation(
		operationID, tenantID, appID, environmentID,
		biz.DeploymentOperationStatusSucceeded, now,
	))
	runner := getOrCreateRunnerInTx(t, repos.runners, biz.CreateRunnerCmd{
		ID:            uuid.New(),
		OwnerType:     biz.RunnerOwnerTypeEnvironment,
		OwnerID:       environmentID,
		EnvironmentID: environmentID,
	})

	runtime := newRunnerControlUsecase(
		repos.environments,
		repos.deployments,
		repos.revisions,
		appdeploydata.NewRevisionRetirementRepo(repos.enterprise),
		repos.runners,
		nil,
		discardLogger(),
	)
	scope := biz.RunnerScope{EnvironmentID: environmentID, RunnerID: runner.ID}
	report := biz.ServingObservation{
		DeploymentID: deploymentID,
		RevisionID:   servingID,
		Residency:    biz.RevisionResidencyFailed,
		FailureStage: "graphon_load",
		Message:      "graphon refused the dsl",
	}
	_, err := runtime.Reconcile(t.Context(), scope, biz.RunnerReport{
		Applied:  biz.AppliedRunnerState{AssignmentRevision: 1, RuntimePolicy: &testRuntimePolicy},
		Observed: []biz.ServingObservation{report},
	})
	require.NoError(t, err)

	stored, err := repos.deployments.Get(t.Context(), deploymentID)
	require.NoError(t, err)
	require.NotNil(t, stored.ServingReport)
	require.Equal(t, servingID, stored.ServingReport.RevisionID)
	require.Equal(t, biz.RevisionResidencyFailed, stored.ServingReport.Residency)
	require.Equal(t, "graphon_load", stored.ServingReport.FailureStage)
	require.Equal(t, "graphon refused the dsl", stored.ServingReport.Message)

	query := newConsoleDeploymentQueryForTest(repos, consoleQueryWorkflowUsecase{})
	consoleScope := biz.ConsoleDeploymentScope{TenantID: tenantID, AppID: appID}
	item, err := query.GetEnvironmentDeployment(t.Context(), consoleScope, environmentID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.InstanceStateError, item.Deployment.RuntimeState)

	report.Residency = biz.RevisionResidencyResident
	report.FailureStage = ""
	report.Message = ""
	_, err = runtime.Reconcile(t.Context(), scope, biz.RunnerReport{
		Applied:  biz.AppliedRunnerState{AssignmentRevision: 1, RuntimePolicy: &testRuntimePolicy},
		Observed: []biz.ServingObservation{report},
	})
	require.NoError(t, err)
	item, err = query.GetEnvironmentDeployment(t.Context(), consoleScope, environmentID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.InstanceStateRunning, item.Deployment.RuntimeState)
}
