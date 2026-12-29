package runtime

import (
	"context"
	"testing"
	"time"

	rg "github.com/langgenius/dify-enterprise/pkg/resource-group"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/group"
)

type stubTokenGroupRepo struct {
	group.Repo
	result *rg.ResourceGroup
	err    error
}

func (s stubTokenGroupRepo) Get(_ context.Context, _ string) (*rg.ResourceGroup, error) {
	return s.result, s.err
}

func TestGroupTokenStateAdapterNotReachedWhenNil(t *testing.T) {
	adapter := NewGroupTokenStateAdapter(stubTokenGroupRepo{result: &rg.ResourceGroup{TokenLimitReachedAt: nil}})
	reached, err := adapter.IsTokenLimitReached(context.Background(), "group-1")
	if err != nil {
		t.Fatalf("IsTokenLimitReached() error = %v", err)
	}
	if reached {
		t.Fatal("IsTokenLimitReached() = true, want false when TokenLimitReachedAt is nil")
	}
}

func TestGroupTokenStateAdapterReachedWhenSet(t *testing.T) {
	now := time.Now()
	adapter := NewGroupTokenStateAdapter(stubTokenGroupRepo{result: &rg.ResourceGroup{TokenLimitReachedAt: &now}})
	reached, err := adapter.IsTokenLimitReached(context.Background(), "group-1")
	if err != nil {
		t.Fatalf("IsTokenLimitReached() error = %v", err)
	}
	if !reached {
		t.Fatal("IsTokenLimitReached() = false, want true when TokenLimitReachedAt is set")
	}
}

func TestGroupTokenStateAdapterNotFoundReturnsNotReached(t *testing.T) {
	adapter := NewGroupTokenStateAdapter(stubTokenGroupRepo{err: rg.ErrGroupNotFound})
	reached, err := adapter.IsTokenLimitReached(context.Background(), "missing")
	if err != nil {
		t.Fatalf("IsTokenLimitReached() error = %v, want nil for not-found group", err)
	}
	if reached {
		t.Fatal("IsTokenLimitReached() = true, want false when group not found")
	}
}
