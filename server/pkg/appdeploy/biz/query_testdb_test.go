package biz_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
)

type queryTestRepos struct {
	enterprise     basedata.EnterpriseClient
	deployments    biz.DeploymentRepo
	revisions      biz.DeploymentRevisionRepo
	operations     biz.DeploymentOperationRepo
	artifacts      biz.ArtifactRepo
	environments   biz.EnvironmentRepo
	webAppSettings biz.EnvironmentWebAppSettingRepo
	apiSettings    biz.EnvironmentAPISettingRepo
	runners        biz.RunnerRepo
	retirements    biz.RevisionRetirementRepo
}

func newQueryTestRepos(t *testing.T) *queryTestRepos {
	t.Helper()
	td := newTestData(t)
	operations := appdeploydata.NewDeploymentOperationRepo(td.enterprise)
	return &queryTestRepos{
		enterprise:     td.enterprise,
		deployments:    appdeploydata.NewDeploymentRepo(td.enterprise, nil),
		revisions:      appdeploydata.NewDeploymentRevisionRepo(td.enterprise),
		operations:     operations,
		artifacts:      appdeploydata.NewArtifactRepo(td.enterprise),
		environments:   appdeploydata.NewEnvironmentRepo(td.enterprise),
		webAppSettings: appdeploydata.NewEnvironmentWebAppSettingRepo(td.enterprise),
		apiSettings:    appdeploydata.NewEnvironmentAPISettingRepo(td.enterprise),
		runners:        appdeploydata.NewRunnerRepo(td.enterprise),
		retirements:    appdeploydata.NewRevisionRetirementRepo(td.enterprise),
	}
}

func (r *queryTestRepos) seedEnvironment(t *testing.T, environment *biz.Environment) {
	t.Helper()
	createEnvironmentInTx(t, r.environments, environment, seedCPUQuota)
}

func newQueryEnvironment(
	id uuid.UUID,
	name string,
	status appdeploy.EnvironmentStatus,
	createdAt time.Time,
) *biz.Environment {
	return &biz.Environment{
		ID:                 id,
		Name:               name,
		Mode:               appdeploy.EnvironmentModeShared,
		Backend:            appdeploy.EnvironmentBackendKubernetes,
		Namespace:          "query-" + id.String(),
		CPUPool:            mustMilliCPU(1),
		Status:             status,
		AssignmentRevision: 1,
		Version:            1,
		CreatedBy:          uuid.New(),
		CreatedAt:          createdAt,
		UpdatedAt:          createdAt,
	}
}

func (r *queryTestRepos) seedDeployment(t *testing.T, deployment *biz.Deployment) {
	t.Helper()
	require.NoError(t, basedata.WithTx(t.Context(), r.deployments, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		return txDeployments.Create(ctx, deployment)
	}))
}

func (r *queryTestRepos) seedRevision(t *testing.T, revision *biz.DeploymentRevision) {
	t.Helper()
	require.NotZero(t, revision.CreatedAt)
	desiredStatus := revision.Status
	desiredFinalizedAt := revision.FinalizedAt
	desiredServingAssignmentGeneration := revision.ServingAssignmentGeneration

	initial := *revision
	initial.FinalizedAt = nil
	initial.ServingAssignmentGeneration = 0
	if initial.Target == nil {
		initial.Status = appdeploy.RevisionStatusReady
	} else {
		initial.Status = appdeploy.RevisionStatusPreparing
	}
	createRevisionInTx(t, r.revisions, &initial)

	switch desiredStatus {
	case appdeploy.RevisionStatusPreparing:
		require.NotNil(t, initial.Target)
	case appdeploy.RevisionStatusReady:
		if initial.Target != nil {
			forceRevisionReady(t, r.enterprise, initial.ID)
		}
	case appdeploy.RevisionStatusFailed:
		require.NotNil(t, desiredFinalizedAt)
		require.NoError(t, failRevisionInTx(t.Context(), r.revisions, biz.FailRevisionCmd{
			RevisionID:  initial.ID,
			FinalizedAt: *desiredFinalizedAt,
		}))
	case appdeploy.RevisionStatusApplied:
		require.NotNil(t, desiredFinalizedAt)
		if initial.Target != nil {
			require.Positive(t, desiredServingAssignmentGeneration)
			forceRevisionReady(t, r.enterprise, initial.ID)
		} else {
			require.Zero(t, desiredServingAssignmentGeneration)
		}
		require.NoError(t, succeedRevisionInTx(t.Context(), r.revisions, biz.SucceedRevisionCmd{
			RevisionID:                  initial.ID,
			ServingAssignmentGeneration: desiredServingAssignmentGeneration,
			FinalizedAt:                 *desiredFinalizedAt,
		}))
	default:
		require.Failf(t, "unsupported revision status", "status: %s", desiredStatus)
	}
}

