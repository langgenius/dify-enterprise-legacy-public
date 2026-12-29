package membersync

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/util/scheduler"
	"github.com/redis/go-redis/v9"
)

type MemberSyncHandler interface {
	SyncMemberDeletionFromWorkspace(ctx context.Context, workspaceID string, memberID string) error
}

// MemberSyncWorker processes member sync tasks from a Redis queue
type MemberSyncWorker struct {
	redis             *redisutil.DifyRedis
	memberSyncHandler MemberSyncHandler
	logger            *slog.Logger
	scheduler         *scheduler.Scheduler
}

// NewWorkspaceSyncWorker creates a new WorkspaceSyncWorker
func NewWorkspaceSyncWorker(
	redis *redisutil.DifyRedis,
	memberSyncHandler MemberSyncHandler,
	logger *slog.Logger,
) *MemberSyncWorker {
	return &MemberSyncWorker{
		redis:             redis,
		memberSyncHandler: memberSyncHandler,
		logger:            logger,
	}
}

// Start begins consuming tasks from the Redis queue using the scheduler
func (w *MemberSyncWorker) Start(ctx context.Context) error {
	w.logger.Info("Starting member sync worker")

	cronSchedule, err := scheduler.ParseCronString("* * * * *")
	if err != nil {
		return err
	}

	w.scheduler = &scheduler.Scheduler{
		Name:             "MemberSyncWorker",
		DifyRedis:        w.redis,
		Logger:           w.logger,
		Schedule:         cronSchedule,
		OperationTimeout: DefaultProcessingTimeout,
		LockKey:          "enterprise:member:sync:worker:lock",
		Processor:        w.processQueue,
	}

	return w.scheduler.Start(ctx)
}

// processQueue processes all available tasks in the queue
func (w *MemberSyncWorker) processQueue(ctx context.Context, _ time.Time) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			if err := w.processNextTask(ctx); err != nil {
				if err == redis.Nil {
					// Queue is empty, done processing for this cycle
					return nil
				}
				w.logger.Error("Error processing task", "error", err)
				time.Sleep(DefaultRetryDelay)
			}
		}
	}
}

func (w *MemberSyncWorker) processNextTask(ctx context.Context) error {
	taskJSON, err := w.redis.Client().RPopLPush(
		ctx,
		MemberSyncQueue,
		MemberSyncProcessing,
	).Result()
	if err != nil {
		return err
	}

	var task MemberSyncTask
	if err := json.Unmarshal([]byte(taskJSON), &task); err != nil {
		w.logger.Error("Failed to unmarshal task", "error", err, "task_json", taskJSON)
		// Remove malformed task from processing
		w.redis.Client().LRem(ctx, MemberSyncProcessing, 1, taskJSON)
		return nil
	}

	w.logger.Info(
		"Processing member sync task",
		"task_id", task.TaskID,
		"workspace_id", task.WorkspaceID,
		"member_id", task.MemberID,
		"retry_count", task.RetryCount,
		"source", task.Source,
		"type", task.Type,
	)

	var processErr error

	switch task.Type {
	case TaskTypeSyncMemberDeletionFromWorkspace, "":
		processErr = w.processSyncMemberDeletionFromWorkspace(ctx, task.WorkspaceID, task.MemberID)
	default:
		processErr = ErrInvalidTaskType
		w.logger.Error("Invalid task type", "task_id", task.TaskID, "type", task.Type)
		w.redis.Client().LRem(ctx, MemberSyncProcessing, 1, taskJSON)
		return processErr
	}

	removeFromProcessing := false

	if processErr != nil {
		w.logger.Error("Task processing failed", "task_id", task.TaskID, "workspace_id", task.WorkspaceID, "member_id", task.MemberID, "error", processErr)

		task.RetryCount++
		if task.RetryCount >= DefaultMaxRetries {
			w.logger.Warn("Task exceeded max retries, moving to DLQ", "task_id", task.TaskID, "workspace_id", task.WorkspaceID)
			updatedTask, err := json.Marshal(task)
			if err != nil {
				w.logger.Error("Failed to marshal task for DLQ", "task_id", task.TaskID, "error", err)
			} else if err := w.redis.Client().LPush(ctx, MemberSyncDLQ, updatedTask).Err(); err != nil {
				w.logger.Error("Failed to push task to DLQ", "task_id", task.TaskID, "error", err)
			} else {
				removeFromProcessing = true
			}
		} else {
			w.logger.Info("Requeuing task for retry", "task_id", task.TaskID, "retry_count", task.RetryCount)
			updatedTask, err := json.Marshal(task)
			if err != nil {
				w.logger.Error("Failed to marshal task for retry", "task_id", task.TaskID, "error", err)
			} else if err := w.redis.Client().LPush(ctx, MemberSyncQueue, updatedTask).Err(); err != nil {
				w.logger.Error("Failed to requeue task", "task_id", task.TaskID, "error", err)
			} else {
				removeFromProcessing = true
			}
		}
	} else {
		w.logger.Info("Task succeeded", "task_id", task.TaskID, "workspace_id", task.WorkspaceID, "member_id", task.MemberID, "type", task.Type)
		removeFromProcessing = true
	}

	if removeFromProcessing {
		w.redis.Client().LRem(ctx, MemberSyncProcessing, 1, taskJSON)
	}

	return nil
}

func (w *MemberSyncWorker) processSyncMemberDeletionFromWorkspace(ctx context.Context, workspaceID string, memberID string) error {
	syncCtx, cancel := context.WithTimeout(ctx, DefaultProcessingTimeout)
	defer cancel()
	return w.memberSyncHandler.SyncMemberDeletionFromWorkspace(syncCtx, workspaceID, memberID)
}

// GetQueueMetrics returns current queue statistics for monitoring
func (w *MemberSyncWorker) GetQueueMetrics(ctx context.Context) map[string]int64 {
	return GetQueueMetrics(ctx, w.redis)
}
