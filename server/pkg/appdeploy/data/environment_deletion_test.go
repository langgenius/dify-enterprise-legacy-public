package data

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/apikey"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deployment"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentoperation"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentrevision"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environment"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environmentapisetting"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environmentwebappacl"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environmentwebappsetting"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/runner"
)

func TestEnvironmentDeletionRepoFenceRejectsActiveDeployment(t *testing.T) {
	client, repo, environmentID := newEnvironmentDeletionFixture(t, appdeploy.EnvironmentStatusReady)
	deploymentID := seedEnvironmentDeletionDeployment(t, client, environmentID)
	require.NoError(t, client.Deployment.UpdateOneID(deploymentID).SetCandidateRevisionID(uuid.New()).Exec(t.Context()))
	operationID := seedEnvironmentDeletionOperation(t, client, environmentID, deploymentoperation.StatusProcessing)

	err := basedata.WithTx(t.Context(), repo, func(ctx context.Context, txDeletion biz.EnvironmentDeletionTxRepo) error {
		_, err := txDeletion.FenceEnvironmentDeletion(ctx, biz.FenceEnvironmentDeletionCmd{
			EnvironmentID: environmentID,
			FinalizedAt:   time.Now().UTC(),
		})
		return err
	})

	require.ErrorIs(t, err, biz.ErrEnvironmentHasActiveDeployments)
	stored, err := client.Environment.Get(t.Context(), environmentID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.EnvironmentStatusReady, stored.Status)
	operation, err := client.DeploymentOperation.Get(t.Context(), operationID)
	require.NoError(t, err)
	require.Equal(t, deploymentoperation.StatusProcessing, operation.Status)
}

func TestEnvironmentDeletionRepoFenceRejectsActiveRetirement(t *testing.T) {
	client, repo, environmentID := newEnvironmentDeletionFixture(t, appdeploy.EnvironmentStatusReady)
	deploymentID := seedEnvironmentDeletionDeployment(t, client, environmentID)
	now := time.Now().UTC()
	require.NoError(t, client.RevisionRetirement.Create().
		SetDeploymentID(deploymentID).
		SetRevisionID(uuid.New()).
		SetAssignmentGeneration(1).
		SetState(appdeploy.RevisionRetirementStatePending).
		SetForcePruneAt(now.Add(time.Hour)).
		Exec(t.Context()))

	err := basedata.WithTx(t.Context(), repo, func(ctx context.Context, txDeletion biz.EnvironmentDeletionTxRepo) error {
		_, err := txDeletion.FenceEnvironmentDeletion(ctx, biz.FenceEnvironmentDeletionCmd{
			EnvironmentID: environmentID,
			FinalizedAt:   now,
		})
		return err
	})

	require.ErrorIs(t, err, biz.ErrEnvironmentHasActiveDeployments)
	stored, err := client.Environment.Get(t.Context(), environmentID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.EnvironmentStatusReady, stored.Status)

	require.NoError(t, client.RevisionRetirement.Update().
		SetState(appdeploy.RevisionRetirementStatePruned).
		Exec(t.Context()))
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txDeletion biz.EnvironmentDeletionTxRepo) error {
		_, err := txDeletion.FenceEnvironmentDeletion(ctx, biz.FenceEnvironmentDeletionCmd{
			EnvironmentID: environmentID,
			FinalizedAt:   now,
		})
		return err
	}))
	stored, err = client.Environment.Get(t.Context(), environmentID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.EnvironmentStatusDeleting, stored.Status)
}

func TestEnvironmentDeletionRepoFenceIsIdempotent(t *testing.T) {
	client, repo, environmentID := newEnvironmentDeletionFixture(t, appdeploy.EnvironmentStatusDeleting)
	operationID := seedEnvironmentDeletionOperation(t, client, environmentID, deploymentoperation.StatusProcessing)
	finalizedAt := time.Now().UTC()

	for range 2 {
		require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txDeletion biz.EnvironmentDeletionTxRepo) error {
			_, err := txDeletion.FenceEnvironmentDeletion(ctx, biz.FenceEnvironmentDeletionCmd{
				EnvironmentID: environmentID,
				FinalizedAt:   finalizedAt,
			})
			return err
		}))
	}

	stored, err := client.Environment.Get(t.Context(), environmentID)
	require.NoError(t, err)
	require.Equal(t, 1, stored.Version)
	operation, err := client.DeploymentOperation.Get(t.Context(), operationID)
	require.NoError(t, err)
	require.Equal(t, deploymentoperation.StatusFailed, operation.Status)
	require.Equal(t, deploymentoperation.FailureCodeTARGET_ENVIRONMENT_REMOVED, *operation.FailureCode)
	require.Equal(t, persistedTime(finalizedAt), *operation.FinalizedAt)
}

