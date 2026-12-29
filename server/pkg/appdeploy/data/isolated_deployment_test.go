package data

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
)

func TestIsolatedDeploymentReaderReturnsOneTargetPerActiveDeployment(t *testing.T) {
	data, _ := newTestData(t)
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	revisions := NewDeploymentRevisionRepo(data.EnterpriseClient())
	artifacts := NewArtifactRepo(data.EnterpriseClient())
	runners := NewRunnerRepo(data.EnterpriseClient())
	deployment := createDeployment(t, deployments)
	serving := newPromoteRevision(t, artifacts, deployment, time.Now().UTC())
	require.NoError(t, createRevisionInTx(t.Context(), revisions, serving, nil, nil))

	require.NoError(t, admitCandidateInTx(t.Context(), deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: 1,
		Transition:                 admitCandidateTransition(t, deployment, serving.ID),
	}, seedCPUQuota))
	current := getDeployment(t, deployments, deployment.ID)
	closeTransition, err := current.ControlState().CloseAdmission()
	require.NoError(t, err)
	closed, err := applyTransitionInTx(t.Context(), deployments, deployment.ID, closeTransition, biz.SubTransitions{})
	require.NoError(t, err)
	require.True(t, closed)
	markCandidateReady(t, deployments, revisions, serving)
	current = getDeployment(t, deployments, deployment.ID)
	commitTransition, err := current.ControlState().CommitCandidate()
	require.NoError(t, err)
	applied, err := commitCandidateInTx(t.Context(), deployments, deployment.ID, commitTransition)
	require.NoError(t, err)
	require.True(t, applied)
	require.NoError(t, succeedRevisionInTx(t.Context(), revisions, biz.SucceedRevisionCmd{
		RevisionID: serving.ID, ServingAssignmentGeneration: current.Generation + 1, FinalizedAt: time.Now().UTC(),
	}))
	current = getDeployment(t, deployments, deployment.ID)
	candidate := newPromoteRevision(t, artifacts, deployment, time.Now().UTC().Add(time.Second))
	require.NoError(t, createRevisionInTx(t.Context(), revisions, candidate, nil, nil))
	require.NoError(t, admitCandidateInTx(t.Context(), deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: 1,
		Transition:                 admitCandidateTransition(t, current, candidate.ID),
	}, seedCPUQuota))

	runnerID := uuid.New()
	_, err = getOrCreateRunnerInTx(t.Context(), runners, biz.CreateRunnerCmd{
		ID:            runnerID,
		OwnerType:     biz.RunnerOwnerTypeDeployment,
		OwnerID:       deployment.ID,
		EnvironmentID: deployment.EnvironmentID,
	})
	require.NoError(t, err)

	targets, err := deployments.ActiveIsolatedTargets(t.Context(), deployment.EnvironmentID)
	require.NoError(t, err)
	require.Len(t, targets, 1)
	require.Equal(t, deployment.ID, targets[0].DeploymentID)
	require.Equal(t, deployment.TenantID, targets[0].TenantID)
	require.Equal(t, deployment.AppID, targets[0].AppID)
	require.Equal(t, runnerID, targets[0].RunnerID)
}

func TestIsolatedDeploymentReaderReportsMissingRunnerAsNilRunnerID(t *testing.T) {
	data, _ := newTestData(t)
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	revisions := NewDeploymentRevisionRepo(data.EnterpriseClient())
	artifacts := NewArtifactRepo(data.EnterpriseClient())
	runners := NewRunnerRepo(data.EnterpriseClient())
	withRunner := createDeployment(t, deployments)
	withoutRunner := createDeploymentForRef(t, deployments, biz.DeploymentRef{
		TenantID:      withRunner.TenantID,
		AppID:         uuid.New(),
		EnvironmentID: withRunner.EnvironmentID,
	})
	for _, deployment := range []*biz.Deployment{withRunner, withoutRunner} {
		revision := newPromoteRevision(t, artifacts, deployment, time.Now().UTC())
		require.NoError(t, createRevisionInTx(t.Context(), revisions, revision, nil, nil))
		require.NoError(t, admitCandidateInTx(t.Context(), deployments, biz.AdmitCandidateCmd{
			DeploymentID:               deployment.ID,
			ExpectedEnvironmentVersion: 1,
			Transition:                 admitCandidateTransition(t, deployment, revision.ID),
		}, seedCPUQuota))
	}
	runnerID := uuid.New()
	_, err := getOrCreateRunnerInTx(t.Context(), runners, biz.CreateRunnerCmd{
		ID:            runnerID,
		OwnerType:     biz.RunnerOwnerTypeDeployment,
		OwnerID:       withRunner.ID,
		EnvironmentID: withRunner.EnvironmentID,
	})
	require.NoError(t, err)

	targets, err := deployments.ActiveIsolatedTargets(t.Context(), withRunner.EnvironmentID)
	require.NoError(t, err)
	require.Len(t, targets, 2)
	byDeployment := make(map[uuid.UUID]biz.IsolatedDeploymentTarget, len(targets))
	for _, target := range targets {
		byDeployment[target.DeploymentID] = target
	}
	require.Equal(t, runnerID, byDeployment[withRunner.ID].RunnerID)
	require.Equal(t, uuid.Nil, byDeployment[withoutRunner.ID].RunnerID)
	require.Equal(t, withoutRunner.TenantID, byDeployment[withoutRunner.ID].TenantID)
	require.Equal(t, withoutRunner.AppID, byDeployment[withoutRunner.ID].AppID)
	require.Equal(t, withoutRunner.IsolatedCPU, byDeployment[withoutRunner.ID].IsolatedCPU)
}

