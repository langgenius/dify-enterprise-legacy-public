package stats

import (
	"context"
	"testing"
	"time"

	rg "github.com/langgenius/dify-enterprise/pkg/resource-group"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/membership"
)

// --- stubs ---

type stubQuotaRepo struct {
	totals  map[string]int64
	byGroup []*rg.TokenUsage
}

func (s *stubQuotaRepo) GetTotalsByGroupIDs(_ context.Context, groupIDs []string) (map[string]int64, error) {
	out := make(map[string]int64)
	for _, id := range groupIDs {
		out[id] = s.totals[id]
	}
	return out, nil
}
func (s *stubQuotaRepo) GetByGroupID(_ context.Context, _ string) ([]*rg.TokenUsage, error) {
	return s.byGroup, nil
}
func (s *stubQuotaRepo) UpsertDelta(_ context.Context, _, _ string, _ int64) error { return nil }
func (s *stubQuotaRepo) DeleteByGroupID(_ context.Context, _ string) error          { return nil }
func (s *stubQuotaRepo) DeleteByGroupAndApp(_ context.Context, _, _ string) error   { return nil }
func (s *stubQuotaRepo) ResetByGroupID(_ context.Context, _ string) error           { return nil }
func (s *stubQuotaRepo) GetTotalsByAppIDs(_ context.Context, _ string, _ []string) (map[string]int64, error) {
	return nil, nil
}

type stubMembershipRepo struct {
	counts map[string]int64
	apps   []*rg.ResourceGroupApp
}

func (s *stubMembershipRepo) CountByGroupIDs(_ context.Context, groupIDs []string) (map[string]int64, error) {
	out := make(map[string]int64)
	for _, id := range groupIDs {
		out[id] = s.counts[id]
	}
	return out, nil
}
func (s *stubMembershipRepo) ListAllByGroupIDRaw(_ context.Context, _ string, _ *membership.Selector) ([]*rg.ResourceGroupApp, error) {
	return s.apps, nil
}
func (s *stubMembershipRepo) Add(_ context.Context, _ string, _ []string) error { return nil }
func (s *stubMembershipRepo) Restore(_ context.Context, _ []*rg.ResourceGroupApp) error { return nil }
func (s *stubMembershipRepo) Remove(_ context.Context, _, _ string) error { return nil }
func (s *stubMembershipRepo) ListByGroupID(_ context.Context, _ string, _ membership.ListOption) ([]*rg.ResourceGroupApp, *membership.Pagination, error) {
	return nil, nil, nil
}
func (s *stubMembershipRepo) ListGroupIDsByAppID(_ context.Context, _ string) ([]string, error) {
	return nil, nil
}
func (s *stubMembershipRepo) ListByAppIDRaw(_ context.Context, _ string) ([]*rg.ResourceGroupApp, error) {
	return nil, nil
}
func (s *stubMembershipRepo) ListAll(_ context.Context) (map[string][]string, error) { return nil, nil }
func (s *stubMembershipRepo) DeleteByGroupID(_ context.Context, _ string) error      { return nil }
func (s *stubMembershipRepo) UpdateCachedFields(_ context.Context, _ string, _ *rg.ResourceGroupApp) error {
	return nil
}
func (s *stubMembershipRepo) RefreshCachedFields(_ context.Context, _ string) error { return nil }
func (s *stubMembershipRepo) SearchAvailableApps(_ context.Context, _, _, _ string, _, _ int32) ([]*rg.ResourceGroupApp, int64, error) {
	return nil, 0, nil
}

type stubTracker struct {
	rpm  map[string]int64
	conc map[string]int64
}

func (s *stubTracker) CurrentRPMAll(_ context.Context, _ string, _ time.Time) (map[string]int64, error) {
	return s.rpm, nil
}
func (s *stubTracker) CurrentConcurrencyAll(_ context.Context, _ string, _ time.Time) (map[string]int64, error) {
	return s.conc, nil
}

// --- tests ---

func TestListStatsDerivesStatusFromReachedAt(t *testing.T) {
	now := time.Now()
	groups := []*rg.ResourceGroup{
		{ID: "g1", RPMLimit: 100, ConcurrencyLimit: 0, RPMLimitReachedAt: &now, TokenQuota: 1000},
		{ID: "g2", RPMLimit: 0, ConcurrencyLimit: 50, TokenQuota: 0},
	}
	uc := &usecase{
		quotaRepo:      &stubQuotaRepo{totals: map[string]int64{"g1": 500}},
		membershipRepo: &stubMembershipRepo{counts: map[string]int64{"g1": 3, "g2": 1}},
	}
	summaries, err := uc.ListStats(context.Background(), groups)
	if err != nil {
		t.Fatalf("ListStats error: %v", err)
	}
	if summaries["g1"].RPMStatus != v1.LimitStatus_LIMIT_STATUS_THROTTLED {
		t.Errorf("g1 RPMStatus = %q, want throttled", summaries["g1"].RPMStatus)
	}
	if summaries["g1"].ConcStatus != v1.LimitStatus_LIMIT_STATUS_NA {
		t.Errorf("g1 ConcStatus = %q, want na", summaries["g1"].ConcStatus)
	}
	if summaries["g2"].RPMStatus != v1.LimitStatus_LIMIT_STATUS_NA {
		t.Errorf("g2 RPMStatus = %q, want na", summaries["g2"].RPMStatus)
	}
	if summaries["g1"].TokenUsage != 500 {
		t.Errorf("g1 TokenUsage = %d, want 500", summaries["g1"].TokenUsage)
	}
	if summaries["g1"].AppCount != 3 {
		t.Errorf("g1 AppCount = %d, want 3", summaries["g1"].AppCount)
	}
}

func TestAppStatsJoinsRedisAndPGData(t *testing.T) {
	uc := &usecase{
		quotaRepo: &stubQuotaRepo{
			byGroup: []*rg.TokenUsage{
				{AppID: "app-1", TokenCount: 999},
				{AppID: "app-2", TokenCount: 42},
			},
		},
		membershipRepo: &stubMembershipRepo{
			apps: []*rg.ResourceGroupApp{
				{AppID: "app-1", AppName: "Chat Bot", WorkspaceName: "Acme"},
				{AppID: "app-2", AppName: "Summary", WorkspaceName: "Beta"},
			},
		},
		tracker: &stubTracker{
			rpm:  map[string]int64{"app-1": 50, "app-2": 10},
			conc: map[string]int64{"app-1": 3},
		},
	}
	appStats, err := uc.AppStats(context.Background(), "group-1", nil)
	if err != nil {
		t.Fatalf("AppStats error: %v", err)
	}
	if len(appStats) != 2 {
		t.Fatalf("len(appStats) = %d, want 2", len(appStats))
	}
	byID := make(map[string]*AppStat)
	for _, s := range appStats {
		byID[s.AppID] = s
	}
	if byID["app-1"].RPM != 50 || byID["app-1"].Concurrency != 3 || byID["app-1"].TokenUsage != 999 {
		t.Errorf("app-1 stats mismatch: %+v", byID["app-1"])
	}
	if byID["app-2"].RPM != 10 || byID["app-2"].Concurrency != 0 || byID["app-2"].TokenUsage != 42 {
		t.Errorf("app-2 stats mismatch: %+v", byID["app-2"])
	}
}
