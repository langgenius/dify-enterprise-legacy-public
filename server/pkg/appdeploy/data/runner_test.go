package data

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
)

func TestRunnerRepoGetOrCreateKeepsOwnerIdentity(t *testing.T) {
	data, _ := newTestData(t)
	repo := NewRunnerRepo(data.EnterpriseClient())
	environmentID := uuid.New()
	createRunnerEnvironment(t, data, environmentID)
	cmd := biz.CreateRunnerCmd{
		ID:            uuid.New(),
		OwnerType:     biz.RunnerOwnerTypeEnvironment,
		OwnerID:       environmentID,
		EnvironmentID: environmentID,
	}

	created, err := getOrCreateRunnerInTx(t.Context(), repo, cmd)
	require.NoError(t, err)
	require.Equal(t, cmd.ID, created.ID)
	require.Equal(t, cmd.OwnerID, created.OwnerID)
	require.Empty(t, created.JoinTokenDigest)

	again, err := getOrCreateRunnerInTx(t.Context(), repo, cmd)
	require.NoError(t, err)
	require.Equal(t, created.ID, again.ID)

	cmd.ID = uuid.New()
	_, err = getOrCreateRunnerInTx(t.Context(), repo, cmd)
	require.ErrorIs(t, err, biz.ErrRunnerConflict)
}

func TestRunnerRepoRequiresPhysicalDeploymentOwner(t *testing.T) {
	data, _ := newTestData(t)
	repo := NewRunnerRepo(data.EnterpriseClient())
	environmentID := uuid.New()
	createIsolatedRunnerEnvironment(t, data, environmentID)

	_, err := getOrCreateRunnerInTx(t.Context(), repo, biz.CreateRunnerCmd{
		ID:            uuid.New(),
		OwnerType:     biz.RunnerOwnerTypeDeployment,
		OwnerID:       uuid.New(),
		EnvironmentID: environmentID,
	})
	require.ErrorIs(t, err, biz.ErrRunnerConflict)
}

func TestRunnerRepoGeneratesStableIDForEnvironmentOwner(t *testing.T) {
	data, _ := newTestData(t)
	repo := NewRunnerRepo(data.EnterpriseClient())
	environmentID := uuid.New()
	createRunnerEnvironment(t, data, environmentID)
	cmd := biz.CreateRunnerCmd{
		OwnerType:     biz.RunnerOwnerTypeEnvironment,
		OwnerID:       environmentID,
		EnvironmentID: environmentID,
	}

	first, err := getOrCreateRunnerInTx(t.Context(), repo, cmd)
	require.NoError(t, err)
	require.NotEqual(t, uuid.Nil, first.ID)
	second, err := getOrCreateRunnerInTx(t.Context(), repo, cmd)
	require.NoError(t, err)
	require.Equal(t, first.ID, second.ID)
}

func TestRunnerRepoUpdatesConnectionTimeAndJoinTokenDigest(t *testing.T) {
	data, _ := newTestData(t)
	repo := NewRunnerRepo(data.EnterpriseClient())
	environmentID := uuid.New()
	createRunnerEnvironment(t, data, environmentID)
	runner, err := getOrCreateRunnerInTx(t.Context(), repo, biz.CreateRunnerCmd{
		ID:            uuid.New(),
		OwnerType:     biz.RunnerOwnerTypeEnvironment,
		OwnerID:       environmentID,
		EnvironmentID: environmentID,
	})
	require.NoError(t, err)

	connectedAt := time.Date(2026, 7, 16, 9, 30, 0, 0, time.UTC)
	require.NoError(t, repo.TouchConnection(t.Context(), runner.ID, connectedAt))
	issued, err := biz.NewRunnerJoinToken(runner.ID)
	digest := issued.Digest
	require.NoError(t, err)
	require.NoError(t, repo.RotateJoinTokenDigest(t.Context(), runner.ID, digest))

	updated, err := repo.Get(t.Context(), runner.ID)
	require.NoError(t, err)
	require.Equal(t, digest, updated.JoinTokenDigest)
	require.Equal(t, connectedAt, *updated.LastConnectedAt)
}

