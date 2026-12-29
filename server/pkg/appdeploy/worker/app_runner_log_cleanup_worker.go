package worker

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	cron "github.com/robfig/cron/v3"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/util/scheduler"
)

const (
	appRunnerLogCleanupLockKey          = "enterprise:appdeploy:app-runner-log-cleanup:lock"
	appRunnerLogCleanupLeaseCallTimeout = 5 * time.Second
)

type AppRunnerLogCleanupWorker struct {
	cleanup  func(context.Context, time.Time) (int, error)
	leases   biz.LeaseProvider
	schedule cron.Schedule
	timeout  time.Duration
	logger   *slog.Logger

	*loop
}

func NewAppRunnerLogCleanupWorker(
	retention *biz.AppRunnerLogRetentionUsecase,
	leases biz.LeaseProvider,
	serverConfig *conf.Server,
	logger *slog.Logger,
) (*AppRunnerLogCleanupWorker, error) {
	if retention == nil {
		return nil, fmt.Errorf("app runner log retention usecase is required")
	}
	if leases == nil {
		return nil, biz.ErrLeaseProviderRequired
	}
	if serverConfig == nil || serverConfig.GetAppRunnerLog() == nil {
		return nil, fmt.Errorf("app runner log configuration is required")
	}
	config := serverConfig.GetAppRunnerLog()
	schedule, err := scheduler.ParseCronString(config.GetCleanupCron())
	if err != nil {
		return nil, fmt.Errorf("parse app runner log cleanup cron: %w", err)
	}
	timeout := config.GetCleanupTimeout().AsDuration()
	if timeout <= 0 {
		return nil, fmt.Errorf("app runner log cleanup timeout must be positive")
	}
	w := &AppRunnerLogCleanupWorker{
		cleanup:  retention.PurgeExpired,
		leases:   leases,
		schedule: schedule,
		timeout:  timeout,
		logger:   logger,
	}
	w.loop = newLoop(w.runLoop)
	return w, nil
}

func (w *AppRunnerLogCleanupWorker) runLoop(ctx context.Context) {
	defer func() {
		if recovered := recover(); recovered != nil {
			w.logger.Error("app runner log cleanup loop panic recovered",
				"panic", recovered,
				"stack", string(debug.Stack()))
		}
	}()
	for {
		next := w.schedule.Next(time.Now().UTC())
		timer := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case runAt := <-timer.C:
			w.runTick(ctx, runAt.UTC())
		}
	}
}

func (w *AppRunnerLogCleanupWorker) runTick(ctx context.Context, runAt time.Time) {
	defer func() {
		if recovered := recover(); recovered != nil {
			w.logger.Error("app runner log cleanup tick panic recovered",
				"panic", recovered,
				"stack", string(debug.Stack()))
		}
	}()

	lease, acquired, err := w.leases.TryAcquire(ctx, appRunnerLogCleanupLockKey, w.timeout)
	if err != nil {
		w.logger.ErrorContext(ctx, "app runner log cleanup lease acquisition failed", "error", err)
		return
	}
	if !acquired {
		w.logger.InfoContext(ctx, "app runner log cleanup skipped because another replica holds the lease")
		return
	}
	defer func() {
		releaseContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), appRunnerLogCleanupLeaseCallTimeout)
		defer cancel()
		if err := lease.Release(releaseContext); err != nil {
			w.logger.Error("app runner log cleanup lease release failed", "error", err)
		}
	}()

	operationContext, cancel := context.WithTimeout(ctx, w.timeout)
	defer cancel()
	deleted, err := w.cleanup(operationContext, runAt)
	if err != nil {
		w.logger.ErrorContext(ctx, "app runner log cleanup failed", "error", err)
		return
	}
	if deleted > 0 {
		w.logger.InfoContext(ctx, "app runner log cleanup completed", "rows", deleted)
	}
}
