package apprunner

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
	"github.com/stretchr/testify/require"
)

func TestReconcileUnavailablePreservesRegistryAndSnapshotReceipts(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	runner.registry.QueuePreparationReceipt(enterpriseclient.PreparationReceipt{
		Revision: assignedRevisionRef(deployment, deployment.Serving.RevisionID, deployment.Serving.Generation),
	})
	runner.controlPlane.(*fakeControlPlane).reconcileErr = errors.New("unavailable")

	err := runner.controller.reconcileCycle(t.Context())

	require.Error(t, err)
	require.Equal(t, []string{deployment.DeploymentID}, runner.registry.deploymentIDs())
	require.Len(t, runner.registry.SnapshotReceipts().results.Preparations, 1)
	require.Zero(t, runner.controller.appliedAssignmentRevision)
}

func TestRunAdmissionDoesNotWaitForReconcileRPC(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	client := runner.controlPlane.(*fakeControlPlane)
	policy := client.runtimePolicy
	runner.runtimePolicy.Store(&policy)
	entered := make(chan struct{})
	release := make(chan struct{})
	client.beforeReconcile = func(int64, enterpriseclient.RunnerReceiptBatch) {
		close(entered)
		<-release
	}
	reconciled := make(chan error, 1)
	go func() { reconciled <- runner.controller.reconcileCycle(t.Context()) }()
	<-entered

	runDone := make(chan error, 1)
	go func() {
		_, err := runner.RunWorkflow(
			t.Context(),
			WorkflowTarget{DeploymentID: "missing", RevisionID: "missing"},
			testServiceAPIWorkflowRunRequest(),
		)
		runDone <- err
	}()
	select {
	case err := <-runDone:
		requireRunError(t, err, RunFailureServiceNotReady)
	case <-time.After(time.Second):
		t.Fatal("run admission waited for reconcile RPC")
	}
	close(release)
	require.NoError(t, <-reconciled)
}

func TestReconcileEmptyAssignmentsUnloadsRegistry(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	_, err := runner.dslStore.Write(deployment.Serving.RevisionID, []byte(testDebugYAML()))
	require.NoError(t, err)

	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	require.Empty(t, runner.registry.deploymentIDs())
	require.NoDirExists(t, filepath.Join(runner.config.GetDslCache().GetDir(), deployment.Serving.RevisionID))
	require.True(t, runner.initialDesiredStateApplied)
	require.Equal(t, int64(1), runner.controller.appliedAssignmentRevision)
}

func TestReconcileDrainUnloadsRegistryWithoutAdvancingAssignmentRevision(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	_, err := runner.dslStore.Write(deployment.Serving.RevisionID, []byte(testDebugYAML()))
	require.NoError(t, err)
	client := runner.controlPlane.(*fakeControlPlane)
	client.directive = enterpriseclient.ReconcileDirectiveDrain

	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	require.Empty(t, runner.registry.deploymentIDs())
	require.NoDirExists(t, filepath.Join(runner.config.GetDslCache().GetDir(), deployment.Serving.RevisionID))
	require.Zero(t, runner.controller.appliedAssignmentRevision)
	require.True(t, runner.initialDesiredStateApplied)
	require.Equal(t, client.runtimePolicy, *runner.runtimePolicy.Load())

	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	require.Equal(t, runner.runtimePolicy.Load(), client.reconcileAt(1).appliedRuntimePolicy)
}

func TestReconcilePreservesRuntimePolicyWhenAssignmentsAreRejected(t *testing.T) {
	for _, test := range []struct {
		name    string
		adopted bool
	}{
		{name: "before first adoption"},
		{name: "after adoption", adopted: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			runner := newRuntimeReconcileTestRunner(t)
			client := runner.controlPlane.(*fakeControlPlane)
			if test.adopted {
				require.NoError(t, runner.controller.reconcileCycle(t.Context()))
			}
			previous := runner.runtimePolicy.Load()
			client.runtimePolicy.WorkflowMaxExecutionTime *= 2
			client.assignmentRevision = -1

			err := runner.controller.reconcileCycle(t.Context())

			require.ErrorIs(t, err, enterpriseclient.ErrInvalidAppDeployData)
			require.Equal(t, previous, runner.runtimePolicy.Load())
		})
	}
}

