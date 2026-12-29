package tokenquota

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/resourcegroupapp"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/resourcegrouptokenusage"
	groupuc "github.com/langgenius/dify-enterprise/pkg/resource-group/group"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/invalidation"
	quotauc "github.com/langgenius/dify-enterprise/pkg/resource-group/quota"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/pdata/pmetric"
)

const (
	metricName        = "dify.tokens.total"
	attrAppID         = "app_id"
	attrOperationType = "operation_type"
	skipOperationType = "node_execution" // avoid double-counting
)

type tokenQuotaExporter struct {
	cfg    *Config
	logger *slog.Logger

	mu               sync.Mutex
	buffer           map[tokenUsageKey]int64
	pendingAppBuffer map[uuid.UUID]int64
	membershipByApp  map[uuid.UUID][]uuid.UUID

	entClient        *enterprise_ent.Client
	groupRepo        groupuc.Repo
	quotaRepo        quotauc.Repo
	redisClient      interface{ Close() error }
	invalidator      invalidation.Invalidator
	stopCh           chan struct{}
	wg               sync.WaitGroup
	queryMemberships func(context.Context, map[uuid.UUID]int64) ([]*enterprise_ent.ResourceGroupApp, error)
	upsertTokenUsage func(context.Context, tokenUsageKey, int64) error
}

type tokenUsageKey struct {
	groupID uuid.UUID
	appID   uuid.UUID
}

func newTokenQuotaExporter(cfg *Config, logger *slog.Logger) *tokenQuotaExporter {
	return &tokenQuotaExporter{
		cfg:              cfg,
		logger:           logger,
		buffer:           make(map[tokenUsageKey]int64),
		pendingAppBuffer: make(map[uuid.UUID]int64),
		membershipByApp:  make(map[uuid.UUID][]uuid.UUID),
		stopCh:           make(chan struct{}),
	}
}

func (e *tokenQuotaExporter) start(_ context.Context, _ component.Host) error {
	if !e.cfg.Enabled {
		e.logger.Warn("token quota exporter disabled: RESOURCE_GROUP_ENABLED=false")
		return nil
	}

	ds, err := common.DataSourceFromEnv()
	if err != nil {
		return fmt.Errorf("token quota exporter: load DB config from env: %w", err)
	}
	client, err := data.NewEnterpriseClient(ds)
	if err != nil {
		return fmt.Errorf("token quota exporter: create enterprise client: %w", err)
	}
	e.entClient = (*enterprise_ent.Client)(client)
	e.groupRepo = groupuc.NewRepo(client, e.logger)
	e.quotaRepo = quotauc.NewRepo(client, e.logger)
	if e.cfg.RuntimeRedisDSN != "" {
		redisClient, err := redisutil.NewClientFromDSNAuto(e.cfg.RuntimeRedisDSN, false)
		if err != nil {
			return fmt.Errorf("token quota exporter: create runtime redis client: %w", err)
		}
		e.redisClient = redisClient
		e.invalidator = invalidation.NewInvalidator(redisClient, e.logger)
	}

	interval := time.Duration(e.cfg.FlushIntervalSec) * time.Second
	if interval <= 0 {
		interval = 20 * time.Second
	}

	e.wg.Go(func() {
		e.flushLoop(interval)
	})

	e.logger.Info("token quota exporter started", "flush_interval", interval)
	return nil
}

func (e *tokenQuotaExporter) shutdown(ctx context.Context) error {
	close(e.stopCh)
	e.wg.Wait()

	// Final flush
	if e.entClient != nil {
		e.flush(ctx)
		e.entClient.Close()
	}
	if e.redisClient != nil {
		_ = e.redisClient.Close()
	}
	e.logger.Info("token quota exporter shut down")
	return nil
}

func (e *tokenQuotaExporter) pushMetrics(ctx context.Context, md pmetric.Metrics) error {
	if e.entClient == nil {
		return nil
	}
	appDeltas := make(map[uuid.UUID]int64)

	resourceMetrics := md.ResourceMetrics()
	for i := 0; i < resourceMetrics.Len(); i++ {
		rm := resourceMetrics.At(i)
		scopeMetrics := rm.ScopeMetrics()
		for j := 0; j < scopeMetrics.Len(); j++ {
			sm := scopeMetrics.At(j)
			metrics := sm.Metrics()
			for k := 0; k < metrics.Len(); k++ {
				metric := metrics.At(k)
				if metric.Name() != metricName {
					continue
				}
				if metric.Type() != pmetric.MetricTypeSum {
					continue
				}
				dataPoints := metric.Sum().DataPoints()
				for l := 0; l < dataPoints.Len(); l++ {
					dp := dataPoints.At(l)
					attrs := dp.Attributes()

					// Skip node_execution to avoid double-counting
					if opType, ok := attrs.Get(attrOperationType); ok {
						if opType.Str() == skipOperationType {
							continue
						}
					}

					appIDVal, ok := attrs.Get(attrAppID)
					if !ok {
						continue
					}
					appUID, err := uuid.Parse(appIDVal.Str())
					if err != nil {
						continue
					}

					delta := dp.IntValue()
					if delta <= 0 {
						continue
					}

					appDeltas[appUID] += delta
				}
			}
		}
	}
	if len(appDeltas) == 0 {
		return nil
	}
	e.mu.Lock()
	for appID, delta := range appDeltas {
		e.pendingAppBuffer[appID] += delta
	}
	e.mu.Unlock()
	e.snapshotPendingAppDeltas(ctx)
	return nil
}

