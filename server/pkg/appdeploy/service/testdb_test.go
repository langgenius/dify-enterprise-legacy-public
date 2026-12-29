package service

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterpriseent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

// seedCPUQuota is deliberately far out of reach: the license bound is consulted
// on every claim now, and a test that did not set out to exercise it should
// never trip over it. Tests that do name their own limit.
const seedCPUQuota = 1_000_000

type serviceTestRepos struct {
	enterprise      basedata.EnterpriseClient
	members         account.MemberRepo
	environments    biz.EnvironmentRepo
	deployments     biz.DeploymentRepo
	revisions       biz.DeploymentRevisionRepo
	operations      biz.DeploymentOperationRepo
	artifacts       biz.ArtifactRepo
	deletionCleanup biz.DeletionCleanupRepo
	apiKeys         biz.APIKeyRepo
}

func newServiceTestRepos(t *testing.T) *serviceTestRepos {
	t.Helper()
	ds := testdb.NewUniqueTestDataSource()
	enterpriseClient, err := basedata.NewEnterpriseClientWithMigrateForTest(ds)
	require.NoError(t, err)
	difyClient, err := basedata.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, (*difyent.Client)(difyClient).Close())
		require.NoError(t, (*enterpriseent.Client)(enterpriseClient).Close())
	})
	logger := slog.New(slog.DiscardHandler)
	operations := appdeploydata.NewDeploymentOperationRepo(enterpriseClient)
	revisions := appdeploydata.NewDeploymentRevisionRepo(enterpriseClient)
	return &serviceTestRepos{
		enterprise:      enterpriseClient,
		members:         account.NewMemberRepo(difyClient, enterpriseClient, ds.GetDriver(), logger),
		environments:    appdeploydata.NewEnvironmentRepo(enterpriseClient),
		deployments:     appdeploydata.NewDeploymentRepo(enterpriseClient, nil),
		revisions:       revisions,
		operations:      operations,
		artifacts:       appdeploydata.NewArtifactRepo(enterpriseClient),
		deletionCleanup: appdeploydata.NewDeletionCleanupRepo(enterpriseClient),
		apiKeys:         appdeploydata.NewAPIKeyRepo(enterpriseClient),
	}
}

func createArtifactInTx(
	t *testing.T,
	repo biz.ArtifactRepo,
	tenantID, appID uuid.UUID,
	artifact *appdeploy.Artifact,
) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txArtifacts biz.ArtifactTxRepo) error {
		var err error
		id, err = txArtifacts.Create(ctx, tenantID, appID, artifact)
		return err
	}))
	return id
}

func setEnvironmentAPISettingInTx(
	t *testing.T,
	repo biz.EnvironmentAPISettingRepo,
	ref biz.DeploymentRef,
	enabled bool,
) *biz.EnvironmentAPISetting {
	t.Helper()
	var setting *biz.EnvironmentAPISetting
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, settings biz.EnvironmentAPISettingTxRepo) error {
		var err error
		setting, err = settings.SetEnabled(ctx, ref, enabled)
		return err
	}))
	return setting
}

func createAPIKeyInTx(t *testing.T, repo biz.APIKeyRepo, key *biz.APIKey) {
	t.Helper()
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, keys biz.APIKeyTxRepo) error {
		return keys.Create(ctx, key)
	}))
}

func createEnvironmentInTx(
	t *testing.T,
	repo biz.EnvironmentRepo,
	environment *biz.Environment,
) {
	t.Helper()
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txEnvironments biz.EnvironmentTxRepo) error {
		return txEnvironments.Create(ctx, environment, seedCPUQuota)
	}))
}

func fenceEnvironmentDeletion(t *testing.T, client basedata.EnterpriseClient, environmentID uuid.UUID) {
	t.Helper()
	repo := appdeploydata.NewEnvironmentDeletionRepo(client)
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, tx biz.EnvironmentDeletionTxRepo) error {
		_, err := tx.FenceEnvironmentDeletion(ctx, biz.FenceEnvironmentDeletionCmd{
			EnvironmentID: environmentID,
			FinalizedAt:   time.Now().UTC(),
		})
		return err
	}))
}

func createDefaultEnvironmentWebAppSettingInTx(
	t *testing.T,
	repo biz.EnvironmentWebAppSettingRepo,
	setting *biz.EnvironmentWebAppSetting,
) {
	t.Helper()
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, tx biz.EnvironmentWebAppSettingTxRepo) error {
		return tx.CreateDefault(ctx, setting)
	}))
}

