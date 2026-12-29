package runtime

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	rg "github.com/langgenius/dify-enterprise/pkg/resource-group"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/group"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/invalidation"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/membership"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/quota"
)

type stubGroupRepo struct {
	groups            []*rg.ResourceGroup
	updateCalled      bool
	lastRPMAt         *time.Time
	lastConcurrencyAt *time.Time
	lastTokenAt       *time.Time
}

func (s *stubGroupRepo) Get(context.Context, string) (*rg.ResourceGroup, error) { return nil, nil }
func (s *stubGroupRepo) Create(context.Context, *rg.ResourceGroup) (*rg.ResourceGroup, error) {
	return nil, nil
}
func (s *stubGroupRepo) Update(context.Context, *rg.ResourceGroup) (*rg.ResourceGroup, error) {
	return nil, nil
}
func (s *stubGroupRepo) ReconcileTokenLimitReachedAt(context.Context, string) error { return nil }
func (s *stubGroupRepo) Delete(context.Context, string) error                       { return nil }
func (s *stubGroupRepo) List(context.Context, group.ListOption) ([]*rg.ResourceGroup, *group.Pagination, error) {
	return nil, nil, nil
}
func (s *stubGroupRepo) FindByName(context.Context, string) (*rg.ResourceGroup, error) {
	return nil, nil
}
func (s *stubGroupRepo) ListAll(context.Context, string) ([]*rg.ResourceGroup, error) {
	return s.groups, nil
}
func (s *stubGroupRepo) UpdateLimitReachedAt(_ context.Context, _ string, rpmAt, concurrencyAt, tokenAt *time.Time) error {
	s.updateCalled = true
	s.lastRPMAt = rpmAt
	s.lastConcurrencyAt = concurrencyAt
	s.lastTokenAt = tokenAt
	return nil
}
func (s *stubGroupRepo) GetByIDs(_ context.Context, _ []string) ([]*rg.ResourceGroup, error) {
	return nil, nil
}

type stubQuotaRepo struct{ totals map[string]int64 }

func (s *stubQuotaRepo) GetByGroupID(context.Context, string) ([]*rg.TokenUsage, error) {
	return nil, nil
}
func (s *stubQuotaRepo) UpsertDelta(context.Context, string, string, int64) error  { return nil }
func (s *stubQuotaRepo) DeleteByGroupID(context.Context, string) error             { return nil }
func (s *stubQuotaRepo) DeleteByGroupAndApp(context.Context, string, string) error { return nil }
func (s *stubQuotaRepo) ResetByGroupID(context.Context, string) error              { return nil }
func (s *stubQuotaRepo) GetTotalsByGroupIDs(context.Context, []string) (map[string]int64, error) {
	return s.totals, nil
}
func (s *stubQuotaRepo) GetTotalsByAppIDs(context.Context, string, []string) (map[string]int64, error) {
	return nil, nil
}

type stubTracker struct {
	rpmByGroup         map[string]int64
	concurrencyByGroup map[string]int64
}

func (s *stubTracker) CurrentRPM(_ context.Context, groupID string, _ time.Time) (int64, error) {
	return s.rpmByGroup[groupID], nil
}
func (s *stubTracker) CurrentConcurrency(_ context.Context, groupID string, _ time.Time) (int64, error) {
	return s.concurrencyByGroup[groupID], nil
}

type stubMembershipRepo struct {
	appsByGroup map[string][]*rg.ResourceGroupApp
}

func (s *stubMembershipRepo) Add(context.Context, string, []string) error           { return nil }
func (s *stubMembershipRepo) Restore(context.Context, []*rg.ResourceGroupApp) error { return nil }
func (s *stubMembershipRepo) Remove(context.Context, string, string) error          { return nil }
func (s *stubMembershipRepo) ListByGroupID(context.Context, string, membership.ListOption) ([]*rg.ResourceGroupApp, *membership.Pagination, error) {
	return nil, nil, nil
}
func (s *stubMembershipRepo) ListGroupIDsByAppID(context.Context, string) ([]string, error) {
	return nil, nil
}
func (s *stubMembershipRepo) ListByAppIDRaw(context.Context, string) ([]*rg.ResourceGroupApp, error) {
	return nil, nil
}
func (s *stubMembershipRepo) ListAll(context.Context) (map[string][]string, error) { return nil, nil }
func (s *stubMembershipRepo) DeleteByGroupID(context.Context, string) error        { return nil }
func (s *stubMembershipRepo) ListAllByGroupIDRaw(_ context.Context, groupID string, _ *membership.Selector) ([]*rg.ResourceGroupApp, error) {
	return s.appsByGroup[groupID], nil
}
func (s *stubMembershipRepo) CountByGroupIDs(context.Context, []string) (map[string]int64, error) {
	return nil, nil
}
func (s *stubMembershipRepo) UpdateCachedFields(context.Context, string, *rg.ResourceGroupApp) error {
	return nil
}
func (s *stubMembershipRepo) RefreshCachedFields(context.Context, string) error { return nil }
func (s *stubMembershipRepo) SearchAvailableApps(context.Context, string, string, string, int32, int32) ([]*rg.ResourceGroupApp, int64, error) {
	return nil, 0, nil
}

type recordingInvalidator struct{ groupIDs []string }

func (r *recordingInvalidator) InvalidateAppMemberships(context.Context, []string) {}

