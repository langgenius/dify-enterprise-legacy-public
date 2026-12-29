package biz_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func TestDeploymentStateQueryListByAppProjectsServingRevisionAndLatestOperation(t *testing.T) {
	repos := newQueryTestRepos(t)
	tenantID, appID, environmentID := uuid.New(), uuid.New(), uuid.New()
	deploymentID := uuid.New()
	servingID, candidateID := uuid.New(), uuid.New()
	servingOperationID := uuid.New()
	olderCandidateOperationID := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	latestCandidateOperationID := uuid.MustParse("22222222-2222-4222-8222-222222222222")
	servingCreatedAt := time.Date(2026, time.July, 20, 8, 0, 0, 0, time.UTC)
	candidateCreatedAt := servingCreatedAt.Add(time.Minute)

	deployment := biz.NewDeployment(biz.DeploymentRef{
		TenantID: tenantID, AppID: appID, EnvironmentID: environmentID,
	}, servingCreatedAt)
	deployment.ID = deploymentID
	deployment.ServingRevisionID = &servingID
	deployment.CandidateRevisionID = &candidateID
	repos.seedDeployment(t, deployment)
	servingFinalizedAt := servingCreatedAt.Add(time.Second)
	repos.seedRevision(t, &biz.DeploymentRevision{
		ID:                          servingID,
		DeploymentID:                deploymentID,
		OperationID:                 servingOperationID,
		Status:                      appdeploy.RevisionStatusApplied,
		Target:                      repos.deploymentTarget(t, deploymentID, uuid.New()),
		ServingAssignmentGeneration: 1,
		CreatedAt:                   servingCreatedAt,
		FinalizedAt:                 &servingFinalizedAt,
	})
	repos.seedRevision(t, &biz.DeploymentRevision{
		ID:           candidateID,
		DeploymentID: deploymentID,
		OperationID:  olderCandidateOperationID,
		Status:       appdeploy.RevisionStatusPreparing,
		Target:       repos.deploymentTarget(t, deploymentID, uuid.New()),
		CreatedAt:    candidateCreatedAt,
	})
	repos.seedOperation(t, newQueryOperation(
		servingOperationID, tenantID, appID, environmentID,
		biz.DeploymentOperationStatusSucceeded, servingCreatedAt,
	))
	repos.seedOperation(t, newQueryOperation(
		olderCandidateOperationID, tenantID, appID, environmentID,
		biz.DeploymentOperationStatusDeploying, candidateCreatedAt,
	))
	repos.seedOperation(t, newQueryOperation(
		latestCandidateOperationID, tenantID, appID, environmentID,
		biz.DeploymentOperationStatusDeploying, candidateCreatedAt,
	))
	earlierDeploymentID, earlierEnvironmentID := uuid.New(), uuid.New()
	earlierDeployment := biz.NewDeployment(biz.DeploymentRef{
		TenantID: tenantID, AppID: appID, EnvironmentID: earlierEnvironmentID,
	}, servingCreatedAt.Add(-time.Hour))
	earlierDeployment.ID = earlierDeploymentID
	repos.seedDeployment(t, earlierDeployment)
	repos.seedOperation(t, newQueryOperation(
		uuid.New(), tenantID, appID, earlierEnvironmentID,
		biz.DeploymentOperationStatusFailed, servingCreatedAt,
	))

	foreignTenantID := uuid.New()
	foreignDeploymentID := uuid.New()
	foreignDeployment := biz.NewDeployment(biz.DeploymentRef{
		TenantID: foreignTenantID, AppID: appID, EnvironmentID: environmentID,
	}, servingCreatedAt.Add(-time.Minute))
	foreignDeployment.ID = foreignDeploymentID
	repos.seedDeployment(t, foreignDeployment)
	repos.seedOperation(t, newQueryOperation(
		uuid.New(), foreignTenantID, appID, environmentID,
		biz.DeploymentOperationStatusFailed, candidateCreatedAt.Add(time.Hour),
	))

	query := biz.NewDeploymentStateQueryUsecase(repos.deployments, repos.revisions, repos.operations)
	states, err := query.ListByApp(t.Context(), tenantID, appID)
	require.NoError(t, err)
	require.Len(t, states, 2)
	require.Equal(t, earlierDeploymentID, states[0].Deployment.ID)
	require.Equal(t, deploymentID, states[1].Deployment.ID)
	require.Equal(t, appdeploy.DeploymentStatusDeploying, states[1].Projection.Status)
	require.Equal(t, servingID, states[1].ServingRevision.ID)
	require.Equal(t, latestCandidateOperationID, states[1].LatestOperation.ID)
	require.Equal(t, servingOperationID, states[1].ServingOperation.ID)
}