func TestEnvironmentDeletionRepoPurgeRollsBackEntireSubtree(t *testing.T) {
	client, repo, environmentID := newEnvironmentDeletionFixture(t, appdeploy.EnvironmentStatusDeleting)
	deploymentID := seedEnvironmentDeletionDeployment(t, client, environmentID)
	settingID := seedEnvironmentDeletionAPISetting(t, client, environmentID)
	rollbackErr := errors.New("rollback environment purge")

	err := basedata.WithTx(t.Context(), repo, func(ctx context.Context, txDeletion biz.EnvironmentDeletionTxRepo) error {
		require.NoError(t, txDeletion.PurgeDeletingEnvironment(ctx, biz.PurgeDeletingEnvironmentCmd{
			EnvironmentID: environmentID,
			FinalizedAt:   time.Now().UTC(),
		}))
		return rollbackErr
	})

	require.ErrorIs(t, err, rollbackErr)
	require.True(t, client.Environment.Query().Where(environment.ID(environmentID)).ExistX(t.Context()))
	require.True(t, client.Deployment.Query().Where(deployment.ID(deploymentID)).ExistX(t.Context()))
	require.True(t, client.EnvironmentAPISetting.Query().Where(environmentapisetting.ID(settingID)).ExistX(t.Context()))
}

func TestEnvironmentDeletionRepoPurgeRetainsOperationHistoryAndAPIKeys(t *testing.T) {
	client, repo, environmentID := newEnvironmentDeletionFixture(t, appdeploy.EnvironmentStatusDeleting)
	deploymentID := seedEnvironmentDeletionDeployment(t, client, environmentID)
	revisionID := uuid.New()
	require.NoError(t, client.DeploymentRevision.Create().
		SetID(revisionID).
		SetDeploymentID(deploymentID).
		SetOperationID(uuid.New()).
		SetStatus(appdeploy.RevisionStatusFailed).
		Exec(t.Context()))
	environmentRunnerID := seedEnvironmentDeletionRunner(t, client, environmentID, runner.OwnerTypeEnvironment, environmentID)
	deploymentRunnerID := seedEnvironmentDeletionRunner(t, client, environmentID, runner.OwnerTypeDeployment, deploymentID)
	apiSettingID := seedEnvironmentDeletionAPISetting(t, client, environmentID)
	webSettingID := seedEnvironmentDeletionWebSetting(t, client, environmentID)
	apiKeyID := seedEnvironmentDeletionAPIKey(t, client, environmentID)
	activeOperationID := seedEnvironmentDeletionOperation(t, client, environmentID, deploymentoperation.StatusProcessing)
	terminalOperationID := seedEnvironmentDeletionOperation(t, client, environmentID, deploymentoperation.StatusSucceeded)
	finalizedAt := time.Now().UTC()

	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txDeletion biz.EnvironmentDeletionTxRepo) error {
		return txDeletion.PurgeDeletingEnvironment(ctx, biz.PurgeDeletingEnvironmentCmd{
			EnvironmentID: environmentID,
			FinalizedAt:   finalizedAt,
		})
	}))

	require.False(t, client.Environment.Query().Where(environment.ID(environmentID)).ExistX(t.Context()))
	require.False(t, client.Deployment.Query().Where(deployment.ID(deploymentID)).ExistX(t.Context()))
	require.False(t, client.DeploymentRevision.Query().Where(deploymentrevision.ID(revisionID)).ExistX(t.Context()))
	require.False(t, client.Runner.Query().Where(runner.IDIn(environmentRunnerID, deploymentRunnerID)).ExistX(t.Context()))
	require.False(t, client.EnvironmentAPISetting.Query().Where(environmentapisetting.ID(apiSettingID)).ExistX(t.Context()))
	require.False(t, client.EnvironmentWebAppSetting.Query().Where(environmentwebappsetting.ID(webSettingID)).ExistX(t.Context()))
	require.False(t, client.EnvironmentWebAppACL.Query().Where(environmentwebappacl.WebAppSettingID(webSettingID)).ExistX(t.Context()))
	require.True(t, client.ApiKey.Query().Where(apikey.ID(apiKeyID)).ExistX(t.Context()))

	active, err := client.DeploymentOperation.Get(t.Context(), activeOperationID)
	require.NoError(t, err)
	require.Equal(t, deploymentoperation.StatusFailed, active.Status)
	require.Equal(t, deploymentoperation.FailureCodeTARGET_ENVIRONMENT_REMOVED, *active.FailureCode)
	require.Equal(t, persistedTime(finalizedAt), *active.FinalizedAt)
	terminal, err := client.DeploymentOperation.Get(t.Context(), terminalOperationID)
	require.NoError(t, err)
	require.Equal(t, deploymentoperation.StatusSucceeded, terminal.Status)
}

