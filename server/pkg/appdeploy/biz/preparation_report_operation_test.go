package biz_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
)

func TestPreparationReceiptFinalizesRevisionAndOperationTogether(t *testing.T) {
	for _, failureKind := range []*appdeploy.PreparationFailureKind{
		nil,
		pointerTo(appdeploy.PreparationFailureRevisionInvalid),
	} {
		name := "succeeded"
		if failureKind != nil {
			name = "failed"
		}
		t.Run(name, func(t *testing.T) {
			fixture := newOperationCutoverFixture(t)
			result := biz.PreparationReceipt{
				DeploymentID:         fixture.deployment.ID,
				RevisionID:           fixture.revision.ID,
				Failure:              failureKind,
				AssignmentGeneration: currentGeneration(t, fixture.deployments, fixture.deployment.ID),
			}

			applied, err := applyPreparationReport(t, fixture.lifecycle, fixture.deployments, result)
			require.NoError(t, err)
			require.Equal(t, biz.LifecycleDispositionChanged, applied.Disposition)
			result.AssignmentGeneration = currentGeneration(t, fixture.deployments, fixture.deployment.ID)
			replay, err := applyPreparationReport(t, fixture.lifecycle, fixture.deployments, result)
			require.NoError(t, err)
			require.Equal(t, biz.LifecycleDispositionIgnoredStale, replay.Disposition)

			revision, err := fixture.revisions.Get(t.Context(), fixture.revision.ID)
			require.NoError(t, err)
			operation, err := fixture.operations.Get(t.Context(), fixture.operation.ID)
			require.NoError(t, err)
			require.NotNil(t, revision.FinalizedAt)
			require.NotNil(t, operation.FinalizedAt)
			require.Equal(t, *revision.FinalizedAt, *operation.FinalizedAt)
			if failureKind == nil {
				require.Equal(t, appdeploy.RevisionStatusApplied, revision.Status)
				require.Equal(t, biz.DeploymentOperationStatusSucceeded, operation.Status)
				require.Nil(t, operation.FailureCode)
				return
			}
			require.Equal(t, appdeploy.RevisionStatusFailed, revision.Status)
			require.Equal(t, biz.DeploymentOperationStatusFailed, operation.Status)
			require.Equal(t, biz.DeploymentOperationFailureCodeVersionNotDeployable, *operation.FailureCode)
		})
	}
}

func TestReportOnTerminallyFailedOperationIsInconsistentAndUntouched(t *testing.T) {
	fixture := newOperationCutoverFixture(t)
	failure := biz.DeploymentOperationFailure{
		Code:    biz.DeploymentOperationFailureCodeInternalError,
		Message: "the deployment failed for an internal reason",
	}
	require.NoError(t, fixture.operations.Fail(t.Context(), biz.FinalizeDeploymentOperationCmd{
		ID:          fixture.operation.ID,
		Snapshot:    fixture.snapshot,
		Failure:     &failure,
		FinalizedAt: time.Now().UTC(),
	}))

	result, err := applyPreparationReport(t, fixture.lifecycle, fixture.deployments, biz.PreparationReceipt{
		DeploymentID:         fixture.deployment.ID,
		RevisionID:           fixture.revision.ID,
		AssignmentGeneration: currentGeneration(t, fixture.deployments, fixture.deployment.ID),
	})
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionInconsistent, result.Disposition,
		"a candidate whose operation is terminal violates I9; the report classifies and writes nothing")

	deployment, err := fixture.deployments.Get(t.Context(), fixture.deployment.ID)
	require.NoError(t, err)
	require.Nil(t, deployment.ServingRevisionID)
	require.Equal(t, fixture.revision.ID, *deployment.CandidateRevisionID)
	revision, err := fixture.revisions.Get(t.Context(), fixture.revision.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusPreparing, revision.Status)
	operation, err := fixture.operations.Get(t.Context(), fixture.operation.ID)
	require.NoError(t, err)
	require.Equal(t, biz.DeploymentOperationStatusFailed, operation.Status)
}