func (e *tokenQuotaExporter) flushLoop(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-e.stopCh:
			return
		case <-ticker.C:
			e.flush(context.Background())
		}
	}
}

func (e *tokenQuotaExporter) flush(ctx context.Context) {
	e.snapshotPendingAppDeltas(ctx)

	e.mu.Lock()
	if len(e.buffer) == 0 {
		e.mu.Unlock()
		return
	}
	buf := e.buffer
	e.buffer = make(map[tokenUsageKey]int64, len(buf))
	e.mu.Unlock()

	flushed := 0
	changedGroupIDs := make(map[string]struct{})
	failed := make(map[tokenUsageKey]int64)
	for key, delta := range buf {
		if delta <= 0 {
			continue
		}
		err := e.upsertTokenDelta(ctx, key, delta)
		if err != nil {
			failed[key] += delta
			e.logger.Error("failed to upsert token usage",
				"group_id", key.groupID,
				"app_id", key.appID,
				"error", err,
			)
			continue
		}
		flushed++
		changedGroupIDs[key.groupID.String()] = struct{}{}
	}
	if len(failed) > 0 {
		e.mu.Lock()
		for key, delta := range failed {
			e.buffer[key] += delta
		}
		e.mu.Unlock()
	}
	if len(changedGroupIDs) > 0 && e.groupRepo != nil && e.quotaRepo != nil {
		e.syncTokenLimitReachedState(ctx, changedGroupIDs)
	}

	if flushed > 0 {
		e.logger.Info("flushed token usage", "count", flushed)
	}
}

func (e *tokenQuotaExporter) upsertTokenDelta(ctx context.Context, key tokenUsageKey, delta int64) error {
	if e.upsertTokenUsage != nil {
		return e.upsertTokenUsage(ctx, key, delta)
	}
	return e.entClient.ResourceGroupTokenUsage.Create().
		SetResourceGroupID(key.groupID).
		SetAppID(key.appID).
		SetTokenCount(delta).
		OnConflictColumns(
			resourcegrouptokenusage.FieldResourceGroupID,
			resourcegrouptokenusage.FieldAppID,
		).
		AddTokenCount(delta).
		Exec(ctx)
}

func (e *tokenQuotaExporter) queryCurrentMemberships(ctx context.Context, appDeltas map[uuid.UUID]int64) ([]*enterprise_ent.ResourceGroupApp, error) {
	if e.queryMemberships != nil {
		return e.queryMemberships(ctx, appDeltas)
	}
	appUUIDs := make([]uuid.UUID, 0, len(appDeltas))
	for appID := range appDeltas {
		appUUIDs = append(appUUIDs, appID)
	}
	rows, err := e.entClient.ResourceGroupApp.Query().
		Where(resourcegroupapp.AppIDIn(appUUIDs...)).
		All(ctx)
	if err != nil {
		e.logger.Error("failed to query app-group memberships for token attribution snapshot", "error", err)
		return nil, err
	}
	return rows, nil
}

func snapshotTokenUsage(rows []*enterprise_ent.ResourceGroupApp, appDeltas map[uuid.UUID]int64) (map[tokenUsageKey]int64, []uuid.UUID, map[uuid.UUID]struct{}, []uuid.UUID, map[uuid.UUID][]uuid.UUID) {
	buffered := make(map[tokenUsageKey]int64)
	resolvedAppIDs := make(map[uuid.UUID]struct{})
	currentMemberships := make(map[uuid.UUID][]uuid.UUID)
	for _, row := range rows {
		if row.AppStatus == int32(v1.AppStatus_APP_STATUS_DELETED) {
			continue
		}
		currentMemberships[row.AppID] = append(currentMemberships[row.AppID], row.ResourceGroupID)
	}
	ambiguousAppIDs := make([]uuid.UUID, 0)
	seenAmbiguous := make(map[uuid.UUID]struct{})
	unresolvedAppIDs := make([]uuid.UUID, 0)
	resolvedSnapshots := make(map[uuid.UUID][]uuid.UUID)
	for appID, delta := range appDeltas {
		if delta <= 0 {
			continue
		}
		groupIDs := currentMemberships[appID]
		if len(groupIDs) == 0 {
			unresolvedAppIDs = append(unresolvedAppIDs, appID)
			continue
		}
		resolvedAppIDs[appID] = struct{}{}
		resolvedSnapshots[appID] = append([]uuid.UUID(nil), groupIDs...)
		for _, groupID := range groupIDs {
			buffered[tokenUsageKey{groupID: groupID, appID: appID}] += delta
		}
		if len(groupIDs) > 1 {
			if _, seen := seenAmbiguous[appID]; !seen {
				ambiguousAppIDs = append(ambiguousAppIDs, appID)
				seenAmbiguous[appID] = struct{}{}
			}
		}
	}
	return buffered, ambiguousAppIDs, resolvedAppIDs, unresolvedAppIDs, resolvedSnapshots
}

