package biz_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	enterpriseent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entdeployment "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deployment"
)

const recoveryRoundLimit = 1000

type recoveryFixture struct {
	*lifecycleFixture
	recovery *biz.DeploymentRecovery
}

func newRecoveryFixture(t *testing.T) *recoveryFixture {
	t.Helper()
	f := newLifecycleFixture(t)
	return &recoveryFixture{
		lifecycleFixture: f,
		recovery: biz.NewDeploymentRecovery(
			f.deployments,
			f.operations,
			f.environments,
			f.lifecycle,
			noopConvergeRequester{},
			discardLogger(),
		),
	}
}

func (f *recoveryFixture) run(t *testing.T, now time.Time) biz.DeploymentRecoveryResult {
	t.Helper()
	result, err := f.recovery.Run(t.Context(), now, lifecycleStaleAfter, recoveryRoundLimit)
	require.NoError(t, err)
	return result
}

// forceClosedAdmission writes the admission behind the repository so a fixture
// can shape the state no transition produces: closed with no candidate.
func (f *recoveryFixture) forceClosedAdmission(t *testing.T) {
	t.Helper()
	require.NoError(t, (*enterpriseent.Client)(f.enterprise).Deployment.UpdateOneID(f.deployment.ID).
		SetAdmission(entdeployment.AdmissionCLOSED).
		Exec(t.Context()))
}

func TestRecoveryScanResumesReadyCutover(t *testing.T) {
	f := newRecoveryFixture(t)
	revision, operation := f.stageReadyDeploy(t)
	f.closeAdmission(t)

	result := f.run(t, time.Now().UTC())

	require.Equal(t, 1, result.Scanned)
	require.Equal(t, 1, result.Recovered)
	require.Zero(t, result.TimedOut)
	require.Zero(t, result.Inconsistent)
	require.Zero(t, result.Failed)
	deployment := f.currentDeployment(t)
	require.Equal(t, revision.ID, *deployment.ServingRevisionID)
	require.Nil(t, deployment.CandidateRevisionID)
	require.Equal(t, biz.AdmissionStateOpen, deployment.Admission)
	require.Equal(t, appdeploy.RevisionStatusApplied, f.currentRevision(t, revision.ID).Status)
	require.Equal(t, biz.DeploymentOperationStatusSucceeded, f.currentOperation(t, operation.ID).Status)
	assertLifecycleInvariants(t, f.lifecycleFixture)
}

func TestRecoveryScanLeavesACandidateInsideItsWindowAlone(t *testing.T) {
	f := newRecoveryFixture(t)
	revision, operation := f.stageDeploy(t)

	result := f.run(t, time.Now().UTC())

	require.Equal(t, 1, result.Scanned)
	require.Zero(t, result.Recovered)
	require.Zero(t, result.Inconsistent)
	require.Zero(t, result.Failed)
	deployment := f.currentDeployment(t)
	require.Equal(t, revision.ID, *deployment.CandidateRevisionID)
	require.Equal(t, appdeploy.RevisionStatusPreparing, f.currentRevision(t, revision.ID).Status)
	require.Equal(t, biz.DeploymentOperationStatusDeploying, f.currentOperation(t, operation.ID).Status)
	assertLifecycleInvariants(t, f.lifecycleFixture)
}

func TestRecoveryScanFailsACandidatePastItsDeadline(t *testing.T) {
	f := newRecoveryFixture(t)
	revision, operation := f.stageDeploy(t)

	result := f.run(t, time.Now().UTC().Add(2*lifecycleStaleAfter))

	require.Equal(t, 1, result.Scanned)
	require.Equal(t, 1, result.Recovered)
	require.Equal(t, 1, result.TimedOut)
	deployment := f.currentDeployment(t)
	require.Nil(t, deployment.CandidateRevisionID)
	require.Equal(t, biz.AdmissionStateOpen, deployment.Admission)
	stored := f.currentRevision(t, revision.ID)
	require.Equal(t, appdeploy.RevisionStatusFailed, stored.Status)
	require.NotNil(t, stored.FinalizedAt)
	failed := f.currentOperation(t, operation.ID)
	require.Equal(t, biz.DeploymentOperationStatusFailed, failed.Status)
	require.Equal(t, biz.DeploymentOperationFailureCodeDeploymentTimeout, *failed.FailureCode)
	assertLifecycleInvariants(t, f.lifecycleFixture)
}

func TestRecoveryScanCompletesAbandonedUndeploy(t *testing.T) {
	f := newRecoveryFixture(t)
	serving, _ := f.stageReadyDeploy(t)
	_, err := f.lifecycle.AdvanceCutover(t.Context(), f.deployment.ID)
	require.NoError(t, err)
	cmd, operation := f.newUndeployCmd(t)
	f.cache.failBumps.Store(2)
	accepted, err := f.lifecycle.StageUndeploy(t.Context(), cmd)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusReady, accepted.Status)

	result := f.run(t, time.Now().UTC())

	require.Equal(t, 1, result.Scanned)
	require.Equal(t, 1, result.Recovered)
	deployment := f.currentDeployment(t)
	require.Nil(t, deployment.ServingRevisionID)
	require.Nil(t, deployment.CandidateRevisionID)
	require.Equal(t, biz.AdmissionStateOpen, deployment.Admission)
	require.Equal(t, appdeploy.RevisionStatusApplied, f.currentRevision(t, accepted.ID).Status)
	require.Equal(t, appdeploy.RevisionStatusApplied, f.currentRevision(t, serving.ID).Status)
	require.Equal(t, biz.DeploymentOperationStatusSucceeded, f.currentOperation(t, operation.ID).Status)
	assertLifecycleInvariants(t, f.lifecycleFixture)
}

