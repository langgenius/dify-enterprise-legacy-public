package apprunner

import (
	"context"
	"errors"
	"sync"
	"time"
)

// activeRun identifies the exact run a lease opened: the same task id can be
// admitted again after a reload, and the older lease must not evict its successor.
type activeRun struct {
	cancel context.CancelCauseFunc
}

type runKey struct {
	deploymentID string
	revisionID   string
	taskID       string
}

type runLease struct {
	registry *deploymentRegistry
	target   WorkflowTarget
	taskID   string
	run      *activeRun
	prepared PreparedRevision
	once     sync.Once
}

func (l *runLease) Close() {
	l.once.Do(func() {
		l.registry.releaseRun(l.target, l.taskID, l.run)
		l.run.cancel(errRunStopped)
	})
}

func (r *deploymentRegistry) OpenRun(
	target WorkflowTarget,
	taskID string,
	cancel context.CancelCauseFunc,
) (*runLease, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	deployment, revision, err := r.runTargetLocked(target)
	if err != nil {
		return nil, err
	}
	if revision.state == RevisionUnloading || !revision.servesRuns() {
		return nil, errRevisionNotServing
	}
	now := r.now()
	if !deployment.matchesRunnableAssignment(target) {
		return nil, errRevisionNotServing
	}
	if requestIdentityExpired(now, target.RequestExpiresAt) {
		return nil, ErrRequestIdentityExpired
	}
	if r.consumeCancelLocked(runKeyOf(target, taskID), now) {
		return nil, errRunCanceled
	}
	if revision.runs == nil {
		revision.runs = make(map[string]*activeRun)
	}
	if _, exists := revision.runs[taskID]; exists {
		return nil, errTaskAlreadyRunning
	}
	run := &activeRun{cancel: cancel}
	revision.runs[taskID] = run
	return &runLease{
		registry: r,
		target:   target,
		taskID:   taskID,
		run:      run,
		prepared: *revision.prepared,
	}, nil
}

// ErrRequestIdentityExpired reports a request whose identity ran out before the
// runner got to admit it, which a slow upload does; it is an authentication
// verdict on the caller, not the runner refusing service.
var ErrRequestIdentityExpired = errors.New("request identity has expired")

// A zero RequestExpiresAt counts as expired, not as unbounded. The boundary
// instant is expired, matching the jws layer's now >= exp.
func requestIdentityExpired(now time.Time, expiresAt time.Time) bool {
	return expiresAt.IsZero() || !now.Before(expiresAt)
}

func (r *deploymentRegistry) CancelRun(target WorkflowTarget, taskID string) error {
	cancel, err := func() (context.CancelCauseFunc, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		deployment, revision, err := r.runTargetLocked(target)
		if err != nil {
			return nil, err
		}
		if !deployment.matchesRunnableAssignment(target) {
			return nil, errRevisionNotAssigned
		}
		run, ok := revision.runs[taskID]
		if !ok {
			r.rememberCancelLocked(runKeyOf(target, taskID), r.now())
			return nil, nil
		}
		return run.cancel, nil
	}()
	if err != nil {
		return err
	}
	if cancel != nil {
		cancel(errRunStopped)
	}
	return nil
}

func (d *deploymentEntry) matchesRunnableAssignment(target WorkflowTarget) bool {
	if d.serving.matches(target.RevisionID, target.Generation) {
		return true
	}
	return d.preparing.revisionID == target.RevisionID &&
		target.Generation == d.controlGeneration+1
}

// CancelRevisionRuns only cancels: the lease is what removes the run from the registry.
func (r *deploymentRegistry) CancelRevisionRuns(deploymentID, revisionID string) {
	cancels := func() []context.CancelCauseFunc {
		r.mu.RLock()
		defer r.mu.RUnlock()
		deployment := r.deployments[deploymentID]
		if deployment == nil {
			return nil
		}
		revision := deployment.revisions[revisionID]
		if revision == nil {
			return nil
		}
		cancels := make([]context.CancelCauseFunc, 0, len(revision.runs))
		for _, run := range revision.runs {
			cancels = append(cancels, run.cancel)
		}
		return cancels
	}()
	for _, cancel := range cancels {
		cancel(errRunStopped)
	}
}

func (r *deploymentRegistry) runTargetLocked(target WorkflowTarget) (*deploymentEntry, *revisionEntry, error) {
	deployment := r.deployments[target.DeploymentID]
	if deployment == nil {
		return nil, nil, errRevisionNotAssigned
	}
	if target.coordinates() != deployment.coordinates() {
		return nil, nil, errDeploymentCoordinatesMismatch
	}
	revision := deployment.revisions[target.RevisionID]
	if revision == nil {
		return nil, nil, errRevisionNotAssigned
	}
	return deployment, revision, nil
}

func (r *deploymentRegistry) releaseRun(target WorkflowTarget, taskID string, run *activeRun) {
	r.mu.Lock()
	defer r.mu.Unlock()
	deployment := r.deployments[target.DeploymentID]
	if deployment == nil {
		return
	}
	revision := deployment.revisions[target.RevisionID]
	if revision == nil || revision.runs[taskID] != run {
		return
	}
	delete(revision.runs, taskID)
	if revision.state == RevisionUnloading && len(revision.runs) == 0 && revision.quiesced != nil {
		close(revision.quiesced)
		revision.quiesced = nil
	}
}

// The tombstone outlives every request identity that could still name the run: a
// task that can no longer be admitted can no longer be cancelled either.
func (r *deploymentRegistry) rememberCancelLocked(key runKey, now time.Time) {
	r.sweepCancelsLocked(now)
	r.pendingCancels[key] = now.Add(cancelTombstoneTTL)
}

func (r *deploymentRegistry) consumeCancelLocked(key runKey, now time.Time) bool {
	r.sweepCancelsLocked(now)
	if _, ok := r.pendingCancels[key]; !ok {
		return false
	}
	delete(r.pendingCancels, key)
	return true
}

func (r *deploymentRegistry) sweepCancelsLocked(now time.Time) {
	for key, expiresAt := range r.pendingCancels {
		if !now.Before(expiresAt) {
			delete(r.pendingCancels, key)
		}
	}
}

func runKeyOf(target WorkflowTarget, taskID string) runKey {
	return runKey{
		deploymentID: target.DeploymentID,
		revisionID:   target.RevisionID,
		taskID:       taskID,
	}
}

func (r *deploymentRegistry) TotalInflight() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	total := 0
	for _, deployment := range r.deployments {
		for _, revision := range deployment.revisions {
			total += len(revision.runs)
		}
	}
	return total
}
