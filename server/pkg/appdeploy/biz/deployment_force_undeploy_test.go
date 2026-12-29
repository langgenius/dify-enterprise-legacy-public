package biz_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	enterpriseent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentoperation"
)

func servingForceUndeployFixture(t *testing.T) *lifecycleFixture {
	t.Helper()
	f := newLifecycleFixture(t)
	f.stageReadyDeploy(t)
	_, err := f.lifecycle.AdvanceCutover(t.Context(), f.deployment.ID)
	require.NoError(t, err)
	return f
}

func forceUndeploy(t *testing.T, f *lifecycleFixture) uuid.UUID {
	t.Helper()
	operationID, err := f.lifecycle.ForceUndeploy(t.Context(), biz.ForceUndeployCmd{
		EnvironmentID: f.environment.ID,
		DeploymentID:  f.deployment.ID,
		OperatorID:    uuid.New(),
	})
	require.NoError(t, err)
	return operationID
}

func TestForceUndeploySupersedesCandidateAtomically(t *testing.T) {
	tests := map[string]bool{
		"candidate open":   false,
		"candidate closed": true,
	}
	for name, closeAdmission := range tests {
		t.Run(name, func(t *testing.T) {
			f := servingForceUndeployFixture(t)
			candidate, candidateOperation := f.stageDeploy(t)
			if closeAdmission {
				f.closeAdmission(t)
			}

			operationID := forceUndeploy(t, f)

			deployment := f.currentDeployment(t)
			require.Nil(t, deployment.ServingRevisionID)
			require.Nil(t, deployment.CandidateRevisionID)
			require.Equal(t, biz.AdmissionStateOpen, deployment.Admission)
			require.Equal(t, appdeploy.RevisionStatusFailed, f.currentRevision(t, candidate.ID).Status)
			interrupted := f.currentOperation(t, candidateOperation.ID)
			require.Equal(t, biz.DeploymentOperationStatusFailed, interrupted.Status)
			require.Equal(t, biz.DeploymentOperationFailureCodeDeploymentInterrupted, *interrupted.FailureCode)
			require.Equal(t, biz.DeploymentOperationStatusSucceeded, f.currentOperation(t, operationID).Status)
		})
	}
}

func TestForceUndeployCancelsInitialCandidate(t *testing.T) {
	f := newLifecycleFixture(t)
	candidate, candidateOperation := f.stageDeploy(t)

	operationID := forceUndeploy(t, f)

	deployment := f.currentDeployment(t)
	require.Nil(t, deployment.ServingRevisionID)
	require.Nil(t, deployment.CandidateRevisionID)
	require.Equal(t, appdeploy.RevisionStatusFailed, f.currentRevision(t, candidate.ID).Status)
	require.Equal(t, biz.DeploymentOperationStatusFailed, f.currentOperation(t, candidateOperation.ID).Status)
	require.Equal(t, biz.DeploymentOperationStatusSucceeded, f.currentOperation(t, operationID).Status)
}

func TestForceUndeployIgnoresEnvironmentReadiness(t *testing.T) {
	f := servingForceUndeployFixture(t)
	require.NoError(t, (*enterpriseent.Client)(f.enterprise).Environment.UpdateOneID(f.environment.ID).
		SetStatus(appdeploy.EnvironmentStatusFailed).
		Exec(t.Context()))

	operationID := forceUndeploy(t, f)

	deployment := f.currentDeployment(t)
	require.Nil(t, deployment.ServingRevisionID)
	require.Nil(t, deployment.CandidateRevisionID)
	require.Equal(t, biz.DeploymentOperationStatusSucceeded, f.currentOperation(t, operationID).Status)
}

func TestForceUndeployIsIdempotentAfterCompletion(t *testing.T) {
	f := servingForceUndeployFixture(t)
	first := forceUndeploy(t, f)
	second := forceUndeploy(t, f)

	require.NotEqual(t, first, second)
	require.Equal(t, biz.DeploymentOperationStatusSucceeded, f.currentOperation(t, second).Status)
	deployment := f.currentDeployment(t)
	require.Nil(t, deployment.ServingRevisionID)
	require.Nil(t, deployment.CandidateRevisionID)
}

func TestForceUndeployReturnsAcceptedWhenRouteFenceFails(t *testing.T) {
	f := servingForceUndeployFixture(t)
	f.cache.failBumps.Store(2)

	operationID := forceUndeploy(t, f)

	deployment := f.currentDeployment(t)
	require.NotNil(t, deployment.ServingRevisionID)
	require.NotNil(t, deployment.CandidateRevisionID)
	require.Equal(t, biz.AdmissionStateClosed, deployment.Admission)
	require.Equal(t, biz.DeploymentOperationStatusDeploying, f.currentOperation(t, operationID).Status)
	f.cache.failBumps.Store(2)
	require.Equal(t, operationID, forceUndeploy(t, f))

	f.cache.failBumps.Store(0)
	recovered, err := f.lifecycle.Recover(t.Context(), f.deployment.ID, time.Now().UTC(), lifecycleStaleAfter)
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionChanged, recovered.Disposition)
	deployment = f.currentDeployment(t)
	require.Nil(t, deployment.ServingRevisionID)
	require.Nil(t, deployment.CandidateRevisionID)
	require.Equal(t, biz.DeploymentOperationStatusSucceeded, f.currentOperation(t, operationID).Status)
}

func TestForceUndeployRejectsInvalidCandidateBeforeWriting(t *testing.T) {
	for _, scenario := range []string{"operation completed", "operation belongs to another app", "candidate belongs to another deployment"} {
		t.Run(scenario, func(t *testing.T) {
			f := servingForceUndeployFixture(t)
			candidate, operation := f.stageDeploy(t)
			client := (*enterpriseent.Client)(f.enterprise)
			wantErr := biz.ErrDeploymentOperationConflict
			switch scenario {
			case "operation completed":
				require.NoError(t, client.DeploymentOperation.UpdateOneID(operation.ID).
					SetStatus(deploymentoperation.StatusSucceeded).Exec(t.Context()))
			case "operation belongs to another app":
				require.NoError(t, client.DeploymentOperation.DeleteOneID(operation.ID).Exec(t.Context()))
				operation.AppID = uuid.New()
				require.NoError(t, f.operations.CreateProcessing(t.Context(), operation))
			case "candidate belongs to another deployment":
				require.NoError(t, client.DeploymentRevision.UpdateOneID(candidate.ID).
					SetDeploymentID(uuid.New()).Exec(t.Context()))
				wantErr = biz.ErrDeploymentConflict
			}
			before := f.currentDeployment(t)
			beforeOperation := f.currentOperation(t, operation.ID)
			operationCount, err := client.DeploymentOperation.Query().Count(t.Context())
			require.NoError(t, err)

			_, err = f.lifecycle.ForceUndeploy(t.Context(), biz.ForceUndeployCmd{
				EnvironmentID: f.environment.ID,
				DeploymentID:  f.deployment.ID,
				OperatorID:    uuid.New(),
			})

			require.ErrorIs(t, err, wantErr)
			require.Equal(t, before, f.currentDeployment(t))
			require.Equal(t, beforeOperation, f.currentOperation(t, operation.ID))
			require.Equal(t, candidate.Status, f.currentRevision(t, candidate.ID).Status)
			remainingOperations, err := client.DeploymentOperation.Query().Count(t.Context())
			require.NoError(t, err)
			require.Equal(t, operationCount, remainingOperations)
		})
	}
}
