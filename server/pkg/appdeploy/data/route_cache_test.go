package data

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

func TestRouteCacheDigest_MatchesSharedRouteDigest(t *testing.T) {
	const secret = "shared-inner-secret"
	rc, err := NewRouteCache(newRedisForRouteCacheTest(t), routeCacheConfig(secret))
	require.NoError(t, err)

	const token = "app-abc123"
	require.Equal(t, apprunnerroute.RouteDigest(secret, token), rc.digest(token))
}

func TestNewRouteCacheRejectsMissingAPISecretConfig(t *testing.T) {
	tests := []struct {
		name  string
		redis *redisutil.DifyRedis
		conf  *conf.Server
	}{
		{name: "nil config", redis: newRedisForRouteCacheTest(t)},
		{name: "nil enterprise config", redis: newRedisForRouteCacheTest(t), conf: &conf.Server{}},
		{name: "empty api secret key", redis: newRedisForRouteCacheTest(t), conf: routeCacheConfig("")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cache, err := NewRouteCache(tt.redis, tt.conf)
			require.Error(t, err)
			require.Nil(t, cache)
		})
	}
}

func TestRouteCacheStoresAndDeletesRoutes(t *testing.T) {
	mini := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	cache, err := NewRouteCache(redisutil.NewDifyRedis(client), routeCacheConfig("secret"))
	require.NoError(t, err)

	const token = "app-abc123"
	resolution := apprunnerroute.APITokenResolution{
		Decision: apprunnerroute.APITokenAvailable,
		Route:    &apprunnerroute.CachedRoute{AppID: "app-1"},
	}
	require.NoError(t, cache.SetRoute(context.Background(), token, resolution))

	key := apprunnerroute.RouteCacheKey(cache.digest(token))
	require.True(t, mini.Exists(key))
	require.Equal(t, apprunnerroute.RouteCacheMaxAge, mini.TTL(key))
	stored, err := client.Get(context.Background(), key).Result()
	require.NoError(t, err)
	var storedResolution apprunnerroute.APITokenResolution
	require.NoError(t, json.Unmarshal([]byte(stored), &storedResolution))
	require.Equal(t, resolution, storedResolution)

	require.NoError(t, cache.InvalidateRoute(context.Background(), token))
	require.False(t, mini.Exists(key))
}

func TestRouteCacheUsesShortTTLForDeploymentCutover(t *testing.T) {
	mini := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	cache, err := NewRouteCache(redisutil.NewDifyRedis(client), routeCacheConfig("secret"))
	require.NoError(t, err)

	const token = "app-cutover"
	resolution := apprunnerroute.APITokenResolution{
		Decision: apprunnerroute.APITokenDeploymentPending,
		Route: &apprunnerroute.CachedRoute{
			TenantID:      uuid.NewString(),
			AppID:         uuid.NewString(),
			EnvironmentID: uuid.NewString(),
		},
		RouteEpoch:  3,
		CutoverDeny: true,
	}
	require.NoError(t, cache.SetRoute(t.Context(), token, resolution))

	key := apprunnerroute.RouteCacheKey(cache.digest(token))
	require.Equal(t, deploymentCutoverRouteTTL, mini.TTL(key))
	require.Less(t, mini.TTL(key), time.Minute)
}

func TestRouteCacheSetRouteIfAbsentKeepsAnExistingEntry(t *testing.T) {
	mini := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	cache, err := NewRouteCache(redisutil.NewDifyRedis(client), routeCacheConfig("secret"))
	require.NoError(t, err)

	const token = "app-abc123"
	key := apprunnerroute.RouteCacheKey(cache.digest(token))
	revoked := apprunnerroute.APITokenResolution{Decision: apprunnerroute.APITokenRevoked}
	require.NoError(t, cache.SetRouteIfAbsent(t.Context(), token, revoked))
	require.Equal(t, apprunnerroute.RouteCacheMaxAge, mini.TTL(key))
	require.Equal(t, revoked, storedResolutionAt(t, client, key))

	serving := apprunnerroute.APITokenResolution{
		Decision: apprunnerroute.APITokenAvailable,
		Route:    &apprunnerroute.CachedRoute{AppID: "app-1"},
	}
	require.NoError(t, cache.SetRoute(t.Context(), token, serving),
		"a positive prime replaces the rejection it raced")
	require.NoError(t, cache.SetRouteIfAbsent(t.Context(), token, revoked))

	require.Equal(t, serving, storedResolutionAt(t, client, key),
		"a late not-found verdict must not revoke a route that already resolved")
}

