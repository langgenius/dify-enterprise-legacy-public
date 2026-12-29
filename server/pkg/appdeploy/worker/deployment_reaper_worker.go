package worker

import (
	"context"
	"errors"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

const (
	reaperInterval         = time.Minute
	reaperStaleAfter       = 10 * time.Minute
	reaperBatchLimit       = 100
	reaperRecoveryLimit    = 1000
	reaperWorkerTimeout    = 2 * time.Minute
	reaperLeaseCallTimeout = 5 * time.Second
	reaperLockKey          = "enterprise:appdeploy:reaper:worker:lock"
)

var (
	errRecoveryMissing         = errors.New("reaper worker requires a deployment recovery")
	errRetirementReaperMissing = errors.New("reaper worker requires a retirement reaper")
	errReaperLeasesMissing     = errors.New("reaper worker requires a lease provider")
)

type reaperTickResult struct {
	retirements biz.RetirementReapResult
	recovery    biz.DeploymentRecoveryResult
}

type DeploymentReaperWorker struct {
	recoverDeployments func(context.Context, time.Time, time.Duration, int) (biz.DeploymentRecoveryResult, error)
	reapRetirements    func(context.Context, time.Time, int) (biz.RetirementReapResult, error)
	leases             biz.LeaseProvider
	logger             *slog.Logger
	interval           time.Duration
	timeout            time.Duration
	leaseTTL           time.Duration
	heartbeat          time.Duration

	*loop
}

func NewDeploymentReaperWorker(
	recovery *biz.DeploymentRecovery,
	retirements *biz.RetirementReaper,
	leases biz.LeaseProvider,
	logger *slog.Logger,
) (*DeploymentReaperWorker, error) {
	if recovery == nil {
		return nil, errRecoveryMissing
	}
	if retirements == nil {
		return nil, errRetirementReaperMissing
	}
	if leases == nil {
		return nil, errReaperLeasesMissing
	}
	w := &DeploymentReaperWorker{
		recoverDeployments: recovery.Run,
		reapRetirements:    retirements.Run,
		leases:             leases,
		logger:             logger,
		interval:           reaperInterval,
		timeout:            reaperWorkerTimeout,
		leaseTTL:           reaperWorkerTimeout,
		heartbeat:          reaperWorkerTimeout / 3,
	}
	w.loop = newLoop(w.runLoop)
	return w, nil
}

func (w *DeploymentReaperWorker) runLoop(ctx context.Context) {
	defer func() {
		if recovered := recover(); recovered != nil {
			w.logger.Error("appdeploy reaper loop panic recovered", "panic", recovered, "stack", string(debug.Stack()))
		}
	}()
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if ctx.Err() != nil {
				return
			}
			w.runTick(ctx)
		}
	}
}

func (w *DeploymentReaperWorker) runTick(ctx context.Context) {
	defer func() {
		if recovered := recover(); recovered != nil {
			w.logger.Error("appdeploy reaper tick panic recovered", "panic", recovered, "stack", string(debug.Stack()))
		}
	}()

	lease, acquired, err := w.leases.TryAcquire(ctx, reaperLockKey, w.leaseTTL)
	if err != nil {
		w.logger.WarnContext(ctx, "appdeploy reaper lease acquisition failed", "err", err)
		return
	}
	if !acquired {
		w.logger.DebugContext(ctx, "appdeploy reaper lease held by another replica")
		return
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), reaperLeaseCallTimeout)
		defer cancel()
		if err := lease.Release(releaseCtx); err != nil {
			w.logger.Warn("appdeploy reaper lease release failed", "err", err)
		}
	}()

	result, err, leaseErr := w.reapWithLease(ctx, lease)
	if leaseErr != nil {
		w.logger.WarnContext(ctx, "appdeploy reaper lease lost", "err", leaseErr)
		return
	}
	if err != nil {
		w.logger.WarnContext(ctx, "appdeploy reaper failed", "err", err)
	}
	recovery := result.recovery
	retirements := result.retirements
	if recovery.Recovered > 0 ||
		recovery.TimedOut > 0 ||
		recovery.Inconsistent > 0 ||
		recovery.Failed > 0 ||
		retirements.Pruned > 0 {
		w.logger.InfoContext(ctx, "appdeploy reaper completed deployment cleanup",
			"scanned", recovery.Scanned,
			"recovered", recovery.Recovered,
			"timed_out", recovery.TimedOut,
			"inconsistent", recovery.Inconsistent,
			"failed", recovery.Failed,
			"pruned_retirements", retirements.Pruned,
			"purged_deployments", retirements.PurgedDeployments)
	}
}

func (w *DeploymentReaperWorker) reap(ctx context.Context) (reaperTickResult, error) {
	now := time.Now().UTC()
	result := reaperTickResult{}
	var reapErr error
	retirements, err := w.reapRetirements(ctx, now, reaperBatchLimit)
	if err != nil {
		reapErr = errors.Join(reapErr, err)
	}
	result.retirements = retirements
	recovery, err := w.recoverDeployments(ctx, now, reaperStaleAfter, reaperRecoveryLimit)
	if err != nil {
		reapErr = errors.Join(reapErr, err)
	}
	result.recovery = recovery
	return result, reapErr
}

func (w *DeploymentReaperWorker) reapWithLease(ctx context.Context, lease biz.Lease) (reaperTickResult, error, error) {
	opCtx, cancelOperation := context.WithTimeout(ctx, w.timeout)
	heartbeatCtx, cancelHeartbeat := context.WithCancel(context.WithoutCancel(ctx))
	leaseLost := make(chan error, 1)
	heartbeatDone := make(chan struct{})
	go w.extendLease(heartbeatCtx, lease, cancelOperation, leaseLost, heartbeatDone)

	stopped := false
	stopHeartbeat := func() {
		if stopped {
			return
		}
		cancelOperation()
		cancelHeartbeat()
		<-heartbeatDone
		stopped = true
	}
	defer stopHeartbeat()

	result, err := w.reap(opCtx)
	stopHeartbeat()
	select {
	case leaseErr := <-leaseLost:
		return reaperTickResult{}, nil, leaseErr
	default:
	}
	return result, err, nil
}

func (w *DeploymentReaperWorker) extendLease(
	ctx context.Context,
	lease biz.Lease,
	cancelOperation context.CancelFunc,
	leaseLost chan<- error,
	done chan<- struct{},
) {
	defer close(done)
	ticker := time.NewTicker(w.heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			extendCtx, cancel := context.WithTimeout(ctx, reaperLeaseCallTimeout)
			err := lease.Extend(extendCtx, w.leaseTTL)
			cancel()
			if err != nil {
				leaseLost <- err
				cancelOperation()
				return
			}
		}
	}
}