func newEnvironmentDeletionFixture(
	t *testing.T,
	status appdeploy.EnvironmentStatus,
) (*enterprise_ent.Client, biz.EnvironmentDeletionRepo, uuid.UUID) {
	t.Helper()
	d, _ := newTestData(t)
	client := (*enterprise_ent.Client)(d.EnterpriseClient())
	environment := newEnvironment()
	environment.Status = status
	require.NoError(t, createEnvironmentInTx(t.Context(), NewEnvironmentRepo(d.EnterpriseClient()), environment, seedCPUQuota))
	return client, NewEnvironmentDeletionRepo(d.EnterpriseClient()), environment.ID
}

func seedEnvironmentDeletionDeployment(t *testing.T, client *enterprise_ent.Client, environmentID uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	require.NoError(t, client.Deployment.Create().
		SetID(id).
		SetTenantID(uuid.New()).
		SetAppID(uuid.New()).
		SetEnvironmentID(environmentID).
		SetAdmission(deployment.AdmissionOPEN).
		SetGeneration(0).
		SetIsolatedCPU(0).
		Exec(t.Context()))
	return id
}

func seedEnvironmentDeletionOperation(
	t *testing.T,
	client *enterprise_ent.Client,
	environmentID uuid.UUID,
	status deploymentoperation.Status,
) uuid.UUID {
	t.Helper()
	id := uuid.New()
	create := client.DeploymentOperation.Create().
		SetID(id).
		SetTenantID(uuid.New()).
		SetTenantName("Workspace").
		SetOperatorType(deploymentoperation.OperatorTypeSystem).
		SetAppID(uuid.New()).
		SetAppName("app").
		SetEnvironmentID(environmentID).
		SetSourceVersionID(uuid.New()).
		SetOperationType(deploymentoperation.OperationTypeDeploy).
		SetStatus(status).
		SetRequestedAt(time.Now().UTC())
	if status == deploymentoperation.StatusSucceeded || status == deploymentoperation.StatusFailed {
		finalizedAt := time.Now().UTC()
		create.SetFinalizedAt(finalizedAt)
	}
	require.NoError(t, create.Exec(t.Context()))
	return id
}

func seedEnvironmentDeletionRunner(
	t *testing.T,
	client *enterprise_ent.Client,
	environmentID uuid.UUID,
	ownerType runner.OwnerType,
	ownerID uuid.UUID,
) uuid.UUID {
	t.Helper()
	id := uuid.New()
	require.NoError(t, client.Runner.Create().
		SetID(id).
		SetOwnerType(ownerType).
		SetOwnerID(ownerID).
		SetEnvironmentID(environmentID).
		SetJoinTokenDigest("digest").
		Exec(t.Context()))
	return id
}

func seedEnvironmentDeletionAPISetting(t *testing.T, client *enterprise_ent.Client, environmentID uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	require.NoError(t, client.EnvironmentAPISetting.Create().
		SetID(id).
		SetTenantID(uuid.New()).
		SetAppID(uuid.New()).
		SetEnvironmentID(environmentID).
		Exec(t.Context()))
	return id
}

func seedEnvironmentDeletionWebSetting(t *testing.T, client *enterprise_ent.Client, environmentID uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	require.NoError(t, client.EnvironmentWebAppSetting.Create().
		SetID(id).
		SetTenantID(uuid.New()).
		SetAppID(uuid.New()).
		SetEnvironmentID(environmentID).
		SetAppCode("delete-"+uuid.NewString()).
		SetAccessMode(access.ModePrivate).
		Exec(t.Context()))
	require.NoError(t, client.EnvironmentWebAppACL.Create().
		SetWebAppSettingID(id).
		SetSubjectType(access.SubjectTypeAccount).
		SetSubjectID(uuid.New()).
		Exec(t.Context()))
	return id
}

func seedEnvironmentDeletionAPIKey(t *testing.T, client *enterprise_ent.Client, environmentID uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	require.NoError(t, client.ApiKey.Create().
		SetID(id).
		SetTenantID(uuid.New()).
		SetAppID(uuid.New()).
		SetEnvironmentID(environmentID).
		SetName("key").
		SetToken("token-"+uuid.NewString()).
		SetCreatedBy(uuid.New()).
		Exec(t.Context()))
	return id
}
