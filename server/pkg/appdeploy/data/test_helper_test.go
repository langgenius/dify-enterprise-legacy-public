package data

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterpriseent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

type testData struct {
	enterprise basedata.EnterpriseClient
	dify       basedata.DifyClient
	driver     common.DBDriver
	sqlDB      *sql.DB
}

func (d *testData) EnterpriseClient() basedata.EnterpriseClient { return d.enterprise }
func (d *testData) DifyClient() basedata.DifyClient             { return d.dify }

func newTestData(t *testing.T) (*testData, *slog.Logger) {
	t.Helper()
	ds := testdb.NewUniqueTestDataSource()
	source, err := ds.GetSource()
	require.NoError(t, err)
	sqlDB, err := sql.Open("sqlite3", source)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	enterpriseClient, err := basedata.NewEnterpriseClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, (*enterpriseent.Client)(enterpriseClient).Close()) })
	difyClient, err := basedata.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, (*difyent.Client)(difyClient).Close()) })

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return &testData{enterprise: enterpriseClient, dify: difyClient, driver: ds.GetDriver(), sqlDB: sqlDB}, logger
}

func milliCPU(cores float64) appdeploy.MilliCPU {
	return appdeploy.MilliCPU(math.Round(cores * float64(appdeploy.MilliCPUPerCore)))
}

func createArtifactInTx(
	ctx context.Context,
	repo biz.ArtifactRepo,
	tenantID, appID uuid.UUID,
	artifact *appdeploy.Artifact,
) (uuid.UUID, error) {
	var id uuid.UUID
	err := basedata.WithTx(ctx, repo, func(ctx context.Context, txArtifacts biz.ArtifactTxRepo) error {
		var err error
		id, err = txArtifacts.Create(ctx, tenantID, appID, artifact)
		return err
	})
	return id, err
}

func createEnvironmentInTx(
	ctx context.Context,
	repo biz.EnvironmentRepo,
	environment *biz.Environment,
	cpuLimit appdeploy.MilliCPU,
) error {
	return basedata.WithTx(ctx, repo, func(ctx context.Context, txEnvironments biz.EnvironmentTxRepo) error {
		return txEnvironments.Create(ctx, environment, cpuLimit)
	})
}

func updateEnvironmentInTx(
	ctx context.Context,
	repo biz.EnvironmentRepo,
	cmd biz.UpdateEnvironmentCmd,
) (*biz.Environment, error) {
	var environment *biz.Environment
	err := basedata.WithTx(ctx, repo, func(ctx context.Context, txEnvironments biz.EnvironmentTxRepo) error {
		change, err := txEnvironments.Update(ctx, cmd)
		if err == nil {
			environment = &change.To
		}
		return err
	})
	return environment, err
}

func setDeploymentResourcesInTx(
	ctx context.Context,
	repo biz.DeploymentRepo,
	cmd biz.AllocateDeploymentResourcesCmd,
	licenseCPULimit appdeploy.MilliCPU,
) (*biz.DeploymentResourceAllocation, error) {
	var allocation *biz.DeploymentResourceAllocation
	err := basedata.WithTx(ctx, repo, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		var err error
		allocation, err = txDeployments.SetResourcesWithinEnvironmentPool(ctx, cmd, licenseCPULimit)
		return err
	})
	return allocation, err
}

