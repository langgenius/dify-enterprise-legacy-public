package biz

import (
	"context"
	"log/slog"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/util/scheduler"
)

const (
	accountFilterStagingCleanupLockKey  = "scheduler:account_filter_staging_cleanup"
	defaultStagingCleanupCronExpression = "*/10 * * * *"
	defaultStagingCleanupTimeout        = 30 * time.Second
)

type AccountFilterStagingCleanupUsecase struct {
	difyClient data.DifyClient
	difyRedis  *redisutil.DifyRedis
	logger     *slog.Logger
}

func NewAccountFilterStagingCleanupUsecase(
	difyClient data.DifyClient,
	difyRedis *redisutil.DifyRedis,
	logger *slog.Logger,
) *AccountFilterStagingCleanupUsecase {
	return &AccountFilterStagingCleanupUsecase{
		difyClient: difyClient,
		difyRedis:  difyRedis,
		logger:     logger,
	}
}

func (uc *AccountFilterStagingCleanupUsecase) Run(ctx context.Context) error {
	cronSchedule, err := scheduler.ParseCronString(defaultStagingCleanupCronExpression)
	if err != nil {
		return err
	}

	job := &scheduler.Scheduler{
		Name:             "AccountFilterStagingCleanup",
		DifyRedis:        uc.difyRedis,
		Logger:           uc.logger,
		Schedule:         cronSchedule,
		OperationTimeout: defaultStagingCleanupTimeout,
		LockKey:          accountFilterStagingCleanupLockKey,
		Processor:        uc.cleanupExpiredRows,
	}
	if err := job.Start(ctx); err != nil {
		return err
	}
	return nil
}

func (uc *AccountFilterStagingCleanupUsecase) cleanupExpiredRows(ctx context.Context, now time.Time) error {
	batchSize := data.DefaultStagingCleanupBatchSize

	deleted, err := data.CleanupExpiredAccountFilterStaging(
		ctx,
		(*dify_ent.Client)(uc.difyClient),
		now.UTC(),
		batchSize,
		data.DefaultStagingCleanupMaxBatches,
	)
	if err != nil {
		return err
	}
	uc.logger.Info("account filter staging cleanup completed", "deleted_rows", deleted, "batch_size", batchSize)
	return nil
}
