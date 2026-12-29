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
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

type failingDeploymentCommandEnvironmentRepo struct {
	biz.EnvironmentRepo
	err error
}

func (r failingDeploymentCommandEnvironmentRepo) Get(context.Context, uuid.UUID) (*biz.Environment, error) {
	return nil, r.err
}

type deploymentCommandTestRepos struct {
	enterprise   basedata.EnterpriseClient
	environments biz.EnvironmentRepo
	deployments  biz.DeploymentRepo
	revisions    biz.DeploymentRevisionRepo
	operations   biz.DeploymentOperationRepo
	artifacts    biz.ArtifactRepo
	runners      biz.RunnerRepo
	retirements  biz.RevisionRetirementRepo
}

func newDeploymentCommandTestRepos(t *testing.T) deploymentCommandTestRepos {
	t.Helper()
	td := newTestData(t)
	return deploymentCommandTestRepos{
		enterprise:   td.enterprise,
		environments: appdeploydata.NewEnvironmentRepo(td.enterprise),
		deployments:  appdeploydata.NewDeploymentRepo(td.enterprise, nil),
		revisions:    appdeploydata.NewDeploymentRevisionRepo(td.enterprise),
		operations:   appdeploydata.NewDeploymentOperationRepo(td.enterprise),
		artifacts:    appdeploydata.NewArtifactRepo(td.enterprise),
		runners:      appdeploydata.NewRunnerRepo(td.enterprise),
		retirements:  appdeploydata.NewRevisionRetirementRepo(td.enterprise),
	}
}

func newDeploymentCommandUsecase(
	t *testing.T,
	repos deploymentCommandTestRepos,
	environments biz.EnvironmentRepo,
	converge biz.EnvironmentConvergeRequester,
) *biz.DeploymentCommandUsecase {
	t.Helper()
	routes, _, _ := newRecordingRouteUsecase(t)
	lifecycle := newTestDeploymentLifecycle(
		repos.deployments,
		repos.revisions,
		repos.operations,
		repos.artifacts,
		repos.runners,
		routes,
	)
	return biz.NewDeploymentCommandUsecase(biz.DeploymentCommandUsecaseParams{
		Deployments:  repos.deployments,
		Revisions:    repos.revisions,
		Operations:   repos.operations,
		Lifecycle:    lifecycle,
		Environments: environments,
		Converge:     converge,
		CPULimiter:   fakeAppRunnerCPULimiter{limit: seedCPUQuota},
		Logger:       discardLogger(),
	})
}

func createDeploymentInTx(t *testing.T, repo biz.DeploymentRepo, deployment *biz.Deployment) *biz.Deployment {
	t.Helper()
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		return txDeployments.Create(ctx, deployment)
	}))
	stored, err := repo.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	return stored
}

func seedServingDeployment(
	t *testing.T,
	repos deploymentCommandTestRepos,
	tenantID, appID uuid.UUID,
	kind appdeploy.Kind,
) (*biz.Environment, *biz.Deployment, *biz.DeploymentRevision) {
	t.Helper()
	environment := newTestEnvironment(uuid.New(), "production", appdeploy.EnvironmentStatusReady)
	environment.AssignmentRevision = 1
	createEnvironmentInTx(t, repos.environments, environment, seedCPUQuota)
	now := time.Now().UTC()
	deployment := createDeploymentInTx(t, repos.deployments, biz.NewDeployment(biz.DeploymentRef{
		TenantID: tenantID, AppID: appID, EnvironmentID: environment.ID,
	}, now))
	revision := newTestRevision(deployment.ID, createTestArtifact(t, repos.artifacts, deployment))
	revision.Target.Kind = kind
	createTestDeployingOperation(t, repos.operations, deployment, environment, revision)
	createRevisionAndAdmitInTx(t, repos.revisions, repos.deployments, revision, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, revision.ID),
	}, seedCPUQuota)
	markCandidateReady(t, repos.deployments, repos.revisions, revision)
	storedDeployment, err := repos.deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	deployment = storedDeployment
	closed := closeDeploymentAdmission(t, repos.deployments, deployment)
	require.True(t, closed)
	transition, err := deployment.ControlState().CommitCandidate()
	transition = mustDeploymentTransition(t, transition, err)
	now = time.Now().UTC()
	require.NoError(t, basedata.WithTx2(t.Context(), repos.revisions, repos.deployments, func(
		ctx context.Context,
		txRevisions biz.DeploymentRevisionTxRepo,
		txDeployments biz.DeploymentTxRepo,
	) error {
		if err := txRevisions.Succeed(ctx, biz.SucceedRevisionCmd{
			RevisionID: revision.ID, ServingAssignmentGeneration: 1, FinalizedAt: now,
		}); err != nil {
			return err
		}
		committed, err := txDeployments.ApplyTransition(ctx, deployment.ID, transition, biz.SubTransitions{})
		if err != nil {
			return err
		}
		if !committed {
			return errors.New("serving deployment was not committed")
		}
		return nil
	}))
	deployment, err = repos.deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	revision, err = repos.revisions.Get(t.Context(), revision.ID)
	require.NoError(t, err)
	return environment, deployment, revision
}

