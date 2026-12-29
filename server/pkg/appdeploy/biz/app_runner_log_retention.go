package biz

import (
	"context"
	"fmt"
	"time"
)

const appRunnerLogCleanupBatchSize = 500

type AppRunnerLogRetention struct {
	days int
}

func NewAppRunnerLogRetention(days int) (AppRunnerLogRetention, error) {
	if days < 1 {
		return AppRunnerLogRetention{}, fmt.Errorf("appdeploy: app runner log retention days must be at least one")
	}
	return AppRunnerLogRetention{days: days}, nil
}

func (r AppRunnerLogRetention) Cutoff(now time.Time) time.Time {
	return now.UTC().AddDate(0, 0, -r.days)
}

type AppRunnerLogLookback struct {
	retention AppRunnerLogRetention
}

func NewAppRunnerLogLookback(retention AppRunnerLogRetention) AppRunnerLogLookback {
	return AppRunnerLogLookback{retention: retention}
}

func (l AppRunnerLogLookback) Start(now time.Time) time.Time {
	return l.retention.Cutoff(now)
}

func (l AppRunnerLogLookback) ClampSince(since, now time.Time) time.Time {
	if start := l.Start(now); since.Before(start) {
		return start
	}
	return since.UTC()
}

type AppRunnerLogRetentionRepo interface {
	// DeleteExpiredBatch deletes at most limit rows with created_at before cutoff.
	DeleteExpiredBatch(ctx context.Context, cutoff time.Time, limit int) (int, error)
}

type AppRunnerLogRetentionUsecase struct {
	repo      AppRunnerLogRetentionRepo
	retention AppRunnerLogRetention
}

func NewAppRunnerLogRetentionUsecase(
	repo AppRunnerLogRetentionRepo,
	retention AppRunnerLogRetention,
) *AppRunnerLogRetentionUsecase {
	return &AppRunnerLogRetentionUsecase{repo: repo, retention: retention}
}

func (uc *AppRunnerLogRetentionUsecase) PurgeExpired(ctx context.Context, now time.Time) (int, error) {
	cutoff := uc.retention.Cutoff(now)
	deletedTotal := 0
	for {
		deleted, err := uc.repo.DeleteExpiredBatch(ctx, cutoff, appRunnerLogCleanupBatchSize)
		if err != nil {
			return deletedTotal, fmt.Errorf("delete expired app runner logs: %w", err)
		}
		deletedTotal += deleted
		if deleted == 0 {
			return deletedTotal, nil
		}
	}
}