func createDeploymentForRef(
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

func createRevisionInTx(
	ctx context.Context,
	repo biz.DeploymentRevisionRepo,
	revision *biz.DeploymentRevision,
	envs []*biz.RevisionEnvValue,
	refs []*biz.RevisionCredential,
) error {
	return basedata.WithTx(ctx, repo, func(ctx context.Context, txRevisions biz.DeploymentRevisionTxRepo) error {
		return txRevisions.Create(ctx, revision, envs, refs)
	})
}

func markCandidateReady(
	t *testing.T,
	deployments biz.DeploymentRepo,
	revisions biz.DeploymentRevisionRepo,
	revision *biz.DeploymentRevision,
) {
	t.Helper()
	deployment, err := deployments.Get(t.Context(), revision.DeploymentID)
	require.NoError(t, err)
	applied, err := revisions.MarkReady(t.Context(), biz.MarkRevisionReadyCmd{
		RevisionID:           revision.ID,
		DeploymentID:         revision.DeploymentID,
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

func failActiveDeploymentOperationsByEnvironmentInTx(
	ctx context.Context,
	repo biz.DeploymentOperationRepo,
	cmd biz.FailDeploymentOperationsByEnvironmentCmd,
) (int, error) {
	var failed int
	err := basedata.WithTx(ctx, repo, func(ctx context.Context, txOperations biz.DeploymentOperationTxRepo) error {
		var err error
		failed, err = txOperations.(*deploymentOperationRepo).FailActiveByEnvironment(ctx, cmd)
		return err
	})
	return failed, err
}

func admitCandidateInTx(
	ctx context.Context,
	repo biz.DeploymentRepo,
	cmd biz.AdmitCandidateCmd,
	licenseCPULimit appdeploy.MilliCPU,
) error {
	return basedata.WithTx(ctx, repo, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		return txDeployments.AdmitCandidate(ctx, cmd, licenseCPULimit)
	})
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

func clearCandidateInTx(
	ctx context.Context,
	repo biz.DeploymentRepo,
	deploymentID uuid.UUID,
	transition biz.DeploymentTransition,
) (bool, error) {
	var cleared bool
	err := basedata.WithTx(ctx, repo, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		var err error
		cleared, err = txDeployments.ApplyTransition(ctx, deploymentID, transition, biz.SubTransitions{})
		return err
	})
	return cleared, err
}

func commitCandidateInTx(
	ctx context.Context,
	repo biz.DeploymentRepo,
	deploymentID uuid.UUID,
	transition biz.DeploymentTransition,
) (bool, error) {
	var committed bool
	err := basedata.WithTx(ctx, repo, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		var err error
		committed, err = txDeployments.ApplyTransition(ctx, deploymentID, transition, biz.SubTransitions{})
		return err
	})
	return committed, err
}

func commitUndeployInTx(
	ctx context.Context,
	repo biz.DeploymentRepo,
	deploymentID uuid.UUID,
	transition biz.DeploymentTransition,
) (bool, error) {
	var committed bool
	err := basedata.WithTx(ctx, repo, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		var err error
		committed, err = txDeployments.ApplyTransition(ctx, deploymentID, transition, biz.SubTransitions{})
		return err
	})
	return committed, err
}

func deleteRevisionsByDeploymentsInTx(
	ctx context.Context,
	repo biz.DeploymentRevisionRepo,
	deploymentIDs []uuid.UUID,
) error {
	return basedata.WithTx(ctx, repo, func(ctx context.Context, txRevisions biz.DeploymentRevisionTxRepo) error {
		return txRevisions.DeleteByDeployments(ctx, deploymentIDs)
	})
}

func deleteDeploymentsByEnvironmentInTx(ctx context.Context, repo biz.DeploymentRepo, environmentID uuid.UUID) error {
	return basedata.WithTx(ctx, repo, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		return txDeployments.DeleteByEnvironment(ctx, environmentID)
	})
}

func updateEnvironmentWithinQuotaInTx(
	ctx context.Context,
	repo biz.EnvironmentRepo,
	cmd biz.UpdateEnvironmentCmd,
	limit appdeploy.MilliCPU,
) (*biz.Environment, error) {
	var environment *biz.Environment
	err := basedata.WithTx(ctx, repo, func(ctx context.Context, txEnvironments biz.EnvironmentTxRepo) error {
		change, err := txEnvironments.UpdateWithinAppRunnerCPUQuota(ctx, cmd, limit)
		if err == nil {
			environment = &change.To
		}
		return err
	})
	return environment, err
}

func getOrCreateRunnerInTx(ctx context.Context, repo biz.RunnerRepo, cmd biz.CreateRunnerCmd) (*biz.Runner, error) {
	var runner *biz.Runner
	err := basedata.WithTx(ctx, repo, func(ctx context.Context, txRunners biz.RunnerTxRepo) error {
		var err error
		runner, err = txRunners.GetOrCreate(ctx, cmd)
		return err
	})
	return runner, err
}

func createRevisionRetirementInTx(
	ctx context.Context,
	repo biz.RevisionRetirementRepo,
	retirement *biz.RevisionRetirement,
) error {
	return basedata.WithTx(ctx, repo, func(ctx context.Context, txRetirements biz.RevisionRetirementTxRepo) error {
		return txRetirements.Create(ctx, retirement)
	})
}

func pruneDueRevisionRetirementsInTx(
	ctx context.Context,
	repo biz.RevisionRetirementRepo,
	now time.Time,
	limit int,
) (biz.RetirementPruneResult, error) {
	var pruned biz.RetirementPruneResult
	err := basedata.WithTx(ctx, repo, func(ctx context.Context, txRetirements biz.RevisionRetirementTxRepo) error {
		var err error
		pruned, err = txRetirements.PruneDue(ctx, now, limit)
		return err
	})
	return pruned, err
}

func retryFailedEnvironmentInTx(
	ctx context.Context,
	repo biz.EnvironmentRepo,
	id uuid.UUID,
	cpuLimit appdeploy.MilliCPU,
) (*biz.Environment, error) {
	var environment *biz.Environment
	err := basedata.WithTx(ctx, repo, func(ctx context.Context, txEnvironments biz.EnvironmentTxRepo) error {
		var err error
		environment, err = txEnvironments.RetryFailedWithinAppRunnerCPUQuota(ctx, id, cpuLimit)
		return err
	})
	return environment, err
}
