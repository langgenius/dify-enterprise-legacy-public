package biz_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/controltoken"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
)

func newRunnerControlUsecase(
	environments biz.EnvironmentRepo,
	deployments biz.DeploymentRepo,
	revisions biz.DeploymentRevisionRepo,
	retirements biz.RevisionRetirementRepo,
	runners biz.RunnerRepo,
	lifecycle *biz.DeploymentLifecycle,
	logger *slog.Logger,
) *biz.RunnerControlUsecase {
	return biz.NewRunnerControlUsecase(biz.RunnerControlUsecaseParams{
		Environments:  environments,
		Deployments:   deployments,
		Revisions:     revisions,
		Retirements:   retirements,
		Runners:       runners,
		Lifecycle:     lifecycle,
		Converge:      noopConvergeRequester{},
		Logger:        logger,
		RuntimePolicy: testRuntimePolicy,
	})
}

func requireDesiredAssignments(t *testing.T, reply biz.ReconcileReply) biz.DesiredAssignments {
	t.Helper()
	assignments, ok := reply.Desired.Assignments()
	require.True(t, ok)
	return assignments
}

func TestRunnerControlReconcileResumesReadyCutover(t *testing.T) {
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(testData.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(testData.enterprise)
	operations := appdeploydata.NewDeploymentOperationRepo(testData.enterprise)
	artifacts := appdeploydata.NewArtifactRepo(testData.enterprise)

	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})
	artifactID := createTestArtifact(t, artifacts, deployment)
	revision := newTestRevision(deployment.ID, artifactID)
	createTestDeployingOperation(t, operations, deployment, environment, revision)
	createRevisionAndAdmitInTx(t, revisions, deployments, revision, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, revision.ID),
	}, seedCPUQuota)
	deployment, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)

	routes, _, routeCache := newRecordingRouteUsecase(t)
	routeCache.bumpErr = errors.New("route invalidation failed")
	lifecycle := newTestDeploymentLifecycle(deployments, revisions, operations, nil, nil, routes)
	runtime := newRunnerControlUsecase(
		environments,
		deployments,
		revisions,
		appdeploydata.NewRevisionRetirementRepo(testData.enterprise),
		appdeploydata.NewRunnerRepo(testData.enterprise),
		lifecycle,
		discardLogger(),
	)
	scope := biz.RunnerScope{EnvironmentID: environment.ID, RunnerID: uuid.New()}
	reconcile := biz.RunnerReport{
		Applied: biz.AppliedRunnerState{RuntimePolicy: &testRuntimePolicy},
		Receipts: biz.RunnerReceiptBatch{
			Preparations: []biz.PreparationReceipt{{
				DeploymentID:         deployment.ID,
				RevisionID:           revision.ID,
				AssignmentGeneration: deployment.Generation,
			}},
		},
	}

	_, err = runtime.Reconcile(t.Context(), scope, reconcile)
	require.ErrorIs(t, err, biz.ErrReceiptRetryLater)
	require.ErrorContains(t, err, "route invalidation failed")
	storedRevision, err := revisions.Get(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusReady, storedRevision.Status)
	require.Nil(t, storedRevision.FinalizedAt)
	interruptedDeployment, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.Nil(t, interruptedDeployment.ServingRevisionID)
	require.NotNil(t, interruptedDeployment.CandidateRevisionID)
	require.Equal(t, revision.ID, *interruptedDeployment.CandidateRevisionID)
	require.Equal(t, biz.AdmissionStateClosed, interruptedDeployment.Admission)

	routeCache.bumpErr = nil
	result, err := runtime.Reconcile(t.Context(), scope, reconcile)
	require.NoError(t, err)
	assignments := requireDesiredAssignments(t, result)
	require.Len(t, assignments.Deployments, 1)
	require.Equal(t, revision.ID, assignments.Deployments[0].Serving.RevisionID)
	require.Nil(t, assignments.Deployments[0].Preparing)

	storedRevision, err = revisions.Get(t.Context(), revision.ID)
	require.NoError(t, err)
	require.NotNil(t, storedRevision.FinalizedAt)
	finalizedAt := *storedRevision.FinalizedAt

	_, err = runtime.Reconcile(t.Context(), scope, reconcile)
	require.NoError(t, err)
	storedRevision, err = revisions.Get(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Equal(t, finalizedAt, *storedRevision.FinalizedAt)
}