func latestDeploymentCommandOperation(
	t *testing.T,
	repo biz.DeploymentOperationRepo,
	environmentID uuid.UUID,
) *biz.DeploymentOperation {
	t.Helper()
	operations, total, err := repo.ListPage(
		t.Context(),
		biz.DeploymentOperationSelector{EnvironmentIDs: []uuid.UUID{environmentID}},
		pagination.PageOption{PageNumber: 1, ResultPerPage: 100},
	)
	require.NoError(t, err)
	require.NotZero(t, total)
	require.NotEmpty(t, operations)
	return operations[0]
}

// Undeploy is no longer workflow-only: a chatflow serving the named source
// version is undeployed like any other kind.
func TestUndeployAcceptsEveryDeployableKind(t *testing.T) {
	for _, kind := range []appdeploy.Kind{appdeploy.KindWorkflow, appdeploy.KindChatflow} {
		t.Run(string(kind), func(t *testing.T) {
			repos := newDeploymentCommandTestRepos(t)
			tenantID, appID := uuid.New(), uuid.New()
			environment, _, serving := seedServingDeployment(t, repos, tenantID, appID, kind)
			uc := newDeploymentCommandUsecase(t, repos, repos.environments, noopConvergeRequester{})

			undeployed, err := uc.Undeploy(t.Context(), biz.UndeployCmd{
				TenantID: tenantID, TenantName: "Workspace",
				OperatorID: uuid.New(), OperatorType: biz.DeploymentOperatorTypeAccount, OperatorName: "Ming",
				AppID: appID, AppName: "App", EnvironmentID: environment.ID,
				ExpectedSourceVersionID: serving.Target.SourceVersionID,
			})

			require.NoError(t, err)
			require.True(t, undeployed.IsUndeploy())
		})
	}
}

func TestUndeployRejectsMismatchedArtifactAtWorkflowBoundary(t *testing.T) {
	for _, kind := range []appdeploy.Kind{appdeploy.KindWorkflow, appdeploy.KindChatflow} {
		t.Run(string(kind), func(t *testing.T) {
			repos := newDeploymentCommandTestRepos(t)
			tenantID, appID := uuid.New(), uuid.New()
			environment, _, _ := seedServingDeployment(t, repos, tenantID, appID, kind)
			expectedSourceVersionID := uuid.New()
			uc := newDeploymentCommandUsecase(t, repos, repos.environments, noopConvergeRequester{})
			_, err := uc.Undeploy(t.Context(), biz.UndeployCmd{
				TenantID: tenantID, TenantName: "Workspace",
				OperatorID: uuid.New(), OperatorType: biz.DeploymentOperatorTypeAccount, OperatorName: "Ming",
				AppID: appID, AppName: "App", EnvironmentID: environment.ID,
				ExpectedSourceVersionID: expectedSourceVersionID,
			})
			require.ErrorIs(t, err, biz.ErrDeploymentConflict)
			operation := latestDeploymentCommandOperation(t, repos.operations, environment.ID)
			require.Equal(t, biz.DeploymentOperationStatusFailed, operation.Status)
			require.Equal(t, biz.DeploymentOperationFailureCodeDeploymentStateChanged, *operation.FailureCode)
			require.Nil(t, operation.FailureMessage)
		})
	}
}

