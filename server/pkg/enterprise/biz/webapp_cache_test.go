package biz_test

import (
    "context"
    "testing"

    "github.com/alicebob/miniredis/v2"
    "github.com/redis/go-redis/v9"
    "github.com/stretchr/testify/require"

    "github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

func newRedis(t *testing.T) redis.UniversalClient {
    t.Helper()
    s := miniredis.RunT(t)
    return redis.NewClient(&redis.Options{Addr: s.Addr()})
}

func TestExternallyAccessibleAppsCache_GetMiss(t *testing.T) {
    ctx := context.Background()
    cache := biz.NewExternallyAccessibleAppsCache(newRedis(t))

    got, hit, err := cache.Get(ctx)
    require.NoError(t, err)
    require.False(t, hit)
    require.Nil(t, got)
}

func TestExternallyAccessibleAppsCache_SetThenGet(t *testing.T) {
    ctx := context.Background()
    cache := biz.NewExternallyAccessibleAppsCache(newRedis(t))

    in := []string{"a", "b"}
    require.NoError(t, cache.Set(ctx, in))

    got, hit, err := cache.Get(ctx)
    require.NoError(t, err)
    require.True(t, hit)
    require.Equal(t, in, got)
}

func TestExternallyAccessibleAppsCache_EmptySentinel(t *testing.T) {
    ctx := context.Background()
    cache := biz.NewExternallyAccessibleAppsCache(newRedis(t))

    require.NoError(t, cache.Set(ctx, []string{}))
    got, hit, err := cache.Get(ctx)
    require.NoError(t, err)
    require.True(t, hit, "empty cache should hit sentinel, not miss")
    require.Empty(t, got)
}

func TestExternallyAccessibleAppsCache_Del(t *testing.T) {
    ctx := context.Background()
    cache := biz.NewExternallyAccessibleAppsCache(newRedis(t))

    require.NoError(t, cache.Set(ctx, []string{"a"}))
    require.NoError(t, cache.Del(ctx))

    _, hit, err := cache.Get(ctx)
    require.NoError(t, err)
    require.False(t, hit)
}
