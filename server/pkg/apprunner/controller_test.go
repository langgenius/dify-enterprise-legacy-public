package apprunner

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
	"github.com/stretchr/testify/require"
)

func TestSplitLoadBatchCountsOnlyUnpreparedRevisions(t *testing.T) {
	loads := []revisionLoad{
		{revision: enterpriseclient.AssignedRevisionRef{RevisionID: "ready"}, prepared: true},
		{revision: enterpriseclient.AssignedRevisionRef{RevisionID: "first"}},
		{revision: enterpriseclient.AssignedRevisionRef{RevisionID: "second"}},
		{revision: enterpriseclient.AssignedRevisionRef{RevisionID: "third"}},
	}

	batch, deferred := splitLoadBatch(loads, 2)

	require.True(t, deferred)
	require.Equal(t, []string{"ready", "first", "second"}, loadedRevisionIDs(batch))

	batch, deferred = splitLoadBatch(loads, 0)
	require.False(t, deferred, "an unset batch width is no width at all")
	require.Len(t, batch, 4)
}

func TestReconcileLoadsOneBatchPerIteration(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	runner.config.Runtime.MaxParallelLoads = 2
	client := runner.controlPlane.(*fakeControlPlane)
	client.assignments = testDeploymentSet(3)

	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	require.Equal(t, []string{"revision-1", "revision-2"}, client.fetchedRevisionIDs())
	require.True(t, revisionReady(runner.registry, "deployment-1", "revision-1"))
	require.False(t, revisionReady(runner.registry, "deployment-3", "revision-3"))
	require.Len(t, runner.controller.wake, 1, "the leftover load wakes the controller again")
	require.False(t, runner.Ready().InitialReconcileDone,
		"a runner that has not finished loading its assignments is not ready")

	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	require.Equal(t, []string{"revision-1", "revision-2", "revision-3"}, client.fetchedRevisionIDs())
	require.True(t, revisionReady(runner.registry, "deployment-3", "revision-3"))
	require.True(t, runner.Ready().InitialReconcileDone)
}

func TestReconcileBacksOffFailedRevisionBeforeRetryingIt(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	now := time.Now().UTC()
	runner.registry.now = func() time.Time { return now }
	client := runner.controlPlane.(*fakeControlPlane)
	client.assignments = testDeploymentSet(1)
	client.fetchErrs["revision-1"] = errors.New("bundle fetch failed")

	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	require.Equal(t, 1, client.fetchCount())
	require.Equal(t, RevisionFailed, revisionStateOf(runner.registry, "deployment-1", "revision-1"))
	require.Equal(t, now.Add(reconcileRetryInitialDelay), runner.registry.NextLoadRetryDeadline())
	require.Equal(t, runner.registry.NextLoadRetryDeadline(), runner.controller.nextDeadline(),
		"the load retry is due before the next poll, so it owns the timer")
	drainWake(runner.controller)

	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	require.Equal(t, 1, client.fetchCount(), "a revision inside its backoff is not retried")
	require.Empty(t, runner.controller.wake, "a backed-off revision does not wake the controller again")

	now = now.Add(reconcileRetryInitialDelay)
	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	require.Equal(t, 2, client.fetchCount(), "the retry runs once the backoff expires")
	require.Equal(t, now.Add(2*reconcileRetryInitialDelay), runner.registry.NextLoadRetryDeadline(),
		"each consecutive failure doubles the backoff")
}

func TestReconcileClearsLoadBackoffWhenTheRevisionFinallyLoads(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	now := time.Now().UTC()
	runner.registry.now = func() time.Time { return now }
	client := runner.controlPlane.(*fakeControlPlane)
	client.assignments = testDeploymentSet(1)
	client.fetchErrs["revision-1"] = errors.New("bundle fetch failed")
	require.NoError(t, runner.controller.reconcileCycle(t.Context()))
	now = now.Add(reconcileRetryInitialDelay)
	require.NoError(t, runner.controller.reconcileCycle(t.Context()))
	failures, _ := revisionLoadBackoffOf(t, runner.registry, "deployment-1", "revision-1")
	require.Equal(t, 2, failures)

	delete(client.fetchErrs, "revision-1")
	now = now.Add(2 * reconcileRetryInitialDelay)
	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	require.True(t, revisionReady(runner.registry, "deployment-1", "revision-1"))
	failures, retryAt := revisionLoadBackoffOf(t, runner.registry, "deployment-1", "revision-1")
	require.Zero(t, failures)
	require.True(t, retryAt.IsZero())
	require.True(t, runner.registry.NextLoadRetryDeadline().IsZero())
}