func TestUndeployRecordsTheCauseWhenTheFailureIsNotAGuard(t *testing.T) {
	repos := newDeploymentCommandTestRepos(t)
	environmentID := uuid.New()
	readErr := errors.New("read environment: connection refused")
	uc := newDeploymentCommandUsecase(t, repos, failingDeploymentCommandEnvironmentRepo{
		EnvironmentRepo: repos.environments,
		err:             readErr,
	}, noopConvergeRequester{})

	_, err := uc.Undeploy(t.Context(), biz.UndeployCmd{
		TenantID: uuid.New(), TenantName: "Workspace",
		OperatorID: uuid.New(), OperatorType: biz.DeploymentOperatorTypeAccount, OperatorName: "Ming",
		AppID: uuid.New(), AppName: "App", EnvironmentID: environmentID, ExpectedSourceVersionID: uuid.New(),
	})

	require.ErrorIs(t, err, readErr)
	operation := latestDeploymentCommandOperation(t, repos.operations, environmentID)
	require.Equal(t, biz.DeploymentOperationStatusFailed, operation.Status)
	require.Equal(t, biz.DeploymentOperationFailureCodeInternalError, *operation.FailureCode)
	require.Equal(t, readErr.Error(), *operation.FailureMessage)
}

func TestForceUndeployFromDashboardRejectsADeploymentFromAnotherEnvironment(t *testing.T) {
	repos := newDeploymentCommandTestRepos(t)
	environment := newTestEnvironment(uuid.New(), "production", appdeploy.EnvironmentStatusReady)
	environment.AssignmentRevision = 1
	createEnvironmentInTx(t, repos.environments, environment, seedCPUQuota)
	deployment := createDeploymentInTx(t, repos.deployments, biz.NewDeployment(biz.DeploymentRef{
		TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID,
	}, time.Now()))
	uc := newDeploymentCommandUsecase(t, repos, repos.environments, noopConvergeRequester{})

	_, err := uc.ForceUndeployFromDashboard(t.Context(), biz.ForceUndeployCmd{
		EnvironmentID: uuid.New(), DeploymentID: deployment.ID, OperatorID: uuid.New(),
	})

	require.ErrorIs(t, err, biz.ErrDeploymentNotFound)
}

func TestForceUndeployFromDashboardUsesTheEnterpriseLedgerAfterDifyAppDeletion(t *testing.T) {
	repos := newDeploymentCommandTestRepos(t)
	tenantID, appID := uuid.New(), uuid.New()
	environment := newTestEnvironment(uuid.New(), "production", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, repos.environments, environment, seedCPUQuota)
	deployment := createDeployment(t, repos.deployments, biz.DeploymentRef{
		TenantID: tenantID, AppID: appID, EnvironmentID: environment.ID,
	})
	serving := seedServingRevision(t, repos, environment, deployment)
	servingOperation, err := repos.operations.Get(t.Context(), serving.OperationID)
	require.NoError(t, err)
	operatorID := uuid.New()
	operatorName := "Admin"
	uc := newDeploymentCommandUsecase(t, repos, repos.environments, noopConvergeRequester{})

	operationID, err := uc.ForceUndeployFromDashboard(t.Context(), biz.ForceUndeployCmd{
		EnvironmentID: environment.ID, DeploymentID: deployment.ID,
		OperatorID: operatorID, OperatorName: operatorName,
	})
	require.NoError(t, err)

	operation, err := repos.operations.Get(t.Context(), operationID)
	require.NoError(t, err)
	require.Equal(t, tenantID, operation.TenantID)
	require.Equal(t, servingOperation.TenantName, operation.TenantName)
	require.Equal(t, appID, operation.AppID)
	require.Equal(t, servingOperation.AppName, operation.AppName)
	require.Equal(t, servingOperation.SourceVersionID, operation.SourceVersionID)
	require.Equal(t, biz.DeploymentOperatorTypeDashboardAccount, operation.OperatorType)
	require.Equal(t, operatorID, *operation.OperatorID)
	require.NotNil(t, operation.OperatorName)
	require.Equal(t, operatorName, *operation.OperatorName)
	require.Equal(t, biz.DeploymentOperationStatusSucceeded, operation.Status)
	stored, err := repos.deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.Nil(t, stored.ServingRevisionID)
	require.Nil(t, stored.CandidateRevisionID)
}

