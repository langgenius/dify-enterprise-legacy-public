package runtime

import (
	"context"
	"log/slog"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/resource-group/group"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/invalidation"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/membership"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/quota"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/util/scheduler"
)

const (
	defaultWorkerTimeout  = 30 * time.Second
	metadataWorkerTimeout = 5 * time.Minute
)

type StateWorker struct {
	cfg            WorkerConfig
	redis          *redisutil.DifyRedis
	tracker        stateTracker
	groupRepo      group.Repo
	membershipRepo membership.Repo
	quotaRepo      quota.Repo
	invalidator    invalidation.Invalidator
	logger         *slog.Logger
	scheduler      *scheduler.Scheduler
	metaScheduler  *scheduler.Scheduler
}

type stateTracker interface {
	CurrentRPM(ctx context.Context, groupID string, now time.Time) (int64, error)
	CurrentConcurrency(ctx context.Context, groupID string, now time.Time) (int64, error)
}

func NewStateWorker(cfg WorkerConfig, redis *redisutil.DifyRedis, groupRepo group.Repo, membershipRepo membership.Repo, quotaRepo quota.Repo, logger *slog.Logger) *StateWorker {
	if logger == nil {
		logger = slog.Default()
	}
	var invalidator invalidation.Invalidator
	tracker := NewTracker(nil, nil, logger)
	if redis != nil {
		invalidator = invalidation.NewInvalidator(redis.Client(), logger)
		tracker = NewTracker(redis.Client(), nil, logger)
	}
	return &StateWorker{
		cfg:            cfg,
		redis:          redis,
		tracker:        tracker,
		groupRepo:      groupRepo,
		membershipRepo: membershipRepo,
		quotaRepo:      quotaRepo,
		invalidator:    invalidator,
		logger:         logger,
	}
}

func (w *StateWorker) Start(ctx context.Context) error {
	if !w.cfg.Enabled {
		w.logger.Info("resource group state worker disabled")
		return nil
	}
	stateSchedule, err := scheduler.ParseCronString(scheduler.DurationToCron(w.cfg.StateRefreshInterval))
	if err != nil {
		return err
	}
	w.scheduler = &scheduler.Scheduler{
		Name:             "ResourceGroupRuntimeStateWorker",
		DifyRedis:        w.redis,
		Logger:           w.logger,
		Schedule:         stateSchedule,
		OperationTimeout: defaultWorkerTimeout,
		LockKey:          "enterprise:resource-group:runtime-state:worker:lock",
		Processor:        w.process,
	}
	if err := w.scheduler.Start(ctx); err != nil {
		return err
	}

	metaSchedule, err := scheduler.ParseCronString(scheduler.DurationToCron(w.cfg.MetadataRefreshInterval))
	if err != nil {
		return err
	}
	w.metaScheduler = &scheduler.Scheduler{
		Name:             "ResourceGroupMetadataRefreshWorker",
		DifyRedis:        w.redis,
		Logger:           w.logger,
		Schedule:         metaSchedule,
		OperationTimeout: metadataWorkerTimeout,
		LockKey:          "enterprise:resource-group:metadata-refresh:worker:lock",
		Processor:        w.refreshMetadata,
	}
	return w.metaScheduler.Start(ctx)
}

func (w *StateWorker) process(ctx context.Context, t time.Time) error {
	groups, err := w.groupRepo.ListAll(ctx, "")
	if err != nil {
		return err
	}
	now := t.UTC()
	var lastErr error
	changedStateGroupIDs := make([]string, 0)
	for _, g := range groups {
		var rpmAt *time.Time
		var concurrencyAt *time.Time
		if g.Enabled && g.RPMLimit > 0 {
			rpm, rpmErr := w.tracker.CurrentRPM(ctx, g.ID, now)
			if rpmErr != nil {
				w.logger.Warn("failed to read resource-group rpm state", "group_id", g.ID, "error", rpmErr)
				lastErr = rpmErr
				rpmAt = g.RPMLimitReachedAt
			} else if rpm >= int64(g.RPMLimit) {
				if g.RPMLimitReachedAt != nil {
					rpmAt = g.RPMLimitReachedAt
				} else {
					rpmReachedAt := now
					rpmAt = &rpmReachedAt
				}
			}
		}
		if g.Enabled && g.ConcurrencyLimit > 0 {
			concurrency, concurrencyErr := w.tracker.CurrentConcurrency(ctx, g.ID, now)
			if concurrencyErr != nil {
				w.logger.Warn("failed to read resource-group concurrency state", "group_id", g.ID, "error", concurrencyErr)
				lastErr = concurrencyErr
				concurrencyAt = g.ConcurrencyLimitReachedAt
			} else if concurrency >= int64(g.ConcurrencyLimit) {
				if g.ConcurrencyLimitReachedAt != nil {
					concurrencyAt = g.ConcurrencyLimitReachedAt
				} else {
					concurrencyReachedAt := now
					concurrencyAt = &concurrencyReachedAt
				}
			}
		}
		if !sameTimePtr(g.RPMLimitReachedAt, rpmAt) || !sameTimePtr(g.ConcurrencyLimitReachedAt, concurrencyAt) {
			if updateErr := w.groupRepo.UpdateLimitReachedAt(ctx, g.ID, rpmAt, concurrencyAt, g.TokenLimitReachedAt); updateErr != nil {
				w.logger.Warn("failed to update resource-group reached timestamps", "group_id", g.ID, "error", updateErr)
				lastErr = updateErr
			} else {
				changedStateGroupIDs = append(changedStateGroupIDs, g.ID)
			}
		}
	}
	if len(changedStateGroupIDs) > 0 {
		w.invalidateResolveCacheForGroups(ctx, changedStateGroupIDs)
	}
	return lastErr
}

func (w *StateWorker) refreshMetadata(ctx context.Context, _ time.Time) error {
	groups, err := w.groupRepo.ListAll(ctx, "")
	if err != nil {
		return err
	}
	var lastErr error
	for _, g := range groups {
		if err := w.membershipRepo.RefreshCachedFields(ctx, g.ID); err != nil {
			w.logger.Warn("failed to refresh app metadata cache", "group_id", g.ID, "error", err)
			lastErr = err
		}
	}
	return lastErr
}

func (w *StateWorker) invalidateResolveCacheForGroups(ctx context.Context, groupIDs []string) {
	if w.invalidator == nil || len(groupIDs) == 0 {
		return
	}
	w.invalidator.InvalidateGroups(ctx, groupIDs)
}

func sameTimePtr(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}
