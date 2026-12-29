package group

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	rg "github.com/langgenius/dify-enterprise/pkg/resource-group"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/membership"
)

type stubGroupRepo struct {
	updated            *rg.ResourceGroup
	updateCalls        []*rg.ResourceGroup
	deleted            string
	byName             *rg.ResourceGroup
	getCalls           int
	gotID              string
	reconciledID       string
	reconcileErr       error
	reconcileErrOnCall int
	reconcileCalls     int
	getErrOnCall       int
	getErr             error
	getAfterUpdate     *rg.ResourceGroup
	stored             *rg.ResourceGroup
	updateErr          error
	updateErrOnCall    int
}

func (s *stubGroupRepo) Get(_ context.Context, id string) (*rg.ResourceGroup, error) {
	s.getCalls++
	s.gotID = id
	if s.getErr != nil && (s.getErrOnCall == 0 || s.getErrOnCall == s.getCalls) {
		return nil, s.getErr
	}
	if s.getAfterUpdate != nil && s.getCalls > 1 {
		return s.getAfterUpdate, nil
	}
	if s.stored != nil {
		return s.stored, nil
	}
	return nil, nil
}
func (s *stubGroupRepo) Create(context.Context, *rg.ResourceGroup) (*rg.ResourceGroup, error) {
	return nil, nil
}
func (s *stubGroupRepo) Update(_ context.Context, g *rg.ResourceGroup) (*rg.ResourceGroup, error) {
	s.updateCalls = append(s.updateCalls, g)
	if s.updateErr != nil && (s.updateErrOnCall == 0 || s.updateErrOnCall == len(s.updateCalls)) {
		return nil, s.updateErr
	}
	s.updated = g
	s.stored = g
	return g, nil
}
func (s *stubGroupRepo) ReconcileTokenLimitReachedAt(_ context.Context, id string) error {
	s.reconciledID = id
	s.reconcileCalls++
	if s.reconcileErrOnCall > 0 && s.reconcileErrOnCall != s.reconcileCalls {
		return nil
	}
	return s.reconcileErr
}
func (s *stubGroupRepo) Delete(_ context.Context, id string) error { s.deleted = id; return nil }
func (s *stubGroupRepo) List(context.Context, ListOption) ([]*rg.ResourceGroup, *Pagination, error) {
	return nil, nil, nil
}
func (s *stubGroupRepo) FindByName(context.Context, string) (*rg.ResourceGroup, error) {
	return s.byName, nil
}
func (s *stubGroupRepo) ListAll(context.Context, string) ([]*rg.ResourceGroup, error) {
	return nil, nil
}
func (s *stubGroupRepo) GetByIDs(_ context.Context, ids []string) ([]*rg.ResourceGroup, error) {
	return nil, nil
}
func (s *stubGroupRepo) UpdateLimitReachedAt(context.Context, string, *time.Time, *time.Time, *time.Time) error {
	return nil
}

