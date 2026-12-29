package biz_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
)

func TestDeploymentProvisionFailureRecorderFinalizesCandidateRevision(t *testing.T) {
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(testData.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(testData.enterprise)
	operations := appdeploydata.NewDeploymentOperationRepo(testData.enterprise)
	artifacts := appdeploydata.NewArtifactRepo(testData.enterprise)
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})
	otherDeployment := createDeployment(t, deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})

	revision := newTestRevision(deployment.ID, createTestArtifact(t, artifacts, deployment))
	createTestDeployingOperation(t, operations, deployment, environment, revision)
	createRevisionInTx(t, revisions, revision)
	otherRevision := newTestRevision(otherDeployment.ID, createTestArtifact(t, artifacts, otherDeployment))
	createTestDeployingOperation(t, operations, otherDeployment, environment, otherRevision)
	createRevisionInTx(t, revisions, otherRevision)
	admitCandidateInTx(t, deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, revision.ID),
	}, seedCPUQuota)
	admitCandidateInTx(t, deployments, biz.AdmitCandidateCmd{
		DeploymentID:               otherDeployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, otherDeployment, otherRevision.ID),
	}, seedCPUQuota)

	routes, _, _ := newRecordingRouteUsecase(t)
	lifecycle := newTestDeploymentLifecycle(deployments, revisions, operations, artifacts, appdeploydata.NewRunnerRepo(testData.enterprise), routes)
	recorder := biz.NewDeploymentProvisionFailureRecorder(deployments, lifecycle, discardLogger())
	require.NoError(t, recorder.RecordRunnerProvisionFailure(t.Context(), biz.RunnerProvisionFailure{
		EnvironmentID: environment.ID,
		Kind:          biz.IsolatedProvisionFailureTargetUnavailable,
	}))

	storedDeployment, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.NotNil(t, storedDeployment.CandidateRevisionID)
	require.Equal(t, revision.ID, *storedDeployment.CandidateRevisionID)
	storedOtherDeployment, err := deployments.Get(t.Context(), otherDeployment.ID)
	require.NoError(t, err)
	require.NotNil(t, storedOtherDeployment.CandidateRevisionID)
	require.Equal(t, otherRevision.ID, *storedOtherDeployment.CandidateRevisionID)

	require.NoError(t, recorder.RecordRunnerProvisionFailure(t.Context(), biz.RunnerProvisionFailure{
		EnvironmentID: environment.ID,
		DeploymentID:  deployment.ID,
		Kind:          biz.IsolatedProvisionFailureInternal,
		Message:       `deployments.apps "runner-7f3a" is forbidden: exceeded quota`,
	}))

	storedDeployment, err = deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.Nil(t, storedDeployment.CandidateRevisionID)
	storedOtherDeployment, err = deployments.Get(t.Context(), otherDeployment.ID)
	require.NoError(t, err)
	require.NotNil(t, storedOtherDeployment.CandidateRevisionID)
	require.Equal(t, otherRevision.ID, *storedOtherDeployment.CandidateRevisionID)
	storedRevision, err := revisions.Get(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusFailed, storedRevision.Status)
	require.NotNil(t, storedRevision.FinalizedAt)
	// The cluster's own refusal is the only account of why the runner never came
	// up, and it is raised in this process rather than reported by the runner.
	storedOperation, err := operations.Get(t.Context(), revision.OperationID)
	require.NoError(t, err)
	require.Equal(t, `deployments.apps "runner-7f3a" is forbidden: exceeded quota`, *storedOperation.FailureMessage)
	storedOtherRevision, err := revisions.Get(t.Context(), otherRevision.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusPreparing, storedOtherRevision.Status)
}

func TestDeploymentProvisionFailureRecorderIgnoresStaleGeneration(t *testing.T) {
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(testData.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(testData.enterprise)
	operations := appdeploydata.NewDeploymentOperationRepo(testData.enterprise)
	artifacts := appdeploydata.NewArtifactRepo(testData.enterprise)
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})
	revision := newTestRevision(deployment.ID, createTestArtifact(t, artifacts, deployment))
	createTestDeployingOperation(t, operations, deployment, environment, revision)
	createRevisionInTx(t, revisions, revision)
	admitCandidateInTx(t, deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, revision.ID),
	}, seedCPUQuota)

	staleDeployments := staleGenerationDeploymentRepo{DeploymentRepo: deployments}
	routes, _, _ := newRecordingRouteUsecase(t)
	lifecycle := newTestDeploymentLifecycle(deployments, revisions, operations, artifacts, appdeploydata.NewRunnerRepo(testData.enterprise), routes)
	recorder := biz.NewDeploymentProvisionFailureRecorder(staleDeployments, lifecycle, discardLogger())
	err := recorder.RecordRunnerProvisionFailure(t.Context(), biz.RunnerProvisionFailure{
		EnvironmentID: environment.ID,
		DeploymentID:  deployment.ID,
		Kind:          biz.IsolatedProvisionFailureInternal,
	})
	require.ErrorIs(t, err, biz.ErrDeploymentConflict)

	storedDeployment, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.Equal(t, revision.ID, *storedDeployment.CandidateRevisionID)
	storedRevision, err := revisions.Get(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusPreparing, storedRevision.Status)
	require.Nil(t, storedRevision.FinalizedAt)
}