func (e *tokenQuotaExporter) snapshotPendingAppDeltas(ctx context.Context) {
	e.mu.Lock()
	if len(e.pendingAppBuffer) == 0 {
		e.mu.Unlock()
		return
	}
	pending := make(map[uuid.UUID]int64, len(e.pendingAppBuffer))
	maps.Copy(pending, e.pendingAppBuffer)
	e.mu.Unlock()

	rows, err := e.queryCurrentMemberships(ctx, pending)
	if err != nil {
		return
	}
	buffered, ambiguousAppIDs, resolvedAppIDs, unresolvedAppIDs, resolvedSnapshots := snapshotTokenUsage(rows, pending)
	for _, appID := range ambiguousAppIDs {
		e.logger.Warn("token usage attribution may be ambiguous because app currently belongs to multiple resource groups", "app_id", appID)
	}
	for _, appID := range unresolvedAppIDs {
		e.logger.Warn("token usage attribution remains unresolved because no membership snapshot is available", "app_id", appID)
	}

	e.mu.Lock()
	for key, delta := range buffered {
		e.buffer[key] += delta
	}
	for appID, groupIDs := range resolvedSnapshots {
		e.membershipByApp[appID] = append([]uuid.UUID(nil), groupIDs...)
	}
	for _, appID := range unresolvedAppIDs {
		delete(e.membershipByApp, appID)
	}
	for appID := range resolvedAppIDs {
		current := e.pendingAppBuffer[appID]
		resolved := pending[appID]
		if current <= resolved {
			delete(e.pendingAppBuffer, appID)
			continue
		}
		e.pendingAppBuffer[appID] = current - resolved
	}
	e.mu.Unlock()
}

func (e *tokenQuotaExporter) syncTokenLimitReachedState(ctx context.Context, changedGroupIDs map[string]struct{}) {
	groupIDs := make([]string, 0, len(changedGroupIDs))
	for groupID := range changedGroupIDs {
		groupIDs = append(groupIDs, groupID)
	}
	totals, err := e.quotaRepo.GetTotalsByGroupIDs(ctx, groupIDs)
	if err != nil {
		e.logger.Error("failed to load token totals for reached-state sync", "error", err)
		return
	}
	groups, err := e.groupRepo.GetByIDs(ctx, groupIDs)
	if err != nil {
		e.logger.Error("failed to load resource groups for token reached-state sync", "error", err)
		return
	}
	now := time.Now().UTC()
	changedTokenStateGroupIDs := make([]string, 0, len(groups))
	for _, group := range groups {
		reached := group.Enabled && group.TokenQuota > 0 && totals[group.ID] >= group.TokenQuota
		tokenAt := group.TokenLimitReachedAt
		if reached && tokenAt == nil {
			t := now
			tokenAt = &t
		}
		if !reached {
			tokenAt = nil
		}
		if sameTimePtr(group.TokenLimitReachedAt, tokenAt) {
			continue
		}
		if err := e.groupRepo.UpdateLimitReachedAt(ctx, group.ID, group.RPMLimitReachedAt, group.ConcurrencyLimitReachedAt, tokenAt); err != nil {
			e.logger.Error("failed to update token reached-state timestamp", "group_id", group.ID, "error", err)
			continue
		}
		changedTokenStateGroupIDs = append(changedTokenStateGroupIDs, group.ID)
	}
	if len(changedTokenStateGroupIDs) > 0 {
		e.invalidateResolveCacheForGroups(ctx, changedTokenStateGroupIDs)
	}
}

func (e *tokenQuotaExporter) invalidateResolveCacheForGroups(ctx context.Context, groupIDs []string) {
	if e.invalidator == nil || len(groupIDs) == 0 {
		return
	}
	e.invalidator.InvalidateGroups(ctx, groupIDs)
}

func sameTimePtr(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}
