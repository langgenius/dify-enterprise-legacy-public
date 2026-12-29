package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/app"
	rg "github.com/langgenius/dify-enterprise/pkg/resource-group"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/enforcement"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/group"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/membership"
	rgruntime "github.com/langgenius/dify-enterprise/pkg/resource-group/runtime"
	"github.com/redis/go-redis/v9"
)

// stubAppRepo implements app.AppRepo for InnerResolve tests; only token/code identity methods matter.
type stubAppRepo struct {
	tokenAppID string
	codeAppID  string
	tokenErr   error
	codeErr    error
}

func (s stubAppRepo) Get(context.Context, uuid.UUID, uuid.UUID) (*app.DifyApp, error) {
	return nil, nil
}
func (s stubAppRepo) GetNormalByID(context.Context, uuid.UUID) (*app.NormalApp, error) {
	return nil, app.ErrAppNotFound
}
func (s stubAppRepo) ListPublishedWorkflow(context.Context, string) ([]*app.DifyApp, error) {
	return nil, nil
}
func (s stubAppRepo) ListPublishedAgent(context.Context, string) ([]*app.DifyApp, error) {
	return nil, nil
}
func (s stubAppRepo) ListNormalByIDs(context.Context, []string, string, string) ([]*app.DifyApp, error) {
	return nil, nil
}
func (s stubAppRepo) GetAppCodeByID(context.Context, string) (string, error)      { return "", nil }
func (s stubAppRepo) GetAppIDByCode(context.Context, string) (string, error)      { return "", nil }
func (s stubAppRepo) GetAppByCode(context.Context, string) (*app.Site, error)     { return nil, nil }
func (s stubAppRepo) IsWebAppReadyForVisit(context.Context, string) (bool, error) { return false, nil }

func (s stubAppRepo) GetAppIDByToken(_ context.Context, _ string) (string, error) {
	return s.tokenAppID, s.tokenErr
}

func (s stubAppRepo) LookupAppIDByCode(_ context.Context, _ string) (string, error) {
	return s.codeAppID, s.codeErr
}

type stubGroupResolver struct {
	resolved *enforcement.ResolveResult
	err      error
}

func (s stubGroupResolver) Resolve(context.Context, string) (*enforcement.ResolveResult, error) {
	return s.resolved, s.err
}

type stubRuntimeTracker struct {
	decision   *rgruntime.Decision
	err        error
	released   *rgruntime.Admission
	releaseErr error
	admitted   []enforcement.ResolvedGroup
}

func (s *stubRuntimeTracker) AdmitRequest(_ context.Context, _ string, groups []enforcement.ResolvedGroup) (*rgruntime.Decision, error) {
	s.admitted = append([]enforcement.ResolvedGroup(nil), groups...)
	if s.decision == nil {
		return &rgruntime.Decision{}, s.err
	}
	return s.decision, s.err
}

func (s *stubRuntimeTracker) ReleaseRequest(_ context.Context, admission *rgruntime.Admission) error {
	s.released = admission
	return s.releaseErr
}

type stubResolveGroupRepo struct {
	groups map[string]*rg.ResourceGroup
	err    error
	calls  map[string]int
}