func TestRunnerControlReconcileIgnoresStaleReadyPreparation(t *testing.T) {
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(testData.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(testData.enterprise)
	operations := appdeploydata.NewDeploymentOperationRepo(testData.enterprise)
	artifacts := appdeploydata.NewArtifactRepo(testData.enterprise)
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})
	routes, _, _ := newRecordingRouteUsecase(t)
	lifecycle := newTestDeploymentLifecycle(deployments, revisions, operations, nil, nil, routes)

	serving := newTestRevision(deployment.ID, createTestArtifact(t, artifacts, deployment))
	createTestDeployingOperation(t, operations, deployment, environment, serving)
	createRevisionInTx(t, revisions, serving)
	admitCandidateInTx(t, deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, serving.ID),
	}, seedCPUQuota)
	_, err := applyPreparationReport(t, lifecycle, deployments, biz.PreparationReceipt{
		DeploymentID:         deployment.ID,
		RevisionID:           serving.ID,
		AssignmentGeneration: currentGeneration(t, deployments, deployment.ID),
	})
	require.NoError(t, err)

	deployment, err = deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	candidate := newTestRevision(deployment.ID, createTestArtifact(t, artifacts, deployment))
	createRevisionInTx(t, revisions, candidate)
	admitCandidateInTx(t, deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, candidate.ID),
	}, seedCPUQuota)
	markCandidateReady(t, deployments, revisions, candidate)
	deployment, err = deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)

	runtime := newRunnerControlUsecase(
		environments,
		deployments,
		revisions,
		appdeploydata.NewRevisionRetirementRepo(testData.enterprise),
		appdeploydata.NewRunnerRepo(testData.enterprise),
		lifecycle,
		discardLogger(),
	)
	result, err := runtime.Reconcile(t.Context(), biz.RunnerScope{
		EnvironmentID: environment.ID,
		RunnerID:      uuid.New(),
	}, biz.RunnerReport{
		Applied: biz.AppliedRunnerState{RuntimePolicy: &testRuntimePolicy},
		Receipts: biz.RunnerReceiptBatch{
			Preparations: []biz.PreparationReceipt{{
				DeploymentID:         deployment.ID,
				RevisionID:           candidate.ID,
				AssignmentGeneration: deployment.Generation - 1,
			}},
		},
	})
	require.NoError(t, err)
	assignments := requireDesiredAssignments(t, result)
	require.Len(t, assignments.Deployments, 1)
	require.Equal(t, serving.ID, assignments.Deployments[0].Serving.RevisionID)
	require.Nil(t, assignments.Deployments[0].Preparing)

	storedDeployment, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.Equal(t, serving.ID, *storedDeployment.ServingRevisionID)
	require.Equal(t, candidate.ID, *storedDeployment.CandidateRevisionID)
	require.Equal(t, biz.AdmissionStateOpen, storedDeployment.Admission)
	storedRevision, err := revisions.Get(t.Context(), candidate.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusReady, storedRevision.Status)
	require.Nil(t, storedRevision.FinalizedAt)
}

func TestRunnerControlReconcileAppliesFailedPreparationAndAcceptsDuplicate(t *testing.T) {
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(testData.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(testData.enterprise)
	operations := appdeploydata.NewDeploymentOperationRepo(testData.enterprise)
	artifacts := appdeploydata.NewArtifactRepo(testData.enterprise)
	retirements := appdeploydata.NewRevisionRetirementRepo(testData.enterprise)
	environment := newTestEnvironment(uuid.New(), "failed-preparation", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: environment.ID,
	})
	revision := newTestRevision(deployment.ID, createTestArtifact(t, artifacts, deployment))
	createTestDeployingOperation(t, operations, deployment, environment, revision)
	createRevisionInTx(t, revisions, revision)
	admitCandidateInTx(t, deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, revision.ID),
	}, seedCPUQuota)
	deployment, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	routes, _, _ := newRecordingRouteUsecase(t)
	lifecycle := newTestDeploymentLifecycle(deployments, revisions, operations, nil, nil, routes)
	runtime := newRunnerControlUsecase(
		environments,
		deployments,
		revisions,
		retirements,
		appdeploydata.NewRunnerRepo(testData.enterprise),
		lifecycle,
		discardLogger(),
	)
	failure := appdeploy.PreparationFailureRuntimeUnavailable
	report := biz.RunnerReport{
		Applied: biz.AppliedRunnerState{RuntimePolicy: &testRuntimePolicy},
		Receipts: biz.RunnerReceiptBatch{
			Preparations: []biz.PreparationReceipt{{
				DeploymentID:         deployment.ID,
				RevisionID:           revision.ID,
				AssignmentGeneration: deployment.Generation,
				Failure:              &failure,
			}},
		},
	}
	scope := biz.RunnerScope{EnvironmentID: environment.ID, RunnerID: uuid.New()}
	withoutPolicy := report
	withoutPolicy.Applied.RuntimePolicy = nil
	notAccepted, err := runtime.Reconcile(t.Context(), scope, withoutPolicy)
	require.NoError(t, err)
	require.False(t, notAccepted.ReceiptsAcknowledged)
	require.Equal(t, testRuntimePolicy, notAccepted.RuntimePolicy)
	requireDesiredAssignments(t, notAccepted)
	stored, err := revisions.Get(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusPreparing, stored.Status)

	wrongPolicy := appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute}
	wrongPolicyReport := report
	wrongPolicyReport.Applied.RuntimePolicy = &wrongPolicy
	notAccepted, err = runtime.Reconcile(t.Context(), scope, wrongPolicyReport)
	require.NoError(t, err)
	require.False(t, notAccepted.ReceiptsAcknowledged)
	require.Equal(t, testRuntimePolicy, notAccepted.RuntimePolicy)
	requireDesiredAssignments(t, notAccepted)
	stored, err = revisions.Get(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusPreparing, stored.Status)

	first, err := runtime.Reconcile(t.Context(), scope, report)
	require.NoError(t, err)
	require.True(t, first.ReceiptsAcknowledged)
	require.Empty(t, requireDesiredAssignments(t, first).Deployments)
	stored, err = revisions.Get(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusFailed, stored.Status)
	require.NotNil(t, stored.FinalizedAt)

	retry, err := runtime.Reconcile(t.Context(), scope, report)
	require.NoError(t, err)
	require.Empty(t, requireDesiredAssignments(t, retry).Deployments)
}

