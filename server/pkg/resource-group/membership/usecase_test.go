package membership

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	rg "github.com/langgenius/dify-enterprise/pkg/resource-group"
)

type stubRepo struct {
	apps       []*rg.ResourceGroupApp
	removeErr  error
	restoreErr error
	steps      *[]string
	restored   []*rg.ResourceGroupApp
}

func (s *stubRepo) Add(_ context.Context, _ string, _ []string) error {
	return nil
}
func (s *stubRepo) Restore(_ context.Context, apps []*rg.ResourceGroupApp) error {
	if s.steps != nil {
		*s.steps = append(*s.steps, "restore-membership")
	}
	s.restored = append([]*rg.ResourceGroupApp(nil), apps...)
	return s.restoreErr
}
func (s *stubRepo) Remove(_ context.Context, _, _ string) error {
	if s.steps != nil {
		*s.steps = append(*s.steps, "remove-membership")
	}
	return s.removeErr
}
func (s *stubRepo) ListByGroupID(context.Context, string, ListOption) ([]*rg.ResourceGroupApp, *Pagination, error) {
	return nil, nil, nil
}
func (s *stubRepo) ListGroupIDsByAppID(context.Context, string) ([]string, error) { return nil, nil }
func (s *stubRepo) ListByAppIDRaw(context.Context, string) ([]*rg.ResourceGroupApp, error) {
	return nil, nil
}
func (s *stubRepo) ListAll(context.Context) (map[string][]string, error) { return nil, nil }
func (s *stubRepo) DeleteByGroupID(context.Context, string) error        { return nil }
func (s *stubRepo) ListAllByGroupIDRaw(context.Context, string, *Selector) ([]*rg.ResourceGroupApp, error) {
	return s.apps, nil
}
func (s *stubRepo) CountByGroupIDs(context.Context, []string) (map[string]int64, error) {
	return nil, nil
}
func (s *stubRepo) UpdateCachedFields(context.Context, string, *rg.ResourceGroupApp) error {
	return nil
}
func (s *stubRepo) RefreshCachedFields(context.Context, string) error { return nil }
func (s *stubRepo) SearchAvailableApps(context.Context, string, string, string, int32, int32) ([]*rg.ResourceGroupApp, int64, error) {
	return nil, 0, nil
}

type stubQuotaRepo struct {
	deletedGroupID string
	deletedAppID   string
	resetGroupID   string
	deleteErr      error
	deleteGroupErr error
	steps          *[]string
}

func (s *stubQuotaRepo) GetByGroupID(context.Context, string) ([]*rg.TokenUsage, error) {
	return nil, nil
}
func (s *stubQuotaRepo) UpsertDelta(context.Context, string, string, int64) error { return nil }
func (s *stubQuotaRepo) DeleteByGroupID(_ context.Context, groupID string) error {
	if s.steps != nil {
		*s.steps = append(*s.steps, "delete-group-usage")
	}
	s.deletedGroupID = groupID
	return s.deleteGroupErr
}
func (s *stubQuotaRepo) DeleteByGroupAndApp(_ context.Context, groupID string, appID string) error {
	if s.steps != nil {
		*s.steps = append(*s.steps, "delete-usage")
	}
	s.deletedGroupID = groupID
	s.deletedAppID = appID
	return s.deleteErr
}
func (s *stubQuotaRepo) ResetByGroupID(_ context.Context, groupID string) error {
	s.resetGroupID = groupID
	return nil
}
func (s *stubQuotaRepo) GetTotalsByGroupIDs(context.Context, []string) (map[string]int64, error) {
	return nil, nil
}
func (s *stubQuotaRepo) GetTotalsByAppIDs(context.Context, string, []string) (map[string]int64, error) {
	return nil, nil
}

type stubInvalidator struct{ appIDs []string }

func (s *stubInvalidator) InvalidateAppMemberships(_ context.Context, appIDs []string) {
	s.appIDs = append([]string(nil), appIDs...)
}

func (s *stubInvalidator) InvalidateGroups(context.Context, []string) {}

