package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

const (
	tracerScope              = "github.com/langgenius/dify-enterprise/pkg/app-runner/worker"
	workerUnavailableMessage = "worker is unavailable"

	defaultStartupTimeout = 10 * time.Second
)

var (
	ErrQueueFull      = errors.New("worker queue full")
	errPoolStopped    = errors.New("worker pool stopped")
	errPoolNotStarted = errors.New("worker pool not started")
)

type Config struct {
	WorkerPoolSize        int32
	QueueSize             int32
	Logger                *slog.Logger
	PluginDaemon          string
	DifyFileAPI           string
	PythonBin             string
	ScriptPath            string
	AllowedScriptRoots    []string
	StartupTimeout        time.Duration
	CancelGrace           time.Duration
	WorkerExtraEnvs       []string
	SSRFProxy             appdeploy.SSRFProxy
	RuntimeSignalsEnabled bool
}

type Pool struct {
	cfg     Config
	queue   chan *job
	workers []*worker
	// The worker slice is built by the constructor and never changes; started
	// publishes it once every worker holds a process.
	started atomic.Bool
	factory workerFactory

	lifecycle       *poolLifecycle
	workerWG        sync.WaitGroup
	forkServerWG    sync.WaitGroup
	active          atomic.Int64
	drainMu         sync.Mutex
	metrics         WorkerMetricsSink
	telemetrySinkMu sync.RWMutex
	telemetrySink   BusinessTelemetrySink
	restartSem      chan struct{}
	// A rejection is a fact the controller must not miss: the map holds the
	// latest report per revision generation and survives an absent consumer,
	// while rejectionWake only signals, so reporting never blocks a worker loop.
	rejectionsMu  sync.Mutex
	rejections    map[revisionRejectionKey]RevisionRejection
	rejectionWake chan struct{}

	// forkServer is nil only when a test constructor supplies its own workerFactory.
	forkServer *forkServer
}

func NewPool(cfg Config) *Pool {
	var metrics WorkerMetricsSink = noopWorkerMetrics{}
	if cfg.RuntimeSignalsEnabled {
		metrics = newWorkerMetrics()
	}
	p := newPool(cfg, metrics)
	p.factory = forkedWorkerFactory{pool: p}
	p.forkServer = newForkServer(newForkServerConfig(p.cfg), &p.forkServerWG)
	return p
}