func (s stubResolveGroupRepo) Create(context.Context, *rg.ResourceGroup) (*rg.ResourceGroup, error) {
	return nil, nil
}
func (s stubResolveGroupRepo) Update(context.Context, *rg.ResourceGroup) (*rg.ResourceGroup, error) {
	return nil, nil
}
func (s stubResolveGroupRepo) ReconcileTokenLimitReachedAt(context.Context, string) error { return nil }
func (s stubResolveGroupRepo) Delete(context.Context, string) error                       { return nil }
func (s stubResolveGroupRepo) List(context.Context, group.ListOption) ([]*rg.ResourceGroup, *group.Pagination, error) {
	return nil, nil, nil
}
func (s stubResolveGroupRepo) FindByName(context.Context, string) (*rg.ResourceGroup, error) {
	return nil, nil
}
func (s stubResolveGroupRepo) ListAll(context.Context, string) ([]*rg.ResourceGroup, error) {
	return nil, nil
}
func (s stubResolveGroupRepo) UpdateLimitReachedAt(context.Context, string, *time.Time, *time.Time, *time.Time) error {
	return nil
}
func (s *stubResolveGroupRepo) GetByIDs(_ context.Context, ids []string) ([]*rg.ResourceGroup, error) {
	if s.calls == nil {
		s.calls = make(map[string]int)
	}
	if s.err != nil {
		return nil, s.err
	}
	out := make([]*rg.ResourceGroup, 0, len(ids))
	for _, id := range ids {
		s.calls[id]++
		if group, ok := s.groups[id]; ok {
			out = append(out, group)
		}
	}
	return out, nil
}

func (s *stubResolveGroupRepo) Get(_ context.Context, id string) (*rg.ResourceGroup, error) {
	if s.calls == nil {
		s.calls = make(map[string]int)
	}
	s.calls[id]++
	if s.err != nil {
		return nil, s.err
	}
	if group, ok := s.groups[id]; ok {
		return group, nil
	}
	return nil, rg.ErrGroupNotFound
}

type stubResolveMembershipRepo struct {
	apps  []*rg.ResourceGroupApp
	calls int
}

func (s stubResolveMembershipRepo) Add(context.Context, string, []string) error           { return nil }
func (s stubResolveMembershipRepo) Restore(context.Context, []*rg.ResourceGroupApp) error { return nil }
func (s stubResolveMembershipRepo) Remove(context.Context, string, string) error          { return nil }
func (s stubResolveMembershipRepo) ListByGroupID(context.Context, string, membership.ListOption) ([]*rg.ResourceGroupApp, *membership.Pagination, error) {
	return nil, nil, nil
}
func (s stubResolveMembershipRepo) ListGroupIDsByAppID(context.Context, string) ([]string, error) {
	return nil, nil
}
func (s stubResolveMembershipRepo) ListAll(context.Context) (map[string][]string, error) {
	return nil, nil
}
func (s stubResolveMembershipRepo) DeleteByGroupID(context.Context, string) error { return nil }
func (s stubResolveMembershipRepo) ListAllByGroupIDRaw(context.Context, string, *membership.Selector) ([]*rg.ResourceGroupApp, error) {
	return nil, nil
}
func (s stubResolveMembershipRepo) CountByGroupIDs(context.Context, []string) (map[string]int64, error) {
	return nil, nil
}
func (s stubResolveMembershipRepo) UpdateCachedFields(context.Context, string, *rg.ResourceGroupApp) error {
	return nil
}
func (s stubResolveMembershipRepo) RefreshCachedFields(context.Context, string) error { return nil }
func (s stubResolveMembershipRepo) SearchAvailableApps(context.Context, string, string, string, int32, int32) ([]*rg.ResourceGroupApp, int64, error) {
	return nil, 0, nil
}

func (s *stubResolveMembershipRepo) ListByAppIDRaw(context.Context, string) ([]*rg.ResourceGroupApp, error) {
	s.calls++
	return s.apps, nil
}

