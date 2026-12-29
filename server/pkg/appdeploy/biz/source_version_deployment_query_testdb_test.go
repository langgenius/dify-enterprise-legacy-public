package biz_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
)

func TestSourceVersionDeploymentQueryUsecaseUsesCanonicalAppTenant(t *testing.T) {
	repos := newQueryTestRepos(t)
	difyClient := newDifyAppTestClient(t)

	canonicalTenantID, appID := uuid.New(), uuid.New()
	_, err := (*difyent.Client)(difyClient).DifyApp.Create().
		SetID(appID).
		SetTenantID(canonicalTenantID).
		SetName("workflow deployment").
		SetMode("workflow").
		Save(t.Context())
	require.NoError(t, err)

	firstSourceVersionID, secondSourceVersionID, missingSourceVersionID := uuid.New(), uuid.New(), uuid.New()
	firstEnvironmentID := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	secondEnvironmentID := uuid.MustParse("22222222-2222-4222-8222-222222222222")
	seedServingWorkflowDeployment(t, repos, canonicalTenantID, appID, secondEnvironmentID, "Second", firstSourceVersionID)
	seedServingWorkflowDeployment(t, repos, canonicalTenantID, appID, firstEnvironmentID, "First", firstSourceVersionID)
	seedServingWorkflowDeployment(t, repos, canonicalTenantID, appID, uuid.New(), "Other source", uuid.New())
	seedServingWorkflowDeployment(t, repos, uuid.New(), appID, uuid.New(), "Other tenant", firstSourceVersionID)
	seedServingWorkflowDeployment(t, repos, canonicalTenantID, uuid.New(), uuid.New(), "Other app", firstSourceVersionID)

	usecase := biz.NewSourceVersionDeploymentQueryUsecase(
		app.NewDifyAppRepo(difyClient, discardLogger()),
		repos.deployments,
	)
	items, err := usecase.ListServingBySourceVersions(
		t.Context(),
		appID,
		[]uuid.UUID{secondSourceVersionID, firstSourceVersionID, missingSourceVersionID},
	)

	require.NoError(t, err)
	require.Equal(t, []biz.SourceVersionDeployment{
		{SourceVersionID: secondSourceVersionID},
		{
			SourceVersionID: firstSourceVersionID,
			Environments: []biz.SourceVersionDeploymentEnvironment{
				{ID: firstEnvironmentID, Name: "First"},
				{ID: secondEnvironmentID, Name: "Second"},
			},
		},
		{SourceVersionID: missingSourceVersionID},
	}, items)
}

func seedServingWorkflowDeployment(
	t *testing.T,
	repos *queryTestRepos,
	tenantID, appID, environmentID uuid.UUID,
	environmentName string,
	sourceVersionID uuid.UUID,
) {
	t.Helper()
	now := time.Now().UTC()
	repos.seedEnvironment(t, newQueryEnvironment(
		environmentID, environmentName, appdeploy.EnvironmentStatusReady, now,
	))
	artifact := &appdeploy.Artifact{Kind: appdeploy.KindWorkflow, DSL: []byte("app:\n  name: workflow-deployment\n")}
	artifact.DSLHash = artifact.ComputeDSLHash()
	artifact.Digest = artifact.ComputeDigest()
	artifactID := createArtifactInTx(t, repos.artifacts, tenantID, appID, artifact)
	deploymentID, revisionID, operationID := uuid.New(), uuid.New(), uuid.New()
	deployment := biz.NewDeployment(biz.DeploymentRef{
		TenantID: tenantID, AppID: appID, EnvironmentID: environmentID,
	}, now)
	deployment.ID = deploymentID
	deployment.ServingRevisionID = &revisionID
	repos.seedDeployment(t, deployment)
	repos.seedRevision(t, &biz.DeploymentRevision{
		ID: revisionID, DeploymentID: deploymentID, OperationID: operationID,
		Status: appdeploy.RevisionStatusApplied,
		Target: &biz.DeploymentTarget{
			ArtifactID: artifactID, SourceVersionID: sourceVersionID, Kind: appdeploy.KindWorkflow,
		},
		ServingAssignmentGeneration: 1, CreatedAt: now, FinalizedAt: &now,
	})
	repos.seedOperation(t, newQueryOperation(
		operationID, tenantID, appID, environmentID,
		biz.DeploymentOperationStatusSucceeded, now,
	))
}
