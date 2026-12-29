package apprunner

import (
	"context"
	"errors"
	"time"

	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
)

const (
	reconcileRetryInitialDelay = 2 * time.Second
	reconcileRetryMaxDelay     = 30 * time.Second
)

var errControllerStopped = errors.New("reconcile controller is stopped")

// appliedAssignmentRevision, retryFailures, retryAt and pollAt are written by
// the controller goroutine alone, which is why none of them is locked.
// Start runs the first iteration on the calling goroutine
// before that loop exists; the goroutine that takes over inherits those writes.
type reconcileController struct {
	runner *Runner

	wake     chan struct{}
	requests chan chan error
	stopped  chan struct{}

	appliedAssignmentRevision int64
	retryFailures             int
	retryAt                   time.Time
	pollAt                    time.Time
	retirementFinalizeTimeout time.Duration
}

func newReconcileController(runner *Runner) *reconcileController {
	return &reconcileController{
		runner:                    runner,
		wake:                      make(chan struct{}, 1),
		requests:                  make(chan chan error),
		stopped:                   make(chan struct{}),
		retirementFinalizeTimeout: appdeploy.RuntimeRetirementFinalizeTimeout,
	}
}

// Request may be called from anywhere, including mid-cycle and from worker
// goroutines. Requests coalesce in the 1-slot buffer and take effect after the
// current cycle finishes.
func (c *reconcileController) Request() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *reconcileController) reconcileNow(ctx context.Context) error {
	done := make(chan error, 1)
	select {
	case c.requests <- done:
	case <-c.stopped:
		return errControllerStopped
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *reconcileController) run(ctx context.Context) {
	defer close(c.stopped)
	rejectionWake := c.runner.workers.RevisionRejectionWake()
	secretFailureWake := c.runner.runSecrets.failureWake
	for {
		select {
		case <-ctx.Done():
			return
		case done := <-c.requests:
			done <- c.reconcile(ctx)
		case <-rejectionWake:
			rejections := c.runner.workers.DrainRevisionRejections()
			if len(rejections) == 0 {
				continue
			}
			for _, rejection := range rejections {
				c.markRevisionFailed(revisionFailure{
					deploymentID: rejection.DeploymentID,
					revisionID:   rejection.RevisionID,
					generation:   rejection.Generation,
					stage:        FailureStageGraphonLoad,
					err:          rejection.Err,
				})
			}
			c.logReconcile(c.reconcile(ctx))
		case <-secretFailureWake:
			failures := c.runner.runSecrets.drainFailures()
			if len(failures) == 0 {
				continue
			}
			for _, failure := range failures {
				c.markRevisionFailed(failure)
			}
			c.logReconcile(c.reconcile(ctx))
		case <-c.wake:
			c.logReconcile(c.reconcile(ctx))
		case <-c.nextTick():
			c.logReconcile(c.reconcile(ctx))
		}
	}
}

func (c *reconcileController) logReconcile(err error) {
	if err != nil {
		c.runner.logger.Error("apprunner assignment reconcile failed", "error", err)
	}
}

func (c *reconcileController) nextTick() <-chan time.Time {
	deadline := c.nextDeadline()
	if deadline.IsZero() {
		return nil
	}
	return time.After(max(time.Until(deadline), 0))
}

func (c *reconcileController) nextDeadline() time.Time {
	var next time.Time
	deadlines := []time.Time{
		c.pollAt,
		c.retryAt,
		c.runner.registry.NextLoadRetryDeadline(),
	}
	for _, deadline := range deadlines {
		if deadline.IsZero() {
			continue
		}
		if next.IsZero() || deadline.Before(next) {
			next = deadline
		}
	}
	return next
}

func (c *reconcileController) reconcile(ctx context.Context) error {
	startedAt := time.Now()
	err := c.reconcileCycle(ctx)
	// An iteration loading a batch can take tens of seconds; a retry dated from
	// before it would already be due by the time it is set.
	if err != nil {
		c.retryAt = time.Now().Add(reconcileRetryDelay(c.retryFailures))
		c.retryFailures++
	} else {
		c.retryFailures = 0
		c.retryAt = time.Time{}
	}
	c.pollAt = startedAt.Add(c.pollInterval())
	return err
}

func (c *reconcileController) pollInterval() time.Duration {
	return time.Duration(c.runner.config.GetAdvanced().GetPolling().GetReconcileIntervalSec()) * time.Second
}

func reconcileRetryDelay(failures int) time.Duration {
	if failures <= 0 {
		return reconcileRetryInitialDelay
	}
	// Duration is int64 nanoseconds: shifting by 62 or more overflows into a delay
	// shorter than the first one.
	if failures >= 62 {
		return reconcileRetryMaxDelay
	}
	shifted := reconcileRetryInitialDelay << failures
	if shifted <= 0 || shifted > reconcileRetryMaxDelay {
		return reconcileRetryMaxDelay
	}
	return shifted
}

// A refused batch was refused for being reported against a runtime policy the
// control plane has already moved on from, so a second pass reports the one this
// iteration just adopted and the results it still holds are accepted without
// waiting for the next tick.
func (c *reconcileController) reconcileCycle(ctx context.Context) error {
	resultsAccepted, err := c.reconcileOnce(ctx)
	if err != nil || resultsAccepted {
		return err
	}
	_, err = c.reconcileOnce(ctx)
	return err
}

// reconcileOnce reports whether the control plane accepted the results it carried;
// a refusal leaves them queued.
func (c *reconcileController) reconcileOnce(ctx context.Context) (bool, error) {
	ctx, span := c.runner.startRuntimeSpan(ctx, "apprunner.reconcile", trace.WithNewRoot())
	defer span.End()

	startedAt := time.Now()
	var reconcileErr error
	defer func() {
		if reconcileErr != nil {
			span.RecordError(reconcileErr)
			span.SetStatus(codes.Error, "assignment reconcile failed")
		}
	}()

	runner := c.runner
	batch := runner.registry.SnapshotReceipts()
	response, err := runner.controlPlane.Reconcile(ctx, enterpriseclient.AppliedRunnerState{
		AssignmentRevision: c.appliedAssignmentRevision,
		RuntimePolicy:      runner.runtimePolicy.Load(),
		Observed:           runner.registry.ServingObservations(),
	}, batch.results)
	if err != nil {
		runner.metrics.IncControlPlanePullFailure()
		runner.markControlPlaneFailure()
		reconcileErr = newControlPlaneError(err)
		return false, reconcileErr
	}
	if response.ReceiptsAcknowledged {
		runner.registry.AcknowledgeReceipts(batch)
	}
	runner.markControlPlaneSuccess(time.Now().UTC())

	var loadsDeferred bool
	switch response.Directive {
	case enterpriseclient.ReconcileDirectiveApply:
		if response.Assignments.AssignmentRevision < c.appliedAssignmentRevision {
			reconcileErr = enterpriseclient.ErrInvalidAppDeployData
			break
		}
		loadsDeferred, reconcileErr = c.applyAssignments(ctx, response.Assignments.Deployments, response.Assignments.AssignmentRevision)
	case enterpriseclient.ReconcileDirectiveDrain:
		// Draining applies no assignment revision: there is none to apply.
		loadsDeferred, reconcileErr = c.applyAssignments(ctx, nil, c.appliedAssignmentRevision)
	default:
		reconcileErr = enterpriseclient.ErrInvalidAppDeployData
	}
	runner.metrics.ObserveReconcile(ctx, time.Since(startedAt))
	if reconcileErr != nil {
		return response.ReceiptsAcknowledged, reconcileErr
	}
	runner.runtimePolicy.Store(&response.RuntimePolicy)
	if loadsDeferred {
		// A cold start spread over several batches is not ready until the last one is in.
		return response.ReceiptsAcknowledged, nil
	}
	runner.mu.Lock()
	runner.initialDesiredStateApplied = true
	runner.mu.Unlock()
	return response.ReceiptsAcknowledged, nil
}

// applyAssignments reports whether revision loads were deferred to the next pass.
func (c *reconcileController) applyAssignments(
	ctx context.Context,
	assignments []enterpriseclient.DeploymentAssignment,
	assignmentRevision int64,
) (bool, error) {
	runner := c.runner
	states := make([]deploymentState, 0, len(assignments))
	for _, assignment := range assignments {
		states = append(states, deploymentStateFromControlPlane(assignment))
	}
	changes, err := runner.registry.ApplyAssignments(states)
	if err != nil {
		return false, &runtimeReconcileError{cause: rejectedAssignmentError(err, runner.RunnerID())}
	}
	c.unload(ctx, changes.Unloads)
	if assignmentRevision != c.appliedAssignmentRevision {
		c.appliedAssignmentRevision = assignmentRevision
		c.Request()
	}
	batch, deferred := splitLoadBatch(changes.Loads, int(runner.config.GetRuntime().GetMaxParallelLoads()))
	// A load failure is already answered per revision — the registry fails it and
	// backs it off, and the receipt is queued — so it must not fail the iteration
	// and hold back what the iteration owes every deployment.
	if err := runner.loadRevisions(ctx, batch); err != nil {
		runner.logger.Error("apprunner revision load failed", "error", err)
		trace.SpanFromContext(ctx).RecordError(err)
	}
	runner.sweepStaleDSL()
	if deferred {
		c.Request()
	}
	return deferred, nil
}

// splitLoadBatch bounds the preparation work one iteration takes on. A revision
// already held ready only rebinds its secrets and re-reports its receipt, so it
// does not count against the width; whatever is deferred stays pending in the
// registry for the next iteration.
func splitLoadBatch(loads []revisionLoad, width int) (batch []revisionLoad, deferred bool) {
	if width <= 0 {
		return loads, false
	}
	batch = make([]revisionLoad, 0, len(loads))
	remaining := width
	for _, load := range loads {
		switch {
		case load.prepared:
			batch = append(batch, load)
		case remaining > 0:
			remaining--
			batch = append(batch, load)
		default:
			deferred = true
		}
	}
	return batch, deferred
}

// unload cancels every claimed run before tearing any revision down: a run
// holding the revision would otherwise be talking to a worker that is dropping it.
// One shared deadline bounds finalization for the whole set: an entry left in
// RevisionUnloading is never listed again, and only CompleteUnload takes it out.
func (c *reconcileController) unload(ctx context.Context, unloads []revisionUnload) {
	if len(unloads) == 0 {
		return
	}
	for _, unload := range unloads {
		for _, cancel := range unload.cancels {
			cancel(errRevisionRetired)
		}
	}
	waitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.retirementFinalizeTimeout)
	defer cancel()
	for _, unload := range unloads {
		select {
		case <-unload.quiesced:
		case <-waitCtx.Done():
			c.runner.logger.WarnContext(ctx, "apprunner revision finalization timed out",
				"deployment_id", unload.deploymentID,
				"revision_id", unload.revisionID,
				"retirement_id", unload.retirementID)
		}
		c.runner.unloadRevision(unload.revisionID)
		c.runner.registry.CompleteUnload(unload)
	}
}

type revisionFailure struct {
	deploymentID string
	revisionID   string
	generation   int64
	stage        FailureStage
	err          error
}

func (c *reconcileController) markRevisionFailed(failure revisionFailure) {
	if !c.runner.registry.MarkLoadFailedIfCurrent(
		failure.deploymentID,
		failure.revisionID,
		failure.generation,
		failure.stage,
		failure.err,
	) {
		return
	}
	c.runner.logger.Warn("revision marked failed",
		"deployment_id", failure.deploymentID,
		"revision_id", failure.revisionID,
		"stage", failure.stage,
		"error", failure.err)
}

func rejectedAssignmentError(err error, runnerID string) error {
	return &RunError{
		Failure:  RunFailure{Code: RunFailureServiceNotReady, Message: "deployment state conflicts with the requested assignment"},
		Stage:    FailureStageReconcile,
		RunnerID: runnerID,
		Cause:    err,
	}
}