// A cutover cannot commit into an environment that is no longer ready. The
// candidate keeps its role and the scan reports the row as unrecovered rather
// than deciding the environment's fate here.
func TestRecoveryScanDoesNotCutOverIntoAFailedEnvironment(t *testing.T) {
	f := newRecoveryFixture(t)
	revision, operation := f.stageReadyDeploy(t)
	f.closeAdmission(t)
	require.NoError(t, f.environments.CASStatus(
		t.Context(),
		f.environment.ID,
		f.environment.Version,
		appdeploy.EnvironmentStatusFailed,
		"failed",
		&biz.EnvironmentError{Code: "FAILED", Message: "failed"},
	))

	result := f.run(t, time.Now().UTC())

	require.Equal(t, 1, result.Scanned)
	require.Equal(t, 1, result.Failed)
	require.Zero(t, result.Recovered)
	deployment := f.currentDeployment(t)
	require.Equal(t, revision.ID, *deployment.CandidateRevisionID)
	require.Nil(t, deployment.ServingRevisionID)
	require.Equal(t, biz.AdmissionStateClosed, deployment.Admission)
	require.Equal(t, appdeploy.RevisionStatusReady, f.currentRevision(t, revision.ID).Status)
	require.Equal(t, biz.DeploymentOperationStatusDeploying, f.currentOperation(t, operation.ID).Status)
}

func TestRecoveryScanReportsClosedAdmissionWithoutCandidate(t *testing.T) {
	f := newRecoveryFixture(t)
	operation := f.newProcessingOperation(t, biz.DeploymentOperationTypeDeploy, time.Now().UTC())
	f.forceClosedAdmission(t)

	result := f.run(t, time.Now().UTC().Add(2*lifecycleStaleAfter))

	require.Equal(t, 1, result.Scanned)
	require.Equal(t, 1, result.Inconsistent)
	require.Zero(t, result.Recovered)
	deployment := f.currentDeployment(t)
	require.Equal(t, biz.AdmissionStateClosed, deployment.Admission)
	require.Nil(t, deployment.CandidateRevisionID)
	require.Equal(t, biz.DeploymentOperationStatusProcessing, f.currentOperation(t, operation.ID).Status)
}

func TestRecoveryScanRepairsAnOperationWhoseDeploymentWasNeverCreated(t *testing.T) {
	f := newRecoveryFixture(t)
	operatorID := uuid.New()
	operation := &biz.DeploymentOperation{
		ID:              uuid.New(),
		TenantID:        uuid.New(),
		TenantName:      "Workspace",
		OperatorType:    biz.DeploymentOperatorTypeAccount,
		OperatorID:      &operatorID,
		AppID:           uuid.New(),
		AppName:         "app",
		EnvironmentID:   f.environment.ID,
		SourceVersionID: uuid.New(),
		Type:            biz.DeploymentOperationTypeDeploy,
		Status:          biz.DeploymentOperationStatusProcessing,
		RequestedAt:     time.Now().UTC(),
	}
	require.NoError(t, f.operations.CreateProcessing(t.Context(), operation))

	result := f.run(t, time.Now().UTC().Add(2*lifecycleStaleAfter))

	require.Equal(t, 1, result.Scanned)
	require.Equal(t, 1, result.Recovered)
	require.Zero(t, result.Failed)
	repaired := f.currentOperation(t, operation.ID)
	require.Equal(t, biz.DeploymentOperationStatusFailed, repaired.Status)
	require.Equal(t, biz.DeploymentOperationFailureCodeDeploymentInterrupted, *repaired.FailureCode)
	require.NotNil(t, repaired.FinalizedAt)
}

// Recovery reaches every unfinished deployment of the ledger, not just the
// oldest: the keyset scan walks past the rows it cannot settle.
func TestRecoveryScanSweepsEveryUnfinishedDeployment(t *testing.T) {
	f := newRecoveryFixture(t)
	stuck, _ := f.stageDeploy(t)
	other := createDeployment(t, f.deployments, biz.DeploymentRef{
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: f.environment.ID,
	})
	artifactID := createTestArtifact(t, f.artifacts, other)
	revision := newTestRevision(other.ID, artifactID)
	createTestDeployingOperation(t, f.operations, other, f.environment, revision)
	createRevisionAndAdmitInTx(t, f.revisions, f.deployments, revision, biz.AdmitCandidateCmd{
		DeploymentID:               other.ID,
		ExpectedEnvironmentVersion: f.environment.Version,
		Transition:                 admitCandidateTransition(t, other, revision.ID),
	}, seedCPUQuota)

	result := f.run(t, time.Now().UTC().Add(2*lifecycleStaleAfter))

	require.Equal(t, 2, result.Scanned)
	require.Equal(t, 2, result.TimedOut)
	require.Equal(t, appdeploy.RevisionStatusFailed, f.currentRevision(t, stuck.ID).Status)
	require.Equal(t, appdeploy.RevisionStatusFailed, f.currentRevision(t, revision.ID).Status)
}
