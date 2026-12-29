package service

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/app"
	appdeploy "github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
)

type lifecycleAppRepo struct {
	app.DifyAppRepo

	normalApp *app.NormalApp
}

func (r lifecycleAppRepo) GetNormalByID(context.Context, uuid.UUID) (*app.NormalApp, error) {
	if r.normalApp == nil {
		return nil, app.ErrAppNotFound
	}
	return r.normalApp, nil
}

func lifecycleApps(tenantID uuid.UUID) lifecycleAppRepo {
	return lifecycleAppRepo{normalApp: &app.NormalApp{TenantID: tenantID}}
}

type failingDeletionCleanupRepo struct {
	biz.DeletionCleanupRepo
	err error
}

func (r failingDeletionCleanupRepo) DeleteByApp(context.Context, uuid.UUID, uuid.UUID) error {
	return r.err
}

func (r failingDeletionCleanupRepo) Begin(context.Context) (basedata.TransactionalRepository[biz.DeletionCleanupTxRepo], error) {
	return nil, r.err
}

type lifecycleRouteCache struct{ biz.RouteCache }

func (lifecycleRouteCache) InvalidateRoute(context.Context, string) error     { return nil }
func (lifecycleRouteCache) InvalidateEntries(context.Context, []string) error { return nil }

func (lifecycleRouteCache) PutRevocation(
	_ context.Context,
	_ biz.RouteRevocationID,
	tokens []string,
) ([]string, error) {
	return tokens, nil
}

func (lifecycleRouteCache) FindRevocation(context.Context, biz.RouteRevocationID) ([]string, error) {
	return nil, nil
}

func (lifecycleRouteCache) DeleteRevocation(context.Context, biz.RouteRevocationID) error {
	return nil
}

// seedServingWorkflowDeployment drives a workflow revision all the way to
// serving so the deletion guard sees an app that is genuinely deployed.
func seedServingWorkflowDeployment(t *testing.T, repos *serviceTestRepos, tenantID, appID, environmentID uuid.UUID) uuid.UUID {
	return seedServingDeployment(t, repos, tenantID, appID, environmentID, appdeploy.KindWorkflow)
}

func seedServingDeployment(
	t *testing.T,
	repos *serviceTestRepos,
	tenantID, appID, environmentID uuid.UUID,
	kind appdeploy.Kind,
) uuid.UUID {
	t.Helper()
	environment := &biz.Environment{
		ID:                 environmentID,
		Name:               "prod",
		Mode:               appdeploy.EnvironmentModeShared,
		Backend:            appdeploy.EnvironmentBackendKubernetes,
		Namespace:          "dify-" + uuid.NewString(),
		CPUPool:            appdeploy.MilliCPUPerCore,
		Status:             appdeploy.EnvironmentStatusReady,
		AssignmentRevision: 1,
		Version:            1,
		CreatedBy:          uuid.New(),
		CreatedAt:          time.Now().UTC(),
		UpdatedAt:          time.Now().UTC(),
	}
	createEnvironmentInTx(t, repos.environments, environment)
	deployment := createDeployment(t, repos.deployments, biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: environmentID})
	sourceVersionID := uuid.New()
	artifact := &appdeploy.Artifact{Kind: kind, DSL: []byte("app: {}\n")}
	artifact.DSLHash = artifact.ComputeDSLHash()
	artifact.Digest = artifact.ComputeDigest()
	artifactID := createArtifactInTx(t, repos.artifacts, tenantID, appID, artifact)
	revisionID := uuid.New()
	revision := &biz.DeploymentRevision{
		ID:           revisionID,
		DeploymentID: deployment.ID,
		OperationID:  uuid.New(),
		Status:       appdeploy.RevisionStatusPreparing,
		Target:       &biz.DeploymentTarget{ArtifactID: artifactID, SourceVersionID: sourceVersionID, Kind: kind},
		CreatedAt:    time.Now().UTC(),
	}
	createRevisionAndAdmitInTx(t, repos.revisions, repos.deployments, revision, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: 1,
		Transition:                 admitCandidateTransition(t, deployment, revisionID),
	})
	claimed, err := repos.deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	closeTransition, err := claimed.ControlState().CloseAdmission()
	require.NoError(t, err)
	require.True(t, applyDeploymentTransitionInTx(t, repos.deployments, deployment.ID, closeTransition))
	markCandidateReady(t, repos.deployments, repos.revisions, revisionID, deployment.ID)
	_, closedState, err := closeTransition.States()
	require.NoError(t, err)
	commitTransition, err := closedState.CommitCandidate()
	require.NoError(t, err)
	applied := applyDeploymentTransitionInTx(t, repos.deployments, deployment.ID, commitTransition)
	require.True(t, applied)
	_, servingState, err := commitTransition.States()
	require.NoError(t, err)
	require.NoError(t, succeedRevisionInTx(t.Context(), repos.revisions, biz.SucceedRevisionCmd{
		RevisionID:                  revisionID,
		ServingAssignmentGeneration: servingState.Generation,
		FinalizedAt:                 time.Now().UTC(),
	}))
	return sourceVersionID
}

