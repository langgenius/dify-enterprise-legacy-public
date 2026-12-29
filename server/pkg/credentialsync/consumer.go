package credentialsync

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/util/scheduler"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"github.com/redis/go-redis/v9"
)

type CredentialSyncHandler interface {
	SyncCredentialForNewWorkspace(ctx context.Context, workspaceID string) error
	DeleteAllCredentialForWorkspace(ctx context.Context, workspaceID string) error
}

type AllWorkspacePluginHandler interface {
	ReconcileWorkspace(ctx context.Context, workspaceID string) error
}

// WorkspaceSyncWorker processes credential sync tasks from a Redis queue
type WorkspaceSyncWorker struct {
	redis                       *redisutil.DifyRedis
	credentialTenantJoinUsecase CredentialSyncHandler
	allWorkspacePluginUsecase   AllWorkspacePluginHandler
	workspaceUsecase            *workspace.WorkspaceCommonUsecase
	logger                      *slog.Logger
	scheduler                   *scheduler.Scheduler
}

// NewWorkspaceSyncWorker creates a new WorkspaceSyncWorker
func NewWorkspaceSyncWorker(
	redis *redisutil.DifyRedis,
	credentialTenantJoinUsecase CredentialSyncHandler,
	allWorkspacePluginUsecase AllWorkspacePluginHandler,
	workspaceUsecase *workspace.WorkspaceCommonUsecase,
	logger *slog.Logger,
) *WorkspaceSyncWorker {
	return &WorkspaceSyncWorker{
		redis:                       redis,
		credentialTenantJoinUsecase: credentialTenantJoinUsecase,
		allWorkspacePluginUsecase:   allWorkspacePluginUsecase,
		workspaceUsecase:            workspaceUsecase,
		logger:                      logger,
	}
}

// Start begins consuming tasks from the Redis queue using the scheduler
func (w *WorkspaceSyncWorker) Start(ctx context.Context) error {
	w.logger.Info("Starting credential sync worker")

	cronSchedule, err := scheduler.ParseCronString("* * * * *")
	if err != nil {
		return err
	}

	w.scheduler = &scheduler.Scheduler{
		Name:             "CredentialSyncWorker",
		DifyRedis:        w.redis,
		Logger:           w.logger,
		Schedule:         cronSchedule,
		OperationTimeout: DefaultProcessingTimeout,
		LockKey:          "enterprise:credential:sync:worker:lock",
		Processor:        w.processQueue,
	}

	return w.scheduler.Start(ctx)
}

// processQueue processes all available tasks in the queue
func (w *WorkspaceSyncWorker) processQueue(ctx context.Context, _ time.Time) error {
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

func (w *WorkspaceSyncWorker) processNextTask(ctx context.Context) error {
	taskJSON, err := w.redis.Client().RPopLPush(
		ctx,
		WorkspaceSyncQueue,
		WorkspaceSyncProcessing,
	).Result()
	if err != nil {
		return err
	}

	var task WorkspaceSyncTask
	if err := json.Unmarshal([]byte(taskJSON), &task); err != nil {
		w.logger.Error("Failed to unmarshal task", "error", err, "task_json", taskJSON)
		// Remove malformed task from processing
		w.redis.Client().LRem(ctx, WorkspaceSyncProcessing, 1, taskJSON)
		return nil
	}

	w.logger.Info(
		"Processing credential sync task",
		"task_id", task.TaskID,
		"workspace_id", task.WorkspaceID,
		"retry_count", task.RetryCount,
		"source", task.Source,
		"type", task.Type,
	)

	var processErr error

	switch task.Type {
	case TaskTypeSyncToWorkspace, "":
		processErr = w.processSyncToWorkspace(ctx, task.WorkspaceID)
	case TaskTypeCleanupFromWorkspace:
		processErr = w.processCleanupFromWorkspace(ctx, task.WorkspaceID)
	default: // for backward compatibility
		processErr = w.processSyncToWorkspace(ctx, task.WorkspaceID)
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
			} else if err := w.redis.Client().LPush(ctx, WorkspaceSyncDLQ, updatedTask).Err(); err != nil {
				w.logger.Error("Failed to push task to DLQ", "task_id", task.TaskID, "error", err)
			} else {
				removeFromProcessing = true
			}
		} else {
			w.logger.Info("Requeuing task for retry", "task_id", task.TaskID, "retry_count", task.RetryCount)
			updatedTask, err := json.Marshal(task)
			if err != nil {
				w.logger.Error("Failed to marshal task for retry", "task_id", task.TaskID, "error", err)
			} else if err := w.redis.Client().LPush(ctx, WorkspaceSyncQueue, updatedTask).Err(); err != nil {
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
		w.redis.Client().LRem(ctx, WorkspaceSyncProcessing, 1, taskJSON)
	}

	return nil
}

func (w *WorkspaceSyncWorker) processSyncToWorkspace(ctx context.Context, workspaceID string) error {
	syncCtx, cancel := context.WithTimeout(ctx, DefaultProcessingTimeout)
	defer cancel()

	return errors.Join(
		w.credentialTenantJoinUsecase.SyncCredentialForNewWorkspace(syncCtx, workspaceID),
		w.allWorkspacePluginUsecase.ReconcileWorkspace(syncCtx, workspaceID),
	)
}

func (w *WorkspaceSyncWorker) processCleanupFromWorkspace(ctx context.Context, workspaceID string) error {
	cleanupCtx, cancel := context.WithTimeout(ctx, DefaultProcessingTimeout)
	defer cancel()

	// We clean up the workspace permissions here as well
	if err := w.deleteWorkspacePermission(ctx, workspaceID); err != nil {
		w.logger.Error("Failed to delete workspace permission", "workspace_id", workspaceID, "error", err)
		return err
	}

	return w.credentialTenantJoinUsecase.DeleteAllCredentialForWorkspace(cleanupCtx, workspaceID)
}

func (w *WorkspaceSyncWorker) deleteWorkspacePermission(ctx context.Context, workspaceID string) error {
	return w.workspaceUsecase.DeleteWorkspacePermission(ctx, workspaceID)
}

// GetQueueMetrics returns current queue statistics for monitoring
func (w *WorkspaceSyncWorker) GetQueueMetrics(ctx context.Context) map[string]int64 {
	return GetQueueMetrics(ctx, w.redis)
}
