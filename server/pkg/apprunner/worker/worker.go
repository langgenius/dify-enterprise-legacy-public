package worker

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"sync/atomic"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

type workerLifecycle uint32

const (
	workerStarting workerLifecycle = iota
	workerRunning
	workerBackoff
	workerStopping
	workerStopped
)

const workerEventBuffer = 4

// worker is one pool slot: at most one python process, at most one run on it.
// Every field but observed is read and written on loop alone.
type worker struct {
	id   int
	pool *Pool

	lifecycle        workerLifecycle
	process          *workerProcess
	desiredRevisions map[string]LoadedRevision
	loadedRevisions  map[string]struct{}
	revisionOp       chan error
	runningJob       *job
	restartFailures  int
	restartTimer     *time.Timer
	owedEvents       int

	commands chan workerCommand
	events   chan workerEvent
	observed atomic.Uint32
}

type workerCommand interface {
	run(w *worker)
}

type workerEvent interface {
	apply(w *worker)
}

func newWorker(id int, pool *Pool) *worker {
	return &worker{
		id:               id,
		pool:             pool,
		desiredRevisions: make(map[string]LoadedRevision),
		loadedRevisions:  make(map[string]struct{}),
		commands:         make(chan workerCommand),
		events:           make(chan workerEvent, workerEventBuffer),
	}
}

// loop exclusively owns worker state. Off-loop work reports back as an event
// naming the process handle it was issued against; a stale handle is dropped.
func (w *worker) loop(ctx context.Context) {
	defer w.pool.workerWG.Done()
	defer w.shutdown()

	for {
		var (
			queue    <-chan *job
			commands <-chan workerCommand
			exited   <-chan error
			restart  <-chan time.Time
		)
		if w.process != nil {
			exited = w.process.exited
		}
		// A worker without a live process must not drain the shared queue: it would
		// out-consume its healthy siblings only to fail every job.
		if w.lifecycle == workerRunning && w.process != nil && w.runningJob == nil {
			queue = w.pool.queue
		}
		// A spawn owns the intent set until its replay finishes, and one revision
		// operation is in flight at a time; both make the worker stop accepting
		// commands rather than answer them out of order.
		if w.lifecycle != workerStarting && w.revisionOp == nil {
			commands = w.commands
		}
		if w.lifecycle == workerBackoff {
			restart = w.restartTimer.C
		}

		select {
		case <-ctx.Done():
			return
		case command := <-commands:
			command.run(w)
		case event := <-w.events:
			w.owedEvents--
			event.apply(w)
		case err := <-exited:
			w.retire("process_exit", fmt.Errorf("python worker reader exited: %w", err))
		case <-restart:
			w.beginSpawn(ctx)
		case job := <-queue:
			if w.pool.lifecycle.shuttingDown() {
				w.pool.failQueuedJob(job)
				continue
			}
			w.beginRun(job)
		}
	}
}

// shutdown stops the process before collecting the events its in-flight
// goroutines owe: a load or a run would otherwise hold shutdown open for its
// whole timeout.
func (w *worker) shutdown() {
	w.setLifecycle(workerStopping)
	if w.restartTimer != nil {
		w.restartTimer.Stop()
	}
	if w.process != nil {
		w.process.ipc.Stop()
		w.process = nil
	}
	for w.owedEvents > 0 {
		event := <-w.events
		w.owedEvents--
		if spawned, ok := event.(spawnCompleted); ok && spawned.process != nil {
			spawned.process.ipc.Stop()
		}
	}
	w.failRevisionOp(errPoolStopped)
	w.setLifecycle(workerStopped)
}

// fn runs off-loop and must not read or write worker fields.
func (w *worker) expectEvent(fn func() workerEvent) {
	w.owedEvents++
	w.pool.workerWG.Go(func() {
		w.events <- fn()
	})
}

func (w *worker) setLifecycle(lifecycle workerLifecycle) {
	w.lifecycle = lifecycle
	w.observed.Store(uint32(lifecycle))
}

func (w *worker) observedLifecycle() workerLifecycle {
	return workerLifecycle(w.observed.Load())
}

func (w *worker) owns(handle string) bool {
	return w.process != nil && w.process.handle == handle
}

func (w *worker) adopt(process *workerProcess, loaded map[string]struct{}) {
	w.process = process
	w.loadedRevisions = loaded
	w.restartFailures = 0
	w.setLifecycle(workerRunning)
}

