package stats

import (
	"context"
	"log/slog"
	"time"

	rg "github.com/langgenius/dify-enterprise/pkg/resource-group"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/enforcement"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/membership"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/quota"
)

// Tracker is the subset of *runtime.Tracker used by stats.
// Exported for wire binding: wire.Bind(new(stats.Tracker), new(*runtime.Tracker)).
type Tracker interface {
	CurrentRPMAll(ctx context.Context, groupID string, now time.Time) (map[string]int64, error)
	CurrentConcurrencyAll(ctx context.Context, groupID string, now time.Time) (map[string]int64, error)
}

type Usecase interface {
	// ListStats returns summary stats for multiple groups. PG-only — no Redis calls.
	ListStats(ctx context.Context, groups []*rg.ResourceGroup) (map[string]*GroupSummary, error)
	// AppStats returns per-app stats for a group, joining Redis and PG data.
	// An optional selector pushes workspace/name filters to the DB layer.
	AppStats(ctx context.Context, groupID string, s *membership.Selector) ([]*AppStat, error)
}

type usecase struct {
	tracker        Tracker
	membershipRepo membership.Repo
	quotaRepo      quota.Repo
	logger         *slog.Logger
}

func NewUsecase(tracker Tracker, membershipRepo membership.Repo, quotaRepo quota.Repo, logger *slog.Logger) Usecase {
	if logger == nil {
		logger = slog.Default()
	}
	return &usecase{tracker: tracker, membershipRepo: membershipRepo, quotaRepo: quotaRepo, logger: logger}
}

func (uc *usecase) ListStats(ctx context.Context, groups []*rg.ResourceGroup) (map[string]*GroupSummary, error) {
	if len(groups) == 0 {
		return map[string]*GroupSummary{}, nil
	}
	groupIDs := make([]string, len(groups))
	for i, g := range groups {
		groupIDs[i] = g.ID
	}
	tokenTotals, err := uc.quotaRepo.GetTotalsByGroupIDs(ctx, groupIDs)
	if err != nil {
		return nil, err
	}
	appCounts, err := uc.membershipRepo.CountByGroupIDs(ctx, groupIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*GroupSummary, len(groups))
	for _, g := range groups {
		out[g.ID] = &GroupSummary{
			TokenUsage: tokenTotals[g.ID],
			TokenQuota: g.TokenQuota,
			AppCount:   appCounts[g.ID],
			RPMStatus:  enforcement.DeriveLimitStatus(g.RPMLimit, g.RPMLimitReachedAt != nil),
			ConcStatus: enforcement.DeriveLimitStatus(g.ConcurrencyLimit, g.ConcurrencyLimitReachedAt != nil),
		}
	}
	return out, nil
}

func (uc *usecase) AppStats(ctx context.Context, groupID string, s *membership.Selector) ([]*AppStat, error) {
	apps, err := uc.membershipRepo.ListAllByGroupIDRaw(ctx, groupID, s)
	if err != nil {
		return nil, err
	}
	tokenUsages, err := uc.quotaRepo.GetByGroupID(ctx, groupID)
	if err != nil {
		return nil, err
	}
	tokenByApp := make(map[string]int64, len(tokenUsages))
	for _, tu := range tokenUsages {
		tokenByApp[tu.AppID] = tu.TokenCount
	}

	now := time.Now().UTC()
	rpmAll, err := uc.tracker.CurrentRPMAll(ctx, groupID, now)
	if err != nil {
		uc.logger.Warn("failed to read per-app rpm", "group_id", groupID, "error", err)
		rpmAll = map[string]int64{}
	}
	concAll, err := uc.tracker.CurrentConcurrencyAll(ctx, groupID, now)
	if err != nil {
		uc.logger.Warn("failed to read per-app concurrency", "group_id", groupID, "error", err)
		concAll = map[string]int64{}
	}

	out := make([]*AppStat, len(apps))
	for i, a := range apps {
		out[i] = &AppStat{
			AppID:         a.AppID,
			AppName:       a.AppName,
			WorkspaceID:   a.WorkspaceID,
			WorkspaceName: a.WorkspaceName,
			AppStatus:     a.AppStatus,
			TokenUsage:    tokenByApp[a.AppID],
			RPM:           rpmAll[a.AppID],
			Concurrency:   concAll[a.AppID],
		}
	}
	return out, nil
}