func (r *recordingInvalidator) InvalidateGroups(_ context.Context, groupIDs []string) {
	r.groupIDs = append(r.groupIDs, groupIDs...)
}

func TestStateWorkerProcessSkipsDBUpdateWhenReachedTimestampsUnchanged(t *testing.T) {
	now := time.Now().UTC()
	groupRepo := &stubGroupRepo{groups: []*rg.ResourceGroup{{
		ID:                  "group-1",
		Enabled:             true,
		TokenLimitReachedAt: &now,
	}}}
	worker := &StateWorker{
		tracker:        &stubTracker{},
		groupRepo:      groupRepo,
		membershipRepo: &stubMembershipRepo{appsByGroup: map[string][]*rg.ResourceGroupApp{"group-1": nil}},
		quotaRepo:      &stubQuotaRepo{totals: map[string]int64{"group-1": 100}},
		logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	err := worker.process(context.Background(), now)
	if err != nil {
		t.Fatalf("process() error = %v", err)
	}
	if groupRepo.updateCalled {
		t.Fatal("UpdateLimitReachedAt() called, want no DB update when timestamps unchanged")
	}
}

func TestStateWorkerProcessAggregatesAppRuntimeStateToGroupReachedState(t *testing.T) {
	now := time.Now().UTC()
	groupRepo := &stubGroupRepo{groups: []*rg.ResourceGroup{{
		ID:               "group-1",
		Enabled:          true,
		RPMLimit:         5,
		ConcurrencyLimit: 3,
	}}}
	worker := &StateWorker{
		tracker: &stubTracker{
			rpmByGroup:         map[string]int64{"group-1": 5},
			concurrencyByGroup: map[string]int64{"group-1": 3},
		},
		groupRepo:      groupRepo,
		membershipRepo: &stubMembershipRepo{},
		quotaRepo:      &stubQuotaRepo{totals: map[string]int64{}},
		logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	err := worker.process(context.Background(), now)
	if err != nil {
		t.Fatalf("process() error = %v", err)
	}
	if !groupRepo.updateCalled {
		t.Fatal("UpdateLimitReachedAt() not called, want group reached-state update")
	}
	if groupRepo.lastRPMAt == nil {
		t.Fatal("rpm reached timestamp = nil, want non-nil")
	}
	if groupRepo.lastConcurrencyAt == nil {
		t.Fatal("concurrency reached timestamp = nil, want non-nil")
	}
	if groupRepo.lastTokenAt != nil {
		t.Fatalf("token reached timestamp = %v, want unchanged nil", groupRepo.lastTokenAt)
	}
}

func TestStateWorkerProcessInvalidatesResolveCacheWhenRPMReachedChanges(t *testing.T) {
	now := time.Now().UTC()
	groupRepo := &stubGroupRepo{groups: []*rg.ResourceGroup{{
		ID:       "group-1",
		Enabled:  true,
		RPMLimit: 2,
	}}}
	membershipRepo := &stubMembershipRepo{appsByGroup: map[string][]*rg.ResourceGroupApp{
		"group-1": {{AppID: "app-1"}},
	}}
	invalidator := &recordingInvalidator{}
	worker := &StateWorker{
		tracker:        &stubTracker{rpmByGroup: map[string]int64{"group-1": 2}},
		groupRepo:      groupRepo,
		membershipRepo: membershipRepo,
		quotaRepo:      &stubQuotaRepo{totals: map[string]int64{}},
		invalidator:    invalidator,
		logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	err := worker.process(context.Background(), now)
	if err != nil {
		t.Fatalf("process() error = %v", err)
	}
	if len(invalidator.groupIDs) != 1 || invalidator.groupIDs[0] != "group-1" {
		t.Fatalf("InvalidateGroups() = %#v, want rpm-changed group id", invalidator.groupIDs)
	}
}

func TestStateWorkerProcessIgnoresTokenReachedStateChanges(t *testing.T) {
	now := time.Now().UTC()
	groupRepo := &stubGroupRepo{groups: []*rg.ResourceGroup{{
		ID:         "group-1",
		Enabled:    true,
		TokenQuota: 100,
	}}}
	quotaRepo := &stubQuotaRepo{totals: map[string]int64{"group-1": 100}}
	membershipRepo := &stubMembershipRepo{appsByGroup: map[string][]*rg.ResourceGroupApp{
		"group-1": {{AppID: "app-1"}, {AppID: "app-2"}, {AppID: "app-1"}},
	}}
	invalidator := &recordingInvalidator{}
	worker := &StateWorker{
		tracker:        &stubTracker{},
		groupRepo:      groupRepo,
		membershipRepo: membershipRepo,
		quotaRepo:      quotaRepo,
		invalidator:    invalidator,
		logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	err := worker.process(context.Background(), now)
	if err != nil {
		t.Fatalf("process() error = %v", err)
	}
	if groupRepo.updateCalled {
		t.Fatal("UpdateLimitReachedAt() called, want token reached-state ignored by runtime worker")
	}
	if len(invalidator.groupIDs) != 0 {
		t.Fatalf("InvalidateGroups() = %#v, want none for token-only state", invalidator.groupIDs)
	}
}

var (
	_ group.Repo               = (*stubGroupRepo)(nil)
	_ membership.Repo          = (*stubMembershipRepo)(nil)
	_ quota.Repo               = (*stubQuotaRepo)(nil)
	_ invalidation.Invalidator = (*recordingInvalidator)(nil)
)
