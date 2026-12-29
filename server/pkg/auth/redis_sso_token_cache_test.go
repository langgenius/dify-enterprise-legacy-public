package auth

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func newMiniRedis(t *testing.T) (*miniredis.Miniredis, redis.UniversalClient) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return mr, rdb
}

func TestRedisSSOTokenCache_RoundTrip(t *testing.T) {
	_, rdb := newMiniRedis(t)
	cache := NewRedisSSOTokenCache(rdb, "test:idtoken:", nil)
	ctx := context.Background()

	tok := &IssuedSSOToken{
		Token:     "id-token-abc",
		TokenType: "Bearer",
		ExpiresAt: time.Now().Add(time.Hour),
	}
	cache.Set(ctx, "user-1", "mcp-x", tok, 30*time.Second)

	got := cache.Get(ctx, "user-1", "mcp-x")
	require.NotNil(t, got)
	require.Equal(t, "id-token-abc", got.Token)
	require.Equal(t, "Bearer", got.TokenType)
}

func TestRedisSSOTokenCache_KeyIsolation(t *testing.T) {
	_, rdb := newMiniRedis(t)
	cache := NewRedisSSOTokenCache(rdb, "test:idtoken:", nil)
	ctx := context.Background()

	cache.Set(ctx, "u1", "a", &IssuedSSOToken{Token: "ta", ExpiresAt: time.Now().Add(time.Hour)}, time.Minute)
	cache.Set(ctx, "u1", "b", &IssuedSSOToken{Token: "tb", ExpiresAt: time.Now().Add(time.Hour)}, time.Minute)
	cache.Set(ctx, "u2", "a", &IssuedSSOToken{Token: "tc", ExpiresAt: time.Now().Add(time.Hour)}, time.Minute)

	require.Equal(t, "ta", cache.Get(ctx, "u1", "a").Token)
	require.Equal(t, "tb", cache.Get(ctx, "u1", "b").Token)
	require.Equal(t, "tc", cache.Get(ctx, "u2", "a").Token)
}

func TestRedisSSOTokenCache_TTLExpiry(t *testing.T) {
	mr, rdb := newMiniRedis(t)
	cache := NewRedisSSOTokenCache(rdb, "test:idtoken:", nil)
	ctx := context.Background()

	cache.Set(ctx, "u", "a",
		&IssuedSSOToken{Token: "x", ExpiresAt: time.Now().Add(time.Hour)},
		30*time.Second,
	)
	require.NotNil(t, cache.Get(ctx, "u", "a"))

	mr.FastForward(31 * time.Second)
	require.Nil(t, cache.Get(ctx, "u", "a"),
		"key should expire from Redis after TTL")
}

func TestRedisSSOTokenCache_ClockExpiryHonored(t *testing.T) {
	_, rdb := newMiniRedis(t)
	cache := NewRedisSSOTokenCache(rdb, "test:idtoken:", nil)
	ctx := context.Background()

	// Token already past its ExpiresAt — even if Redis still holds it, Get
	// should treat it as a miss.
	tok := &IssuedSSOToken{Token: "stale", ExpiresAt: time.Now().Add(-1 * time.Minute)}
	cache.Set(ctx, "u", "a", tok, time.Minute) // long TTL on the key
	require.Nil(t, cache.Get(ctx, "u", "a"))
}

func TestRedisSSOTokenCache_NilTokenAndZeroTTL(t *testing.T) {
	_, rdb := newMiniRedis(t)
	cache := NewRedisSSOTokenCache(rdb, "test:idtoken:", nil)
	ctx := context.Background()

	cache.Set(ctx, "u", "a", nil, time.Minute)
	cache.Set(ctx, "u", "a", &IssuedSSOToken{Token: "x", ExpiresAt: time.Now().Add(time.Hour)}, 0)

	require.Nil(t, cache.Get(ctx, "u", "a"))
}