func TestRunnerControlReconcileSkipsTargetlessCandidateRevision(t *testing.T) {
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(testData.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(testData.enterprise)
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})
	undeploy := newTestUndeployRevision(deployment.ID)
	createRevisionInTx(t, revisions, undeploy)
	admitCandidateInTx(t, deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, undeploy.ID),
	}, seedCPUQuota)

	runtime := newRunnerControlUsecase(environments, deployments, revisions, appdeploydata.NewRevisionRetirementRepo(testData.enterprise), appdeploydata.NewRunnerRepo(testData.enterprise), nil, discardLogger())
	result, err := runtime.Reconcile(t.Context(), biz.RunnerScope{
		EnvironmentID: environment.ID,
		RunnerID:      uuid.New(),
	}, biz.RunnerReport{})
	require.NoError(t, err)
	require.False(t, result.Desired.Drain())
	require.Empty(t, requireDesiredAssignments(t, result).Deployments)
}

func TestRunnerControlReconcileSkipsReadyCandidateRevision(t *testing.T) {
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(testData.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(testData.enterprise)
	artifacts := appdeploydata.NewArtifactRepo(testData.enterprise)
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})
	artifactID := createTestArtifact(t, artifacts, deployment)
	revision := newTestRevision(deployment.ID, artifactID)
	createRevisionInTx(t, revisions, revision)
	admitCandidateInTx(t, deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, revision.ID),
	}, seedCPUQuota)
	markCandidateReady(t, deployments, revisions, revision)

	runtime := newRunnerControlUsecase(environments, deployments, revisions, appdeploydata.NewRevisionRetirementRepo(testData.enterprise), appdeploydata.NewRunnerRepo(testData.enterprise), nil, discardLogger())
	result, err := runtime.Reconcile(t.Context(), biz.RunnerScope{
		EnvironmentID: environment.ID,
		RunnerID:      uuid.New(),
	}, biz.RunnerReport{})
	require.NoError(t, err)
	require.False(t, result.Desired.Drain())
	require.Empty(t, requireDesiredAssignments(t, result).Deployments)
}

func TestRunnerControlReconcileRejectsMissingCandidateRevision(t *testing.T) {
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(testData.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(testData.enterprise)
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})
	require.NoError(t, (*enterprise_ent.Client)(testData.enterprise).Deployment.
		UpdateOneID(deployment.ID).
		SetCandidateRevisionID(uuid.New()).
		Exec(t.Context()))

	runtime := newRunnerControlUsecase(environments, deployments, revisions, appdeploydata.NewRevisionRetirementRepo(testData.enterprise), appdeploydata.NewRunnerRepo(testData.enterprise), nil, discardLogger())
	_, err := runtime.Reconcile(t.Context(), biz.RunnerScope{
		EnvironmentID: environment.ID,
		RunnerID:      uuid.New(),
	}, biz.RunnerReport{})
	require.ErrorIs(t, err, biz.ErrRevisionNotFound)
}