func newLifecycleService(repos *serviceTestRepos, apps app.DifyAppRepo) *InnerLifecycleService {
	guard := biz.NewDeletionGuardUsecase(apps, repos.deployments, repos.revisions)
	return NewInnerLifecycleService(guard, biz.NewDeletionCleanupUsecase(guard, repos.deletionCleanup, lifecycleAPIKeys(repos)))
}

func lifecycleAPIKeys(repos *serviceTestRepos) *biz.APIKeyUsecase {
	return biz.NewAPIKeyUsecase(repos.apiKeys, repos.environments, lifecycleRouteCache{}, slog.New(slog.DiscardHandler))
}

func TestPrepareAppDeletionReturnsConflictForActiveDeployment(t *testing.T) {
	repos := newServiceTestRepos(t)
	tenantID, appID, environmentID := uuid.New(), uuid.New(), uuid.New()
	seedServingWorkflowDeployment(t, repos, tenantID, appID, environmentID)
	service := newLifecycleService(repos, lifecycleApps(tenantID))

	_, err := service.PrepareAppDeletion(t.Context(), &v1.PrepareAppDeletionRequest{
		TenantId: tenantID.String(),
		AppId:    appID.String(),
	})

	require.Equal(t, 409, kratoserrors.Code(err))
	require.Equal(t, v1.ErrorReason_APPDEPLOY_APP_HAS_ACTIVE_DEPLOYMENTS.String(), kratoserrors.Reason(err))
	_, err = repos.deployments.GetByRef(t.Context(), biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: environmentID})
	require.NoError(t, err)
}

func TestCheckAppDeletableRejectsServingApp(t *testing.T) {
	repos := newServiceTestRepos(t)
	tenantID, appID, environmentID := uuid.New(), uuid.New(), uuid.New()
	seedServingWorkflowDeployment(t, repos, tenantID, appID, environmentID)
	service := newLifecycleService(repos, lifecycleApps(tenantID))

	response, err := service.CheckAppDeletable(t.Context(), &v1.CheckAppDeletableRequest{AppId: appID.String()})

	require.NoError(t, err)
	require.False(t, response.GetDeletable())
	require.NotEmpty(t, response.GetReason())
}

func TestCheckAppDeletableAllowsUndeployedApp(t *testing.T) {
	repos := newServiceTestRepos(t)
	tenantID, appID, environmentID := uuid.New(), uuid.New(), uuid.New()
	createDeployment(t, repos.deployments, biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: environmentID})
	service := newLifecycleService(repos, lifecycleApps(tenantID))

	response, err := service.CheckAppDeletable(t.Context(), &v1.CheckAppDeletableRequest{AppId: appID.String()})

	require.NoError(t, err)
	require.True(t, response.GetDeletable())
}

// A Dify app that no longer exists cannot be blocked by a deployment, and Dify
// itself answers the delete with a 404.
func TestCheckAppDeletableAllowsMissingApp(t *testing.T) {
	repos := newServiceTestRepos(t)
	tenantID, appID, environmentID := uuid.New(), uuid.New(), uuid.New()
	seedServingWorkflowDeployment(t, repos, tenantID, appID, environmentID)
	service := newLifecycleService(repos, lifecycleAppRepo{})

	response, err := service.CheckAppDeletable(t.Context(), &v1.CheckAppDeletableRequest{AppId: appID.String()})

	require.NoError(t, err)
	require.True(t, response.GetDeletable())
}

func TestCheckSourceVersionDeletableRejectsServingSourceVersion(t *testing.T) {
	repos := newServiceTestRepos(t)
	tenantID, appID, environmentID := uuid.New(), uuid.New(), uuid.New()
	sourceVersionID := seedServingWorkflowDeployment(t, repos, tenantID, appID, environmentID)
	service := newLifecycleService(repos, lifecycleApps(tenantID))

	response, err := service.CheckSourceVersionDeletable(t.Context(), &v1.CheckSourceVersionDeletableRequest{
		AppId:           appID.String(),
		SourceVersionId: sourceVersionID.String(),
	})

	require.NoError(t, err)
	require.False(t, response.GetDeletable())
	require.NotEmpty(t, response.GetReason())
}

