package quota

import (
	"context"
	"io"
	"log/slog"
	"testing"

	rg "github.com/langgenius/dify-enterprise/pkg/resource-group"
)

type stubRepo struct{ resetGroupID string }

func (s *stubRepo) GetByGroupID(context.Context, string) ([]*rg.TokenUsage, error) { return nil, nil }
func (s *stubRepo) UpsertDelta(context.Context, string, string, int64) error       { return nil }
func (s *stubRepo) DeleteByGroupID(context.Context, string) error                  { return nil }
func (s *stubRepo) DeleteByGroupAndApp(context.Context, string, string) error      { return nil }
func (s *stubRepo) ResetByGroupID(_ context.Context, groupID string) error {
	s.resetGroupID = groupID
	return nil
}
func (s *stubRepo) GetTotalsByGroupIDs(context.Context, []string) (map[string]int64, error) {
	return nil, nil
}
func (s *stubRepo) GetTotalsByAppIDs(context.Context, string, []string) (map[string]int64, error) {
	return nil, nil
}

type stubInvalidator struct{ groupIDs []string }

func (s *stubInvalidator) InvalidateAppMemberships(context.Context, []string) {}

func (s *stubInvalidator) InvalidateGroups(_ context.Context, groupIDs []string) {
	s.groupIDs = append([]string(nil), groupIDs...)
}

func TestCommonUsecaseResetUsageInvalidatesAffectedApps(t *testing.T) {
	repo := &stubRepo{}
	invalidator := &stubInvalidator{}
	uc := NewCommonUsecase(
		repo,
		invalidator,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)

	if err := uc.ResetUsage(context.Background(), "group-1"); err != nil {
		t.Fatalf("ResetUsage() error = %v", err)
	}
	if repo.resetGroupID != "group-1" {
		t.Fatalf("ResetByGroupID() group = %q, want group-1", repo.resetGroupID)
	}
	if len(invalidator.groupIDs) != 1 || invalidator.groupIDs[0] != "group-1" {
		t.Fatalf("InvalidateGroups() = %#v, want group id", invalidator.groupIDs)
	}
}
