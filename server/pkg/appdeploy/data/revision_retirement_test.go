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

func TestRevisionRetirementRepoScopesExactAssignmentGenerations(t *testing.T) {
	data, _ := newTestData(t)
	fixture := newRetirementFixture(t, data)
	repo := NewRevisionRetirementRepo(data.EnterpriseClient())
	now := time.Date(2026, time.July, 31, 12, 0, 0, 0, time.UTC)

	first := fixture.retirement(now, 7)
	second := fixture.retirement(now.Add(time.Minute), 8)
	require.NoError(t, createRevisionRetirementInTx(t.Context(), repo, first))
	require.NoError(t, createRevisionRetirementInTx(t.Context(), repo, second))

	items, err := repo.ListByDeploymentIDs(t.Context(), fixture.deployment.EnvironmentID, []uuid.UUID{
		fixture.deployment.ID,
		fixture.deployment.ID,
	})
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, int64(7), items[0].AssignmentGeneration)
	require.Equal(t, int64(8), items[1].AssignmentGeneration)

	got, err := repo.GetRuntime(t.Context(), fixture.scope(8))
	require.NoError(t, err)
	require.Equal(t, second.ID, got.ID)
	runtimeRetirement, err := repo.GetRuntime(t.Context(), fixture.scope(7))
	require.NoError(t, err)
	require.Equal(t, first.ID, runtimeRetirement.ID)
	_, err = repo.GetRuntime(t.Context(), fixture.scope(6))
	require.ErrorIs(t, err, biz.ErrRevisionRetirementNotFound)

	wrongTenant := fixture.scope(8)
	wrongTenant.TenantID = uuid.New()
	_, err = repo.GetRuntime(t.Context(), wrongTenant)
	require.ErrorIs(t, err, biz.ErrRevisionRetirementNotFound)
	_, err = repo.ListByDeploymentIDs(t.Context(), uuid.New(), []uuid.UUID{fixture.deployment.ID})
	require.ErrorIs(t, err, biz.ErrDeploymentConflict)
}

func TestRevisionRetirementRepoListsOnlyPendingDeploymentIDs(t *testing.T) {
	data, _ := newTestData(t)
	repo := NewRevisionRetirementRepo(data.EnterpriseClient())
	client := (*enterprise_ent.Client)(data.EnterpriseClient())
	now := time.Date(2026, time.August, 1, 8, 0, 0, 0, time.UTC)

	pendingFixture := newRetirementFixture(t, data)
	pendingRetirement := pendingFixture.retirement(now, 7)
	require.NoError(t, createRevisionRetirementInTx(t.Context(), repo, pendingRetirement))

	prunedFixture := newRetirementFixture(t, data)
	prunedRetirement := prunedFixture.retirement(now, 7)
	require.NoError(t, createRevisionRetirementInTx(t.Context(), repo, prunedRetirement))
	require.NoError(t, client.RevisionRetirement.UpdateOneID(prunedRetirement.ID).
		SetState(appdeploy.RevisionRetirementStatePruned).
		Exec(t.Context()))

	unrequested := newRetirementFixture(t, data)
	require.NoError(t, createRevisionRetirementInTx(t.Context(), repo, unrequested.retirement(now, 7)))
	require.NoError(t, createRevisionRetirementInTx(t.Context(), repo, pendingFixture.retirement(now.Add(time.Second), 8)))

	requested := []uuid.UUID{
		pendingFixture.deployment.ID,
		prunedFixture.deployment.ID,
	}
	got, err := repo.ListPendingDeploymentIDs(t.Context(), requested)

	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{pendingFixture.deployment.ID}, got)

	got, err = repo.ListPendingDeploymentIDs(t.Context(), nil)
	require.NoError(t, err)
	require.Nil(t, got)
}

func TestRevisionRetirementRepoForcePrunesPendingInBatches(t *testing.T) {
	data, _ := newTestData(t)
	fixture := newRetirementFixture(t, data)
	repo := NewRevisionRetirementRepo(data.EnterpriseClient())
	now := time.Date(2026, time.August, 1, 10, 0, 0, 0, time.UTC)
	retirement := fixture.retirement(now, 7)
	require.NoError(t, createRevisionRetirementInTx(t.Context(), repo, retirement))
	require.NoError(t, createRevisionRetirementInTx(t.Context(), repo, fixture.retirement(now, 8)))
	before := fixture.assignmentRevision(t, data)

	pruned, err := pruneDueRevisionRetirementsInTx(t.Context(), repo, retirement.ForcePruneAt.Add(-time.Nanosecond), 100)
	require.NoError(t, err)
	require.Zero(t, pruned.Count)
	pruned, err = pruneDueRevisionRetirementsInTx(t.Context(), repo, retirement.ForcePruneAt, 100)
	require.NoError(t, err)
	require.Equal(t, 2, pruned.Count)
	require.Equal(t, []uuid.UUID{fixture.deployment.EnvironmentID}, pruned.EnvironmentIDs)
	require.Equal(t, before+1, fixture.assignmentRevision(t, data))
	_, err = repo.GetRuntime(t.Context(), fixture.scope(7))
	require.ErrorIs(t, err, biz.ErrRevisionRetirementNotFound)
}