func seedServingRevision(
	t *testing.T,
	repos deploymentCommandTestRepos,
	environment *biz.Environment,
	deployment *biz.Deployment,
) *biz.DeploymentRevision {
	t.Helper()
	routes, _, _ := newRecordingRouteUsecase(t)
	lifecycle := newTestDeploymentLifecycle(
		repos.deployments, repos.revisions, repos.operations, repos.artifacts, repos.runners, routes)
	serving := newTestRevision(deployment.ID, createTestArtifact(t, repos.artifacts, deployment))
	createTestDeployingOperation(t, repos.operations, deployment, environment, serving)
	createRevisionInTx(t, repos.revisions, serving)
	admitCandidateInTx(t, repos.deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, serving.ID),
	}, seedCPUQuota)
	result, err := applyPreparationReport(t, lifecycle, repos.deployments, biz.PreparationReceipt{
		DeploymentID:         deployment.ID,
		RevisionID:           serving.ID,
		AssignmentGeneration: currentGeneration(t, repos.deployments, deployment.ID),
	})
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionChanged, result.Disposition)
	return serving
}

func TestUndeployCompletesThroughCandidateLifecycle(t *testing.T) {
	repos := newDeploymentCommandTestRepos(t)
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	environment.Mode = appdeploy.EnvironmentModeIsolated
	createEnvironmentInTx(t, repos.environments, environment, seedCPUQuota)
	deployment := createDeployment(t, repos.deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})
	serving := seedServingRevision(t, repos, environment, deployment)
	converge := &recordingConvergeRequester{}
	commands := newDeploymentCommandUsecase(t, repos, repos.environments, converge)

	undeployed, err := commands.Undeploy(t.Context(), biz.UndeployCmd{
		TenantID:                deployment.TenantID,
		TenantName:              "Workspace",
		OperatorID:              uuid.New(),
		OperatorType:            biz.DeploymentOperatorTypeAccount,
		OperatorName:            "Ming",
		AppID:                   deployment.AppID,
		AppName:                 "app",
		EnvironmentID:           environment.ID,
		ExpectedSourceVersionID: serving.Target.SourceVersionID,
	})
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusApplied, undeployed.Status)

	stored, err := repos.revisions.Get(t.Context(), undeployed.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusApplied, stored.Status)
	require.NotNil(t, stored.FinalizedAt)
	for _, revision := range storedRevisions(t, repos.enterprise, deployment.ID) {
		require.NotEqual(t, appdeploy.RevisionStatusReady, revision.Status)
	}
	storedDeployment, err := repos.deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.Nil(t, storedDeployment.ServingRevisionID)
	require.Nil(t, storedDeployment.CandidateRevisionID)
	require.Equal(t, []uuid.UUID{environment.ID}, converge.pokes)
}