func storedResolutionAt(t *testing.T, client goredis.UniversalClient, key string) apprunnerroute.APITokenResolution {
	t.Helper()
	raw, err := client.Get(t.Context(), key).Bytes()
	require.NoError(t, err)
	var resolution apprunnerroute.APITokenResolution
	require.NoError(t, json.Unmarshal(raw, &resolution))
	return resolution
}

func TestRouteCacheRejectsStaleRouteEpoch(t *testing.T) {
	mini := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	cache, err := NewRouteCache(redisutil.NewDifyRedis(client), routeCacheConfig("secret"))
	require.NoError(t, err)

	scope := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	const token = "app-abc123"
	resolution := apprunnerroute.APITokenResolution{
		Decision: apprunnerroute.APITokenAvailable,
		Route: &apprunnerroute.CachedRoute{
			TenantID: scope.TenantID.String(), AppID: scope.AppID.String(), EnvironmentID: scope.EnvironmentID.String(),
		},
		RouteEpoch: 1,
	}
	require.NoError(t, cache.SetRoute(t.Context(), token, resolution))
	require.NoError(t, cache.AdvanceRouteEpoch(t.Context(), scope, 2))
	require.NoError(t, cache.InvalidateRoute(t.Context(), token))

	require.NoError(t, cache.SetRoute(t.Context(), token, resolution))
	routeKey := apprunnerroute.RouteCacheKey(cache.digest(token))
	require.False(t, mini.Exists(routeKey), "a resolver using the old access setting must not recreate the route")

	resolution.RouteEpoch = 2
	require.NoError(t, cache.SetRoute(t.Context(), token, resolution))
	require.True(t, mini.Exists(routeKey))
}

func TestRouteCacheBumpedGenerationRejectsCapturedPrime(t *testing.T) {
	mini := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	cache, err := NewRouteCache(redisutil.NewDifyRedis(client), routeCacheConfig("secret"))
	require.NoError(t, err)

	scope := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	captured, err := cache.RouteEpoch(t.Context(), scope)
	require.NoError(t, err)
	require.Zero(t, captured, "a scope without invalidations starts at generation zero")

	const token = "app-abc123"
	resolution := apprunnerroute.APITokenResolution{
		Decision: apprunnerroute.APITokenAvailable,
		Route: &apprunnerroute.CachedRoute{
			TenantID: scope.TenantID.String(), AppID: scope.AppID.String(), EnvironmentID: scope.EnvironmentID.String(),
		},
		RouteEpoch: captured,
	}
	require.NoError(t, cache.BumpRouteEpoch(t.Context(), scope))
	require.NoError(t, cache.SetRoute(t.Context(), token, resolution))
	routeKey := apprunnerroute.RouteCacheKey(cache.digest(token))
	require.False(t, mini.Exists(routeKey), "a prime fenced on a generation captured before the bump must lose")

	current, err := cache.RouteEpoch(t.Context(), scope)
	require.NoError(t, err)
	require.Equal(t, captured+1, current)
	resolution.RouteEpoch = current
	require.NoError(t, cache.SetRoute(t.Context(), token, resolution))
	require.True(t, mini.Exists(routeKey))
}

func TestRouteCacheStoresFindsAndDeletesRevocations(t *testing.T) {
	mini := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	cache, err := NewRouteCache(
		redisutil.NewDifyRedis(client),
		routeCacheConfig("secret"),
	)
	require.NoError(t, err)

	ctx := t.Context()
	id := biz.RouteRevocationID("api-key:" + uuid.NewString())
	tokens := []string{"app-first", "app-second"}
	missing, err := cache.FindRevocation(ctx, id)
	require.NoError(t, err)
	require.Nil(t, missing)

	entries, err := cache.PutRevocation(ctx, id, tokens)
	require.NoError(t, err)
	require.Equal(t, []string{cache.digest("app-first"), cache.digest("app-second")}, entries,
		"the ledger must keep the cache entries, not the tokens the caller passed in")
	key := routeRevocationKey(id)
	require.True(t, mini.Exists(key))
	require.Equal(t, time.Duration(0), mini.TTL(key), "failed revocations must remain retryable until explicitly completed")
	stored, err := cache.FindRevocation(ctx, id)
	require.NoError(t, err)
	require.Equal(t, entries, stored)

	require.NoError(t, cache.DeleteRevocation(ctx, id))
	require.False(t, mini.Exists(key), "successful revocation must not leave a retry record")
}

func routeCacheConfig(secret string) *conf.Server {
	return &conf.Server{Enterprise: &conf.Server_Enterprise{ApiSecretKey: secret}}
}

func newRedisForRouteCacheTest(t *testing.T) *redisutil.DifyRedis {
	client := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:0"})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	return redisutil.NewDifyRedis(client)
}