func TestRunnerControlReconcilePromotesPendingEnvironmentOnExactAck(t *testing.T) {
	for _, backend := range []appdeploy.EnvironmentBackend{
		appdeploy.EnvironmentBackendKubernetes,
		appdeploy.EnvironmentBackendExternal,
	} {
		t.Run(backend.String(), func(t *testing.T) {
			td := newTestData(t)
			environments := appdeploydata.NewEnvironmentRepo(td.enterprise)
			id := uuid.New()
			environment := newTestEnvironment(id, backend.String(), appdeploy.EnvironmentStatusPending)
			if backend == appdeploy.EnvironmentBackendExternal {
				environment = newExternalTestEnvironment(id, backend.String(), appdeploy.EnvironmentStatusPending)
			}
			createEnvironmentInTx(t, environments, environment, seedCPUQuota)

			runtime := newRunnerControlUsecase(
				environments,
				appdeploydata.NewDeploymentRepo(td.enterprise, nil),
				appdeploydata.NewDeploymentRevisionRepo(td.enterprise),
				appdeploydata.NewRevisionRetirementRepo(td.enterprise),
				appdeploydata.NewRunnerRepo(td.enterprise),
				nil,
				discardLogger(),
			)
			scope := biz.RunnerScope{EnvironmentID: environment.ID, RunnerID: uuid.New()}

			// Nothing applied yet, so nothing is proven: serve the assignments the
			// runner needs in order to prove it, and stay pending meanwhile.
			result, err := runtime.Reconcile(t.Context(), scope, biz.RunnerReport{})
			require.NoError(t, err)
			require.False(t, result.Desired.Drain())
			require.False(t, result.ReceiptsAcknowledged)
			require.Equal(t, testRuntimePolicy, result.RuntimePolicy)
			assignments := requireDesiredAssignments(t, result)
			require.Greater(t, assignments.AssignmentRevision, int64(0))
			stored, err := environments.Get(t.Context(), environment.ID)
			require.NoError(t, err)
			require.Equal(t, appdeploy.EnvironmentStatusPending, stored.Status)

			assignmentOnly, err := runtime.Reconcile(t.Context(), scope, biz.RunnerReport{
				Applied: biz.AppliedRunnerState{AssignmentRevision: assignments.AssignmentRevision},
			})
			require.NoError(t, err)
			require.False(t, assignmentOnly.ReceiptsAcknowledged)
			requireDesiredAssignments(t, assignmentOnly)
			stored, err = environments.Get(t.Context(), environment.ID)
			require.NoError(t, err)
			require.Equal(t, appdeploy.EnvironmentStatusPending, stored.Status)

			wrongTime := testRuntimePolicy
			wrongTime.WorkflowMaxExecutionTime = time.Minute
			wrongSteps := testRuntimePolicy
			wrongSteps.WorkflowMaxExecutionSteps = 12
			for _, wrongPolicy := range []appdeploy.RuntimePolicy{wrongTime, wrongSteps} {
				wrongPolicyAck, err := runtime.Reconcile(t.Context(), scope, biz.RunnerReport{
					Applied: biz.AppliedRunnerState{
						AssignmentRevision: assignments.AssignmentRevision,
						RuntimePolicy:      &wrongPolicy,
					},
				})
				require.NoError(t, err)
				require.False(t, wrongPolicyAck.ReceiptsAcknowledged)
				requireDesiredAssignments(t, wrongPolicyAck)
				stored, err = environments.Get(t.Context(), environment.ID)
				require.NoError(t, err)
				require.Equal(t, appdeploy.EnvironmentStatusPending, stored.Status)
			}

			acknowledged, err := runtime.Reconcile(t.Context(), scope, biz.RunnerReport{
				Applied: biz.AppliedRunnerState{
					AssignmentRevision: assignments.AssignmentRevision,
					RuntimePolicy:      &testRuntimePolicy,
				},
			})
			require.NoError(t, err)
			require.True(t, acknowledged.ReceiptsAcknowledged)
			requireDesiredAssignments(t, acknowledged)
			stored, err = environments.Get(t.Context(), environment.ID)
			require.NoError(t, err)
			require.Equal(t, appdeploy.EnvironmentStatusReady, stored.Status)

			// A runner that predates the step limit echoes the policy without it.
			legacyPolicy := testRuntimePolicy
			legacyPolicy.WorkflowMaxExecutionSteps = 0
			legacyAck, err := runtime.Reconcile(t.Context(), scope, biz.RunnerReport{
				Applied: biz.AppliedRunnerState{
					AssignmentRevision: assignments.AssignmentRevision,
					RuntimePolicy:      &legacyPolicy,
				},
			})
			require.NoError(t, err)
			require.True(t, legacyAck.ReceiptsAcknowledged)
		})
	}
}

func TestRunnerControlReconcileDrainsEnvironmentsThatRefuseRuntime(t *testing.T) {
	for _, status := range []appdeploy.EnvironmentStatus{
		appdeploy.EnvironmentStatusFailed,
		appdeploy.EnvironmentStatusDeleting,
	} {
		t.Run(status.String(), func(t *testing.T) {
			td := newTestData(t)
			environments := appdeploydata.NewEnvironmentRepo(td.enterprise)
			environment := newTestEnvironment(uuid.New(), status.String(), status)
			createEnvironmentInTx(t, environments, environment, seedCPUQuota)

			runtime := newRunnerControlUsecase(
				environments,
				appdeploydata.NewDeploymentRepo(td.enterprise, nil),
				appdeploydata.NewDeploymentRevisionRepo(td.enterprise),
				appdeploydata.NewRevisionRetirementRepo(td.enterprise),
				appdeploydata.NewRunnerRepo(td.enterprise),
				nil,
				discardLogger(),
			)
			scope := biz.RunnerScope{EnvironmentID: environment.ID, RunnerID: uuid.New()}

			result, err := runtime.Reconcile(t.Context(), scope, biz.RunnerReport{})
			require.NoError(t, err)
			require.True(t, result.Desired.Drain())
			require.Equal(t, testRuntimePolicy, result.RuntimePolicy)
			// A drain discards the batch, so it is acknowledged even though the
			// runner reported no policy at all.
			require.True(t, result.ReceiptsAcknowledged)
			_, ok := result.Desired.Assignments()
			require.False(t, ok)
		})
	}
}