func TestReconcileConfirmsPreparationReceiptAndAppliesAssignments(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	preparing := testDeployment(1, "", "revision-1")
	serving := testDeployment(2, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(preparing))
	client := runner.controlPlane.(*fakeControlPlane)
	client.assignments = []enterpriseclient.DeploymentAssignment{serving}
	client.assignmentRevision = 2
	runner.registry.QueuePreparationReceipt(enterpriseclient.PreparationReceipt{
		Revision: assignedRevisionRef(preparing, preparing.Preparing.RevisionID, preparing.Preparing.Generation),
	})

	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	servingRevisionID, preparingRevisionID, ok := deploymentActiveRevisionIDs(runner.registry, serving.DeploymentID)
	require.True(t, ok)
	require.Equal(t, serving.Serving.RevisionID, servingRevisionID)
	require.Empty(t, preparingRevisionID)
	require.Empty(t, runner.registry.SnapshotReceipts().results.Preparations)
	require.Equal(t, int64(2), runner.controller.appliedAssignmentRevision)
	require.Equal(t, int64(0), client.reconcileAt(0).appliedAssignmentRevision)
	require.Nil(t, client.reconcileAt(0).appliedRuntimePolicy)
	require.Len(t, client.reconcileAt(0).results.Preparations, 1)
	require.NoError(t, runner.controller.reconcileCycle(t.Context()))
	require.Equal(t, client.runtimePolicy, *client.reconcileAt(1).appliedRuntimePolicy)
}

func TestReconcileRetainsResultsUntilRuntimePolicyIsAcknowledged(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "", "revision-1")
	runner.registry.QueuePreparationReceipt(enterpriseclient.PreparationReceipt{
		Revision: assignedRevisionRef(deployment, deployment.Preparing.RevisionID, deployment.Preparing.Generation),
	})
	client := runner.controlPlane.(*fakeControlPlane)
	client.acceptResults = func(applied enterpriseclient.AppliedRunnerState) bool {
		return applied.RuntimePolicy != nil && *applied.RuntimePolicy == client.runtimePolicy
	}
	var calls int
	client.beforeReconcile = func(_ int64, _ enterpriseclient.RunnerReceiptBatch) {
		calls++
		if calls == 2 {
			require.Len(t, runner.registry.SnapshotReceipts().results.Preparations, 1)
		}
	}

	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	require.Equal(t, 2, calls)
	require.Nil(t, client.reconcileAt(0).appliedRuntimePolicy)
	require.Equal(t, client.runtimePolicy, *client.reconcileAt(1).appliedRuntimePolicy)
	require.Len(t, client.reconcileAt(0).results.Preparations, 1)
	require.Len(t, client.reconcileAt(1).results.Preparations, 1)
	require.Empty(t, runner.registry.SnapshotReceipts().results.Preparations)
}

func TestReconcileConfirmsResultsAndReplaysOldRevisionAfterApplyFailure(t *testing.T) {
	runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), newFakeControlPlane())
	require.NoError(t, err)
	backgroundCtx, cancel := context.WithCancel(t.Context())
	runner.mu.Lock()
	runner.backgroundCtx = backgroundCtx
	runner.backgroundCancel = cancel
	runner.mu.Unlock()
	t.Cleanup(func() {
		cancel()
		runner.runSecrets.stop()
	})

	now := time.Now().UTC()
	runner.registry.now = func() time.Time { return now }
	deployment := testDeployment(7, "revision-1", "")
	client := runner.controlPlane.(*fakeControlPlane)
	client.assignmentRevision = deployment.ControlGeneration
	client.assignments = []enterpriseclient.DeploymentAssignment{deployment}
	runner.registry.QueuePreparationReceipt(enterpriseclient.PreparationReceipt{
		Revision: assignedRevisionRef(deployment, deployment.Serving.RevisionID, deployment.Serving.Generation),
	})

	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	require.Empty(t, runner.registry.SnapshotReceipts().results.Preparations)
	require.Equal(t, int64(0), client.reconcileAt(0).appliedAssignmentRevision)
	require.Len(t, client.reconcileAt(0).results.Preparations, 1)
	state, ok := runner.registry.revisionDebugState(deployment.DeploymentID, deployment.Serving.RevisionID)
	require.True(t, ok)
	require.Equal(t, RevisionFailed, state.State)
	require.Equal(t, FailureStageGraphonLoad, state.Failure.Stage)

	now = now.Add(reconcileRetryInitialDelay)
	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	require.Equal(t, deployment.ControlGeneration, client.reconcileAt(1).appliedAssignmentRevision)
	require.Empty(t, client.reconcileAt(1).results.Preparations)
	require.Equal(t, 2, client.fetchCount(), "a failed revision is retried once its backoff expires")
	require.False(t, revisionReady(runner.registry, deployment.DeploymentID, deployment.Serving.RevisionID))
}

func TestReconcileDoesNotDeleteNewerReceiptQueuedDuringCall(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "", "revision-1")
	first := enterpriseclient.PreparationReceipt{
		Revision: assignedRevisionRef(deployment, deployment.Preparing.RevisionID, deployment.Preparing.Generation),
	}
	runner.registry.QueuePreparationReceipt(first)
	client := runner.controlPlane.(*fakeControlPlane)
	client.beforeReconcile = func(_ int64, _ enterpriseclient.RunnerReceiptBatch) {
		replacement := first
		failure := appdeploy.PreparationFailureRuntimeUnavailable
		replacement.Failure = &failure
		runner.registry.QueuePreparationReceipt(replacement)
	}

	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	pending := runner.registry.SnapshotReceipts().results.Preparations
	require.Len(t, pending, 1)
	require.Equal(t, appdeploy.PreparationFailureRuntimeUnavailable, *pending[0].Failure)
}