func TestActiveRevisionRetirementBlocksRevisionAndArtifactDeletion(t *testing.T) {
	t.Run("pending", func(t *testing.T) {
		data, _ := newTestData(t)
		fixture := newRetirementFixture(t, data)
		retirements := NewRevisionRetirementRepo(data.EnterpriseClient())
		revisions := NewDeploymentRevisionRepo(data.EnterpriseClient())
		runners := NewRunnerRepo(data.EnterpriseClient())
		artifacts := NewArtifactRepo(data.EnterpriseClient())
		retirement := fixture.retirement(time.Now().UTC(), 7)
		require.NoError(t, createRevisionRetirementInTx(t.Context(), retirements, retirement))
		err := deleteRevisionsByDeploymentsInTx(t.Context(), revisions, []uuid.UUID{fixture.deployment.ID})
		require.ErrorIs(t, err, biz.ErrDeploymentConflict)
		stored, err := revisions.Get(t.Context(), fixture.revision.ID)
		require.NoError(t, err)
		require.Equal(t, fixture.revision.Target.ArtifactID, stored.Target.ArtifactID)
		_, err = runners.Get(t.Context(), fixture.runner.ID)
		require.NoError(t, err)
		_, err = artifacts.Get(t.Context(), fixture.revision.Target.ArtifactID)
		require.NoError(t, err)
	})
}

func TestDeploymentDeletionRemovesPrunedRetirementHistory(t *testing.T) {
	data, _ := newTestData(t)
	fixture := newRetirementFixture(t, data)
	retirements := NewRevisionRetirementRepo(data.EnterpriseClient())
	revisions := NewDeploymentRevisionRepo(data.EnterpriseClient())
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	retirement := fixture.retirement(time.Now().UTC(), 7)
	require.NoError(t, createRevisionRetirementInTx(t.Context(), retirements, retirement))
	pruned, err := pruneDueRevisionRetirementsInTx(t.Context(), retirements, retirement.ForcePruneAt, 100)
	require.NoError(t, err)
	require.Equal(t, 1, pruned.Count)

	require.NoError(t, deleteRevisionsByDeploymentsInTx(t.Context(), revisions, []uuid.UUID{fixture.deployment.ID}))
	require.NoError(t, deleteDeploymentsByEnvironmentInTx(t.Context(), deployments, fixture.deployment.EnvironmentID))
	count, err := (*enterprise_ent.Client)(data.EnterpriseClient()).RevisionRetirement.Query().Count(t.Context())
	require.NoError(t, err)
	require.Zero(t, count)
}

type retirementFixture struct {
	deployment *biz.Deployment
	revision   *biz.DeploymentRevision
	runner     *biz.Runner
}

func newRetirementFixture(t *testing.T, data *testData) retirementFixture {
	t.Helper()
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	revisions := NewDeploymentRevisionRepo(data.EnterpriseClient())
	artifacts := NewArtifactRepo(data.EnterpriseClient())
	deployment := createDeployment(t, deployments)
	revision := newPromoteRevision(t, artifacts, deployment, time.Now().UTC())
	require.NoError(t, createRevisionInTx(t.Context(), revisions, revision, nil, nil))
	runner, err := getOrCreateRunnerInTx(t.Context(), NewRunnerRepo(data.EnterpriseClient()), biz.CreateRunnerCmd{
		ID:            uuid.New(),
		OwnerType:     biz.RunnerOwnerTypeDeployment,
		OwnerID:       deployment.ID,
		EnvironmentID: deployment.EnvironmentID,
	})
	require.NoError(t, err)
	return retirementFixture{deployment: deployment, revision: revision, runner: runner}
}

func (f retirementFixture) retirement(now time.Time, generation int64) *biz.RevisionRetirement {
	return &biz.RevisionRetirement{
		ID:                   uuid.New(),
		DeploymentID:         f.deployment.ID,
		RevisionID:           f.revision.ID,
		AssignmentGeneration: generation,
		State:                appdeploy.RevisionRetirementStatePending,
		ForcePruneAt:         now.Add(12 * time.Minute),
		CreatedAt:            now,
		UpdatedAt:            now,
	}
}

func (f retirementFixture) scope(generation int64) biz.RevisionRetirementRef {
	return biz.RevisionRetirementRef{
		TenantID:             f.deployment.TenantID,
		EnvironmentID:        f.deployment.EnvironmentID,
		DeploymentID:         f.deployment.ID,
		RevisionID:           f.revision.ID,
		AssignmentGeneration: generation,
	}
}

func (f retirementFixture) assignmentRevision(t *testing.T, data *testData) int64 {
	t.Helper()
	environment, err := (*enterprise_ent.Client)(data.EnterpriseClient()).Environment.Get(
		t.Context(),
		f.deployment.EnvironmentID,
	)
	require.NoError(t, err)
	return environment.AssignmentRevision
}
