package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	auditevents "github.com/langgenius/dify-enterprise/pkg/audit/events"
	"github.com/langgenius/dify-enterprise/pkg/util/mq"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/util/scheduler"
)

const (
	solidifyFetchBatchSize = 2000
)

func GetLogKeysByTimeRange(begin time.Time, end time.Time, ossPrefix string) ([]string, error) {
	begin = begin.UTC().Truncate(24 * time.Hour)
	end = end.UTC().Truncate(24 * time.Hour)
	if begin.After(end) {
		return nil, nil
	}

	var keys []string
	for t := begin; t.Before(end) || t.Equal(end); t = t.AddDate(0, 0, 1) {
		keys = append(keys, GetOSSKey(t.Format(OSSDateFormat), ossPrefix))
	}
	return keys, nil
}

func GetOSSKey(datetime string, prefix string) string {
	prefix = strings.TrimSuffix(prefix, "/")
	prefix = strings.TrimPrefix(prefix, "/")
	if prefix == "" {
		return fmt.Sprintf("audit-log-%s.json.zst", datetime)
	}
	return fmt.Sprintf("%s/audit-log-%s.json.zst", prefix, datetime)
}

func (uc *AuditLogUsecase) Run(ctx context.Context) error {
	// Implement the logic to perform audit log synchronization and solidification.

	client, err := redisutil.NewClientFromConf(uc.dataConf.GetRedis(), false)
	if err != nil {
		return err
	}
	redisMq := mq.NewRedisMQWithClient(client)

	// 1. Start shardedConsumer to listen for log entries
	uc.StartMqSync(ctx, redisMq)

	// 2. Start log solidifier — its scheduler lock runs on the primary
	// Redis (uc.difyRedis), not on the MQ broker. Earlier code built a
	// fresh client off the MQ DSN here, which coupled the OSS scheduler's
	// lock to the MQ instance — the same anti-pattern the plugin-manager
	// lock fix removed.
	schedule, err := scheduler.ParseCronString(uc.serverConf.Audit.OssSolidifyCron)
	if err != nil {
		return err
	}
	ossScheduler := &scheduler.Scheduler{
		Name:             "OSS Solidify Scheduler",
		DifyRedis:        uc.difyRedis,
		Logger:           uc.logger,
		Schedule:         schedule,
		OperationTimeout: uc.serverConf.Audit.OssSolidifyTimeout.AsDuration(),
		LockKey:          "audit:oss_solidify_lock",
		Processor:        uc.solidifyOSSData,
	}
	err = ossScheduler.Start(ctx)
	if err != nil {
		return err
	}
	return nil
}

func (uc *AuditLogUsecase) StartMqSync(ctx context.Context, redisMq *mq.RedisMQ) {
	// Implement the logic to sync audit logs from the message queue
	// This will involve consuming messages from the queue and processing them
	shardedConsumer := &mq.ShardedConsumer{
		MQ:            redisMq,
		ShardCount:    int(uc.serverConf.Audit.MqShardCount),
		Prefix:        auditevents.AuditMqKey,
		Threshold:     int(uc.serverConf.Audit.MqSyncThreshold),
		MaxWait:       uc.serverConf.Audit.MqSyncMaxWait.AsDuration(),
		CheckInterval: uc.serverConf.Audit.MqCheckInterval.AsDuration(),
		Handle:        uc.handleMQMessage,
	}

	shardedConsumer.Start()
}

func (uc *AuditLogUsecase) handleMQMessage(msg []byte) {
	// Convert the message to LogEntry
	var rawEntry *auditevents.AuditEntryV1
	err := json.Unmarshal(msg, &rawEntry)
	if err != nil {
		uc.logger.Error("failed to unmarshal message to AuditEntryV1", "error", err)
		return
	}
	logEntry, err := ConvertRawLogToLogEntry(rawEntry)
	if err != nil {
		uc.logger.Error("failed to convert raw log to LogEntry", "error", err)
		return
	}

	// Handle the log entry using dispenser
	uc.dispenser.Handle(logEntry)
}

