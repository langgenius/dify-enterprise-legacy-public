package membersync

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

func QueueMemberSyncTask(ctx context.Context, redis *redisutil.DifyRedis, workspaceID, memberID, source string, logger *slog.Logger) error {
	return queueTask(ctx, redis, workspaceID, memberID, source, TaskTypeSyncMemberDeletionFromWorkspace, logger)
}

func queueTask(ctx context.Context, redis *redisutil.DifyRedis, workspaceID, memberID, source, taskType string, logger *slog.Logger) error {
	task := MemberSyncTask{
		TaskID:      fmt.Sprintf("%d", time.Now().UnixNano()),
		WorkspaceID: workspaceID,
		MemberID:    memberID,
		RetryCount:  0,
		CreatedAt:   time.Now().UTC().Format(time.RFC3339),
		Source:      source,
		Type:        taskType,
	}

	taskJSON, err := json.Marshal(task)
	if err != nil {
		if logger != nil {
			logger.Error("Failed to marshal task", "workspace_id", workspaceID, "member_id", memberID, "type", taskType, "error", err)
		}
		return err
	}

	if err := redis.Client().LPush(ctx, MemberSyncQueue, taskJSON).Err(); err != nil {
		if logger != nil {
			logger.Error("Failed to queue task", "workspace_id", workspaceID, "member_id", memberID, "type", taskType, "error", err)
		}
		return err
	}

	if logger != nil {
		logger.Info("Queued task", "workspace_id", workspaceID, "member_id", memberID, "type", taskType, "source", source)
	}

	return nil
}

// GetQueueMetrics returns current queue statistics for monitoring
func GetQueueMetrics(ctx context.Context, redis *redisutil.DifyRedis) map[string]int64 {
	queueLen, _ := redis.Client().LLen(ctx, MemberSyncQueue).Result()
	processingLen, _ := redis.Client().LLen(ctx, MemberSyncProcessing).Result()
	dlqLen, _ := redis.Client().LLen(ctx, MemberSyncDLQ).Result()

	return map[string]int64{
		"queue_length":      queueLen,
		"processing_length": processingLen,
		"dlq_length":        dlqLen,
	}
}