func TestCheckSourceVersionDeletableAllowsUnreferencedSourceVersion(t *testing.T) {
	repos := newServiceTestRepos(t)
	tenantID, appID, environmentID := uuid.New(), uuid.New(), uuid.New()
	seedServingWorkflowDeployment(t, repos, tenantID, appID, environmentID)
	service := newLifecycleService(repos, lifecycleApps(tenantID))

	response, err := service.CheckSourceVersionDeletable(t.Context(), &v1.CheckSourceVersionDeletableRequest{
		AppId:           appID.String(),
		SourceVersionId: uuid.NewString(),
	})

	require.NoError(t, err)
	require.True(t, response.GetDeletable())
}

func TestPrepareAppDeletionDeletesMetadata(t *testing.T) {
	repos := newServiceTestRepos(t)
	tenantID, appID, environmentID := uuid.New(), uuid.New(), uuid.New()
	createDeployment(t, repos.deployments, biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: environmentID})
	service := newLifecycleService(repos, lifecycleApps(tenantID))

	_, err := service.PrepareAppDeletion(t.Context(), &v1.PrepareAppDeletionRequest{
		TenantId: tenantID.String(),
		AppId:    appID.String(),
	})

	require.NoError(t, err)
	_, err = repos.deployments.GetByRef(t.Context(), biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: environmentID})
	require.ErrorIs(t, err, biz.ErrDeploymentNotFound)
}

// The guard derives the tenant from the app row while the cleanup below it is
// scoped by the request's tenant id, so a mismatched pair has to be refused --
// it would otherwise delete nothing and still answer 200.
func TestPrepareAppDeletionRejectsForeignTenant(t *testing.T) {
	repos := newServiceTestRepos(t)
	tenantID, appID, environmentID := uuid.New(), uuid.New(), uuid.New()
	createDeployment(t, repos.deployments, biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: environmentID})
	service := newLifecycleService(repos, lifecycleApps(tenantID))

	_, err := service.PrepareAppDeletion(t.Context(), &v1.PrepareAppDeletionRequest{
		TenantId: uuid.NewString(),
		AppId:    appID.String(),
	})

	require.Equal(t, 400, kratoserrors.Code(err))
	_, err = repos.deployments.GetByRef(t.Context(), biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: environmentID})
	require.NoError(t, err)
}

// An app already gone from Dify has no canonical tenant to check against, so
// its orphaned metadata stays deletable by the tenant id the caller supplies.
func TestPrepareAppDeletionCleansOrphanedMetadataOfMissingApp(t *testing.T) {
	repos := newServiceTestRepos(t)
	tenantID, appID, environmentID := uuid.New(), uuid.New(), uuid.New()
	createDeployment(t, repos.deployments, biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: environmentID})
	service := newLifecycleService(repos, lifecycleAppRepo{})

	_, err := service.PrepareAppDeletion(t.Context(), &v1.PrepareAppDeletionRequest{
		TenantId: tenantID.String(),
		AppId:    appID.String(),
	})

	require.NoError(t, err)
	_, err = repos.deployments.GetByRef(t.Context(), biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: environmentID})
	require.ErrorIs(t, err, biz.ErrDeploymentNotFound)
}

func TestPrepareAppDeletionFailsClosed(t *testing.T) {
	repos := newServiceTestRepos(t)
	tenantID, appID, environmentID := uuid.New(), uuid.New(), uuid.New()
	createDeployment(t, repos.deployments, biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: environmentID})
	ownerRepo := failingDeletionCleanupRepo{
		DeletionCleanupRepo: repos.deletionCleanup,
		err:                 errors.New("database unavailable"),
	}
	guard := biz.NewDeletionGuardUsecase(lifecycleApps(tenantID), repos.deployments, repos.revisions)
	service := NewInnerLifecycleService(guard, biz.NewDeletionCleanupUsecase(guard, ownerRepo, lifecycleAPIKeys(repos)))

	_, err := service.PrepareAppDeletion(t.Context(), &v1.PrepareAppDeletionRequest{
		TenantId: tenantID.String(),
		AppId:    appID.String(),
	})

	require.Equal(t, 500, kratoserrors.Code(err))
	_, err = repos.deployments.GetByRef(t.Context(), biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: environmentID})
	require.NoError(t, err)
}
