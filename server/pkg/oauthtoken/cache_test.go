package oauthtoken

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

func newTestCache(t *testing.T) *Cache {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return NewCache(redisutil.NewDifyRedis(rdb))
}

func TestCache_GetMiss_ReturnsNil(t *testing.T) {
	c := newTestCache(t)

	row, hit, err := c.Get(context.Background(), SHA256Hex("absent"))
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	if hit {
		t.Fatalf("expected miss, got hit")
	}
	if row != nil {
		t.Fatalf("expected nil row on miss, got %+v", row)
	}
}

func TestCache_RoundTripPositive(t *testing.T) {
	c := newTestCache(t)
	ctx := context.Background()

	tokenID := uuid.New()
	accountID := uuid.New()
	expires := time.Now().UTC().Add(1 * time.Hour).Round(time.Second)

	want := &AccessToken{
		ID:            tokenID,
		SubjectEmail:  "alice@example.com",
		SubjectIssuer: "https://issuer.example.com",
		AccountID:     &accountID,
		Prefix:        "dfoa_", // must be dropped from cache wire payload
		ExpiresAt:     expires,
	}

	hash := SHA256Hex("dfoa_raw_token")
	if err := c.SetPositive(ctx, hash, want); err != nil {
		t.Fatalf("SetPositive: %v", err)
	}

	got, hit, err := c.Get(ctx, hash)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !hit {
		t.Fatalf("expected hit after SetPositive")
	}
	if got == nil {
		t.Fatalf("expected non-nil row on positive hit")
	}
	if got.ID != want.ID {
		t.Errorf("ID: got %s want %s", got.ID, want.ID)
	}
	if got.SubjectEmail != want.SubjectEmail {
		t.Errorf("SubjectEmail: got %q want %q", got.SubjectEmail, want.SubjectEmail)
	}
	if got.SubjectIssuer != want.SubjectIssuer {
		t.Errorf("SubjectIssuer: got %q want %q", got.SubjectIssuer, want.SubjectIssuer)
	}
	if got.AccountID == nil || *got.AccountID != *want.AccountID {
		t.Errorf("AccountID: got %v want %v", got.AccountID, want.AccountID)
	}
	if !got.ExpiresAt.Equal(want.ExpiresAt) {
		t.Errorf("ExpiresAt: got %s want %s", got.ExpiresAt, want.ExpiresAt)
	}
	if got.Prefix != "" {
		t.Errorf("Prefix should not round-trip via cache; got %q", got.Prefix)
	}
}

func TestCache_NegativeSentinel(t *testing.T) {
	c := newTestCache(t)
	ctx := context.Background()
	hash := SHA256Hex("garbage_token")

	if err := c.SetNegative(ctx, hash); err != nil {
		t.Fatalf("SetNegative: %v", err)
	}

	row, hit, err := c.Get(ctx, hash)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !hit {
		t.Fatalf("expected hit on negative sentinel")
	}
	if row != nil {
		t.Fatalf("expected nil row on negative hit, got %+v", row)
	}
}

func TestCache_Invalidate(t *testing.T) {
	c := newTestCache(t)
	ctx := context.Background()
	hash := SHA256Hex("dfoa_invalidate_me")

	row := &AccessToken{
		ID:           uuid.New(),
		SubjectEmail: "bob@example.com",
		ExpiresAt:    time.Now().UTC().Add(1 * time.Hour),
	}
	if err := c.SetPositive(ctx, hash, row); err != nil {
		t.Fatalf("SetPositive: %v", err)
	}
	if err := c.Invalidate(ctx, hash); err != nil {
		t.Fatalf("Invalidate: %v", err)
	}

	got, hit, err := c.Get(ctx, hash)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if hit {
		t.Fatalf("expected miss after Invalidate, got hit")
	}
	if got != nil {
		t.Fatalf("expected nil row after Invalidate, got %+v", got)
	}
}

func TestSHA256Hex_KnownVector(t *testing.T) {
	const want = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	if got := SHA256Hex(""); got != want {
		t.Errorf("SHA256Hex(\"\") = %s, want %s", got, want)
	}
}