func TestCommonUsecaseAddAppsInvalidatesAffectedApps(t *testing.T) {
	invalidator := &stubInvalidator{}
	uc := NewCommonUsecase(&stubRepo{}, &stubQuotaRepo{}, invalidator, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := uc.AddApps(context.Background(), "group-1", []string{"app-1", "app-2"}); err != nil {
		t.Fatalf("AddApps() error = %v", err)
	}
	if len(invalidator.appIDs) != 2 || invalidator.appIDs[0] != "app-1" || invalidator.appIDs[1] != "app-2" {
		t.Fatalf("InvalidateAppMemberships() = %#v, want added app ids", invalidator.appIDs)
	}
}

func TestCommonUsecaseRemoveAllAppsInvalidatesAffectedApps(t *testing.T) {
	invalidator := &stubInvalidator{}
	quotaRepo := &stubQuotaRepo{}
	uc := NewCommonUsecase(&stubRepo{apps: []*rg.ResourceGroupApp{{AppID: "app-1"}, {AppID: "app-2"}}}, quotaRepo, invalidator, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := uc.RemoveAllApps(context.Background(), "group-1"); err != nil {
		t.Fatalf("RemoveAllApps() error = %v", err)
	}
	if len(invalidator.appIDs) != 2 || invalidator.appIDs[0] != "app-1" || invalidator.appIDs[1] != "app-2" {
		t.Fatalf("InvalidateAppMemberships() = %#v, want removed app ids", invalidator.appIDs)
	}
	if quotaRepo.deletedGroupID != "group-1" {
		t.Fatalf("DeleteByGroupID() group = %q, want group-1", quotaRepo.deletedGroupID)
	}
}

func TestCommonUsecaseRemoveAppInvalidatesAffectedApp(t *testing.T) {
	invalidator := &stubInvalidator{}
	quotaRepo := &stubQuotaRepo{}
	uc := NewCommonUsecase(&stubRepo{apps: []*rg.ResourceGroupApp{{ID: "membership-1", ResourceGroupID: "group-1", AppID: "app-1"}}}, quotaRepo, invalidator, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := uc.RemoveApp(context.Background(), "group-1", "app-1"); err != nil {
		t.Fatalf("RemoveApp() error = %v", err)
	}
	if len(invalidator.appIDs) != 1 || invalidator.appIDs[0] != "app-1" {
		t.Fatalf("InvalidateAppMemberships() = %#v, want removed app id", invalidator.appIDs)
	}
	if quotaRepo.deletedGroupID != "group-1" || quotaRepo.deletedAppID != "app-1" {
		t.Fatalf("DeleteByGroupAndApp() = (%q, %q), want (group-1, app-1)", quotaRepo.deletedGroupID, quotaRepo.deletedAppID)
	}
}

func TestCommonUsecaseRemoveAppSkipsQuotaDeleteWhenMembershipRemovalFails(t *testing.T) {
	steps := make([]string, 0, 2)
	invalidator := &stubInvalidator{}
	quotaRepo := &stubQuotaRepo{steps: &steps}
	uc := NewCommonUsecase(&stubRepo{removeErr: errors.New("remove failed"), steps: &steps}, quotaRepo, invalidator, slog.New(slog.NewTextHandler(io.Discard, nil)))

	err := uc.RemoveApp(context.Background(), "group-1", "app-1")
	if err == nil {
		t.Fatal("RemoveApp() error = nil, want membership removal error")
	}
	if len(steps) != 1 || steps[0] != "remove-membership" {
		t.Fatalf("steps = %#v, want only membership removal", steps)
	}
	if quotaRepo.deletedAppID != "" {
		t.Fatalf("DeleteByGroupAndApp() called unexpectedly: (%q, %q)", quotaRepo.deletedGroupID, quotaRepo.deletedAppID)
	}
	if len(invalidator.appIDs) != 0 {
		t.Fatalf("InvalidateAppMemberships() = %#v, want none", invalidator.appIDs)
	}
}

func TestCommonUsecaseRemoveAppDeletesQuotaAfterMembershipRemoval(t *testing.T) {
	steps := make([]string, 0, 2)
	invalidator := &stubInvalidator{}
	quotaRepo := &stubQuotaRepo{steps: &steps}
	uc := NewCommonUsecase(&stubRepo{steps: &steps}, quotaRepo, invalidator, slog.New(slog.NewTextHandler(io.Discard, nil)))

	err := uc.RemoveApp(context.Background(), "group-1", "app-1")
	if err != nil {
		t.Fatalf("RemoveApp() error = %v", err)
	}
	if len(steps) != 2 || steps[0] != "remove-membership" || steps[1] != "delete-usage" {
		t.Fatalf("steps = %#v, want membership removal before usage delete", steps)
	}
}

func TestCommonUsecaseRemoveAppInvalidatesCacheWhenQuotaCleanupFails(t *testing.T) {
	invalidator := &stubInvalidator{}
	quotaRepo := &stubQuotaRepo{deleteErr: errors.New("cleanup failed")}
	repo := &stubRepo{apps: []*rg.ResourceGroupApp{{ID: "membership-1", ResourceGroupID: "group-1", AppID: "app-1"}}}
	uc := NewCommonUsecase(repo, quotaRepo, invalidator, slog.New(slog.NewTextHandler(io.Discard, nil)))

	err := uc.RemoveApp(context.Background(), "group-1", "app-1")
	if err == nil {
		t.Fatal("RemoveApp() error = nil, want cleanup error")
	}
	if len(repo.restored) != 1 || repo.restored[0].ID != "membership-1" || repo.restored[0].AppID != "app-1" {
		t.Fatalf("Restore() rollback = %#v, want original membership restored", repo.restored)
	}
	if len(invalidator.appIDs) != 1 || invalidator.appIDs[0] != "app-1" {
		t.Fatalf("InvalidateAppMemberships() = %#v, want app cache invalidated after membership removal", invalidator.appIDs)
	}
}

func TestCommonUsecaseRemoveAppPreservesCleanupAndRollbackErrors(t *testing.T) {
	cleanupErr := errors.New("cleanup failed")
	rollbackErr := errors.New("restore failed")
	repo := &stubRepo{
		apps:       []*rg.ResourceGroupApp{{ID: "membership-1", ResourceGroupID: "group-1", AppID: "app-1"}},
		restoreErr: rollbackErr,
	}
	uc := NewCommonUsecase(
		repo,
		&stubQuotaRepo{deleteErr: cleanupErr},
		&stubInvalidator{},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)

	err := uc.RemoveApp(context.Background(), "group-1", "app-1")
	if !errors.Is(err, cleanupErr) {
		t.Fatalf("RemoveApp() error = %v, want cleanup cause", err)
	}
	if !errors.Is(err, rollbackErr) {
		t.Fatalf("RemoveApp() error = %v, want rollback cause", err)
	}
}

func TestCommonUsecaseRemoveAppDoesNotPanicWhenMembershipSnapshotMissing(t *testing.T) {
	invalidator := &stubInvalidator{}
	quotaRepo := &stubQuotaRepo{deleteErr: errors.New("cleanup failed")}
	repo := &stubRepo{}
	uc := NewCommonUsecase(repo, quotaRepo, invalidator, slog.New(slog.NewTextHandler(io.Discard, nil)))

	err := uc.RemoveApp(context.Background(), "group-1", "app-1")
	if err == nil {
		t.Fatal("RemoveApp() error = nil, want cleanup error")
	}
	if len(repo.restored) != 0 {
		t.Fatalf("Restore() = %#v, want no restore without membership snapshot", repo.restored)
	}
	if len(invalidator.appIDs) != 1 || invalidator.appIDs[0] != "app-1" {
		t.Fatalf("InvalidateAppMemberships() = %#v, want app cache invalidated", invalidator.appIDs)
	}
}

func TestCommonUsecaseRemoveAllAppsInvalidatesCacheWhenQuotaCleanupFails(t *testing.T) {
	invalidator := &stubInvalidator{}
	quotaRepo := &stubQuotaRepo{deleteGroupErr: errors.New("cleanup failed")}
	repo := &stubRepo{apps: []*rg.ResourceGroupApp{{ID: "membership-1", AppID: "app-1"}, {ID: "membership-2", AppID: "app-2"}}}
	uc := NewCommonUsecase(repo, quotaRepo, invalidator, slog.New(slog.NewTextHandler(io.Discard, nil)))

	err := uc.RemoveAllApps(context.Background(), "group-1")
	if err == nil {
		t.Fatal("RemoveAllApps() error = nil, want cleanup error")
	}
	if len(repo.restored) != 2 || repo.restored[0].ID != "membership-1" || repo.restored[1].ID != "membership-2" {
		t.Fatalf("Restore() rollback = %#v, want original memberships restored", repo.restored)
	}
	if len(invalidator.appIDs) != 2 || invalidator.appIDs[0] != "app-1" || invalidator.appIDs[1] != "app-2" {
		t.Fatalf("InvalidateAppMemberships() = %#v, want removed app caches invalidated", invalidator.appIDs)
	}
}

func TestCommonUsecaseRemoveAllAppsPreservesCleanupAndRollbackErrors(t *testing.T) {
	cleanupErr := errors.New("cleanup failed")
	rollbackErr := errors.New("restore failed")
	repo := &stubRepo{
		apps:       []*rg.ResourceGroupApp{{ID: "membership-1", AppID: "app-1"}},
		restoreErr: rollbackErr,
	}
	uc := NewCommonUsecase(
		repo,
		&stubQuotaRepo{deleteGroupErr: cleanupErr},
		&stubInvalidator{},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)

	err := uc.RemoveAllApps(context.Background(), "group-1")
	if !errors.Is(err, cleanupErr) {
		t.Fatalf("RemoveAllApps() error = %v, want cleanup cause", err)
	}
	if !errors.Is(err, rollbackErr) {
		t.Fatalf("RemoveAllApps() error = %v, want rollback cause", err)
	}
}