type stubMembershipRepo struct{ apps []*rg.ResourceGroupApp }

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
func (s *stubMembershipRepo) ListAllByGroupIDRaw(context.Context, string, *membership.Selector) ([]*rg.ResourceGroupApp, error) {
	return s.apps, nil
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

type stubInvalidator struct {
	appIDs   []string
	groupIDs []string
}

func (s *stubInvalidator) InvalidateAppMemberships(_ context.Context, appIDs []string) {
	s.appIDs = append([]string(nil), appIDs...)
}

func (s *stubInvalidator) InvalidateGroups(_ context.Context, groupIDs []string) {
	s.groupIDs = append(s.groupIDs, groupIDs...)
}

func TestCommonUsecaseUpdateInvalidatesGroupApps(t *testing.T) {
	repo := &stubGroupRepo{stored: &rg.ResourceGroup{ID: "group-1", Name: "before"}, getAfterUpdate: &rg.ResourceGroup{ID: "group-1", Name: "group"}}
	membershipRepo := &stubMembershipRepo{apps: []*rg.ResourceGroupApp{{AppID: "app-1"}, {AppID: "app-2"}}}
	invalidator := &stubInvalidator{}
	uc := NewCommonUsecase(repo, membershipRepo, invalidator, slog.New(slog.NewTextHandler(io.Discard, nil)))

	updated, err := uc.Update(context.Background(), &rg.ResourceGroup{ID: "group-1", Name: "group"})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if repo.reconciledID != "group-1" {
		t.Fatalf("ReconcileTokenLimitReachedAt() id = %q, want group-1", repo.reconciledID)
	}
	if repo.gotID != "group-1" {
		t.Fatalf("Get() id = %q, want group-1", repo.gotID)
	}
	if updated == nil || updated.ID != "group-1" {
		t.Fatalf("Update() group = %#v, want refreshed group", updated)
	}
	if len(invalidator.appIDs) != 0 {
		t.Fatalf("InvalidateAppMemberships() = %#v, want none", invalidator.appIDs)
	}
	if len(invalidator.groupIDs) != 1 || invalidator.groupIDs[0] != "group-1" {
		t.Fatalf("InvalidateGroups() = %#v, want updated group id", invalidator.groupIDs)
	}
}

func TestCommonUsecaseUpdateReturnsReconcileError(t *testing.T) {
	reconcileErr := errors.New("reconcile failed")
	repo := &stubGroupRepo{
		reconcileErr:       reconcileErr,
		reconcileErrOnCall: 1,
		stored:             &rg.ResourceGroup{ID: "group-1", Name: "before", Enabled: true, TokenQuota: 10},
	}
	invalidator := &stubInvalidator{}
	uc := NewCommonUsecase(repo, &stubMembershipRepo{apps: []*rg.ResourceGroupApp{{AppID: "app-1"}}}, invalidator, slog.New(slog.NewTextHandler(io.Discard, nil)))

	_, err := uc.Update(context.Background(), &rg.ResourceGroup{ID: "group-1", Name: "group"})
	if err == nil {
		t.Fatal("Update() error = nil, want reconcile error")
	}
	if !errors.Is(err, reconcileErr) {
		t.Fatalf("Update() error = %v, want reconcile cause", err)
	}
	if len(repo.updateCalls) != 2 || repo.updateCalls[1].Name != "before" {
		t.Fatalf("Update() calls = %#v, want rollback to previous config", repo.updateCalls)
	}
	if len(invalidator.appIDs) != 0 {
		t.Fatalf("InvalidateAppMemberships() = %#v, want none", invalidator.appIDs)
	}
	if len(invalidator.groupIDs) != 1 || invalidator.groupIDs[0] != "group-1" {
		t.Fatalf("InvalidateGroups() = %#v, want updated group invalidated", invalidator.groupIDs)
	}
}

func TestCommonUsecaseUpdatePreservesReconcileAndRollbackErrors(t *testing.T) {
	reconcileErr := errors.New("reconcile failed")
	rollbackErr := errors.New("rollback update failed")
	repo := &stubGroupRepo{
		reconcileErr:       reconcileErr,
		reconcileErrOnCall: 1,
		stored:             &rg.ResourceGroup{ID: "group-1", Name: "before", Enabled: true, TokenQuota: 10},
		updateErr:          rollbackErr,
		updateErrOnCall:    2,
	}
	invalidator := &stubInvalidator{}
	uc := NewCommonUsecase(repo, &stubMembershipRepo{}, invalidator, slog.New(slog.NewTextHandler(io.Discard, nil)))

	_, err := uc.Update(context.Background(), &rg.ResourceGroup{ID: "group-1", Name: "group"})
	if !errors.Is(err, reconcileErr) {
		t.Fatalf("Update() error = %v, want reconcile cause", err)
	}
	if !errors.Is(err, rollbackErr) {
		t.Fatalf("Update() error = %v, want rollback cause", err)
	}
	if len(repo.updateCalls) != 2 || repo.updateCalls[1].Name != "before" {
		t.Fatalf("Update() calls = %#v, want rollback to previous config", repo.updateCalls)
	}
	if len(invalidator.groupIDs) != 1 || invalidator.groupIDs[0] != "group-1" {
		t.Fatalf("InvalidateGroups() = %#v, want updated group invalidated", invalidator.groupIDs)
	}
}

func TestCommonUsecaseUpdateInvalidatesGroupAppsWhenReloadFails(t *testing.T) {
	repo := &stubGroupRepo{stored: &rg.ResourceGroup{ID: "group-1", Name: "before"}, getErr: context.DeadlineExceeded, getErrOnCall: 2}
	invalidator := &stubInvalidator{}
	uc := NewCommonUsecase(repo, &stubMembershipRepo{apps: []*rg.ResourceGroupApp{{AppID: "app-1"}}}, invalidator, slog.New(slog.NewTextHandler(io.Discard, nil)))

	_, err := uc.Update(context.Background(), &rg.ResourceGroup{ID: "group-1", Name: "group"})
	if err == nil {
		t.Fatal("Update() error = nil, want reload error")
	}
	if len(invalidator.appIDs) != 0 {
		t.Fatalf("InvalidateAppMemberships() = %#v, want none", invalidator.appIDs)
	}
	if len(invalidator.groupIDs) != 1 || invalidator.groupIDs[0] != "group-1" {
		t.Fatalf("InvalidateGroups() = %#v, want updated group invalidated", invalidator.groupIDs)
	}
}

func TestCommonUsecaseUpdateInvalidatesOnReconcileError(t *testing.T) {
	repo := &stubGroupRepo{
		stored:       &rg.ResourceGroup{ID: "group-1", Name: "old"},
		reconcileErr: errors.New("reconcile failed"),
	}
	invalidator := &stubInvalidator{}
	uc := NewCommonUsecase(repo, &stubMembershipRepo{}, invalidator, slog.New(slog.NewTextHandler(io.Discard, nil)))

	_, err := uc.Update(context.Background(), &rg.ResourceGroup{ID: "group-1", Name: "new"})
	if err == nil {
		t.Fatal("expected error from reconcile failure")
	}
	if len(invalidator.groupIDs) != 1 || invalidator.groupIDs[0] != "group-1" {
		t.Fatalf("InvalidateGroups() = %v, want [group-1] even on error path", invalidator.groupIDs)
	}
	if len(repo.updateCalls) != 2 {
		t.Fatalf("expected 2 repo.Update calls (write + rollback), got %d", len(repo.updateCalls))
	}
}

func TestCommonUsecaseDeleteInvalidatesGroupApps(t *testing.T) {
	repo := &stubGroupRepo{}
	membershipRepo := &stubMembershipRepo{apps: []*rg.ResourceGroupApp{{AppID: "app-1"}}}
	invalidator := &stubInvalidator{}
	uc := NewCommonUsecase(repo, membershipRepo, invalidator, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := uc.Delete(context.Background(), "group-1"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if len(invalidator.appIDs) != 1 || invalidator.appIDs[0] != "app-1" {
		t.Fatalf("InvalidateAppMemberships() = %#v, want deleted group app ids", invalidator.appIDs)
	}
	if len(invalidator.groupIDs) != 1 || invalidator.groupIDs[0] != "group-1" {
		t.Fatalf("InvalidateGroups() = %#v, want deleted group id", invalidator.groupIDs)
	}
}