// A success receipt on a deleting environment cannot be committed -- the
// cutover demands a Ready environment -- so applying receipts first left the
// runner failing the whole call and never receiving its drain answer.
func TestRunnerControlReconcileDrainsBeforeApplyingReceipts(t *testing.T) {
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(testData.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(testData.enterprise)
	operations := appdeploydata.NewDeploymentOperationRepo(testData.enterprise)
	artifacts := appdeploydata.NewArtifactRepo(testData.enterprise)

	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})
	revision := newTestRevision(deployment.ID, createTestArtifact(t, artifacts, deployment))
	createTestDeployingOperation(t, operations, deployment, environment, revision)
	createRevisionInTx(t, revisions, revision)
	admitCandidateInTx(t, deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, revision.ID),
	}, seedCPUQuota)
	deployment, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.NoError(t, environments.CASStatus(
		t.Context(),
		environment.ID,
		environment.Version,
		appdeploy.EnvironmentStatusDeleting,
		"",
		nil,
	))

	routes, _, _ := newRecordingRouteUsecase(t)
	lifecycle := newTestDeploymentLifecycle(deployments, revisions, operations, nil, nil, routes)
	runtime := newRunnerControlUsecase(
		environments,
		deployments,
		revisions,
		appdeploydata.NewRevisionRetirementRepo(testData.enterprise),
		appdeploydata.NewRunnerRepo(testData.enterprise),
		lifecycle,
		discardLogger(),
	)

	result, err := runtime.Reconcile(
		t.Context(),
		biz.RunnerScope{EnvironmentID: environment.ID, RunnerID: uuid.New()},
		biz.RunnerReport{
			Applied: biz.AppliedRunnerState{RuntimePolicy: &testRuntimePolicy},
			Receipts: biz.RunnerReceiptBatch{
				Preparations: []biz.PreparationReceipt{{
					DeploymentID:         deployment.ID,
					RevisionID:           revision.ID,
					AssignmentGeneration: deployment.Generation,
				}},
			},
		},
	)

	require.NoError(t, err)
	require.True(t, result.Desired.Drain())
	require.True(t, result.ReceiptsAcknowledged)
	_, ok := result.Desired.Assignments()
	require.False(t, ok)
	storedRevision, err := revisions.Get(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusPreparing, storedRevision.Status)
	storedDeployment, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.Nil(t, storedDeployment.ServingRevisionID)
	require.Equal(t, biz.AdmissionStateOpen, storedDeployment.Admission)
}

func TestRunnerControlReconcileReturnsDrainForFailedAndDeletingEnvironment(t *testing.T) {
	for _, status := range []appdeploy.EnvironmentStatus{
		appdeploy.EnvironmentStatusFailed,
		appdeploy.EnvironmentStatusDeleting,
	} {
		t.Run(status.String(), func(t *testing.T) {
			td := newTestData(t)
			environments := appdeploydata.NewEnvironmentRepo(td.enterprise)
			environment := newTestEnvironment(uuid.New(), status.String(), status)
			createEnvironmentInTx(t, environments, environment, seedCPUQuota)

			runtime := newRunnerControlUsecase(
				environments,
				appdeploydata.NewDeploymentRepo(td.enterprise, nil),
				appdeploydata.NewDeploymentRevisionRepo(td.enterprise),
				appdeploydata.NewRevisionRetirementRepo(td.enterprise),
				appdeploydata.NewRunnerRepo(td.enterprise),
				nil,
				discardLogger(),
			)
			result, err := runtime.Reconcile(
				t.Context(),
				biz.RunnerScope{EnvironmentID: environment.ID, RunnerID: uuid.New()},
				biz.RunnerReport{},
			)
			require.NoError(t, err)
			require.True(t, result.Desired.Drain())
			_, ok := result.Desired.Assignments()
			require.False(t, ok)
		})
	}
}