func TestReconcileLoadsHealthyRevisionsQueuedBehindFailingOnes(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	runner.config.Runtime.MaxParallelLoads = 2
	now := time.Now().UTC()
	runner.registry.now = func() time.Time { return now }
	client := runner.controlPlane.(*fakeControlPlane)
	client.assignments = testDeploymentSet(4)
	for _, revisionID := range []string{"revision-1", "revision-2", "revision-3"} {
		client.fetchErrs[revisionID] = errors.New("bundle fetch failed")
	}

	require.NoError(t, runner.controller.reconcileCycle(t.Context()))
	require.False(t, revisionReady(runner.registry, "deployment-4", "revision-4"))

	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	require.True(t, revisionReady(runner.registry, "deployment-4", "revision-4"),
		"revisions that keep failing stop holding every load slot")
}

// A revision that will not load is answered where it fails; the iteration still
// owes the runner the policy, the readiness and the receipt it went out for.
func TestReconcileFinishesTheIterationWhileOneRevisionKeepsFailingToLoad(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "", "revision-1")
	client := runner.controlPlane.(*fakeControlPlane)
	client.assignments = []enterpriseclient.DeploymentAssignment{deployment}
	client.fetchErrs["revision-1"] = errors.New("bundle fetch failed")
	client.acceptResults = func(applied enterpriseclient.AppliedRunnerState) bool {
		return applied.RuntimePolicy != nil
	}

	require.NoError(t, runner.controller.reconcile(t.Context()))

	require.Equal(t, client.runtimePolicy, *runner.runtimePolicy.Load(),
		"runs are admitted under a policy the failing revision cannot hold back")
	require.True(t, runner.Ready().InitialReconcileDone)
	require.True(t, runner.controller.retryAt.IsZero(),
		"a load failure is not the control plane refusing to talk")
	require.Zero(t, runner.controller.retryFailures)
	require.Equal(t, RevisionFailed, revisionStateOf(runner.registry, deployment.DeploymentID, "revision-1"))

	reported := client.reconcileAt(1).results.Preparations
	require.Len(t, reported, 1)
	require.Equal(t, "revision-1", reported[0].Revision.RevisionID)
	require.NotNil(t, reported[0].Failure)
	require.Empty(t, runner.registry.SnapshotReceipts().results.Preparations,
		"the control plane accepted the receipt the second pass carried")
}

func TestReconcileDoesNotLoadRevisionRevokedBetweenBatches(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	runner.config.Runtime.MaxParallelLoads = 2
	client := runner.controlPlane.(*fakeControlPlane)
	client.assignments = testDeploymentSet(3)
	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	client.assignments = client.assignments[:2]
	client.assignmentRevision = 2
	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	require.Equal(t, []string{"revision-1", "revision-2"}, client.fetchedRevisionIDs())
	require.Equal(t, []string{"deployment-1", "deployment-2"}, runner.registry.deploymentIDs())
}

func TestRetirementCompletesWhileLoadsAreStillPending(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	runner.config.Runtime.MaxParallelLoads = 1
	serving := testDeployment(1, "revision-retiring", "")
	client := runner.controlPlane.(*fakeControlPlane)
	client.assignments = []enterpriseclient.DeploymentAssignment{serving}
	require.NoError(t, runner.controller.reconcileCycle(t.Context()))
	require.True(t, revisionReady(runner.registry, serving.DeploymentID, serving.Serving.RevisionID))

	retired := serving
	retired.ControlGeneration = 2
	retired.Serving = nil
	retired.Retirements = []enterpriseclient.RevisionRetirement{{
		RetirementID:         "retirement-1",
		RevisionID:           serving.Serving.RevisionID,
		AssignmentGeneration: serving.Serving.Generation,
	}}
	client.assignments = append([]enterpriseclient.DeploymentAssignment{retired}, testDeploymentSet(3)...)
	client.assignmentRevision = 2
	require.NoError(t, runner.controller.reconcileCycle(t.Context()))
	require.False(t, revisionReady(runner.registry, serving.DeploymentID, serving.Serving.RevisionID))
	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	require.False(t, revisionReady(runner.registry, serving.DeploymentID, serving.Serving.RevisionID),
		"the retired revision is no longer ready")
	require.False(t, revisionReady(runner.registry, "deployment-3", "revision-3"),
		"the retirement completed with preparation work still outstanding")
}