func TestDeploymentStateQueryListByAppIncludesInitialDeploymentInProgress(t *testing.T) {
	repos := newQueryTestRepos(t)
	tenantID, appID, environmentID := uuid.New(), uuid.New(), uuid.New()
	deploymentID, candidateID, operationID := uuid.New(), uuid.New(), uuid.New()
	requestedAt := time.Date(2026, time.July, 20, 9, 0, 0, 0, time.UTC)
	deployment := biz.NewDeployment(biz.DeploymentRef{
		TenantID: tenantID, AppID: appID, EnvironmentID: environmentID,
	}, requestedAt)
	deployment.ID = deploymentID
	deployment.CandidateRevisionID = &candidateID
	repos.seedDeployment(t, deployment)
	repos.seedRevision(t, &biz.DeploymentRevision{
		ID: candidateID, DeploymentID: deploymentID, OperationID: operationID,
		Status:    appdeploy.RevisionStatusPreparing,
		Target:    repos.deploymentTarget(t, deploymentID, uuid.New()),
		CreatedAt: requestedAt,
	})
	repos.seedOperation(t, newQueryOperation(
		operationID, tenantID, appID, environmentID,
		biz.DeploymentOperationStatusDeploying, requestedAt,
	))

	query := biz.NewDeploymentStateQueryUsecase(repos.deployments, repos.revisions, repos.operations)
	states, err := query.ListByApp(t.Context(), tenantID, appID)
	require.NoError(t, err)
	require.Len(t, states, 1)
	require.Equal(t, appdeploy.DeploymentStatusDeploying, states[0].Projection.Status)
	require.Equal(t, operationID, states[0].LatestOperation.ID)
}

func TestDeploymentStateQueryListByAppKeepsInitialTerminalOperation(t *testing.T) {
	tests := []struct {
		name      string
		hasTarget bool
	}{
		{name: "deploy failed", hasTarget: true},
		{name: "undeploy failed"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repos := newQueryTestRepos(t)
			tenantID, appID, environmentID := uuid.New(), uuid.New(), uuid.New()
			deploymentID, revisionID, operationID := uuid.New(), uuid.New(), uuid.New()
			finalizedAt := time.Date(2026, time.July, 20, 10, 0, 0, 0, time.UTC)
			deployment := biz.NewDeployment(biz.DeploymentRef{
				TenantID: tenantID, AppID: appID, EnvironmentID: environmentID,
			}, finalizedAt)
			deployment.ID = deploymentID
			repos.seedDeployment(t, deployment)
			revision := &biz.DeploymentRevision{
				ID: revisionID, DeploymentID: deploymentID, OperationID: operationID,
				Status: appdeploy.RevisionStatusFailed, CreatedAt: finalizedAt,
				FinalizedAt: &finalizedAt,
			}
			if test.hasTarget {
				revision.Target = repos.deploymentTarget(t, deploymentID, uuid.New())
			}
			repos.seedRevision(t, revision)
			repos.seedOperation(t, newQueryOperation(
				operationID, tenantID, appID, environmentID,
				biz.DeploymentOperationStatusFailed, finalizedAt,
			))

			query := biz.NewDeploymentStateQueryUsecase(repos.deployments, repos.revisions, repos.operations)
			states, err := query.ListByApp(t.Context(), tenantID, appID)
			require.NoError(t, err)
			require.Len(t, states, 1)
			require.Equal(t, appdeploy.DeploymentStatusUndeployed, states[0].Projection.Status)
			require.Equal(t, operationID, states[0].LatestOperation.ID)
		})
	}
}

func TestDeploymentStateQueryListByAppKeepsLatestOperationWithoutDeploymentPointers(t *testing.T) {
	repos := newQueryTestRepos(t)
	tenantID, appID, environmentID := uuid.New(), uuid.New(), uuid.New()
	deploymentID, revisionID, operationID := uuid.New(), uuid.New(), uuid.New()
	finalizedAt := time.Date(2026, time.July, 20, 11, 0, 0, 0, time.UTC)
	deployment := biz.NewDeployment(biz.DeploymentRef{
		TenantID: tenantID, AppID: appID, EnvironmentID: environmentID,
	}, finalizedAt)
	deployment.ID = deploymentID
	repos.seedDeployment(t, deployment)
	repos.seedRevision(t, &biz.DeploymentRevision{
		ID: revisionID, DeploymentID: deploymentID, OperationID: operationID,
		Status:                      appdeploy.RevisionStatusApplied,
		Target:                      repos.deploymentTarget(t, deploymentID, uuid.New()),
		ServingAssignmentGeneration: 1, CreatedAt: finalizedAt, FinalizedAt: &finalizedAt,
	})
	repos.seedOperation(t, newQueryOperation(
		operationID, tenantID, appID, environmentID,
		biz.DeploymentOperationStatusSucceeded, finalizedAt,
	))

	query := biz.NewDeploymentStateQueryUsecase(repos.deployments, repos.revisions, repos.operations)
	states, err := query.ListByApp(t.Context(), tenantID, appID)
	require.NoError(t, err)
	require.Len(t, states, 1)
	require.Equal(t, appdeploy.DeploymentStatusUndeployed, states[0].Projection.Status)
	require.Nil(t, states[0].ServingRevision)
	require.Equal(t, operationID, states[0].LatestOperation.ID)
}