func TestRunnerControlReconcileRecordsTheRunnerObservation(t *testing.T) {
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	runners := appdeploydata.NewRunnerRepo(testData.enterprise)
	environment := newTestEnvironment(uuid.New(), "observed", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	runner := getOrCreateRunnerInTx(t, runners, biz.CreateRunnerCmd{
		ID:            uuid.New(),
		OwnerType:     biz.RunnerOwnerTypeEnvironment,
		OwnerID:       environment.ID,
		EnvironmentID: environment.ID,
	})
	stored, err := environments.Get(t.Context(), environment.ID)
	require.NoError(t, err)
	runtime := newRunnerControlUsecase(
		environments,
		appdeploydata.NewDeploymentRepo(testData.enterprise, nil),
		appdeploydata.NewDeploymentRevisionRepo(testData.enterprise),
		appdeploydata.NewRevisionRetirementRepo(testData.enterprise),
		runners,
		nil,
		discardLogger(),
	)
	scope := biz.RunnerScope{EnvironmentID: environment.ID, RunnerID: runner.ID}

	_, err = runtime.Reconcile(t.Context(), scope, biz.RunnerReport{
		Applied: biz.AppliedRunnerState{
			AssignmentRevision: stored.AssignmentRevision,
			RuntimePolicy:      &testRuntimePolicy,
		},
	})
	require.NoError(t, err)
	applied, err := runners.Get(t.Context(), runner.ID)
	require.NoError(t, err)
	require.NotNil(t, applied.LastConnectedAt)
	require.Equal(t, stored.AssignmentRevision, applied.AppliedAssignmentRevision)
	require.Nil(t, applied.AppliedRegressedAt)

	_, err = runtime.Reconcile(t.Context(), scope, biz.RunnerReport{
		Applied: biz.AppliedRunnerState{RuntimePolicy: &testRuntimePolicy},
	})
	require.NoError(t, err)
	restarted, err := runners.Get(t.Context(), runner.ID)
	require.NoError(t, err)
	require.Zero(t, restarted.AppliedAssignmentRevision)
	require.NotNil(t, restarted.AppliedRegressedAt)

	_, err = runtime.Reconcile(t.Context(), scope, biz.RunnerReport{
		Applied: biz.AppliedRunnerState{
			AssignmentRevision: stored.AssignmentRevision,
			RuntimePolicy:      &testRuntimePolicy,
		},
	})
	require.NoError(t, err)
	reloaded, err := runners.Get(t.Context(), runner.ID)
	require.NoError(t, err)
	require.Equal(t, stored.AssignmentRevision, reloaded.AppliedAssignmentRevision)
	require.Nil(t, reloaded.AppliedRegressedAt)
}

// The observation is not a step of the control loop: a runner still gets its
// assignments when the row it would have been stamped on is gone.
func TestRunnerControlReconcileSurvivesAnUnrecordableObservation(t *testing.T) {
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	environment := newTestEnvironment(uuid.New(), "unobserved", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	runtime := newRunnerControlUsecase(
		environments,
		appdeploydata.NewDeploymentRepo(testData.enterprise, nil),
		appdeploydata.NewDeploymentRevisionRepo(testData.enterprise),
		appdeploydata.NewRevisionRetirementRepo(testData.enterprise),
		appdeploydata.NewRunnerRepo(testData.enterprise),
		nil,
		discardLogger(),
	)

	result, err := runtime.Reconcile(t.Context(), biz.RunnerScope{
		EnvironmentID: environment.ID,
		RunnerID:      uuid.New(),
	}, biz.RunnerReport{Applied: biz.AppliedRunnerState{RuntimePolicy: &testRuntimePolicy}})
	require.NoError(t, err)
	requireDesiredAssignments(t, result)
}

func admitPreparingDeployment(
	t *testing.T,
	testData *testData,
	environment *biz.Environment,
) (*biz.Deployment, *biz.DeploymentRevision) {
	t.Helper()
	deployments := appdeploydata.NewDeploymentRepo(testData.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(testData.enterprise)
	operations := appdeploydata.NewDeploymentOperationRepo(testData.enterprise)
	artifacts := appdeploydata.NewArtifactRepo(testData.enterprise)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: environment.ID,
	})
	revision := newTestRevision(deployment.ID, createTestArtifact(t, artifacts, deployment))
	createTestDeployingOperation(t, operations, deployment, environment, revision)
	createRevisionAndAdmitInTx(t, revisions, deployments, revision, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, revision.ID),
	}, seedCPUQuota)
	admitted, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	return admitted, revision
}

type flakySnapshotDeployments struct {
	biz.DeploymentRepo
	failFor uuid.UUID
	failed  bool
}

func (r *flakySnapshotDeployments) LoadLifecycleSnapshotInEnvironment(
	ctx context.Context,
	environmentID, deploymentID uuid.UUID,
) (biz.LifecycleSnapshot, error) {
	if deploymentID == r.failFor && !r.failed {
		r.failed = true
		return biz.LifecycleSnapshot{}, errors.New("snapshot read timed out")
	}
	return r.DeploymentRepo.LoadLifecycleSnapshotInEnvironment(ctx, environmentID, deploymentID)
}