func TestRunnerRepoRejectsExternalEnvironmentWithoutEndpoint(t *testing.T) {
	data, _ := newTestData(t)
	environments := NewEnvironmentRepo(data.EnterpriseClient())
	runners := NewRunnerRepo(data.EnterpriseClient())
	environment := newEnvironment()
	environment.Backend = appdeploy.EnvironmentBackendExternal
	environment.Namespace = ""
	environment.Status = appdeploy.EnvironmentStatusReady
	require.NoError(t, createEnvironmentInTx(t.Context(), environments, environment, seedCPUQuota))

	_, err := getOrCreateRunnerInTx(t.Context(), runners, biz.CreateRunnerCmd{
		ID:            uuid.New(),
		OwnerType:     biz.RunnerOwnerTypeEnvironment,
		OwnerID:       environment.ID,
		EnvironmentID: environment.ID,
	})
	require.ErrorIs(t, err, biz.ErrRunnerRegistrationNotAllowed)
}

func TestRunnerRepoRecordsReconcileObservations(t *testing.T) {
	data, _ := newTestData(t)
	repo := NewRunnerRepo(data.EnterpriseClient())
	environmentID := uuid.New()
	createRunnerEnvironment(t, data, environmentID)
	runner, err := getOrCreateRunnerInTx(t.Context(), repo, biz.CreateRunnerCmd{
		ID:            uuid.New(),
		OwnerType:     biz.RunnerOwnerTypeEnvironment,
		OwnerID:       environmentID,
		EnvironmentID: environmentID,
	})
	require.NoError(t, err)
	require.Zero(t, runner.AppliedAssignmentRevision)
	require.Nil(t, runner.AppliedRegressedAt)

	firstReconcile := time.Date(2026, 8, 21, 9, 30, 0, 0, time.UTC)
	require.NoError(t, repo.RecordReconcile(t.Context(), biz.RunnerObservation{
		RunnerID:                  runner.ID,
		ReconciledAt:              firstReconcile,
		AppliedAssignmentRevision: 4,
	}))
	applied, err := repo.Get(t.Context(), runner.ID)
	require.NoError(t, err)
	require.Equal(t, firstReconcile, *applied.LastConnectedAt)
	require.EqualValues(t, 4, applied.AppliedAssignmentRevision)
	require.Nil(t, applied.AppliedRegressedAt)

	restarted := firstReconcile.Add(45 * time.Second)
	require.NoError(t, repo.RecordReconcile(t.Context(), biz.RunnerObservation{
		RunnerID:     runner.ID,
		ReconciledAt: restarted,
	}))
	regressed, err := repo.Get(t.Context(), runner.ID)
	require.NoError(t, err)
	require.Zero(t, regressed.AppliedAssignmentRevision)
	require.Equal(t, restarted, *regressed.AppliedRegressedAt)

	stillReloading := restarted.Add(45 * time.Second)
	require.NoError(t, repo.RecordReconcile(t.Context(), biz.RunnerObservation{
		RunnerID:     runner.ID,
		ReconciledAt: stillReloading,
	}))
	unchanged, err := repo.Get(t.Context(), runner.ID)
	require.NoError(t, err)
	require.Equal(t, stillReloading, *unchanged.LastConnectedAt)
	require.Equal(t, restarted, *unchanged.AppliedRegressedAt)

	caughtUp := stillReloading.Add(45 * time.Second)
	require.NoError(t, repo.RecordReconcile(t.Context(), biz.RunnerObservation{
		RunnerID:                  runner.ID,
		ReconciledAt:              caughtUp,
		AppliedAssignmentRevision: 4,
	}))
	reloaded, err := repo.Get(t.Context(), runner.ID)
	require.NoError(t, err)
	require.EqualValues(t, 4, reloaded.AppliedAssignmentRevision)
	require.Nil(t, reloaded.AppliedRegressedAt)

	require.ErrorIs(t, repo.RecordReconcile(t.Context(), biz.RunnerObservation{
		RunnerID:     uuid.New(),
		ReconciledAt: caughtUp,
	}), biz.ErrRunnerNotFound)
}

