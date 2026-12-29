package worker

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

const (
	unfinishedRecoveryInterval = time.Minute
	runnerConvergenceInterval  = 30 * time.Minute
	// perEnvironmentConvergeTimeout keeps one stuck provisioner from holding the
	// single convergence goroutine past the environments queued behind it.
	perEnvironmentConvergeTimeout = 2 * time.Minute
)

// EnvironmentConvergenceWorker recovers unfinished environments and converges runners.
type EnvironmentConvergenceWorker struct {
	environments              *biz.EnvironmentQueryUsecase
	reconciler                *biz.EnvironmentReconciler
	destroyer                 *biz.EnvironmentDestroyer
	isolated                  *biz.IsolatedRunnerReconciler
	logger                    *slog.Logger
	recoveryInterval          time.Duration
	runnerConvergenceInterval time.Duration
	perEnvironmentTimeout     time.Duration

	mu      sync.Mutex
	pending map[uuid.UUID]struct{}
	wake    chan struct{}

	*loop
}

func NewEnvironmentConvergenceWorker(
	environments *biz.EnvironmentQueryUsecase,
	reconciler *biz.EnvironmentReconciler,
	destroyer *biz.EnvironmentDestroyer,
	isolated *biz.IsolatedRunnerReconciler,
	logger *slog.Logger,
) *EnvironmentConvergenceWorker {
	w := &EnvironmentConvergenceWorker{
		environments:              environments,
		reconciler:                reconciler,
		destroyer:                 destroyer,
		isolated:                  isolated,
		logger:                    logger,
		recoveryInterval:          unfinishedRecoveryInterval,
		runnerConvergenceInterval: runnerConvergenceInterval,
		perEnvironmentTimeout:     perEnvironmentConvergeTimeout,
		pending:                   make(map[uuid.UUID]struct{}),
		wake:                      make(chan struct{}, 1),
	}
	w.loop = newLoop(w.runLoop)
	return w
}

func (w *EnvironmentConvergenceWorker) RequestEnvironmentConverge(environmentID uuid.UUID) {
	if environmentID == uuid.Nil {
		return
	}
	w.mu.Lock()
	w.pending[environmentID] = struct{}{}
	w.mu.Unlock()
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *EnvironmentConvergenceWorker) takePending() []uuid.UUID {
	w.mu.Lock()
	batch := w.pending
	w.pending = make(map[uuid.UUID]struct{})
	w.mu.Unlock()
	return slices.Collect(maps.Keys(batch))
}

func (w *EnvironmentConvergenceWorker) convergePending(ctx context.Context) {
	for _, environmentID := range w.takePending() {
		w.safely(func() { w.convergeEnvironment(ctx, environmentID) })
	}
}

func (w *EnvironmentConvergenceWorker) runLoop(ctx context.Context) {
	recoveryTicker := time.NewTicker(w.recoveryInterval)
	defer recoveryTicker.Stop()
	runnerConvergenceTicker := time.NewTicker(w.runnerConvergenceInterval)
	defer runnerConvergenceTicker.Stop()

	w.recoverUnfinished(ctx)
	w.convergeRunners(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
			w.convergePending(ctx)
		case <-recoveryTicker.C:
			w.recoverUnfinished(ctx)
		case <-runnerConvergenceTicker.C:
			w.convergeRunners(ctx)
		}
	}
}

func (w *EnvironmentConvergenceWorker) recoverUnfinished(ctx context.Context) {
	w.safely(func() {
		if err := w.recoverUnfinishedEnvironments(ctx); err != nil {
			w.logger.WarnContext(ctx, "appdeploy unfinished environment recovery failed", "err", err)
		}
	})
}

// recoverUnfinishedEnvironments resumes pending and deleting environments after a
// crash. A failing environment is logged and does not stop recovery of the remainder.
func (w *EnvironmentConvergenceWorker) recoverUnfinishedEnvironments(ctx context.Context) error {
	unfinished, err := w.environments.ListUnfinished(ctx)
	if err != nil {
		return err
	}
	for _, env := range unfinished {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		envCtx, cancel := w.perEnvironment(ctx)
		err := w.recover(envCtx, env)
		cancel()
		if err != nil {
			w.logger.WarnContext(ctx, "appdeploy unfinished environment recovery failed",
				"environment_id", env.ID, "status", env.Status, "err", err)
		}
	}
	return nil
}

func (w *EnvironmentConvergenceWorker) recover(ctx context.Context, env *biz.Environment) error {
	switch env.Status {
	case appdeploy.EnvironmentStatusDeleting:
		return w.destroyer.Destroy(ctx, env.ID)
	case appdeploy.EnvironmentStatusPending:
		return w.reconciler.Reconcile(ctx, env.ID)
	default:
		return nil
	}
}

func (w *EnvironmentConvergenceWorker) convergeRunners(ctx context.Context) {
	w.safely(func() {
		if err := w.convergeReadyEnvironments(ctx); err != nil {
			w.logger.WarnContext(ctx, "appdeploy runner converge failed", "err", err)
		}
	})
}

func (w *EnvironmentConvergenceWorker) convergeReadyEnvironments(ctx context.Context) error {
	environmentIDs, err := w.environments.ListReadyEnvironmentIDs(ctx)
	if err != nil {
		return err
	}
	for _, environmentID := range environmentIDs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		w.convergeEnvironment(ctx, environmentID)
	}
	return nil
}

func (w *EnvironmentConvergenceWorker) convergeEnvironment(ctx context.Context, environmentID uuid.UUID) {
	// One budget covers the whole iteration, so a stuck reconcile cannot
	// hand the isolated pass a fresh allowance on top of its own.
	envCtx, cancel := w.perEnvironment(ctx)
	defer cancel()
	if err := w.reconciler.Reconcile(envCtx, environmentID); err != nil {
		w.logger.WarnContext(ctx, "appdeploy environment converge failed",
			"environment_id", environmentID, "err", err)
	}
	w.convergeIsolatedRunners(envCtx, environmentID)
}

func (w *EnvironmentConvergenceWorker) convergeIsolatedRunners(ctx context.Context, environmentID uuid.UUID) {
	envCtx, cancel := w.perEnvironment(ctx)
	defer cancel()
	if err := w.isolated.Reconcile(envCtx, environmentID); err != nil && !errors.Is(err, context.Canceled) {
		w.logger.WarnContext(ctx, "appdeploy isolated runner reconcile failed",
			"environment_id", environmentID, "err", err)
	}
}

func (w *EnvironmentConvergenceWorker) perEnvironment(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, w.perEnvironmentTimeout)
}

// safely keeps a panic in one sweep from terminating the long-lived worker.
func (w *EnvironmentConvergenceWorker) safely(run func()) {
	defer func() {
		if recovered := recover(); recovered != nil {
			w.logger.Error("appdeploy environment convergence panic recovered",
				"panic", recovered, "stack", string(debug.Stack()))
		}
	}()
	run()
}