func TestReconcileDoesNotScheduleAnotherPassAfterRetirementUnload(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	require.NoError(t, runner.registry.CommitLoaded(
		deployment.DeploymentID,
		deployment.Serving.RevisionID,
		deployment.ControlGeneration,
		PreparedRevision{},
	))
	retired := deployment
	retired.ControlGeneration = 2
	retired.Serving = nil
	retired.Retirements = []enterpriseclient.RevisionRetirement{{
		RetirementID:         "retirement-1",
		RevisionID:           deployment.Serving.RevisionID,
		AssignmentGeneration: deployment.Serving.Generation,
	}}
	client := runner.controlPlane.(*fakeControlPlane)
	client.assignmentRevision = 2
	client.assignments = []enterpriseclient.DeploymentAssignment{retired}
	runner.controller.appliedAssignmentRevision = client.assignmentRevision

	require.NoError(t, runner.controller.reconcileCycle(t.Context()))

	_, present := runner.registry.revisionDebugState(deployment.DeploymentID, deployment.Serving.RevisionID)
	require.False(t, present)
	require.Empty(t, runner.controller.wake,
		"local retirement unload does not schedule another reconcile pass")
}

func TestRunCompletionDoesNotScheduleReconcile(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	target := loadServingRevision(t, runner.registry, "deployment-1", "revision-1", 1)
	const runCount = 10
	runContexts := make([]context.Context, 0, runCount)
	leases := make([]*runLease, 0, runCount)
	for i := range runCount {
		runCtx, cancel := context.WithCancelCause(t.Context())
		lease, err := runner.registry.OpenRun(target, fmt.Sprintf("task-%d", i), cancel)
		require.NoError(t, err)
		runContexts = append(runContexts, runCtx)
		leases = append(leases, lease)
	}
	require.Equal(t, runCount, runner.registry.TotalInflight())

	for _, lease := range leases {
		lease.Close()
	}

	require.Zero(t, runner.registry.TotalInflight())
	for _, runCtx := range runContexts {
		require.ErrorIs(t, context.Cause(runCtx), errRunStopped)
	}
	require.Empty(t, runner.controller.wake)
}

func TestRevisionRejectionOnlyFailsTheGenerationItRefused(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(2, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	require.NoError(t, runner.registry.CommitLoaded(
		deployment.DeploymentID,
		deployment.Serving.RevisionID,
		deployment.ControlGeneration,
		PreparedRevision{},
	))
	rejection := revisionFailure{
		deploymentID: deployment.DeploymentID,
		revisionID:   deployment.Serving.RevisionID,
		generation:   1,
		stage:        FailureStageGraphonLoad,
		err:          errors.New("revision refused"),
	}

	runner.controller.markRevisionFailed(rejection)

	require.True(t, revisionReady(runner.registry, deployment.DeploymentID, deployment.Serving.RevisionID))

	rejection.generation = deployment.ControlGeneration
	runner.controller.markRevisionFailed(rejection)

	state, ok := runner.registry.revisionDebugState(deployment.DeploymentID, deployment.Serving.RevisionID)
	require.True(t, ok)
	require.Equal(t, RevisionFailed, state.State)
	require.Equal(t, FailureStageGraphonLoad, state.Failure.Stage)
	require.Equal(t, "revision refused", state.Failure.Message)
}

// Credentials that go away between refreshes reach the registry through the
// controller, like a worker's replay refusal does, and not by the store writing
// revision state behind it.
func TestControllerFailsRevisionReportedBySecretsStore(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	client := runner.controlPlane.(*fakeControlPlane)
	client.reconcileErr = errors.New("unavailable")
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	require.NoError(t, runner.registry.CommitLoaded(
		deployment.DeploymentID,
		deployment.Serving.RevisionID,
		deployment.ControlGeneration,
		PreparedRevision{},
	))
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		runner.controller.run(ctx)
		close(stopped)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
	})

	runner.runSecrets.reportFailure(revisionFailure{
		deploymentID: deployment.DeploymentID,
		revisionID:   deployment.Serving.RevisionID,
		generation:   deployment.ControlGeneration,
		stage:        FailureStageSecretPrepare,
		err:          errors.New("credential no longer exists"),
	})

	require.Eventually(t, func() bool {
		state, ok := runner.registry.revisionDebugState(
			deployment.DeploymentID,
			deployment.Serving.RevisionID,
		)
		return ok && state.State == RevisionFailed && state.Failure.Stage == FailureStageSecretPrepare
	}, 2*time.Second, 10*time.Millisecond)
}

