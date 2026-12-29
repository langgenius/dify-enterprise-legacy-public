package runtime

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/enforcement"
	"github.com/redis/go-redis/v9"
)

func TestTrackerAdmitRequestBlocksWhenGroupRPMAlreadyReached(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	tracker := NewTracker(client, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	group := enforcement.ResolvedGroup{
		MembershipID: "membership-1",
		ID:           "group-1",
		Limits:       []enforcement.Limit{{Type: v1.LimitType_LIMIT_TYPE_RPM, Threshold: 1, Action: v1.LimitAction_LIMIT_ACTION_BLOCK}},
	}

	decision, err := tracker.AdmitRequest(context.Background(), "test-app", []enforcement.ResolvedGroup{group})
	if err != nil {
		t.Fatalf("first AdmitRequest() error = %v", err)
	}
	defer func() {
		if err := tracker.ReleaseRequest(context.Background(), decision.Admission); err != nil {
			t.Fatalf("ReleaseRequest() error = %v", err)
		}
	}()
	if decision.Blocked {
		t.Fatal("first AdmitRequest() blocked = true, want false")
	}

	decision, err = tracker.AdmitRequest(context.Background(), "test-app", []enforcement.ResolvedGroup{group})
	if err != nil {
		t.Fatalf("second AdmitRequest() error = %v", err)
	}
	if !decision.Blocked {
		t.Fatal("second AdmitRequest() blocked = false, want true")
	}
	if decision.BlockGroupID != "group-1" || decision.BlockReason != "LIMIT_TYPE_RPM" {
		t.Fatalf("blocked decision = %#v, want rpm block on group-1", decision)
	}
}

func TestSortAdmissionGroupsOrdersByGroupAndMembership(t *testing.T) {
	groups := []enforcement.ResolvedGroup{
		{ID: "group-b", MembershipID: "membership-2"},
		{ID: "group-a", MembershipID: "membership-3"},
		{ID: "group-a", MembershipID: "membership-1"},
	}
	ordered := sortAdmissionGroups(groups)
	if ordered[0].ID != "group-a" || ordered[0].MembershipID != "membership-1" {
		t.Fatalf("ordered[0] = %#v, want group-a membership-1", ordered[0])
	}
	if ordered[1].ID != "group-a" || ordered[1].MembershipID != "membership-3" {
		t.Fatalf("ordered[1] = %#v, want group-a membership-3", ordered[1])
	}
	if ordered[2].ID != "group-b" || ordered[2].MembershipID != "membership-2" {
		t.Fatalf("ordered[2] = %#v, want group-b membership-2", ordered[2])
	}
}

func TestTrackerAdmitRequestRemovesConcurrencyOnCleanup(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	tracker := NewTracker(client, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	group := enforcement.ResolvedGroup{
		MembershipID: "membership-1",
		ID:           "group-1",
		Limits:       []enforcement.Limit{{Type: v1.LimitType_LIMIT_TYPE_CONCURRENCY, Threshold: 1, Action: v1.LimitAction_LIMIT_ACTION_BLOCK}},
	}

	decision, err := tracker.AdmitRequest(context.Background(), "test-app", []enforcement.ResolvedGroup{group})
	if err != nil {
		t.Fatalf("AdmitRequest() error = %v", err)
	}
	if decision.Blocked {
		t.Fatal("AdmitRequest() blocked = true, want false")
	}
	current, err := tracker.CurrentConcurrency(context.Background(), "group-1", time.Now().UTC())
	if err != nil {
		t.Fatalf("CurrentConcurrency() error = %v", err)
	}
	if current != 1 {
		t.Fatalf("CurrentConcurrency() = %d, want 1", current)
	}
	if err := tracker.ReleaseRequest(context.Background(), decision.Admission); err != nil {
		t.Fatalf("ReleaseRequest() error = %v", err)
	}
	current, err = tracker.CurrentConcurrency(context.Background(), "group-1", time.Now().UTC())
	if err != nil {
		t.Fatalf("CurrentConcurrency() after cleanup error = %v", err)
	}
	if current != 0 {
		t.Fatalf("CurrentConcurrency() after cleanup = %d, want 0", current)
	}
}

func TestTrackerAdmitRequestDoesNotWriteMembershipRuntimeKeys(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	tracker := NewTracker(client, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	group := enforcement.ResolvedGroup{
		MembershipID: "membership-1",
		ID:           "group-1",
		Limits: []enforcement.Limit{
			{Type: v1.LimitType_LIMIT_TYPE_RPM, Threshold: 2, Action: v1.LimitAction_LIMIT_ACTION_BLOCK},
			{Type: v1.LimitType_LIMIT_TYPE_CONCURRENCY, Threshold: 2, Action: v1.LimitAction_LIMIT_ACTION_BLOCK},
		},
	}

	decision, err := tracker.AdmitRequest(context.Background(), "test-app", []enforcement.ResolvedGroup{group})
	if err != nil {
		t.Fatalf("AdmitRequest() error = %v", err)
	}
	defer func() {
		if err := tracker.ReleaseRequest(context.Background(), decision.Admission); err != nil {
			t.Fatalf("ReleaseRequest() error = %v", err)
		}
	}()
	if decision.Blocked {
		t.Fatal("AdmitRequest() blocked = true, want false")
	}
	currentRPM, err := tracker.CurrentRPM(context.Background(), "group-1", time.Now().UTC())
	if err != nil {
		t.Fatalf("CurrentRPM() error = %v", err)
	}
	if currentRPM != 1 {
		t.Fatalf("CurrentRPM() = %d, want 1", currentRPM)
	}

	hasRPMBucket := false
	for _, key := range mr.Keys() {
		if strings.HasPrefix(key, "rg:runtime:rpm:group:group-1:") {
			hasRPMBucket = true
			break
		}
	}
	if !hasRPMBucket {
		t.Fatal("group rpm bucket key missing")
	}
	if !mr.Exists(groupConcurrencyKey("group-1")) {
		t.Fatal("group concurrency key missing")
	}
	if mr.Exists("rg:runtime:rpm:membership:membership-1") {
		t.Fatal("membership rpm key exists, want none")
	}
	if mr.Exists("rg:runtime:concurrency:membership:membership-1") {
		t.Fatal("membership concurrency key exists, want none")
	}
}

func TestCurrentRPMCountsLatestSixtyBuckets(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	tracker := NewTracker(client, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	now := time.Unix(200, 0).UTC()

	if err := client.HSet(context.Background(), groupRPMBucketKey("group-1", now.Unix()-61), "test-app", "9").Err(); err != nil {
		t.Fatalf("seed old rpm bucket: %v", err)
	}
	if err := client.HSet(context.Background(), groupRPMBucketKey("group-1", now.Unix()-59), "test-app", "2").Err(); err != nil {
		t.Fatalf("seed recent rpm bucket: %v", err)
	}
	if err := client.HSet(context.Background(), groupRPMBucketKey("group-1", now.Unix()), "test-app", "3").Err(); err != nil {
		t.Fatalf("seed current rpm bucket: %v", err)
	}

	current, err := tracker.CurrentRPM(context.Background(), "group-1", now)
	if err != nil {
		t.Fatalf("CurrentRPM() error = %v", err)
	}
	if current != 5 {
		t.Fatalf("CurrentRPM() = %d, want 5", current)
	}
}

func TestTrackerAdmitRequestTracksTriggeredSoftLimitWithoutBlocking(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	tracker := NewTracker(client, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	group := enforcement.ResolvedGroup{
		ID:     "group-1",
		Limits: []enforcement.Limit{{Type: v1.LimitType_LIMIT_TYPE_RPM, Threshold: 1, Action: v1.LimitAction_LIMIT_ACTION_TRACK}},
	}

	decision, err := tracker.AdmitRequest(context.Background(), "test-app", []enforcement.ResolvedGroup{group})
	if err != nil {
		t.Fatalf("first AdmitRequest() error = %v", err)
	}
	if decision.Blocked {
		t.Fatal("first AdmitRequest() blocked = true, want false")
	}

	decision, err = tracker.AdmitRequest(context.Background(), "test-app", []enforcement.ResolvedGroup{group})
	if err != nil {
		t.Fatalf("second AdmitRequest() error = %v", err)
	}
	if decision.Blocked {
		t.Fatal("second AdmitRequest() blocked = true, want false")
	}
	if len(decision.TriggeredLimits) != 1 || decision.TriggeredLimits[0].LimitType != v1.LimitType_LIMIT_TYPE_RPM {
		t.Fatalf("TriggeredLimits = %#v, want one rpm trigger", decision.TriggeredLimits)
	}
}

func TestRPMMechanismTracksPerAppInHash(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	tracker := NewTracker(client, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))

	group := enforcement.ResolvedGroup{
		ID:     "group-1",
		Limits: []enforcement.Limit{{Type: v1.LimitType_LIMIT_TYPE_RPM, Threshold: 10, Action: v1.LimitAction_LIMIT_ACTION_BLOCK}},
	}

	// Admit two requests for different apps
	_, err := tracker.AdmitRequest(context.Background(), "app-aaa", []enforcement.ResolvedGroup{group})
	if err != nil {
		t.Fatalf("first AdmitRequest error: %v", err)
	}
	_, err = tracker.AdmitRequest(context.Background(), "app-bbb", []enforcement.ResolvedGroup{group})
	if err != nil {
		t.Fatalf("second AdmitRequest error: %v", err)
	}

	rpmAll, err := tracker.CurrentRPMAll(context.Background(), "group-1", time.Now().UTC())
	if err != nil {
		t.Fatalf("CurrentRPMAll error: %v", err)
	}
	if rpmAll["app-aaa"] != 1 {
		t.Fatalf("app-aaa rpm = %d, want 1", rpmAll["app-aaa"])
	}
	if rpmAll["app-bbb"] != 1 {
		t.Fatalf("app-bbb rpm = %d, want 1", rpmAll["app-bbb"])
	}
}

type failingMechanism struct {
	err error
}

func (m failingMechanism) Type() v1.LimitType { return v1.LimitType(999) }

func (m failingMechanism) Admit(context.Context, enforcement.AdmissionContext, enforcement.Limit) (enforcement.AdmissionResult, error) {
	return enforcement.AdmissionResult{}, m.err
}

func TestTrackerAdmitRequestReturnsErrorAndRollsBackEarlierLimitsOnMechanismFailure(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	tracker := NewTracker(client, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	tracker.RegisterMechanism(failingMechanism{err: errors.New("boom")})
	groups := []enforcement.ResolvedGroup{{
		ID: "group-1",
		Limits: []enforcement.Limit{
			{Type: v1.LimitType_LIMIT_TYPE_RPM, Threshold: 10, Action: v1.LimitAction_LIMIT_ACTION_BLOCK},
			{Type: v1.LimitType(999), Threshold: 1, Action: v1.LimitAction_LIMIT_ACTION_BLOCK},
		},
	}}

	decision, err := tracker.AdmitRequest(context.Background(), "test-app", groups)
	if err == nil || err.Error() != "boom" {
		t.Fatalf("AdmitRequest() error = %v, want boom", err)
	}
	if decision != nil {
		t.Fatalf("AdmitRequest() decision = %#v, want nil on error", decision)
	}
	currentRPM, err := tracker.CurrentRPM(context.Background(), "group-1", time.Now().UTC())
	if err != nil {
		t.Fatalf("CurrentRPM() error = %v", err)
	}
	if currentRPM != 0 {
		t.Fatalf("CurrentRPM() = %d, want 0 after rollback", currentRPM)
	}
}

func TestConcurrencyTracksPerAppInZSET(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	tracker := NewTracker(client, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))

	group := enforcement.ResolvedGroup{
		ID:     "group-1",
		Limits: []enforcement.Limit{{Type: v1.LimitType_LIMIT_TYPE_CONCURRENCY, Threshold: 5, Action: v1.LimitAction_LIMIT_ACTION_BLOCK}},
	}

	d1, err := tracker.AdmitRequest(context.Background(), "app-aaa", []enforcement.ResolvedGroup{group})
	if err != nil || d1.Blocked {
		t.Fatalf("first admit failed: err=%v blocked=%v", err, d1.Blocked)
	}
	d2, err := tracker.AdmitRequest(context.Background(), "app-bbb", []enforcement.ResolvedGroup{group})
	if err != nil || d2.Blocked {
		t.Fatalf("second admit failed: err=%v blocked=%v", err, d2.Blocked)
	}

	concAll, err := tracker.CurrentConcurrencyAll(context.Background(), "group-1", time.Now().UTC())
	if err != nil {
		t.Fatalf("CurrentConcurrencyAll error: %v", err)
	}
	if concAll["app-aaa"] != 1 {
		t.Fatalf("app-aaa concurrency = %d, want 1", concAll["app-aaa"])
	}
	if concAll["app-bbb"] != 1 {
		t.Fatalf("app-bbb concurrency = %d, want 1", concAll["app-bbb"])
	}

	// release app-aaa and verify count drops
	if err := tracker.ReleaseRequest(context.Background(), d1.Admission); err != nil {
		t.Fatalf("ReleaseRequest error: %v", err)
	}
	concAll, _ = tracker.CurrentConcurrencyAll(context.Background(), "group-1", time.Now().UTC())
	if concAll["app-aaa"] != 0 {
		t.Fatalf("app-aaa concurrency after release = %d, want 0", concAll["app-aaa"])
	}
	if concAll["app-bbb"] != 1 {
		t.Fatalf("app-bbb concurrency after release = %d, want 1", concAll["app-bbb"])
	}
}

type stubTokenStateReader struct {
	reached bool
	err     error
	calls   int
}

func (s *stubTokenStateReader) IsTokenLimitReached(_ context.Context, _ string) (bool, error) {
	s.calls++
	return s.reached, s.err
}

func TestTokenMechanismBlocksWhenReachedAndActionIsBlock(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	reader := &stubTokenStateReader{reached: true}
	tracker := NewTracker(client, reader, slog.New(slog.NewTextHandler(io.Discard, nil)))
	group := enforcement.ResolvedGroup{
		ID:     "group-1",
		Limits: []enforcement.Limit{{Type: v1.LimitType_LIMIT_TYPE_TOKEN, Threshold: 1000, Action: v1.LimitAction_LIMIT_ACTION_BLOCK}},
	}
	decision, err := tracker.AdmitRequest(context.Background(), "app-1", []enforcement.ResolvedGroup{group})
	if err != nil {
		t.Fatalf("AdmitRequest() error = %v", err)
	}
	if !decision.Blocked || decision.BlockReason != "LIMIT_TYPE_TOKEN" {
		t.Fatalf("decision = %#v, want token block", decision)
	}
}

func TestTokenMechanismAdmitsWhenNotReached(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	reader := &stubTokenStateReader{reached: false}
	tracker := NewTracker(client, reader, slog.New(slog.NewTextHandler(io.Discard, nil)))
	group := enforcement.ResolvedGroup{
		ID:     "group-1",
		Limits: []enforcement.Limit{{Type: v1.LimitType_LIMIT_TYPE_TOKEN, Threshold: 1000, Action: v1.LimitAction_LIMIT_ACTION_BLOCK}},
	}
	decision, err := tracker.AdmitRequest(context.Background(), "app-1", []enforcement.ResolvedGroup{group})
	if err != nil {
		t.Fatalf("AdmitRequest() error = %v", err)
	}
	if decision.Blocked {
		t.Fatal("AdmitRequest() blocked = true, want false when token not reached")
	}
}

func TestTokenMechanismCacheHitSkipsDBRead(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	mr.Set(enforcement.TokenReachedCacheKey("group-1"), "1")
	reader := &stubTokenStateReader{reached: false} // DB says not reached; cache says reached
	tracker := NewTracker(client, reader, slog.New(slog.NewTextHandler(io.Discard, nil)))

	group := enforcement.ResolvedGroup{
		ID:     "group-1",
		Limits: []enforcement.Limit{{Type: v1.LimitType_LIMIT_TYPE_TOKEN, Threshold: 1000, Action: v1.LimitAction_LIMIT_ACTION_BLOCK}},
	}
	decision, err := tracker.AdmitRequest(context.Background(), "app-1", []enforcement.ResolvedGroup{group})
	if err != nil {
		t.Fatalf("AdmitRequest() error = %v", err)
	}
	if !decision.Blocked {
		t.Fatal("AdmitRequest() blocked = false, want true (cache hit says reached)")
	}
	if reader.calls != 0 {
		t.Fatalf("DB reader calls = %d, want 0 (cache hit)", reader.calls)
	}
}

func TestTokenMechanismCacheHitNotReachedSkipsDBRead(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	mr.Set(enforcement.TokenReachedCacheKey("group-1"), "0")
	reader := &stubTokenStateReader{reached: true} // DB says reached; cache says not reached
	tracker := NewTracker(client, reader, slog.New(slog.NewTextHandler(io.Discard, nil)))
	group := enforcement.ResolvedGroup{
		ID:     "group-1",
		Limits: []enforcement.Limit{{Type: v1.LimitType_LIMIT_TYPE_TOKEN, Threshold: 1000, Action: v1.LimitAction_LIMIT_ACTION_BLOCK}},
	}
	decision, err := tracker.AdmitRequest(context.Background(), "app-1", []enforcement.ResolvedGroup{group})
	if err != nil {
		t.Fatalf("AdmitRequest() error = %v", err)
	}
	if decision.Blocked {
		t.Fatal("AdmitRequest() blocked = true, want false (cache says not reached)")
	}
	if reader.calls != 0 {
		t.Fatalf("DB reader calls = %d, want 0 (cache hit)", reader.calls)
	}
}

func TestTokenMechanismTrackActionSkipsLookup(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	reader := &stubTokenStateReader{reached: true} // would block if checked
	tracker := NewTracker(client, reader, slog.New(slog.NewTextHandler(io.Discard, nil)))
	group := enforcement.ResolvedGroup{
		ID:     "group-1",
		Limits: []enforcement.Limit{{Type: v1.LimitType_LIMIT_TYPE_TOKEN, Threshold: 1000, Action: v1.LimitAction_LIMIT_ACTION_TRACK}},
	}
	decision, err := tracker.AdmitRequest(context.Background(), "app-1", []enforcement.ResolvedGroup{group})
	if err != nil {
		t.Fatalf("AdmitRequest() error = %v", err)
	}
	if decision.Blocked {
		t.Fatal("AdmitRequest() blocked = true, want false for TRACK action")
	}
	if reader.calls != 0 {
		t.Fatalf("DB reader calls = %d, want 0 (TRACK skips lookup)", reader.calls)
	}
}

func TestTokenMechanismBlocksBeforeRPMWrite(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	reader := &stubTokenStateReader{reached: true}
	tracker := NewTracker(client, reader, slog.New(slog.NewTextHandler(io.Discard, nil)))
	group := enforcement.ResolvedGroup{
		ID: "group-1",
		Limits: []enforcement.Limit{
			// RPM listed first — token must still be evaluated first after sort
			{Type: v1.LimitType_LIMIT_TYPE_RPM, Threshold: 10, Action: v1.LimitAction_LIMIT_ACTION_BLOCK},
			{Type: v1.LimitType_LIMIT_TYPE_TOKEN, Threshold: 1000, Action: v1.LimitAction_LIMIT_ACTION_BLOCK},
		},
	}
	decision, err := tracker.AdmitRequest(context.Background(), "app-1", []enforcement.ResolvedGroup{group})
	if err != nil {
		t.Fatalf("AdmitRequest() error = %v", err)
	}
	if !decision.Blocked || decision.BlockReason != "LIMIT_TYPE_TOKEN" {
		t.Fatalf("decision = %#v, want token block (not rpm)", decision)
	}
	for _, key := range mr.Keys() {
		if strings.HasPrefix(key, "rg:runtime:rpm:") {
			t.Fatalf("RPM bucket key %q exists after token block; want no RPM write", key)
		}
	}
}