// For solidifying OSS data
func (uc *AuditLogUsecase) solidifyOSSData(ctx context.Context, t time.Time) error {
	logSolidifyDelay := uc.serverConf.Audit.OssMigrationDelayDays
	if logSolidifyDelay < 0 {
		logSolidifyDelay = 0 // Ensure at least 1 day gap
		uc.logger.Warn("OSS solidify gap is less than 1 day, setting to 1 day")
	}
	logSolidifyGap := time.Duration(logSolidifyDelay+1) * 24 * time.Hour

	// 1. find gatekeeper time
	lastSolidifyTime, err := uc.sysRepo.GetOssGatekeeperTime(ctx)
	if err != nil {
		return err
	}
	uc.logger.Info("last solidified log operation", "time", lastSolidifyTime.UTC().String())

	// 2. Fetch new logs by date
	oldestLogTime, err := uc.auditLogRepo.GetOldestLogOperationTime(ctx)
	if err != nil {
		return err
	}
	if oldestLogTime.IsZero() {
		uc.logger.Info("no logs found in the database")
		return nil
	}

	until := t.Add(-logSolidifyGap).UTC().Truncate(24 * time.Hour)
	// iterate from the oldest log time to until, fetching logs for each day
	oldestLogTime = oldestLogTime.UTC().Truncate(24 * time.Hour)
	if oldestLogTime.After(until) {
		uc.logger.Info("no logs found in the database")
	}
	// ignore the until day for timezone issues
	for current := oldestLogTime; current.Before(until); current = current.Add(24 * time.Hour) {
		logs, err := uc.fetchLogsByDate(ctx, current)
		if err != nil {
			return fmt.Errorf("failed to fetch logs for date %s: %w", current.String(), err)
		}

		if len(logs) == 0 {
			// o.logger.Debugf("No logs found for date %s, skipping.", current.String())
			continue
		}
		logTimeStartsAt := logs[0].OperatedAt.UTC()
		logTimeEndsAt := logs[len(logs)-1].OperatedAt.UTC()

		uc.fillModelCredentialJobContexts(ctx, logs)

		// 3. upload logs to OSS
		_, err = uc.auditLogOSSRepo.Create(ctx, &AuditOSSMetadata{
			Rows: len(logs),
			From: logTimeStartsAt,
			To:   logTimeEndsAt,
		}, logs)
		if err != nil {
			return err
		}

		// 5. delete logs from db
		if err = uc.clearLogsByDate(ctx, current); err != nil {
			return fmt.Errorf("failed to clear logs for date %s: %w", current.String(), err)
		}

		// 4. update gatekeeper time
		if err := uc.sysRepo.SetOssGatekeeperTime(ctx, logTimeEndsAt.UTC()); err != nil {
			return fmt.Errorf("failed to update gatekeeper time: %w", err)
		}
	}
	return nil
}

func (uc *AuditLogUsecase) fetchLogsByDate(ctx context.Context, t time.Time) ([]*AuditLog, error) {
	start := t.Truncate(24 * time.Hour)
	end := start.Add(24 * time.Hour)

	selector := &AuditLogSelector{
		OperatedSince:  &start,
		OperatedBefore: &end,
	}

	var (
		offset   = 0
		pageSize = solidifyFetchBatchSize
		allLogs  = make([]*AuditLog, 0, pageSize)
	)

	for {
		chunk, err := uc.auditLogRepo.ListAsc(ctx, selector, offset, pageSize)
		if err != nil {
			return nil, err
		}
		if len(chunk) == 0 {
			break
		}
		allLogs = append(allLogs, chunk...)
		offset += len(chunk)
		if len(chunk) < pageSize {
			break
		}
	}

	return allLogs, nil
}

func (uc *AuditLogUsecase) clearLogsByDate(ctx context.Context, t time.Time) error {
	// Clear logs from the database for the specified date
	start := t.Truncate(24 * time.Hour)
	end := start.Add(24 * time.Hour)
	_, err := uc.auditLogRepo.Delete(ctx, &AuditLogSelector{
		OperatedSince:  &start,
		OperatedBefore: &end,
	})
	if err != nil {
		return fmt.Errorf("failed to delete logs for date %s: %w", t.String(), err)
	}
	return nil
}