func TestUndeployReturnsAcceptedWhenInlineCutoverNeedsRecovery(t *testing.T) {
	repos := newDeploymentCommandTestRepos(t)
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, repos.environments, environment, seedCPUQuota)
	deployment := createDeployment(t, repos.deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})
	serving := seedServingRevision(t, repos, environment, deployment)

	routes, _, routeCache := newRecordingRouteUsecase(t)
	lifecycle := newTestDeploymentLifecycle(
		repos.deployments, repos.revisions, repos.operations, repos.artifacts, repos.runners, routes)
	commands := biz.NewDeploymentCommandUsecase(biz.DeploymentCommandUsecaseParams{
		Deployments:  repos.deployments,
		Revisions:    repos.revisions,
		Operations:   repos.operations,
		Lifecycle:    lifecycle,
		Environments: repos.environments,
		Converge:     noopConvergeRequester{},
		CPULimiter:   fakeAppRunnerCPULimiter{limit: seedCPUQuota},
		Logger:       discardLogger(),
	})
	routeCache.bumpErr = errors.New("route invalidation failed")
	accepted, err := commands.Undeploy(t.Context(), biz.UndeployCmd{
		TenantID:                deployment.TenantID,
		TenantName:              "Workspace",
		OperatorID:              uuid.New(),
		OperatorType:            biz.DeploymentOperatorTypeAccount,
		OperatorName:            "Operator",
		AppID:                   deployment.AppID,
		AppName:                 "app",
		EnvironmentID:           environment.ID,
		ExpectedSourceVersionID: serving.Target.SourceVersionID,
	})
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusReady, accepted.Status)
	require.Nil(t, accepted.FinalizedAt)

	storedDeployment, err := repos.deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.Equal(t, serving.ID, *storedDeployment.ServingRevisionID)
	require.Equal(t, accepted.ID, *storedDeployment.CandidateRevisionID)
	require.Equal(t, biz.AdmissionStateClosed, storedDeployment.Admission)

	routeCache.bumpErr = nil
	recovery := biz.NewDeploymentRecovery(
		repos.deployments,
		repos.operations,
		repos.environments,
		lifecycle,
		noopConvergeRequester{},
		discardLogger(),
	)
	result, err := recovery.Run(t.Context(), time.Now().UTC(), time.Hour, 100)
	require.NoError(t, err)
	require.Equal(t, 1, result.Recovered)

	storedDeployment, err = repos.deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.Nil(t, storedDeployment.ServingRevisionID)
	require.Nil(t, storedDeployment.CandidateRevisionID)
	storedRevision, err := repos.revisions.Get(t.Context(), accepted.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusApplied, storedRevision.Status)
	require.NotNil(t, storedRevision.FinalizedAt)
}

func TestUndeployRollsBackRevisionWhenCandidateSlotFails(t *testing.T) {
	repos := newDeploymentCommandTestRepos(t)
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	environment.Mode = appdeploy.EnvironmentModeIsolated
	createEnvironmentInTx(t, repos.environments, environment, seedCPUQuota)
	deployment := createDeployment(t, repos.deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})
	serving := seedServingRevision(t, repos, environment, deployment)
	before, err := repos.deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	revisionsBefore := storedRevisions(t, repos.enterprise, deployment.ID)

	admitCandidateErr := errors.New("set candidate failed")
	routes, _, _ := newRecordingRouteUsecase(t)
	lifecycle := newTestDeploymentLifecycle(
		&failingAdmitCandidateRepo{DeploymentRepo: repos.deployments, err: admitCandidateErr},
		repos.revisions,
		repos.operations,
		repos.artifacts,
		repos.runners,
		routes,
	)
	converge := &recordingConvergeRequester{}
	commands := biz.NewDeploymentCommandUsecase(biz.DeploymentCommandUsecaseParams{
		Deployments:  repos.deployments,
		Revisions:    repos.revisions,
		Operations:   repos.operations,
		Lifecycle:    lifecycle,
		Environments: repos.environments,
		Converge:     converge,
		CPULimiter:   fakeAppRunnerCPULimiter{limit: seedCPUQuota},
		Logger:       discardLogger(),
	})
	_, err = commands.Undeploy(t.Context(), biz.UndeployCmd{
		TenantID:                deployment.TenantID,
		TenantName:              "Workspace",
		OperatorID:              uuid.New(),
		OperatorType:            biz.DeploymentOperatorTypeAccount,
		OperatorName:            "Ming",
		AppID:                   deployment.AppID,
		AppName:                 "app",
		EnvironmentID:           environment.ID,
		ExpectedSourceVersionID: serving.Target.SourceVersionID,
	})
	require.ErrorIs(t, err, admitCandidateErr)
	require.Empty(t, converge.pokes)

	after, err := repos.deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.Equal(t, before.Generation, after.Generation)
	require.Equal(t, before.ServingRevisionID, after.ServingRevisionID)
	require.Equal(t, before.CandidateRevisionID, after.CandidateRevisionID)
	require.Len(t, storedRevisions(t, repos.enterprise, deployment.ID), len(revisionsBefore))
}
