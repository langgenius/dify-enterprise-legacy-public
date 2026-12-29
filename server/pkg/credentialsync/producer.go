package credentialsync

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

func QueueWorkspaceSyncTask(ctx context.Context, redis *redisutil.DifyRedis, workspaceID, source string, logger *slog.Logger) error {
	return queueTask(ctx, redis, workspaceID, source, TaskTypeSyncToWorkspace, logger)
}

func QueueWorkspaceCleanupTask(ctx context.Context, redis *redisutil.DifyRedis, workspaceID, source string, logger *slog.Logger) error {
	return queueTask(ctx, redis, workspaceID, source, TaskTypeCleanupFromWorkspace, logger)
}

func queueTask(ctx context.Context, redis *redisutil.DifyRedis, workspaceID, source, taskType string, logger *slog.Logger) error {
	task := WorkspaceSyncTask{
		TaskID:      fmt.Sprintf("%d", time.Now().UnixNano()),
		WorkspaceID: workspaceID,
		RetryCount:  0,
		CreatedAt:   time.Now().UTC().Format(time.RFC3339),
		Source:      source,
		Type:        taskType,
	}

	taskJSON, err := json.Marshal(task)
	if err != nil {
		if logger != nil {
			logger.Error("Failed to marshal task", "workspace_id", workspaceID, "type", taskType, "error", err)
		}
		return err
	}

	if err := redis.Client().LPush(ctx, WorkspaceSyncQueue, taskJSON).Err(); err != nil {
		if logger != nil {
			logger.Error("Failed to queue task", "workspace_id", workspaceID, "type", taskType, "error", err)
		}
		return err
	}

	if logger != nil {
		logger.Info("Queued task", "workspace_id", workspaceID, "type", taskType, "source", source)
	}

	return nil
}

// GetQueueMetrics returns current queue statistics for monitoring
func GetQueueMetrics(ctx context.Context, redis *redisutil.DifyRedis) map[string]int64 {
	queueLen, _ := redis.Client().LLen(ctx, WorkspaceSyncQueue).Result()
	processingLen, _ := redis.Client().LLen(ctx, WorkspaceSyncProcessing).Result()
	dlqLen, _ := redis.Client().LLen(ctx, WorkspaceSyncDLQ).Result()

	return map[string]int64{
		"queue_length":      queueLen,
		"processing_length": processingLen,
		"dlq_length":        dlqLen,
	}
}