func (r *queryTestRepos) seedOperation(t *testing.T, operation *biz.DeploymentOperation) {
	t.Helper()
	desiredStatus := operation.Status
	desiredStartedAt := operation.StartedAt
	desiredFinalizedAt := operation.FinalizedAt
	var desiredFailure *biz.DeploymentOperationFailure
	if operation.FailureCode != nil {
		desiredFailure = &biz.DeploymentOperationFailure{Code: *operation.FailureCode}
		if operation.FailureMessage != nil {
			desiredFailure.Message = *operation.FailureMessage
		}
	}
	snapshot := biz.DeploymentOperationSnapshot{
		EnvironmentName:     operation.EnvironmentName,
		SourceVersion:       operation.SourceVersion,
		SourceVersionName:   operation.SourceVersionName,
		SourceVersionNumber: operation.SourceVersionNumber,
		SourceDSLHash:       operation.SourceDSLHash,
	}

	initial := *operation
	initial.Status = biz.DeploymentOperationStatusProcessing
	initial.EnvironmentName = nil
	initial.SourceVersion = nil
	initial.SourceVersionName = nil
	initial.SourceVersionNumber = nil
	initial.SourceDSLHash = nil
	initial.StartedAt = nil
	initial.FinalizedAt = nil
	initial.FailureCode = nil
	initial.FailureMessage = nil
	require.NoError(t, r.operations.CreateProcessing(t.Context(), &initial))

	if desiredStatus == biz.DeploymentOperationStatusProcessing {
		return
	}
	if desiredStartedAt != nil {
		require.NoError(t, r.operations.MarkDeploying(t.Context(), biz.MarkDeploymentOperationDeployingCmd{
			ID:        initial.ID,
			Snapshot:  snapshot,
			StartedAt: *desiredStartedAt,
		}))
	}
	switch desiredStatus {
	case biz.DeploymentOperationStatusDeploying:
		require.NotNil(t, desiredStartedAt)
	case biz.DeploymentOperationStatusFailed:
		require.NotNil(t, desiredFinalizedAt)
		command := biz.FinalizeDeploymentOperationCmd{
			ID:          initial.ID,
			Snapshot:    snapshot,
			Failure:     desiredFailure,
			FinalizedAt: *desiredFinalizedAt,
		}
		if desiredStartedAt == nil {
			require.NoError(t, r.operations.FailProcessing(t.Context(), command))
		} else {
			require.NoError(t, r.operations.Fail(t.Context(), command))
		}
	case biz.DeploymentOperationStatusSucceeded:
		require.NotNil(t, desiredStartedAt)
		require.NotNil(t, desiredFinalizedAt)
		require.NoError(t, succeedDeploymentOperationInTx(t.Context(), r.operations, biz.FinalizeDeploymentOperationCmd{
			ID:          initial.ID,
			Snapshot:    snapshot,
			FinalizedAt: *desiredFinalizedAt,
		}))
	default:
		require.Failf(t, "unsupported deployment operation status", "status: %s", desiredStatus)
	}
}

func newQueryOperation(
	id, tenantID, appID, environmentID uuid.UUID,
	status biz.DeploymentOperationStatus,
	requestedAt time.Time,
) *biz.DeploymentOperation {
	operation := &biz.DeploymentOperation{
		ID:              id,
		TenantID:        tenantID,
		TenantName:      "workspace",
		OperatorType:    biz.DeploymentOperatorTypeSystem,
		AppID:           appID,
		AppName:         "app",
		EnvironmentID:   environmentID,
		SourceVersionID: uuid.New(),
		Type:            biz.DeploymentOperationTypeDeploy,
		Status:          status,
		RequestedAt:     requestedAt,
	}
	finishedAt := requestedAt.Add(time.Second)
	switch status {
	case biz.DeploymentOperationStatusDeploying:
		operation.StartedAt = new(requestedAt)
	case biz.DeploymentOperationStatusSucceeded:
		operation.StartedAt = new(requestedAt)
		operation.FinalizedAt = &finishedAt
	case biz.DeploymentOperationStatusFailed:
		code := biz.DeploymentOperationFailureCodeInternalError
		operation.FailureCode = &code
		operation.FinalizedAt = &finishedAt
	}
	return operation
}

func (r *queryTestRepos) deploymentTarget(
	t *testing.T,
	deploymentID, sourceVersionID uuid.UUID,
) *biz.DeploymentTarget {
	t.Helper()
	deployment, err := r.deployments.Get(t.Context(), deploymentID)
	require.NoError(t, err)
	artifact := &appdeploy.Artifact{
		Kind: appdeploy.KindWorkflow,
		DSL:  []byte("app:\n  name: query-" + sourceVersionID.String() + "\n"),
	}
	artifact.DSLHash = artifact.ComputeDSLHash()
	artifact.Digest = artifact.ComputeDigest()
	return &biz.DeploymentTarget{
		ArtifactID:      createArtifactInTx(t, r.artifacts, deployment.TenantID, deployment.AppID, artifact),
		SourceVersionID: sourceVersionID,
		Kind:            appdeploy.KindWorkflow,
	}
}

func (r *queryTestRepos) enableWebApp(t *testing.T, ref biz.DeploymentRef) {
	t.Helper()
	now := time.Now().UTC()
	createDefaultEnvironmentWebAppSettingInTx(t, r.webAppSettings, &biz.EnvironmentWebAppSetting{
		ID:            uuid.New(),
		TenantID:      ref.TenantID,
		AppID:         ref.AppID,
		EnvironmentID: ref.EnvironmentID,
		AppCode:       uuid.NewString(),
		Enabled:       true,
		Mode:          access.ModePublic,
		CreatedAt:     now,
		UpdatedAt:     now,
	})
}

func (r *queryTestRepos) enableAPI(t *testing.T, ref biz.DeploymentRef) {
	t.Helper()
	setEnvironmentAPISettingInTx(t, r.apiSettings, ref, true)
}
