package invalidation

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/enforcement"
	"github.com/redis/go-redis/v9"
)

func TestRedisInvalidatorInvalidatesAppMemberships(t *testing.T) {
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { rc.Close() })
	mr.Set(enforcement.ResolveMembershipCacheKey("app-1"), "value")
	mr.Set(enforcement.ResolveMembershipCacheKey("app-2"), "value")
	invalidator := NewInvalidator(rc, slog.New(slog.NewTextHandler(io.Discard, nil)))

	invalidator.InvalidateAppMemberships(context.Background(), []string{"app-1", "app-1", "app-2"})

	if mr.Exists(enforcement.ResolveMembershipCacheKey("app-1")) || mr.Exists(enforcement.ResolveMembershipCacheKey("app-2")) {
		t.Fatal("membership cache keys still exist after invalidation")
	}
}

func TestRedisInvalidatorInvalidatesGroupStates(t *testing.T) {
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { rc.Close() })
	mr.Set(enforcement.ResolveGroupStateCacheKey("group-1"), "value")
	mr.Set(enforcement.ResolveGroupStateCacheKey("group-2"), "value")
	invalidator := NewInvalidator(rc, slog.New(slog.NewTextHandler(io.Discard, nil)))

	invalidator.InvalidateGroups(context.Background(), []string{"group-1", "group-1", "group-2"})

	if mr.Exists(enforcement.ResolveGroupStateCacheKey("group-1")) || mr.Exists(enforcement.ResolveGroupStateCacheKey("group-2")) {
		t.Fatal("group-state cache keys still exist after invalidation")
	}
}

func TestRedisInvalidatorCanInvalidateMembershipsAndGroupsForDelete(t *testing.T) {
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { rc.Close() })
	mr.Set(enforcement.ResolveMembershipCacheKey("app-1"), "value")
	mr.Set(enforcement.ResolveGroupStateCacheKey("group-1"), "value")
	invalidator := NewInvalidator(rc, slog.New(slog.NewTextHandler(io.Discard, nil)))

	invalidator.InvalidateAppMemberships(context.Background(), []string{"app-1"})
	invalidator.InvalidateGroups(context.Background(), []string{"group-1"})

	if mr.Exists(enforcement.ResolveMembershipCacheKey("app-1")) {
		t.Fatal("membership cache key still exists after delete invalidation")
	}
	if mr.Exists(enforcement.ResolveGroupStateCacheKey("group-1")) {
		t.Fatal("group-state cache key still exists after delete invalidation")
	}
}

func TestRedisInvalidatorInvalidatesTokenReachedCacheKey(t *testing.T) {
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { rc.Close() })
	mr.Set(enforcement.ResolveGroupStateCacheKey("group-1"), "state")
	mr.Set(enforcement.TokenReachedCacheKey("group-1"), "1")
	invalidator := NewInvalidator(rc, slog.New(slog.NewTextHandler(io.Discard, nil)))

	invalidator.InvalidateGroups(context.Background(), []string{"group-1"})

	if mr.Exists(enforcement.ResolveGroupStateCacheKey("group-1")) {
		t.Fatal("group state cache key still exists after invalidation")
	}
	if mr.Exists(enforcement.TokenReachedCacheKey("group-1")) {
		t.Fatal("token reached cache key still exists after invalidation")
	}
}