func TestDeploymentStateQueryListByEnvironmentScopesOrdersAndInvalidatesMismatchedRevisionOwner(t *testing.T) {
	repos := newQueryTestRepos(t)
	environmentID, foreignEnvironmentID := uuid.New(), uuid.New()
	createdAt := time.Date(2026, time.July, 20, 12, 0, 0, 0, time.UTC)

	first := biz.NewDeployment(biz.DeploymentRef{
		TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environmentID,
	}, createdAt)
	first.ID = uuid.New()
	repos.seedDeployment(t, first)
	firstOperationID := uuid.New()
	repos.seedOperation(t, newQueryOperation(
		firstOperationID, first.TenantID, first.AppID, environmentID,
		biz.DeploymentOperationStatusFailed, createdAt,
	))

	foreignOwner := biz.NewDeployment(biz.DeploymentRef{
		TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: foreignEnvironmentID,
	}, createdAt.Add(2*time.Minute))
	foreignOwner.ID = uuid.New()
	repos.seedDeployment(t, foreignOwner)
	foreignRevisionID := uuid.New()
	foreignFinalizedAt := createdAt.Add(2*time.Minute + time.Second)
	repos.seedRevision(t, &biz.DeploymentRevision{
		ID:                          foreignRevisionID,
		DeploymentID:                foreignOwner.ID,
		OperationID:                 uuid.New(),
		Status:                      appdeploy.RevisionStatusApplied,
		Target:                      repos.deploymentTarget(t, foreignOwner.ID, uuid.New()),
		ServingAssignmentGeneration: 1,
		CreatedAt:                   createdAt.Add(2 * time.Minute),
		FinalizedAt:                 &foreignFinalizedAt,
	})

	mismatched := biz.NewDeployment(biz.DeploymentRef{
		TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environmentID,
	}, createdAt.Add(time.Minute))
	mismatched.ID = uuid.New()
	mismatched.ServingRevisionID = &foreignRevisionID
	repos.seedDeployment(t, mismatched)
	mismatchedOperationID := uuid.New()
	repos.seedOperation(t, newQueryOperation(
		mismatchedOperationID, mismatched.TenantID, mismatched.AppID, environmentID,
		biz.DeploymentOperationStatusFailed, createdAt.Add(time.Minute),
	))

	query := biz.NewDeploymentStateQueryUsecase(repos.deployments, repos.revisions, repos.operations)
	states, err := query.ListByEnvironment(t.Context(), environmentID)
	require.NoError(t, err)
	require.Len(t, states, 2)
	require.Equal(t, first.ID, states[0].Deployment.ID)
	require.Equal(t, mismatched.ID, states[1].Deployment.ID)
	require.Equal(t, appdeploy.DeploymentStatusInvalid, states[1].Projection.Status)
	require.Nil(t, states[1].ServingRevision)
	require.Nil(t, states[1].ServingOperation)
	require.Equal(t, mismatchedOperationID, states[1].LatestOperation.ID)
}

func TestDeploymentStateQueryListByAppsReadsOnlyTheAskedApps(t *testing.T) {
	repos := newQueryTestRepos(t)
	tenantID := uuid.New()
	asked, alsoAsked, notAsked := uuid.New(), uuid.New(), uuid.New()
	createdAt := time.Date(2026, time.September, 23, 8, 0, 0, 0, time.UTC)
	seed := func(appID uuid.UUID, offset time.Duration) *biz.Deployment {
		environmentID := uuid.New()
		deployment := biz.NewDeployment(biz.DeploymentRef{
			TenantID: tenantID, AppID: appID, EnvironmentID: environmentID,
		}, createdAt.Add(offset))
		deployment.ID = uuid.New()
		repos.seedDeployment(t, deployment)
		repos.seedOperation(t, newQueryOperation(
			uuid.New(), tenantID, appID, environmentID,
			biz.DeploymentOperationStatusFailed, createdAt.Add(offset),
		))
		return deployment
	}
	first := seed(asked, 0)
	second := seed(asked, time.Minute)
	third := seed(alsoAsked, 2*time.Minute)
	seed(notAsked, 3*time.Minute)

	query := biz.NewDeploymentStateQueryUsecase(repos.deployments, repos.revisions, repos.operations)
	states, err := query.ListByApps(t.Context(), []uuid.UUID{tenantID}, []uuid.UUID{asked, alsoAsked})
	require.NoError(t, err)
	ids := make([]uuid.UUID, 0, len(states))
	for _, state := range states {
		ids = append(ids, state.Deployment.ID)
		require.NotNil(t, state.LatestOperation)
	}
	require.Equal(t, []uuid.UUID{first.ID, second.ID, third.ID}, ids)

	none, err := query.ListByApps(t.Context(), []uuid.UUID{uuid.New()}, []uuid.UUID{asked})
	require.NoError(t, err)
	require.Empty(t, none, "an app is read only under its own tenant")
}
