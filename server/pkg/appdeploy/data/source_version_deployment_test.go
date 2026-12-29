package data

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func TestSourceVersionDeploymentReaderListsOnlyServingRevisionsInScope(t *testing.T) {
	testData, _ := newTestData(t)
	deployments := NewDeploymentRepo(testData.EnterpriseClient(), testData.DifyClient())
	revisions := NewDeploymentRevisionRepo(testData.EnterpriseClient())
	artifacts := NewArtifactRepo(testData.EnterpriseClient())
	environments := NewEnvironmentRepo(testData.EnterpriseClient())
	reader := NewDeploymentRepo(testData.EnterpriseClient(), testData.DifyClient())
	tenantID, appID := uuid.New(), uuid.New()
	servingSourceVersionID, candidateSourceVersionID := uuid.New(), uuid.New()

	servingEnvironment := newEnvironment()
	servingEnvironment.Name = "Production"
	servingEnvironment.Status = appdeploy.EnvironmentStatusReady
	require.NoError(t, createEnvironmentInTx(t.Context(), environments, servingEnvironment, seedCPUQuota))
	servingDeployment := createDeploymentForRef(t, deployments, biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: servingEnvironment.ID})
	setServingRevision(t, deployments, revisions, artifacts, servingDeployment, servingSourceVersionID)

	candidateEnvironment := newEnvironment()
	candidateEnvironment.Status = appdeploy.EnvironmentStatusReady
	require.NoError(t, createEnvironmentInTx(t.Context(), environments, candidateEnvironment, seedCPUQuota))
	candidateDeployment := createDeploymentForRef(t, deployments, biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: candidateEnvironment.ID})
	setCandidateRevision(t, deployments, revisions, artifacts, candidateDeployment, candidateSourceVersionID)

	otherEnvironment := newEnvironment()
	otherEnvironment.Status = appdeploy.EnvironmentStatusReady
	require.NoError(t, createEnvironmentInTx(t.Context(), environments, otherEnvironment, seedCPUQuota))
	otherDeployment := createDeploymentForRef(t, deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: appID, EnvironmentID: otherEnvironment.ID})
	setServingRevision(t, deployments, revisions, artifacts, otherDeployment, servingSourceVersionID)

	items, err := reader.ListServingBySourceVersions(
		t.Context(),
		tenantID,
		appID,
		[]uuid.UUID{candidateSourceVersionID, servingSourceVersionID},
	)

	require.NoError(t, err)
	require.Equal(t, []biz.SourceVersionDeployment{
		{SourceVersionID: candidateSourceVersionID},
		{
			SourceVersionID: servingSourceVersionID,
			Environments: []biz.SourceVersionDeploymentEnvironment{{
				ID:   servingEnvironment.ID,
				Name: servingEnvironment.Name,
			}},
		},
	}, items)
}

func setServingRevision(
	t *testing.T,
	deployments biz.DeploymentRepo,
	revisions biz.DeploymentRevisionRepo,
	artifacts biz.ArtifactRepo,
	deployment *biz.Deployment,
	sourceVersionID uuid.UUID,
) {
	t.Helper()
	revision := setCandidateRevisionWithArtifact(t, deployments, revisions, artifacts, deployment, newArtifact(t), sourceVersionID)
	commitServingRevision(t, deployments, revisions, deployment, revision)
}

func commitServingRevision(
	t *testing.T,
	deployments biz.DeploymentRepo,
	revisions biz.DeploymentRevisionRepo,
	deployment *biz.Deployment,
	revision *biz.DeploymentRevision,
) {
	t.Helper()
	current, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	markCandidateReady(t, deployments, revisions, revision)
	closeTransition, err := current.ControlState().CloseAdmission()
	require.NoError(t, err)
	closed, err := applyTransitionInTx(t.Context(), deployments, deployment.ID, closeTransition, biz.SubTransitions{})
	require.NoError(t, err)
	require.True(t, closed)
	current, err = deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	commitTransition, err := current.ControlState().CommitCandidate()
	require.NoError(t, err)
	committed, err := commitCandidateInTx(t.Context(), deployments, deployment.ID, commitTransition)
	require.NoError(t, err)
	require.True(t, committed)
}

func setCandidateRevision(
	t *testing.T,
	deployments biz.DeploymentRepo,
	revisions biz.DeploymentRevisionRepo,
	artifacts biz.ArtifactRepo,
	deployment *biz.Deployment,
	sourceVersionID uuid.UUID,
) *biz.DeploymentRevision {
	t.Helper()
	return setCandidateRevisionWithArtifact(t, deployments, revisions, artifacts, deployment, newArtifact(t), sourceVersionID)
}

func setCandidateRevisionWithArtifact(
	t *testing.T,
	deployments biz.DeploymentRepo,
	revisions biz.DeploymentRevisionRepo,
	artifacts biz.ArtifactRepo,
	deployment *biz.Deployment,
	artifact *appdeploy.Artifact,
	sourceVersionID uuid.UUID,
) *biz.DeploymentRevision {
	t.Helper()
	artifactID, err := createArtifactInTx(t.Context(), artifacts, deployment.TenantID, deployment.AppID, artifact)
	require.NoError(t, err)
	revision := &biz.DeploymentRevision{
		ID:           uuid.New(),
		DeploymentID: deployment.ID,
		OperationID:  uuid.New(),
		Status:       appdeploy.RevisionStatusPreparing,
		Target:       &biz.DeploymentTarget{ArtifactID: artifactID, SourceVersionID: sourceVersionID, Kind: artifact.Kind},
		CreatedAt:    time.Now().UTC(),
	}
	require.NoError(t, createRevisionInTx(t.Context(), revisions, revision, nil, nil))
	require.NoError(t, admitCandidateInTx(t.Context(), deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: 1,
		Transition:                 admitCandidateTransition(t, deployment, revision.ID),
	}, seedCPUQuota))
	return revision
}