func TestRunnerControlReconcileKeepsConsumingPastATransientReceipt(t *testing.T) {
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(testData.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(testData.enterprise)
	operations := appdeploydata.NewDeploymentOperationRepo(testData.enterprise)
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	poisoned, poisonedRevision := admitPreparingDeployment(t, testData, environment)
	healthy, healthyRevision := admitPreparingDeployment(t, testData, environment)

	flaky := &flakySnapshotDeployments{DeploymentRepo: deployments, failFor: poisoned.ID}
	routes, _, _ := newRecordingRouteUsecase(t)
	lifecycle := newTestDeploymentLifecycle(flaky, revisions, operations, nil, nil, routes)
	runtime := newRunnerControlUsecase(
		environments,
		flaky,
		revisions,
		appdeploydata.NewRevisionRetirementRepo(testData.enterprise),
		appdeploydata.NewRunnerRepo(testData.enterprise),
		lifecycle,
		discardLogger(),
	)
	scope := biz.RunnerScope{EnvironmentID: environment.ID, RunnerID: uuid.New()}
	report := biz.RunnerReport{
		Applied: biz.AppliedRunnerState{RuntimePolicy: &testRuntimePolicy},
		Receipts: biz.RunnerReceiptBatch{
			Preparations: []biz.PreparationReceipt{
				{DeploymentID: poisoned.ID, RevisionID: poisonedRevision.ID, AssignmentGeneration: poisoned.Generation},
				{DeploymentID: healthy.ID, RevisionID: healthyRevision.ID, AssignmentGeneration: healthy.Generation},
			},
		},
	}

	_, err := runtime.Reconcile(t.Context(), scope, report)
	require.ErrorIs(t, err, biz.ErrReceiptRetryLater)
	require.ErrorContains(t, err, "snapshot read timed out")
	served, err := deployments.Get(t.Context(), healthy.ID)
	require.NoError(t, err)
	require.NotNil(t, served.ServingRevisionID)
	require.Equal(t, healthyRevision.ID, *served.ServingRevisionID)
	stalled, err := deployments.Get(t.Context(), poisoned.ID)
	require.NoError(t, err)
	require.Nil(t, stalled.ServingRevisionID)

	result, err := runtime.Reconcile(t.Context(), scope, report)
	require.NoError(t, err)
	require.True(t, result.ReceiptsAcknowledged)
	recovered, err := deployments.Get(t.Context(), poisoned.ID)
	require.NoError(t, err)
	require.NotNil(t, recovered.ServingRevisionID)
	require.Equal(t, poisonedRevision.ID, *recovered.ServingRevisionID)
	replayed, err := revisions.Get(t.Context(), healthyRevision.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusApplied, replayed.Status)
}

// A receipt naming a deployment of another environment is not visible through
// this runner's scope, so it is consumed as stale, and the receipts behind it
// still land.
func TestRunnerControlReconcileIgnoresAForeignReceiptAndKeepsConsuming(t *testing.T) {
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(testData.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(testData.enterprise)
	operations := appdeploydata.NewDeploymentOperationRepo(testData.enterprise)
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	foreignEnvironment := newTestEnvironment(uuid.New(), "staging", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, foreignEnvironment, seedCPUQuota)
	foreign, foreignRevision := admitPreparingDeployment(t, testData, foreignEnvironment)
	healthy, healthyRevision := admitPreparingDeployment(t, testData, environment)

	routes, _, _ := newRecordingRouteUsecase(t)
	lifecycle := newTestDeploymentLifecycle(deployments, revisions, operations, nil, nil, routes)
	runtime := newRunnerControlUsecase(
		environments,
		deployments,
		revisions,
		appdeploydata.NewRevisionRetirementRepo(testData.enterprise),
		appdeploydata.NewRunnerRepo(testData.enterprise),
		lifecycle,
		discardLogger(),
	)
	result, err := runtime.Reconcile(t.Context(), biz.RunnerScope{
		EnvironmentID: environment.ID,
		RunnerID:      uuid.New(),
	}, biz.RunnerReport{
		Applied: biz.AppliedRunnerState{RuntimePolicy: &testRuntimePolicy},
		Receipts: biz.RunnerReceiptBatch{
			Preparations: []biz.PreparationReceipt{
				{DeploymentID: foreign.ID, RevisionID: foreignRevision.ID, AssignmentGeneration: foreign.Generation},
				{DeploymentID: healthy.ID, RevisionID: healthyRevision.ID, AssignmentGeneration: healthy.Generation},
			},
		},
	})

	require.NoError(t, err)
	require.True(t, result.ReceiptsAcknowledged)
	served, err := deployments.Get(t.Context(), healthy.ID)
	require.NoError(t, err)
	require.NotNil(t, served.ServingRevisionID)
	require.Equal(t, healthyRevision.ID, *served.ServingRevisionID)
	untouched, err := deployments.Get(t.Context(), foreign.ID)
	require.NoError(t, err)
	require.Nil(t, untouched.ServingRevisionID)
	require.NotNil(t, untouched.CandidateRevisionID)
	require.Equal(t, foreignRevision.ID, *untouched.CandidateRevisionID)
}

func TestRunnerControlReconcileConsumesTargetlessPreparationWithoutAssignment(t *testing.T) {
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(testData.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(testData.enterprise)
	operations := appdeploydata.NewDeploymentOperationRepo(testData.enterprise)
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID})
	undeploy := newTestUndeployRevision(deployment.ID)
	createRevisionInTx(t, revisions, undeploy)
	admitCandidateInTx(t, deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, undeploy.ID),
	}, seedCPUQuota)
	deployment, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	routes, _, _ := newRecordingRouteUsecase(t)
	runtime := newRunnerControlUsecase(
		environments,
		deployments,
		revisions,
		appdeploydata.NewRevisionRetirementRepo(testData.enterprise),
		appdeploydata.NewRunnerRepo(testData.enterprise),
		newTestDeploymentLifecycle(deployments, revisions, operations, nil, nil, routes),
		discardLogger(),
	)

	result, err := runtime.Reconcile(t.Context(), biz.RunnerScope{
		EnvironmentID: environment.ID,
		RunnerID:      uuid.New(),
	}, biz.RunnerReport{
		Applied: biz.AppliedRunnerState{RuntimePolicy: &testRuntimePolicy},
		Receipts: biz.RunnerReceiptBatch{
			Preparations: []biz.PreparationReceipt{{
				DeploymentID:         deployment.ID,
				RevisionID:           undeploy.ID,
				AssignmentGeneration: deployment.Generation,
			}},
		},
	})
	require.NoError(t, err)
	require.True(t, result.ReceiptsAcknowledged, "a receipt landing on a broken invariant is consumed, not resent")
	require.Empty(t, requireDesiredAssignments(t, result).Deployments)
}

