package biz_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func TestRetirementReaperConvergesIsolatedEnvironmentOfPrunedRetirement(t *testing.T) {
	repos := newDeploymentCommandTestRepos(t)
	environmentID := seedEnvironmentMode(t, repos.environments, appdeploy.EnvironmentStatusReady, appdeploy.EnvironmentModeIsolated)
	deployment := createDeployment(t, repos.deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environmentID})
	revision := newTestRevision(deployment.ID, createTestArtifact(t, repos.artifacts, deployment))
	createRevisionInTx(t, repos.revisions, revision)
	now := time.Now().UTC()
	createRevisionRetirementInTx(t, repos.retirements, &biz.RevisionRetirement{
		ID:                   uuid.New(),
		DeploymentID:         deployment.ID,
		RevisionID:           revision.ID,
		AssignmentGeneration: 1,
		State:                appdeploy.RevisionRetirementStatePending,
		ForcePruneAt:         now.Add(-time.Minute),
		CreatedAt:            now.Add(-3 * time.Minute),
		UpdatedAt:            now.Add(-3 * time.Minute),
	})
	converge := &recordingConvergeRequester{}
	reaper := biz.NewRetirementReaper(repos.retirements, repos.deployments, repos.environments, converge, discardLogger())

	result, err := reaper.Run(t.Context(), now, 100)

	require.NoError(t, err)
	require.Equal(t, biz.RetirementReapResult{Pruned: 1, PurgedDeployments: 1}, result)
	require.Equal(t, []uuid.UUID{environmentID}, converge.pokes)
	_, err = repos.deployments.Get(t.Context(), deployment.ID)
	require.ErrorIs(t, err, biz.ErrDeploymentNotFound)
}