func TestResourceGroupInnerServiceInnerResolveReturnsReachedStateFields(t *testing.T) {
	svc := &ResourceGroupInnerService{
		appRepo: stubAppRepo{tokenAppID: "app-123"},
		groupResolver: stubGroupResolver{resolved: &enforcement.ResolveResult{Groups: []enforcement.ResolvedGroup{{
			MembershipID: "membership-1",
			ID:           "group-1",
			Limits: []enforcement.Limit{
				{Type: v1.LimitType_LIMIT_TYPE_RPM, Threshold: 10, Action: v1.LimitAction_LIMIT_ACTION_BLOCK, Reached: true},
				{Type: v1.LimitType_LIMIT_TYPE_CONCURRENCY, Threshold: 2, Action: v1.LimitAction_LIMIT_ACTION_TRACK, Reached: true},
				{Type: v1.LimitType_LIMIT_TYPE_TOKEN, Threshold: 100, Action: v1.LimitAction_LIMIT_ACTION_BLOCK, Reached: true},
			},
		}}}},
		tracker: &stubRuntimeTracker{},
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	resp, err := svc.InnerResolve(context.Background(), &v1.InnerResolveRequest{Identity: &v1.InnerResolveRequest_Token{Token: "token-123"}})
	if err != nil {
		t.Fatalf("InnerResolve() error = %v", err)
	}
	if len(resp.Groups) != 1 {
		t.Fatalf("InnerResolve().Groups len = %d, want 1", len(resp.Groups))
	}
	if resp.Groups[0].MembershipId != "membership-1" {
		t.Fatalf("MembershipId = %q, want %q", resp.Groups[0].MembershipId, "membership-1")
	}
	if !resp.Groups[0].Enabled {
		t.Fatal("Enabled = false, want true")
	}
	if len(resp.Groups[0].GetLimits()) != 3 {
		t.Fatalf("Limits len = %d, want 3", len(resp.Groups[0].GetLimits()))
	}
	if !hasReachedProtoLimit(resp.Groups[0], v1.LimitType_LIMIT_TYPE_RPM) {
		t.Fatal("rpm reached limit missing from proto response")
	}
	if !hasReachedProtoLimit(resp.Groups[0], v1.LimitType_LIMIT_TYPE_CONCURRENCY) {
		t.Fatal("concurrency reached limit missing from proto response")
	}
	if !hasReachedProtoLimit(resp.Groups[0], v1.LimitType_LIMIT_TYPE_TOKEN) {
		t.Fatal("token reached limit missing from proto response")
	}
}

func TestResourceGroupInnerServiceInnerResolveReturnsAppAndGroups(t *testing.T) {
	tracker := &stubRuntimeTracker{decision: &rgruntime.Decision{Admission: &rgruntime.Admission{Marker: "marker-1", ConcurrencyGroupIDs: []string{"group-1"}}}}
	svc := &ResourceGroupInnerService{
		appRepo: stubAppRepo{tokenAppID: "app-123"},
		groupResolver: stubGroupResolver{resolved: &enforcement.ResolveResult{Groups: []enforcement.ResolvedGroup{{
			MembershipID: "membership-1",
			ID:           "group-1",
		}}}},
		tracker: tracker,
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	resp, err := svc.InnerResolve(context.Background(), &v1.InnerResolveRequest{Identity: &v1.InnerResolveRequest_Token{Token: "token-123"}})
	if err != nil {
		t.Fatalf("InnerResolve() error = %v", err)
	}
	if resp.AppId != "app-123" {
		t.Fatalf("InnerResolve().AppId = %q, want %q", resp.AppId, "app-123")
	}
	if len(resp.Groups) != 1 || resp.Groups[0].MembershipId != "membership-1" {
		t.Fatalf("InnerResolve().Groups = %#v, want one membership-aware group", resp.Groups)
	}
	if resp.Admission == nil || resp.Admission.Marker != "marker-1" {
		t.Fatalf("InnerResolve().Admission = %#v, want marker-1", resp.Admission)
	}
	if len(tracker.admitted) != 1 || tracker.admitted[0].MembershipID != "" {
		t.Fatalf("AdmitRequest() groups = %#v, want one deduped group without membership id", tracker.admitted)
	}
}

func TestResourceGroupInnerServiceInnerResolveDedupesAdmissionGroupsButPreservesResponseMemberships(t *testing.T) {
	tracker := &stubRuntimeTracker{decision: &rgruntime.Decision{Admission: &rgruntime.Admission{Marker: "marker-1", ConcurrencyGroupIDs: []string{"group-1"}}}}
	svc := &ResourceGroupInnerService{
		appRepo: stubAppRepo{tokenAppID: "app-123"},
		groupResolver: stubGroupResolver{resolved: &enforcement.ResolveResult{Groups: []enforcement.ResolvedGroup{
			{
				MembershipID: "membership-1",
				ID:           "group-1",
				Limits:       []enforcement.Limit{{Type: v1.LimitType_LIMIT_TYPE_RPM, Threshold: 10, Action: v1.LimitAction_LIMIT_ACTION_BLOCK}},
			},
			{
				MembershipID: "membership-2",
				ID:           "group-1",
				Limits:       []enforcement.Limit{{Type: v1.LimitType_LIMIT_TYPE_RPM, Threshold: 10, Action: v1.LimitAction_LIMIT_ACTION_BLOCK}},
			},
		}}},
		tracker: tracker,
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	resp, err := svc.InnerResolve(context.Background(), &v1.InnerResolveRequest{Identity: &v1.InnerResolveRequest_Token{Token: "token-123"}})
	if err != nil {
		t.Fatalf("InnerResolve() error = %v", err)
	}
	if len(resp.Groups) != 2 || resp.Groups[0].MembershipId != "membership-1" || resp.Groups[1].MembershipId != "membership-2" {
		t.Fatalf("InnerResolve().Groups = %#v, want both membership-aware rows preserved", resp.Groups)
	}
	if len(tracker.admitted) != 1 {
		t.Fatalf("AdmitRequest() groups len = %d, want 1 deduped group", len(tracker.admitted))
	}
	if tracker.admitted[0].ID != "group-1" || tracker.admitted[0].MembershipID != "" {
		t.Fatalf("AdmitRequest() groups = %#v, want deduped group-1 without membership identity", tracker.admitted)
	}
	if len(tracker.admitted[0].Limits) != 1 || tracker.admitted[0].Limits[0].Type != v1.LimitType_LIMIT_TYPE_RPM {
		t.Fatalf("AdmitRequest() limits = %#v, want original group limits preserved", tracker.admitted[0].Limits)
	}
}

func TestResourceGroupInnerServiceInnerResolveReturnsRuntimeAdmissionBlock(t *testing.T) {
	svc := &ResourceGroupInnerService{
		appRepo: stubAppRepo{tokenAppID: "app-123"},
		groupResolver: stubGroupResolver{resolved: &enforcement.ResolveResult{Groups: []enforcement.ResolvedGroup{{
			MembershipID: "membership-1",
			ID:           "group-1",
		}}}},
		tracker: &stubRuntimeTracker{decision: &rgruntime.Decision{Blocked: true, BlockGroupID: "group-1", BlockReason: "LIMIT_TYPE_RPM"}},
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	resp, err := svc.InnerResolve(context.Background(), &v1.InnerResolveRequest{Identity: &v1.InnerResolveRequest_Token{Token: "token-123"}})
	if err != nil {
		t.Fatalf("InnerResolve() error = %v", err)
	}
	if !resp.Blocked || resp.BlockReason != "LIMIT_TYPE_RPM" || resp.BlockGroupId != "group-1" {
		t.Fatalf("InnerResolve() = %#v, want rpm block on group-1", resp)
	}
}

func TestResourceGroupInnerServiceInnerResolveReturnsRuntimeAdmissionError(t *testing.T) {
	svc := &ResourceGroupInnerService{
		appRepo: stubAppRepo{tokenAppID: "app-123"},
		groupResolver: stubGroupResolver{resolved: &enforcement.ResolveResult{Groups: []enforcement.ResolvedGroup{{
			MembershipID: "membership-1",
			ID:           "group-1",
			Limits:       []enforcement.Limit{{Type: v1.LimitType_LIMIT_TYPE_RPM, Threshold: 10, Action: v1.LimitAction_LIMIT_ACTION_BLOCK}},
		}}}},
		tracker: &stubRuntimeTracker{err: errors.New("runtime unavailable")},
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	resp, err := svc.InnerResolve(context.Background(), &v1.InnerResolveRequest{Identity: &v1.InnerResolveRequest_Token{Token: "token-123"}})
	if err == nil || err.Error() != "runtime unavailable" {
		t.Fatalf("InnerResolve() error = %v, want runtime unavailable", err)
	}
	if resp != nil {
		t.Fatalf("InnerResolve() response = %#v, want nil on runtime error", resp)
	}
}

func TestResourceGroupInnerServiceInnerReleaseAdmissionDelegatesToTracker(t *testing.T) {
	tracker := &stubRuntimeTracker{}
	svc := &ResourceGroupInnerService{tracker: tracker, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}

	_, err := svc.InnerReleaseAdmission(context.Background(), &v1.InnerReleaseAdmissionRequest{Admission: &v1.InnerAdmission{Marker: "marker-1", ConcurrencyGroupIds: []string{"group-1"}}})
	if err != nil {
		t.Fatalf("InnerReleaseAdmission() error = %v", err)
	}
	if tracker.released == nil || tracker.released.Marker != "marker-1" || len(tracker.released.ConcurrencyGroupIDs) != 1 || tracker.released.ConcurrencyGroupIDs[0] != "group-1" {
		t.Fatalf("ReleaseRequest() admission = %#v, want marker-1/group-1", tracker.released)
	}
}

func TestEnterpriseGroupResolverCachesMembershipsAndGroupStates(t *testing.T) {
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { rc.Close() })
	groupRepo := &stubResolveGroupRepo{groups: map[string]*rg.ResourceGroup{
		"group-1": {ID: "group-1", Enabled: true, RPMLimit: 10, RPMAction: v1.LimitAction_LIMIT_ACTION_BLOCK},
	}}
	membershipRepo := &stubResolveMembershipRepo{apps: []*rg.ResourceGroupApp{{ID: "membership-1", ResourceGroupID: "group-1", AppID: "app-1"}}}
	resolver := newEnterpriseGroupResolver(groupRepo, membershipRepo, rc, slog.New(slog.NewTextHandler(io.Discard, nil)))

	first, err := resolver.Resolve(context.Background(), "app-1")
	if err != nil {
		t.Fatalf("Resolve() first error = %v", err)
	}
	second, err := resolver.Resolve(context.Background(), "app-1")
	if err != nil {
		t.Fatalf("Resolve() second error = %v", err)
	}
	if len(first.Groups) != 1 || len(second.Groups) != 1 {
		t.Fatalf("Resolve() groups = %#v / %#v, want one group from both calls", first.Groups, second.Groups)
	}
	if membershipRepo.calls != 1 {
		t.Fatalf("membershipRepo calls = %d, want 1", membershipRepo.calls)
	}
	if groupRepo.calls["group-1"] != 1 {
		t.Fatalf("groupRepo calls = %#v, want one fetch for group-1", groupRepo.calls)
	}
}

func TestEnterpriseGroupResolverAssemblesMembershipCacheMissWithMixedGroupCacheHits(t *testing.T) {
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { rc.Close() })
	preloaded := cachedGroupState{ID: "group-1", Enabled: true, Limits: []enforcement.Limit{{Type: v1.LimitType_LIMIT_TYPE_RPM, Threshold: 10, Action: v1.LimitAction_LIMIT_ACTION_BLOCK}}}
	encoded, err := json.Marshal(preloaded)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	mr.Set(enforcement.ResolveGroupStateCacheKey("group-1"), string(encoded))
	groupRepo := &stubResolveGroupRepo{groups: map[string]*rg.ResourceGroup{
		"group-2": {ID: "group-2", Enabled: true, ConcurrencyLimit: 3, ConcurrencyAction: v1.LimitAction_LIMIT_ACTION_TRACK},
	}}
	membershipRepo := &stubResolveMembershipRepo{apps: []*rg.ResourceGroupApp{
		{ID: "membership-1", ResourceGroupID: "group-1", AppID: "app-1"},
		{ID: "membership-2", ResourceGroupID: "group-2", AppID: "app-1"},
	}}
	resolver := newEnterpriseGroupResolver(groupRepo, membershipRepo, rc, slog.New(slog.NewTextHandler(io.Discard, nil)))

	resolved, err := resolver.Resolve(context.Background(), "app-1")
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if len(resolved.Groups) != 2 {
		t.Fatalf("Resolve().Groups len = %d, want 2", len(resolved.Groups))
	}
	if groupRepo.calls["group-1"] != 0 {
		t.Fatalf("groupRepo calls for group-1 = %d, want cache hit", groupRepo.calls["group-1"])
	}
	if groupRepo.calls["group-2"] != 1 {
		t.Fatalf("groupRepo calls for group-2 = %d, want cache miss fetch", groupRepo.calls["group-2"])
	}
}

func hasReachedProtoLimit(group *v1.InnerGroupConfig, limitType v1.LimitType) bool {
	for _, limit := range group.GetLimits() {
		if limit.GetType() == limitType && limit.GetReached() {
			return true
		}
	}
	return false
}

func TestEnterpriseGroupResolverSkipsDeletedGroupMembershipAndSelfHeals(t *testing.T) {
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { rc.Close() })
	memberships := []cachedMembership{{MembershipID: "membership-stale", GroupID: "group-deleted"}, {MembershipID: "membership-1", GroupID: "group-1"}}
	encoded, err := json.Marshal(memberships)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	mr.Set(enforcement.ResolveMembershipCacheKey("app-1"), string(encoded))
	groupRepo := &stubResolveGroupRepo{groups: map[string]*rg.ResourceGroup{
		"group-1": {ID: "group-1", Enabled: true, RPMLimit: 10, RPMAction: v1.LimitAction_LIMIT_ACTION_BLOCK},
	}}
	membershipRepo := &stubResolveMembershipRepo{}
	resolver := newEnterpriseGroupResolver(groupRepo, membershipRepo, rc, slog.New(slog.NewTextHandler(io.Discard, nil)))

	resolved, err := resolver.Resolve(context.Background(), "app-1")
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if len(resolved.Groups) != 1 || resolved.Groups[0].MembershipID != "membership-1" {
		t.Fatalf("Resolve().Groups = %#v, want stale membership skipped", resolved.Groups)
	}
	if membershipRepo.calls != 0 {
		t.Fatalf("membershipRepo calls = %d, want cached memberships used", membershipRepo.calls)
	}
	if mr.Exists(enforcement.ResolveMembershipCacheKey("app-1")) {
		t.Fatal("membership cache key still exists, want self-healed invalidation")
	}
}

func TestEnterpriseGroupResolverPreservesMembershipIdentityAcrossSharedGroupState(t *testing.T) {
	groupRepo := &stubResolveGroupRepo{groups: map[string]*rg.ResourceGroup{
		"group-1": {ID: "group-1", Enabled: true, RPMLimit: 10, RPMAction: v1.LimitAction_LIMIT_ACTION_BLOCK},
	}}
	membershipRepo := &stubResolveMembershipRepo{apps: []*rg.ResourceGroupApp{
		{ID: "membership-1", ResourceGroupID: "group-1", AppID: "app-1"},
		{ID: "membership-2", ResourceGroupID: "group-1", AppID: "app-1"},
	}}
	resolver := newEnterpriseGroupResolver(groupRepo, membershipRepo, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))

	resolved, err := resolver.Resolve(context.Background(), "app-1")
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if len(resolved.Groups) != 2 {
		t.Fatalf("Resolve().Groups len = %d, want 2", len(resolved.Groups))
	}
	if resolved.Groups[0].MembershipID != "membership-1" || resolved.Groups[1].MembershipID != "membership-2" {
		t.Fatalf("Resolve().Groups = %#v, want membership ids preserved", resolved.Groups)
	}
}
