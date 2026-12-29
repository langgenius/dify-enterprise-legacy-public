package biz

import (
	"context"
	"errors"
	"testing"
)

func TestMemoryStateNonceStore_FirstClaimSucceedsSecondFails(t *testing.T) {
	s := NewMemoryStateNonceStore()
	ctx := context.Background()

	ok, err := s.Claim(ctx, "nonce-abc")
	if err != nil || !ok {
		t.Fatalf("first claim: ok=%v err=%v", ok, err)
	}

	ok, err = s.Claim(ctx, "nonce-abc")
	if err != nil {
		t.Fatalf("second claim returned error: %v", err)
	}
	if ok {
		t.Fatal("second claim must return ok=false")
	}
}

func TestMemoryStateNonceStore_DistinctNoncesBothClaim(t *testing.T) {
	s := NewMemoryStateNonceStore()
	ctx := context.Background()
	for _, n := range []string{"a", "b", "c"} {
		if ok, err := s.Claim(ctx, n); !ok || err != nil {
			t.Fatalf("claim(%q) failed: ok=%v err=%v", n, ok, err)
		}
	}
}

func TestStateNonceStore_RejectsEmpty(t *testing.T) {
	s := NewMemoryStateNonceStore()
	_, err := s.Claim(context.Background(), "")
	if !errors.Is(err, ErrNonceEmpty) {
		t.Fatalf("want ErrNonceEmpty, got %v", err)
	}
}