func TestFailureReportOnSucceededOperationIsInconsistentAndUntouched(t *testing.T) {
	fixture := newOperationCutoverFixture(t)
	require.NoError(t, succeedDeploymentOperationInTx(t.Context(), fixture.operations, biz.FinalizeDeploymentOperationCmd{
		ID:          fixture.operation.ID,
		Snapshot:    fixture.snapshot,
		FinalizedAt: time.Now().UTC(),
	}))
	failureKind := appdeploy.PreparationFailureInternal

	result, err := applyPreparationReport(t, fixture.lifecycle, fixture.deployments, biz.PreparationReceipt{
		DeploymentID:         fixture.deployment.ID,
		RevisionID:           fixture.revision.ID,
		Failure:              &failureKind,
		AssignmentGeneration: currentGeneration(t, fixture.deployments, fixture.deployment.ID),
	})
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionInconsistent, result.Disposition,
		"a candidate whose operation is terminal violates I9; the report classifies and writes nothing")

	deployment, err := fixture.deployments.Get(t.Context(), fixture.deployment.ID)
	require.NoError(t, err)
	require.Equal(t, fixture.revision.ID, *deployment.CandidateRevisionID)
	revision, err := fixture.revisions.Get(t.Context(), fixture.revision.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusPreparing, revision.Status)
	require.Nil(t, revision.FinalizedAt)
	operation, err := fixture.operations.Get(t.Context(), fixture.operation.ID)
	require.NoError(t, err)
	require.Equal(t, biz.DeploymentOperationStatusSucceeded, operation.Status)
}

type operationCutoverFixture struct {
	deployments biz.DeploymentRepo
	revisions   biz.DeploymentRevisionRepo
	operations  biz.DeploymentOperationRepo
	lifecycle   *biz.DeploymentLifecycle
	deployment  *biz.Deployment
	revision    *biz.DeploymentRevision
	operation   *biz.DeploymentOperation
	snapshot    biz.DeploymentOperationSnapshot
}

func newOperationCutoverFixture(t *testing.T) *operationCutoverFixture {
	t.Helper()
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(testData.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(testData.enterprise)
	operations := appdeploydata.NewDeploymentOperationRepo(testData.enterprise)
	artifacts := appdeploydata.NewArtifactRepo(testData.enterprise)
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: environment.ID,
	})
	revision := newTestRevision(deployment.ID, createTestArtifact(t, artifacts, deployment))
	operatorID := uuid.New()
	operation := &biz.DeploymentOperation{
		ID:              revision.OperationID,
		TenantID:        deployment.TenantID,
		TenantName:      "Workspace",
		OperatorType:    biz.DeploymentOperatorTypeAccount,
		OperatorID:      &operatorID,
		AppID:           deployment.AppID,
		AppName:         "App",
		EnvironmentID:   environment.ID,
		SourceVersionID: revision.Target.SourceVersionID,
		Type:            biz.DeploymentOperationTypeDeploy,
		Status:          biz.DeploymentOperationStatusProcessing,
		RequestedAt:     time.Now().UTC(),
	}
	require.NoError(t, operations.CreateProcessing(t.Context(), operation))
	environmentName := environment.Name
	version := "v1"
	snapshot := biz.DeploymentOperationSnapshot{
		EnvironmentName: &environmentName,
		SourceVersion:   &version,
	}
	require.NoError(t, operations.MarkDeploying(t.Context(), biz.MarkDeploymentOperationDeployingCmd{
		ID:        operation.ID,
		Snapshot:  snapshot,
		StartedAt: time.Now().UTC(),
	}))
	createRevisionAndAdmitInTx(t, revisions, deployments, revision, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, revision.ID),
	}, seedCPUQuota)
	routes, _, _ := newRecordingRouteUsecase(t)
	lifecycle := newTestDeploymentLifecycle(deployments, revisions, operations, artifacts, appdeploydata.NewRunnerRepo(testData.enterprise), routes)
	return &operationCutoverFixture{
		deployments: deployments,
		revisions:   revisions,
		operations:  operations,
		lifecycle:   lifecycle,
		deployment:  deployment,
		revision:    revision,
		operation:   operation,
		snapshot:    snapshot,
	}
}

//go:fix inline
func pointerTo[T any](value T) *T {
	return new(value)
}
