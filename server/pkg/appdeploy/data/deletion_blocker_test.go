package data

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
)

func TestDeletionBlockerReaderFindsActiveDeploymentInEveryScope(t *testing.T) {
	data, _ := newTestData(t)
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	blockers := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	deployment := createDeployment(t, deployments)
	revisionID := uuid.New()
	require.NoError(t, (*enterprise_ent.Client)(data.EnterpriseClient()).Deployment.
		UpdateOneID(deployment.ID).
		SetServingRevisionID(revisionID).
		Exec(t.Context()))

	assertDeletionBlocked(t, blockers, deployment, true)
}

func TestDeletionBlockerReaderTracksPendingRetirement(t *testing.T) {
	data, _ := newTestData(t)
	fixture := newRetirementFixture(t, data)
	blockers := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	retirements := NewRevisionRetirementRepo(data.EnterpriseClient())
	now := time.Now().UTC()
	retirement := fixture.retirement(now, 7)
	require.NoError(t, createRevisionRetirementInTx(t.Context(), retirements, retirement))

	assertDeletionBlocked(t, blockers, fixture.deployment, true)

	pruned, err := pruneDueRevisionRetirementsInTx(t.Context(), retirements, retirement.ForcePruneAt, 1)
	require.NoError(t, err)
	require.Equal(t, 1, pruned.Count)
	assertDeletionBlocked(t, blockers, fixture.deployment, false)
}

func assertDeletionBlocked(t *testing.T, reader biz.DeploymentRepo, deployment *biz.Deployment, want bool) {
	t.Helper()

	got, err := reader.AppDeletionBlocked(t.Context(), deployment.TenantID, deployment.AppID)
	require.NoError(t, err)
	require.Equal(t, want, got)

	got, err = reader.WorkspaceDeletionBlocked(t.Context(), deployment.TenantID)
	require.NoError(t, err)
	require.Equal(t, want, got)

}
