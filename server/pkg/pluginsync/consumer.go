package pluginsync

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/util/scheduler"
	"github.com/redis/go-redis/v9"
)

type PluginCleanupHandler interface {
	UninstallAllPluginsForTenant(ctx context.Context, tenantID string) error
}

type PluginSyncWorker struct {
	redis                *redisutil.DifyRedis
	pluginInstallUsecase PluginCleanupHandler
	logger               *slog.Logger
	scheduler            *scheduler.Scheduler
}

func NewPluginSyncWorker(
	redis *redisutil.DifyRedis,
	pluginInstallUsecase PluginCleanupHandler,
	logger *slog.Logger,
) *PluginSyncWorker {
	return &PluginSyncWorker{
		redis:                redis,
		pluginInstallUsecase: pluginInstallUsecase,
		logger:               logger,
	}
}

func (w *PluginSyncWorker) Start(ctx context.Context) error {
	w.logger.Info("Starting plugin sync worker")

	cronSchedule, err := scheduler.ParseCronString("* * * * *")
	if err != nil {
		return err
	}

	w.scheduler = &scheduler.Scheduler{
		Name:             "PluginSyncWorker",
		DifyRedis:        w.redis,
		Logger:           w.logger,
		Schedule:         cronSchedule,
		OperationTimeout: DefaultProcessingTimeout,
		LockKey:          "enterprise:plugin:sync:worker:lock",
		Processor:        w.processQueue,
	}

	return w.scheduler.Start(ctx)
}

func (w *PluginSyncWorker) processQueue(ctx context.Context, _ time.Time) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			if err := w.processNextTask(ctx); err != nil {
				if err == redis.Nil {
					return nil
				}
				w.logger.Error("Error processing task", "error", err)
				time.Sleep(DefaultRetryDelay)
			}
		}
	}
}

func (w *PluginSyncWorker) processNextTask(ctx context.Context) error {
	taskJSON, err := w.redis.Client().RPopLPush(
		ctx,
		PluginSyncQueue,
		PluginSyncProcessing,
	).Result()
	if err != nil {
		return err
	}

	var task PluginSyncTask
	if err := json.Unmarshal([]byte(taskJSON), &task); err != nil {
		w.logger.Error("Failed to unmarshal task", "error", err, "task_json", taskJSON)
		w.redis.Client().LRem(ctx, PluginSyncProcessing, 1, taskJSON)
		return nil
	}

	w.logger.Info(
		"Processing plugin sync task",
		"task_id", task.TaskID,
		"workspace_id", task.WorkspaceID,
		"retry_count", task.RetryCount,
		"source", task.Source,
		"type", task.Type,
	)

	var processErr error

	switch task.Type {
	case TaskTypeUninstallFromWorkspace:
		processErr = w.processUninstallFromWorkspace(ctx, task.WorkspaceID)
	default:
		w.redis.Client().LRem(ctx, PluginSyncProcessing, 1, taskJSON)
		return ErrInvalidTaskType
	}

	removeFromProcessing := false

	if processErr != nil {
		w.logger.Error("Task processing failed", "task_id", task.TaskID, "workspace_id", task.WorkspaceID, "error", processErr)

		task.RetryCount++
		if task.RetryCount >= DefaultMaxRetries {
			w.logger.Warn("Task exceeded max retries, moving to DLQ", "task_id", task.TaskID, "workspace_id", task.WorkspaceID)
			updatedTask, err := json.Marshal(task)
			if err != nil {
				w.logger.Error("Failed to marshal task for DLQ", "task_id", task.TaskID, "error", err)
			} else if err := w.redis.Client().LPush(ctx, PluginSyncDLQ, updatedTask).Err(); err != nil {
				w.logger.Error("Failed to push task to DLQ", "task_id", task.TaskID, "error", err)
			} else {
				removeFromProcessing = true
			}
		} else {
			w.logger.Info("Requeuing task for retry", "task_id", task.TaskID, "retry_count", task.RetryCount)
			updatedTask, err := json.Marshal(task)
			if err != nil {
				w.logger.Error("Failed to marshal task for retry", "task_id", task.TaskID, "error", err)
			} else if err := w.redis.Client().LPush(ctx, PluginSyncQueue, updatedTask).Err(); err != nil {
				w.logger.Error("Failed to requeue task", "task_id", task.TaskID, "error", err)
			} else {
				removeFromProcessing = true
			}
		}
	} else {
		w.logger.Info("Task succeeded", "task_id", task.TaskID, "workspace_id", task.WorkspaceID, "type", task.Type)
		removeFromProcessing = true
	}

	if removeFromProcessing {
		w.redis.Client().LRem(ctx, PluginSyncProcessing, 1, taskJSON)
	}

	return nil
}

func (w *PluginSyncWorker) processUninstallFromWorkspace(ctx context.Context, workspaceID string) error {
	cleanupCtx, cancel := context.WithTimeout(ctx, DefaultProcessingTimeout)
	defer cancel()
	return w.pluginInstallUsecase.UninstallAllPluginsForTenant(cleanupCtx, workspaceID)
}

func (w *PluginSyncWorker) GetQueueMetrics(ctx context.Context) map[string]int64 {
	return GetQueueMetrics(ctx, w.redis)
}
