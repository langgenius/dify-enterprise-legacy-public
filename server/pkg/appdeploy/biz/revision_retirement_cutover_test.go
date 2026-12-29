package biz_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
)

func TestCutoverCreatesDurableRetirementWithServingCAS(t *testing.T) {
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(testData.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(testData.enterprise)
	operations := appdeploydata.NewDeploymentOperationRepo(testData.enterprise)
	retirements := appdeploydata.NewRevisionRetirementRepo(testData.enterprise)
	artifacts := appdeploydata.NewArtifactRepo(testData.enterprise)
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})
	routes, _, _ := newRecordingRouteUsecase(t)
	lifecycle := newTestDeploymentLifecycle(deployments, revisions, operations, artifacts, appdeploydata.NewRunnerRepo(testData.enterprise), routes)

	first := cutOverRevision(t, lifecycle, deployments, revisions, operations, artifacts, environment, deployment)
	withServing, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	aborted := newTestRevision(withServing.ID, createTestArtifact(t, artifacts, withServing))
	createRevisionAndAdmitInTx(t, revisions, deployments, aborted, biz.AdmitCandidateCmd{
		DeploymentID:               withServing.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, withServing, aborted.ID),
	}, seedCPUQuota)
	claimed, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	clearTransition, err := claimed.ControlState().ClearCandidate()
	require.NoError(t, err)
	var cleared bool
	err = basedata.WithTx(t.Context(), deployments, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		var err error
		cleared, err = txDeployments.ApplyTransition(ctx, claimed.ID, clearTransition, biz.SubTransitions{})
		return err
	})
	require.NoError(t, err)
	require.True(t, cleared)
	beforeSecond, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	second := cutOverRevision(t, lifecycle, deployments, revisions, operations, artifacts, environment, beforeSecond)

	items, err := retirements.ListByDeploymentIDs(t.Context(), environment.ID, []uuid.UUID{deployment.ID})
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, first.ID, items[0].RevisionID)
	require.Equal(t, first.ServingAssignmentGeneration, items[0].AssignmentGeneration)
	require.Equal(t, appdeploy.RevisionRetirementStatePending, items[0].State)
	require.Equal(t, appdeploy.RuntimeRetirementForcePruneInterval, items[0].ForcePruneAt.Sub(items[0].CreatedAt))
	runtime, runtimeErr := retirements.GetRuntime(t.Context(), biz.RevisionRetirementRef{
		TenantID:             deployment.TenantID,
		EnvironmentID:        environment.ID,
		DeploymentID:         deployment.ID,
		RevisionID:           first.ID,
		AssignmentGeneration: first.ServingAssignmentGeneration,
	})
	require.NoError(t, runtimeErr)
	require.Equal(t, items[0].ID, runtime.ID)

	beforeThird, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	third := cutOverRevision(t, lifecycle, deployments, revisions, operations, artifacts, environment, beforeThird)
	require.NotEqual(t, second.ID, third.ID)
	items, err = retirements.ListByDeploymentIDs(t.Context(), environment.ID, []uuid.UUID{deployment.ID})
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, first.ID, items[0].RevisionID)
	require.Equal(t, second.ID, items[1].RevisionID)

	current, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.Equal(t, third.ID, *current.ServingRevisionID)
	require.Nil(t, current.CandidateRevisionID)
}

func cutOverRevision(
	t *testing.T,
	lifecycle *biz.DeploymentLifecycle,
	deployments biz.DeploymentRepo,
	revisions biz.DeploymentRevisionRepo,
	operations biz.DeploymentOperationRepo,
	artifacts biz.ArtifactRepo,
	environment *biz.Environment,
	deployment *biz.Deployment,
) *biz.DeploymentRevision {
	t.Helper()
	revision := newTestRevision(deployment.ID, createTestArtifact(t, artifacts, deployment))
	createTestDeployingOperation(t, operations, deployment, environment, revision)
	createRevisionAndAdmitInTx(t, revisions, deployments, revision, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, revision.ID),
	}, seedCPUQuota)
	_, err := applyPreparationReport(t, lifecycle, deployments, biz.PreparationReceipt{
		DeploymentID:         deployment.ID,
		RevisionID:           revision.ID,
		AssignmentGeneration: currentGeneration(t, deployments, deployment.ID),
	})
	require.NoError(t, err)
	stored, err := revisions.Get(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusApplied, stored.Status)
	require.WithinDuration(t, time.Now().UTC(), *stored.FinalizedAt, time.Second)
	return stored
}
