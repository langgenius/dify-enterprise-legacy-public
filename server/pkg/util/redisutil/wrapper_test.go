package redisutil

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
)

func TestDistributedLock_ExtendWithOwnershipReportsMissingOrStolenLock(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*miniredis.Miniredis, string)
	}{
		{
			name: "missing",
			mutate: func(mr *miniredis.Miniredis, key string) {
				mr.Del(key)
			},
		},
		{
			name: "stolen",
			mutate: func(mr *miniredis.Miniredis, key string) {
				mr.Set(key, "other-holder")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mr := miniredis.RunT(t)
			lock := NewDifyRedis(goredis.NewClient(&goredis.Options{Addr: mr.Addr()})).NewDistributedLockWithIdentifier("lock", "holder", time.Minute)
			if err := lock.Lock(context.Background()); err != nil {
				t.Fatalf("lock: %v", err)
			}

			tt.mutate(mr, "lock")
			extended, err := lock.ExtendWithOwnership(context.Background(), time.Minute)
			if err != nil {
				t.Fatalf("extend lock: %v", err)
			}
			if extended {
				t.Fatal("extended = true, want false")
			}
		})
	}
}

func TestSlidingWindowRateLimiter_Reserve(t *testing.T) {
	ctx := context.Background()
	mr := miniredis.RunT(t)
	limiter := NewDifyRedis(goredis.NewClient(&goredis.Options{Addr: mr.Addr()})).NewSlidingWindowRateLimiter("limit", 2, time.Minute)
	reserve := func(want bool) string {
		t.Helper()
		slot, reserved, err := limiter.Reserve(ctx)
		if err != nil {
			t.Fatalf("reserve: %v", err)
		}
		if reserved != want {
			t.Fatalf("reserved = %v, want %v", reserved, want)
		}
		return slot
	}

	expired := float64(time.Now().Add(-2 * time.Minute).Unix())
	if _, err := mr.ZAdd("limit", expired, "expired"); err != nil {
		t.Fatalf("seed expired entry: %v", err)
	}

	reserve(true)
	slot := reserve(true)
	reserve(false)
	if ttl := mr.TTL("limit"); ttl != time.Minute {
		t.Fatalf("ttl = %v, want %v", ttl, time.Minute)
	}

	if err := limiter.Release(ctx, slot); err != nil {
		t.Fatalf("release: %v", err)
	}
	reserve(true)
	reserve(false)
}