func TestRunnerRepoListsRunnersByOwner(t *testing.T) {
	data, _ := newTestData(t)
	repo := NewRunnerRepo(data.EnterpriseClient())
	firstEnvironment := uuid.New()
	secondEnvironment := uuid.New()
	createRunnerEnvironment(t, data, firstEnvironment)
	createRunnerEnvironment(t, data, secondEnvironment)
	for _, environmentID := range []uuid.UUID{firstEnvironment, secondEnvironment} {
		_, err := getOrCreateRunnerInTx(t.Context(), repo, biz.CreateRunnerCmd{
			ID:            uuid.New(),
			OwnerType:     biz.RunnerOwnerTypeEnvironment,
			OwnerID:       environmentID,
			EnvironmentID: environmentID,
		})
		require.NoError(t, err)
	}

	owners := []uuid.UUID{firstEnvironment, secondEnvironment, uuid.New()}
	runners, err := repo.ListByOwners(t.Context(), biz.RunnerOwnerTypeEnvironment, owners)
	require.NoError(t, err)
	require.Len(t, runners, 2)

	scoped, err := repo.ListByOwners(t.Context(), biz.RunnerOwnerTypeEnvironment, []uuid.UUID{secondEnvironment})
	require.NoError(t, err)
	require.Len(t, scoped, 1)
	require.Equal(t, secondEnvironment, scoped[0].EnvironmentID)

	otherKind, err := repo.ListByOwners(t.Context(), biz.RunnerOwnerTypeDeployment, owners)
	require.NoError(t, err)
	require.Empty(t, otherKind)

	empty, err := repo.ListByOwners(t.Context(), biz.RunnerOwnerTypeEnvironment, nil)
	require.NoError(t, err)
	require.Empty(t, empty)

	_, err = repo.ListByOwners(t.Context(), biz.RunnerOwnerType("future"), owners)
	require.ErrorIs(t, err, biz.ErrInvalidArgument)
}

func createRunnerEnvironment(t *testing.T, data *testData, environmentID uuid.UUID) {
	t.Helper()
	environment := newEnvironment()
	environment.ID = environmentID
	require.NoError(t, createEnvironmentInTx(t.Context(), NewEnvironmentRepo(data.EnterpriseClient()), environment, seedCPUQuota))
}

func createIsolatedRunnerEnvironment(t *testing.T, data *testData, environmentID uuid.UUID) {
	t.Helper()
	environment := newEnvironment()
	environment.ID = environmentID
	environment.Mode = appdeploy.EnvironmentModeIsolated
	environment.Status = appdeploy.EnvironmentStatusReady
	require.NoError(t, createEnvironmentInTx(t.Context(), NewEnvironmentRepo(data.EnterpriseClient()), environment, seedCPUQuota))
}

func TestWithTx4RollsBackRunnerAndCandidateRole(t *testing.T) {
	data, _ := newTestData(t)
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	revisions := NewDeploymentRevisionRepo(data.EnterpriseClient())
	runners := NewRunnerRepo(data.EnterpriseClient())
	artifacts := NewArtifactRepo(data.EnterpriseClient())
	deployment := createDeployment(t, deployments)
	revision := newRevision(deployment.ID, time.Now().UTC())
	runnerID := uuid.New()
	wantErr := errors.New("stop transaction")

	err := basedata.WithTx4(t.Context(), artifacts, revisions, deployments, runners,
		func(
			ctx context.Context,
			_ biz.ArtifactTxRepo,
			txRevisions biz.DeploymentRevisionTxRepo,
			txDeployments biz.DeploymentTxRepo,
			txRunners biz.RunnerTxRepo,
		) error {
			require.NoError(t, txRevisions.Create(ctx, revision, nil, nil))
			_, err := txRunners.GetOrCreate(ctx, biz.CreateRunnerCmd{
				ID:            runnerID,
				OwnerType:     biz.RunnerOwnerTypeDeployment,
				OwnerID:       deployment.ID,
				EnvironmentID: deployment.EnvironmentID,
			})
			require.NoError(t, err)
			require.NoError(t, txDeployments.AdmitCandidate(ctx, biz.AdmitCandidateCmd{
				DeploymentID:               deployment.ID,
				ExpectedEnvironmentVersion: 1,
				Transition:                 admitCandidateTransition(t, deployment, revision.ID),
			}, seedCPUQuota))
			return wantErr
		})
	require.ErrorIs(t, err, wantErr)
	_, err = revisions.Get(t.Context(), revision.ID)
	require.ErrorIs(t, err, biz.ErrRevisionNotFound)
	_, err = runners.Get(t.Context(), runnerID)
	require.ErrorIs(t, err, biz.ErrRunnerNotFound)
	require.Nil(t, getDeployment(t, deployments, deployment.ID).CandidateRevisionID)
}