// An undeployed deployment keeps its runner until the runner acknowledges the retirement.
func TestIsolatedDeploymentReaderKeepsPendingRunner(t *testing.T) {
	data, _ := newTestData(t)
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	revisions := NewDeploymentRevisionRepo(data.EnterpriseClient())
	retirements := NewRevisionRetirementRepo(data.EnterpriseClient())
	artifacts := NewArtifactRepo(data.EnterpriseClient())
	runners := NewRunnerRepo(data.EnterpriseClient())
	deployment := createDeployment(t, deployments)
	now := time.Date(2026, time.July, 31, 12, 0, 0, 0, time.UTC)
	retiring := newPromoteRevision(t, artifacts, deployment, now)
	require.NoError(t, createRevisionInTx(t.Context(), revisions, retiring, nil, nil))
	forceRevisionReady(t, data.EnterpriseClient(), retiring.ID)
	require.NoError(t, succeedRevisionInTx(t.Context(), revisions, biz.SucceedRevisionCmd{
		RevisionID:                  retiring.ID,
		ServingAssignmentGeneration: 1,
		FinalizedAt:                 now,
	}))
	_, err := getOrCreateRunnerInTx(t.Context(), runners, biz.CreateRunnerCmd{
		ID:            uuid.New(),
		OwnerType:     biz.RunnerOwnerTypeDeployment,
		OwnerID:       deployment.ID,
		EnvironmentID: deployment.EnvironmentID,
	})
	require.NoError(t, err)
	require.NoError(t, (*enterprise_ent.Client)(data.EnterpriseClient()).Deployment.
		UpdateOneID(deployment.ID).
		SetGeneration(7).
		Exec(t.Context()))
	retirement := &biz.RevisionRetirement{
		ID:                   uuid.New(),
		DeploymentID:         deployment.ID,
		RevisionID:           retiring.ID,
		AssignmentGeneration: 5,
		State:                appdeploy.RevisionRetirementStatePending,
		ForcePruneAt:         now.Add(12 * time.Minute),
		CreatedAt:            now,
		UpdatedAt:            now,
	}
	require.NoError(t, createRevisionRetirementInTx(t.Context(), retirements, retirement))

	reader := deployments
	targets, err := reader.ActiveIsolatedTargets(t.Context(), deployment.EnvironmentID)
	require.NoError(t, err)
	require.Len(t, targets, 1)
	require.Equal(t, deployment.ID, targets[0].DeploymentID)

	require.NoError(t, (*enterprise_ent.Client)(data.EnterpriseClient()).RevisionRetirement.
		UpdateOneID(retirement.ID).
		SetState(appdeploy.RevisionRetirementStatePruned).
		SetPrunedAt(now).
		Exec(t.Context()))
	targets, err = reader.ActiveIsolatedTargets(t.Context(), deployment.EnvironmentID)
	require.NoError(t, err)
	require.Empty(t, targets)
}

// An undeploy in flight still occupies its deployment's runner: the unload is
// delivered to the same pod that is serving.
func TestIsolatedDeploymentReaderKeepsUndeployCandidate(t *testing.T) {
	data, _ := newTestData(t)
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	revisions := NewDeploymentRevisionRepo(data.EnterpriseClient())
	runners := NewRunnerRepo(data.EnterpriseClient())
	deployment := createDeployment(t, deployments)
	undeploy := newRevision(deployment.ID, time.Now().UTC())
	require.NoError(t, createRevisionInTx(t.Context(), revisions, undeploy, nil, nil))
	require.NoError(t, admitCandidateInTx(t.Context(), deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: 1,
		Transition:                 admitCandidateTransition(t, deployment, undeploy.ID),
	}, seedCPUQuota))
	_, err := getOrCreateRunnerInTx(t.Context(), runners, biz.CreateRunnerCmd{
		ID:            uuid.New(),
		OwnerType:     biz.RunnerOwnerTypeDeployment,
		OwnerID:       deployment.ID,
		EnvironmentID: deployment.EnvironmentID,
	})
	require.NoError(t, err)

	targets, err := deployments.ActiveIsolatedTargets(t.Context(), deployment.EnvironmentID)
	require.NoError(t, err)
	require.Len(t, targets, 1)
	require.Equal(t, deployment.ID, targets[0].DeploymentID)
}