func TestRetirementWaitsForInflightRunFinalizerBeforeUnload(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	require.NoError(t, runner.registry.CommitLoaded(
		deployment.DeploymentID,
		deployment.Serving.RevisionID,
		deployment.Serving.Generation,
		PreparedRevision{},
	))

	runContext, cancel := context.WithCancelCause(t.Context())
	run, err := runner.registry.OpenRun(testWorkflowTarget(deployment), "task-1", cancel)
	require.NoError(t, err)

	changes, err := runner.registry.ApplyAssignments([]deploymentState{retiringState(deployment)})
	require.NoError(t, err)
	completed := make(chan struct{})
	go func() {
		runner.controller.unload(t.Context(), changes.Unloads)
		close(completed)
	}()
	require.Eventually(t, func() bool {
		return errors.Is(context.Cause(runContext), errRevisionRetired)
	}, time.Second, time.Millisecond)
	select {
	case <-completed:
		t.Fatal("retirement completed before the active run finalized")
	default:
	}

	run.Close()
	select {
	case <-completed:
	case <-time.After(time.Second):
		t.Fatal("retirement did not complete after the active run finalized")
	}

	_, present := runner.registry.revisionDebugState(deployment.DeploymentID, deployment.Serving.RevisionID)
	require.False(t, present)
}

func TestRetirementFinalizeTimeoutForcesUnload(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	runner.controller.retirementFinalizeTimeout = time.Millisecond
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	require.NoError(t, runner.registry.CommitLoaded(
		deployment.DeploymentID,
		deployment.Serving.RevisionID,
		deployment.Serving.Generation,
		PreparedRevision{},
	))

	runContext, cancel := context.WithCancelCause(t.Context())
	run, err := runner.registry.OpenRun(testWorkflowTarget(deployment), "task-1", cancel)
	require.NoError(t, err)
	t.Cleanup(run.Close)

	require.NoError(t, applyRunnerAssignments(runner, retiringState(deployment)))

	require.ErrorIs(t, context.Cause(runContext), errRevisionRetired)
	_, present := runner.registry.revisionDebugState(deployment.DeploymentID, deployment.Serving.RevisionID)
	require.False(t, present)
}

func retiringState(retired enterpriseclient.DeploymentAssignment) deploymentState {
	return deploymentState{
		deploymentID:      retired.DeploymentID,
		coordinates:       deploymentCoordinatesFromControlPlane(retired),
		controlGeneration: retired.ControlGeneration + 1,
		serving: revisionAssignment{
			revisionID: "revision-2",
			generation: retired.ControlGeneration + 1,
		},
		retirements: []retirementState{{
			retirementID:         "retirement-1",
			revisionID:           retired.Serving.RevisionID,
			assignmentGeneration: retired.Serving.Generation,
		}},
	}
}

func newRuntimeReconcileTestRunner(t *testing.T) *Runner {
	t.Helper()
	runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), newFakeControlPlane())
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	require.NoError(t, runner.workers.Start(ctx))
	t.Cleanup(func() {
		cancel()
		runner.workers.Stop()
		runner.runSecrets.stop()
	})
	runner.mu.Lock()
	runner.backgroundCtx = ctx
	runner.backgroundCancel = cancel
	runner.mu.Unlock()
	return runner
}

func TestReconcileReportsServingLoadFailureInTheNextSnapshot(t *testing.T) {
	runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), newFakeControlPlane())
	require.NoError(t, err)
	backgroundCtx, cancel := context.WithCancel(t.Context())
	runner.mu.Lock()
	runner.backgroundCtx = backgroundCtx
	runner.backgroundCancel = cancel
	runner.mu.Unlock()
	t.Cleanup(func() {
		cancel()
		runner.runSecrets.stop()
	})
	deployment := testDeployment(7, "revision-1", "")
	client := runner.controlPlane.(*fakeControlPlane)
	client.assignmentRevision = deployment.ControlGeneration
	client.assignments = []enterpriseclient.DeploymentAssignment{deployment}

	require.NoError(t, runner.controller.reconcileCycle(t.Context()))
	require.Empty(t, client.reconcileAt(0).observed)

	require.NoError(t, runner.controller.reconcileCycle(t.Context()))
	states := client.reconcileAt(1).observed
	require.Len(t, states, 1)
	require.Equal(t, deployment.DeploymentID, states[0].DeploymentID)
	require.Equal(t, deployment.Serving.RevisionID, states[0].RevisionID)
	require.Equal(t, enterpriseclient.AssignmentResidencyFailed, states[0].Residency)
	require.Equal(t, string(FailureStageGraphonLoad), states[0].FailureStage)
	require.NotEmpty(t, states[0].Message)
}