func setEnvironmentWebAppEnabledInTx(
	t *testing.T,
	repo biz.EnvironmentWebAppSettingRepo,
	ref biz.DeploymentRef,
	enabled bool,
) {
	t.Helper()
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, tx biz.EnvironmentWebAppSettingTxRepo) error {
		return tx.SetEnabled(ctx, ref, enabled)
	}))
}

func createDeployment(
	t *testing.T,
	repo biz.DeploymentRepo,
	ref biz.DeploymentRef,
) *biz.Deployment {
	t.Helper()
	deployment := biz.NewDeployment(ref, time.Now().UTC())
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		return txDeployments.Create(ctx, deployment)
	}))
	stored, err := repo.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	return stored
}

func createRevisionAndAdmitInTx(
	t *testing.T,
	revisions biz.DeploymentRevisionRepo,
	deployments biz.DeploymentRepo,
	revision *biz.DeploymentRevision,
	cmd biz.AdmitCandidateCmd,
) {
	t.Helper()
	require.NoError(t, basedata.WithTx2(t.Context(), revisions, deployments, func(
		ctx context.Context,
		txRevisions biz.DeploymentRevisionTxRepo,
		txDeployments biz.DeploymentTxRepo,
	) error {
		if err := txRevisions.Create(ctx, revision, nil, nil); err != nil {
			return err
		}
		return txDeployments.AdmitCandidate(ctx, cmd, seedCPUQuota)
	}))
}

func admitCandidateTransition(
	t *testing.T,
	deployment *biz.Deployment,
	candidateRevisionID uuid.UUID,
) biz.DeploymentTransition {
	t.Helper()
	transition, err := deployment.ControlState().AdmitCandidate(candidateRevisionID)
	require.NoError(t, err)
	return transition
}

func createRevisionInTx(
	t *testing.T,
	repo biz.DeploymentRevisionRepo,
	revision *biz.DeploymentRevision,
) {
	t.Helper()
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txRevisions biz.DeploymentRevisionTxRepo) error {
		return txRevisions.Create(ctx, revision, nil, nil)
	}))
}

func markCandidateReady(
	t *testing.T,
	deployments biz.DeploymentRepo,
	revisions biz.DeploymentRevisionRepo,
	revisionID uuid.UUID,
	deploymentID uuid.UUID,
) {
	t.Helper()
	deployment, err := deployments.Get(t.Context(), deploymentID)
	require.NoError(t, err)
	applied, err := revisions.MarkReady(t.Context(), biz.MarkRevisionReadyCmd{
		RevisionID:           revisionID,
		DeploymentID:         deploymentID,
		AssignmentGeneration: deployment.Generation,
	})
	require.NoError(t, err)
	require.True(t, applied)
}

// forceRevisionReady writes READY behind the repository so fixtures can shape
// revisions the production CAS would refuse, non-candidates above all.
func forceRevisionReady(t *testing.T, enterprise basedata.EnterpriseClient, revisionID uuid.UUID) {
	t.Helper()
	require.NoError(t, (*enterpriseent.Client)(enterprise).DeploymentRevision.UpdateOneID(revisionID).
		SetStatus(appdeploy.RevisionStatusReady).
		Exec(t.Context()))
}

func failRevisionInTx(ctx context.Context, repo biz.DeploymentRevisionRepo, cmd biz.FailRevisionCmd) error {
	return basedata.WithTx(ctx, repo, func(ctx context.Context, txRevisions biz.DeploymentRevisionTxRepo) error {
		return txRevisions.Fail(ctx, cmd)
	})
}

func succeedRevisionInTx(ctx context.Context, repo biz.DeploymentRevisionRepo, cmd biz.SucceedRevisionCmd) error {
	return basedata.WithTx(ctx, repo, func(ctx context.Context, txRevisions biz.DeploymentRevisionTxRepo) error {
		return txRevisions.Succeed(ctx, cmd)
	})
}

func succeedDeploymentOperationInTx(
	ctx context.Context,
	repo biz.DeploymentOperationRepo,
	cmd biz.FinalizeDeploymentOperationCmd,
) error {
	return basedata.WithTx(ctx, repo, func(ctx context.Context, txOperations biz.DeploymentOperationTxRepo) error {
		return txOperations.Succeed(ctx, cmd)
	})
}

func applyDeploymentTransitionInTx(
	t *testing.T,
	repo biz.DeploymentRepo,
	deploymentID uuid.UUID,
	transition biz.DeploymentTransition,
) bool {
	t.Helper()
	var applied bool
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		var err error
		applied, err = txDeployments.ApplyTransition(ctx, deploymentID, transition, biz.SubTransitions{})
		return err
	}))
	return applied
}