func newPool(cfg Config, metrics WorkerMetricsSink) *Pool {
	queueSize := int(cfg.QueueSize)
	if queueSize <= 0 {
		queueSize = 1
	}
	if metrics == nil {
		metrics = noopWorkerMetrics{}
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.StartupTimeout <= 0 {
		cfg.StartupTimeout = defaultStartupTimeout
	}
	p := &Pool{
		cfg:           cfg,
		queue:         make(chan *job, queueSize),
		lifecycle:     newPoolLifecycle(),
		metrics:       metrics,
		telemetrySink: noopBusinessTelemetrySink{},
		restartSem:    make(chan struct{}, restartConcurrency(int(cfg.WorkerPoolSize))),
		rejections:    make(map[revisionRejectionKey]RevisionRejection),
		rejectionWake: make(chan struct{}, 1),
	}
	p.workers = make([]*worker, 0, max(int(cfg.WorkerPoolSize), 0))
	for id := range int(cfg.WorkerPoolSize) {
		p.workers = append(p.workers, newWorker(id, p))
	}
	return p
}

const maxConcurrentRestarts = 2

func restartConcurrency(poolSize int) int {
	return max(min(poolSize/2, maxConcurrentRestarts), 1)
}

func (p *Pool) SetTelemetrySink(sink BusinessTelemetrySink) {
	p.telemetrySinkMu.Lock()
	defer p.telemetrySinkMu.Unlock()
	p.telemetrySink = sink
}

func (p *Pool) currentTelemetrySink() BusinessTelemetrySink {
	p.telemetrySinkMu.RLock()
	defer p.telemetrySinkMu.RUnlock()
	return p.telemetrySink
}

// publishedWorkers is empty until every worker has a process: a partial pool
// must never answer counts or take work.
func (p *Pool) publishedWorkers() []*worker {
	if !p.started.Load() {
		return nil
	}
	return p.workers
}

func (p *Pool) Start(ctx context.Context) error {
	poolCtx, ownsStartup, err := p.lifecycle.beginStart(ctx)
	if err != nil || !ownsStartup {
		return err
	}
	context.AfterFunc(poolCtx, p.requestStop)

	bootErr := p.startWorkers(ctx, poolCtx)
	ownsShutdown, startErr := p.lifecycle.completeStart(ctx, bootErr)
	if ownsShutdown {
		p.startShutdown()
	}
	return startErr
}

func (p *Pool) startWorkers(startCtx, poolCtx context.Context) error {
	if len(p.workers) == 0 {
		return fmt.Errorf("worker_pool_size must be > 0")
	}
	if err := validateWorkerConfig(p.cfg); err != nil {
		return err
	}
	if p.cfg.CancelGrace <= 0 {
		return fmt.Errorf("cancel_grace must be > 0")
	}
	if err := p.lifecycle.startupAbortError(startCtx); err != nil {
		return err
	}

	if p.forkServer != nil {
		if err := p.forkServer.start(poolCtx); err != nil {
			if abortErr := p.lifecycle.startupAbortError(startCtx); abortErr != nil {
				return abortErr
			}
			return fmt.Errorf("start fork-server: %w", err)
		}
	}

	// The loops start only once every worker has a process, so each inherits its
	// worker's state through the goroutine that created it and needs no lock.
	spawned := make([]*worker, 0, len(p.workers))
	for _, worker := range p.workers {
		process, err := p.factory.New(poolCtx, worker.id)
		if err != nil {
			if abortErr := p.lifecycle.startupAbortError(startCtx); abortErr != nil {
				err = abortErr
			}
			p.rollbackStart(spawned)
			return err
		}
		worker.adopt(process, make(map[string]struct{}))
		spawned = append(spawned, worker)
	}
	if err := p.lifecycle.startupAbortError(startCtx); err != nil {
		p.rollbackStart(spawned)
		return err
	}

	p.started.Store(true)
	if p.forkServer != nil {
		p.forkServer.startSupervisor(poolCtx)
	}
	for _, worker := range p.workers {
		p.workerWG.Add(1)
		go worker.loop(poolCtx)
	}
	return nil
}

func (p *Pool) rollbackStart(spawned []*worker) {
	for _, worker := range spawned {
		if worker.process != nil {
			worker.process.ipc.Stop()
			worker.process = nil
		}
		worker.setLifecycle(workerStopped)
	}
	if p.forkServer != nil {
		p.forkServer.rollbackStart()
	}
}

func (p *Pool) Stop() {
	if err := p.StopContext(context.Background()); err != nil {
		p.cfg.Logger.Warn("worker pool stop did not complete cleanly", "error", err)
	}
}

func (p *Pool) StopContext(ctx context.Context) error {
	p.requestStop()

	select {
	case <-p.lifecycle.stopDone:
		return nil
	case <-ctx.Done():
		select {
		case <-p.lifecycle.stopDone:
			return nil
		default:
			return ctx.Err()
		}
	}
}

func (p *Pool) requestStop() {
	if !p.lifecycle.requestStop() {
		return
	}
	p.startShutdown()
}

func (p *Pool) startShutdown() {
	p.failQueuedJobs()
	go p.finishStop()
}

// A worker terminates its process through the fork-server's control socket, so
// the worker loops must be done before the fork-server is torn down.
func (p *Pool) finishStop() {
	defer p.lifecycle.completeStop()

	p.lifecycle.waitForStartCompletion()
	p.workerWG.Wait()
	if p.forkServer != nil {
		p.forkServer.stop()
	}
	p.forkServerWG.Wait()
	p.failQueuedJobs()
}

func (p *Pool) failQueuedJobs() {
	p.drainMu.Lock()
	defer p.drainMu.Unlock()

	for {
		select {
		case job := <-p.queue:
			p.failQueuedJob(job)
		default:
			return
		}
	}
}

func (p *Pool) failQueuedJob(job *job) {
	p.failJob(job, "worker_manager_stopped", workerUnavailableMessage)
}

func (p *Pool) failJob(job *job, code, message string) {
	taskErr := taskExecutionError(job.task, code, message)
	job.finish(Outcome{Error: &taskErr})
	job.events.Close()
	close(job.outcome)
	job.cancel()
}

func (p *Pool) WorkerCount() int {
	return len(p.publishedWorkers())
}

func (p *Pool) WorkerCounts() (total int, running int) {
	workers := p.publishedWorkers()
	for _, worker := range workers {
		if worker.observedLifecycle() == workerRunning {
			running++
		}
	}
	return len(workers), running
}

func (p *Pool) RunningWorkerCount() int {
	_, running := p.WorkerCounts()
	return running
}

func (p *Pool) FailedWorkerCount() int {
	count := 0
	for _, worker := range p.publishedWorkers() {
		switch worker.observedLifecycle() {
		case workerStarting, workerBackoff:
			count++
		}
	}
	return count
}

func (p *Pool) ActiveTaskCount() int {
	return int(p.active.Load())
}

func (p *Pool) QueueDepth() int {
	return len(p.queue)
}

func (p *Pool) QueueCapacity() int {
	return cap(p.queue)
}

func (p *Pool) spawnProcess(ctx context.Context, workerID int, desired []LoadedRevision) spawnCompleted {
	select {
	case p.restartSem <- struct{}{}:
		defer func() { <-p.restartSem }()
	case <-ctx.Done():
		return spawnCompleted{err: ctx.Err()}
	}
	if p.lifecycle.shuttingDown() {
		return spawnCompleted{err: errPoolStopped}
	}

	process, err := p.factory.New(ctx, workerID)
	if err != nil {
		return spawnCompleted{err: err}
	}
	loaded := make(map[string]struct{}, len(desired))
	var rejected []RevisionRejection
	for _, loadedRevision := range desired {
		loadCtx, cancel := context.WithTimeout(ctx, p.cfg.StartupTimeout)
		err := process.ipc.LoadRevision(loadCtx, loadedRevision)
		cancel()
		switch {
		case err == nil:
			loaded[loadedRevision.RevisionID] = struct{}{}
		case condemnsRevision(err):
			p.cfg.Logger.Warn("evicted condemned revision on replay",
				"worker_id", workerID, "revision_id", loadedRevision.RevisionID, "error", err)
			rejected = append(rejected, newRevisionRejection(loadedRevision, err))
		default:
			process.ipc.Stop()
			return spawnCompleted{
				rejected: rejected,
				err:      fmt.Errorf("reload revision %s: %w", loadedRevision.RevisionID, err),
			}
		}
	}
	return spawnCompleted{process: process, loaded: loaded, rejected: rejected}
}