type listCountingDeployments struct {
	biz.DeploymentRepo
	listCalls int
}

func (r *listCountingDeployments) ListByEnvironment(
	ctx context.Context,
	environmentID uuid.UUID,
) ([]*biz.Deployment, error) {
	r.listCalls++
	return r.DeploymentRepo.ListByEnvironment(ctx, environmentID)
}

func newIsolatedRunnerControlUsecase(
	testData *testData,
	environments biz.EnvironmentRepo,
	deployments biz.DeploymentRepo,
) *biz.RunnerControlUsecase {
	return newRunnerControlUsecase(
		environments,
		deployments,
		appdeploydata.NewDeploymentRevisionRepo(testData.enterprise),
		appdeploydata.NewRevisionRetirementRepo(testData.enterprise),
		appdeploydata.NewRunnerRepo(testData.enterprise),
		nil,
		discardLogger(),
	)
}

func TestRunnerControlReconcileDrainsIsolatedRunnerWhoseDeploymentIsGone(t *testing.T) {
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	deployments := &listCountingDeployments{DeploymentRepo: appdeploydata.NewDeploymentRepo(testData.enterprise, nil)}
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	tenantID := uuid.New()
	deployment := createDeployment(t, deployments, biz.DeploymentRef{
		TenantID:      tenantID,
		AppID:         uuid.New(),
		EnvironmentID: environment.ID,
	})
	require.NoError(t, (*enterprise_ent.Client)(testData.enterprise).Deployment.
		DeleteOneID(deployment.ID).
		Exec(t.Context()))

	runtime := newIsolatedRunnerControlUsecase(testData, environments, deployments)
	result, err := runtime.Reconcile(t.Context(), biz.RunnerScope{
		TenantID:      tenantID,
		EnvironmentID: environment.ID,
		RunnerID:      uuid.New(),
		DeploymentID:  deployment.ID,
	}, biz.RunnerReport{})
	require.NoError(t, err)
	require.False(t, result.Desired.Drain())
	require.Empty(t, requireDesiredAssignments(t, result).Deployments)
	require.Zero(t, deployments.listCalls, "an isolated runner reads its own deployment, not the environment")
}

func TestRunnerControlReconcileEmptiesIsolatedRunnerBoundToAForeignEnvironment(t *testing.T) {
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	deployments := &listCountingDeployments{DeploymentRepo: appdeploydata.NewDeploymentRepo(testData.enterprise, nil)}
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	foreign := newTestEnvironment(uuid.New(), "staging", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, foreign, seedCPUQuota)
	tenantID := uuid.New()
	deployment := createDeployment(t, deployments, biz.DeploymentRef{
		TenantID:      tenantID,
		AppID:         uuid.New(),
		EnvironmentID: foreign.ID,
	})

	runtime := newIsolatedRunnerControlUsecase(testData, environments, deployments)
	result, err := runtime.Reconcile(t.Context(), biz.RunnerScope{
		TenantID:      tenantID,
		EnvironmentID: environment.ID,
		RunnerID:      uuid.New(),
		DeploymentID:  deployment.ID,
	}, biz.RunnerReport{})
	require.NoError(t, err)
	require.False(t, result.Desired.Drain())
	require.Empty(t, requireDesiredAssignments(t, result).Deployments)
	require.Zero(t, deployments.listCalls)
}

func TestRunnerControlReconcileRejectsIsolatedScopeOfAnotherTenant(t *testing.T) {
	testData := newTestData(t)
	environments := appdeploydata.NewEnvironmentRepo(testData.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(testData.enterprise, nil)
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	deployment := createDeployment(t, deployments, biz.DeploymentRef{
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: environment.ID,
	})

	runtime := newIsolatedRunnerControlUsecase(testData, environments, deployments)
	_, err := runtime.Reconcile(t.Context(), biz.RunnerScope{
		TenantID:      uuid.New(),
		EnvironmentID: environment.ID,
		RunnerID:      uuid.New(),
		DeploymentID:  deployment.ID,
	}, biz.RunnerReport{})
	require.ErrorIs(t, err, controltoken.ErrInvalidControlTokenScope)
}