// Both failures are pending behind the one wake token their reports coalesced
// into, so both revisions failing proves a single drain took the whole backlog.
func TestControllerDrainsEveryPendingSecretFailureInOneWake(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	client := runner.controlPlane.(*fakeControlPlane)
	client.reconcileErr = errors.New("unavailable")
	deployments := testDeploymentSet(2)
	seedDeploymentState(t, runner,
		deploymentStateFromControlPlane(deployments[0]),
		deploymentStateFromControlPlane(deployments[1]))
	for _, deployment := range deployments {
		require.NoError(t, runner.registry.CommitLoaded(
			deployment.DeploymentID,
			deployment.Serving.RevisionID,
			deployment.ControlGeneration,
			PreparedRevision{},
		))
		runner.runSecrets.reportFailure(revisionFailure{
			deploymentID: deployment.DeploymentID,
			revisionID:   deployment.Serving.RevisionID,
			generation:   deployment.ControlGeneration,
			stage:        FailureStageSecretPrepare,
			err:          errors.New("credential no longer exists"),
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		runner.controller.run(ctx)
		close(stopped)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
	})

	require.Eventually(t, func() bool {
		for _, deployment := range deployments {
			state, ok := runner.registry.revisionDebugState(
				deployment.DeploymentID,
				deployment.Serving.RevisionID,
			)
			if !ok || state.State != RevisionFailed {
				return false
			}
		}
		return true
	}, 2*time.Second, 10*time.Millisecond)
	require.Empty(t, runner.runSecrets.drainFailures())
}

func TestReconcileBacksOffAfterFailureAndClearsAfterSuccess(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	client := runner.controlPlane.(*fakeControlPlane)
	client.reconcileErr = errors.New("unavailable")

	require.Error(t, runner.controller.reconcile(t.Context()))
	first := runner.controller.retryAt
	require.Equal(t, 1, runner.controller.retryFailures)
	require.WithinDuration(t, time.Now().Add(reconcileRetryInitialDelay), first, time.Second)
	require.Equal(t, first, runner.controller.nextDeadline(),
		"the retry is due before the next poll, so it owns the timer")

	require.Error(t, runner.controller.reconcile(t.Context()))
	require.Equal(t, 2, runner.controller.retryFailures)
	require.WithinDuration(t, time.Now().Add(2*reconcileRetryInitialDelay), runner.controller.retryAt, time.Second)

	client.reconcileErr = nil
	require.NoError(t, runner.controller.reconcile(t.Context()))

	require.Zero(t, runner.controller.retryFailures)
	require.True(t, runner.controller.retryAt.IsZero())
	require.WithinDuration(t, time.Now().Add(runner.controller.pollInterval()), runner.controller.nextDeadline(), time.Second)
}

func TestReconcileResetsPeriodicPullAfterEvent(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	runner.config.Advanced.Polling.ReconcileIntervalSec = 10
	runner.controller.pollAt = time.Now().Add(time.Second)

	reconciledAt := time.Now()
	require.NoError(t, runner.controller.reconcile(t.Context()))

	require.WithinDuration(t, reconciledAt.Add(10*time.Second), runner.controller.pollAt, time.Second)
}

func TestReconcileRetryDelaySaturates(t *testing.T) {
	tests := []struct {
		name     string
		failures int
		want     time.Duration
	}{
		{name: "first", failures: 0, want: reconcileRetryInitialDelay},
		{name: "second", failures: 1, want: 2 * reconcileRetryInitialDelay},
		{name: "saturates", failures: 5, want: reconcileRetryMaxDelay},
		{name: "overflow safe", failures: 80, want: reconcileRetryMaxDelay},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, reconcileRetryDelay(tt.failures))
		})
	}
}

func drainWake(c *reconcileController) {
	select {
	case <-c.wake:
	default:
	}
}

func revisionLoadBackoffOf(
	t *testing.T,
	registry *deploymentRegistry,
	deploymentID string,
	revisionID string,
) (failures int, retryAt time.Time) {
	t.Helper()
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	deployment := registry.deployments[deploymentID]
	require.NotNil(t, deployment)
	revision := deployment.revisions[revisionID]
	require.NotNil(t, revision)
	return revision.loadFailures, revision.loadRetryAt
}

func loadedRevisionIDs(loads []revisionLoad) []string {
	revisionIDs := make([]string, 0, len(loads))
	for _, load := range loads {
		revisionIDs = append(revisionIDs, load.revision.RevisionID)
	}
	return revisionIDs
}

func testDeploymentSet(count int) []enterpriseclient.DeploymentAssignment {
	assignments := make([]enterpriseclient.DeploymentAssignment, 0, count)
	for i := range count {
		deployment := testDeployment(1, fmt.Sprintf("revision-%d", i+1), "")
		deployment.DeploymentID = fmt.Sprintf("deployment-%d", i+1)
		deployment.EnvironmentID = fmt.Sprintf("environment-%d", i+1)
		assignments = append(assignments, deployment)
	}
	return assignments
}