// retire disposes the current process and schedules a replacement. Every revision
// IPC with an unknown result (timeout, EOF, transport) ends here: the python side
// may still apply it, so residency is unknown until a fresh process replays the intent set.
func (w *worker) retire(reason string, cause error) {
	process := w.process
	if process == nil {
		return
	}
	w.process = nil
	clear(w.loadedRevisions)
	w.failRevisionOp(cause)
	process.ipc.Stop()
	if w.pool.lifecycle.shuttingDown() {
		w.setLifecycle(workerStopping)
		return
	}
	w.pool.metrics.RecordRestart(context.Background(), reason)
	w.pool.cfg.Logger.Warn("apprunner worker process retired",
		"worker_id", w.id, "reason", reason, "error", cause)
	w.enterBackoff()
}

func (w *worker) enterBackoff() {
	restartAt := time.Now().UTC().Add(jitteredRestartDelay(w.restartFailures))
	w.restartFailures++
	delay := time.Until(restartAt)
	if w.restartTimer == nil {
		w.restartTimer = time.NewTimer(delay)
	} else {
		w.restartTimer.Stop()
		w.restartTimer.Reset(delay)
	}
	w.setLifecycle(workerBackoff)
}

func (w *worker) beginSpawn(ctx context.Context) {
	w.setLifecycle(workerStarting)
	desired := slices.Collect(maps.Values(w.desiredRevisions))
	workerID := w.id
	w.expectEvent(func() workerEvent { return w.pool.spawnProcess(ctx, workerID, desired) })
}

func (w *worker) beginRun(job *job) {
	loadedRevision := w.servableRevision(job.task.RevisionID)
	process := w.process
	workerID := w.id
	w.runningJob = job
	w.expectEvent(func() workerEvent {
		return runCompleted{
			handle:        process.handle,
			job:           job,
			restartReason: w.pool.execute(workerID, process, loadedRevision, job),
		}
	})
}

func (w *worker) servableRevision(revisionID string) *LoadedRevision {
	if _, loaded := w.loadedRevisions[revisionID]; !loaded {
		return nil
	}
	loadedRevision, ok := w.desiredRevisions[revisionID]
	if !ok {
		return nil
	}
	return &loadedRevision
}

func (w *worker) beginRevisionOp(reply chan error, call func(process *workerProcess) workerEvent) {
	process := w.process
	w.revisionOp = reply
	w.expectEvent(func() workerEvent { return call(process) })
}

func (w *worker) finishRevisionOp(err error) {
	if reply := w.takeRevisionOp(); reply != nil {
		reply <- err
	}
}

func (w *worker) takeRevisionOp() chan error {
	reply := w.revisionOp
	w.revisionOp = nil
	return reply
}

func (w *worker) failRevisionOp(cause error) {
	if w.revisionOp == nil {
		return
	}
	w.finishRevisionOp(NewLoadFailure(appdeploy.PreparationFailureRuntimeUnavailable, cause))
}

type loadCommand struct {
	loadedRevision LoadedRevision
	reply          chan error
}

func (c loadCommand) run(w *worker) {
	// Recorded before the IPC so a worker that dies mid-load still replays the
	// revision when it comes back.
	w.desiredRevisions[c.loadedRevision.RevisionID] = c.loadedRevision
	if w.process == nil {
		c.reply <- NewLoadFailure(appdeploy.PreparationFailureRuntimeUnavailable,
			errors.New("worker is not running: worker process is restarting"))
		return
	}
	loadedRevision := c.loadedRevision
	w.beginRevisionOp(c.reply, func(process *workerProcess) workerEvent {
		loadCtx, cancel := context.WithTimeout(w.pool.lifecycle.context(), w.pool.cfg.StartupTimeout)
		defer cancel()
		return loadCompleted{
			handle:     process.handle,
			revisionID: loadedRevision.RevisionID,
			err:        process.ipc.LoadRevision(loadCtx, loadedRevision),
		}
	})
}

type loadCompleted struct {
	handle     string
	revisionID string
	err        error
}

func (e loadCompleted) apply(w *worker) {
	if !w.owns(e.handle) {
		return
	}
	err := e.err
	if err == nil {
		w.loadedRevisions[e.revisionID] = struct{}{}
		w.finishRevisionOp(nil)
		return
	}
	if _, ok := LoadFailureKindOf(err); !ok &&
		!errors.Is(err, context.Canceled) &&
		!errors.Is(err, context.DeadlineExceeded) {
		err = loadTransportFailure(err)
	}
	if condemnsRevision(err) {
		if loadedRevision, ok := w.desiredRevisions[e.revisionID]; ok {
			w.pool.reportRevisionRejection(newRevisionRejection(loadedRevision, err))
		}
		delete(w.desiredRevisions, e.revisionID)
		w.finishRevisionOp(err)
		return
	}
	// The process is retired before the caller hears about the failure, so a retry
	// can never land on the process that just proved unusable.
	reply := w.takeRevisionOp()
	w.retire("load_failed", fmt.Errorf("load revision %s: %w", e.revisionID, e.err))
	if reply != nil {
		reply <- err
	}
}

type unloadCommand struct {
	revisionID string
	reply      chan error
}

func (c unloadCommand) run(w *worker) {
	delete(w.desiredRevisions, c.revisionID)
	if w.process == nil {
		c.reply <- nil
		return
	}
	revisionID := c.revisionID
	w.beginRevisionOp(c.reply, func(process *workerProcess) workerEvent {
		unloadCtx, cancel := context.WithTimeout(w.pool.lifecycle.context(), workerUnloadTimeout)
		defer cancel()
		return unloadCompleted{
			handle:     process.handle,
			revisionID: revisionID,
			err:        process.ipc.UnloadRevision(unloadCtx, revisionID),
		}
	})
}

type unloadCompleted struct {
	handle     string
	revisionID string
	err        error
}

func (e unloadCompleted) apply(w *worker) {
	if !w.owns(e.handle) {
		return
	}
	if e.err == nil {
		delete(w.loadedRevisions, e.revisionID)
		w.finishRevisionOp(nil)
		return
	}
	// A failed unload leaves the revision and its secrets resident; replacing the
	// process is the only purge, and it must precede telling the caller the revision is gone.
	w.pool.cfg.Logger.Warn("apprunner unload failed; replacing worker process",
		"worker_id", w.id, "revision_id", e.revisionID, "error", e.err)
	reply := w.takeRevisionOp()
	w.retire("unload_failed", fmt.Errorf("unload revision %s: %w", e.revisionID, e.err))
	if reply != nil {
		reply <- e.err
	}
}

type runCompleted struct {
	handle        string
	job           *job
	restartReason string
}

func (e runCompleted) apply(w *worker) {
	if w.runningJob == e.job {
		w.runningJob = nil
	}
	if e.restartReason == "" || !w.owns(e.handle) {
		return
	}
	w.retire(e.restartReason, fmt.Errorf("run task on worker %d failed: %s", w.id, e.restartReason))
}

type spawnCompleted struct {
	process  *workerProcess
	loaded   map[string]struct{}
	rejected []RevisionRejection
	err      error
}

func (e spawnCompleted) apply(w *worker) {
	for _, rejection := range e.rejected {
		delete(w.desiredRevisions, rejection.RevisionID)
		w.pool.reportRevisionRejection(rejection)
	}
	if e.err != nil {
		if w.pool.lifecycle.shuttingDown() {
			w.setLifecycle(workerStopping)
			return
		}
		w.pool.cfg.Logger.Error("restart apprunner python worker", "worker_id", w.id, "error", e.err)
		w.enterBackoff()
		return
	}
	w.adopt(e.process, e.loaded)
	w.pool.cfg.Logger.Info("restarted apprunner python worker",
		"worker_id", w.id, "loaded_revisions", len(e.loaded))
}

const (
	workerRestartInitialDelay = time.Second
	workerRestartMaxDelay     = 30 * time.Second
	restartJitter             = 0.2
)

func workerRestartDelay(attempt int) time.Duration {
	if attempt <= 0 {
		return workerRestartInitialDelay
	}
	if attempt >= 30 {
		return workerRestartMaxDelay
	}
	delay := workerRestartInitialDelay << attempt
	if delay <= 0 || delay > workerRestartMaxDelay {
		return workerRestartMaxDelay
	}
	return delay
}

func jitteredRestartDelay(attempt int) time.Duration {
	base := workerRestartDelay(attempt)
	jitter := 1 + (rand.Float64()*2-1)*restartJitter
	return time.Duration(float64(base) * jitter)
}
