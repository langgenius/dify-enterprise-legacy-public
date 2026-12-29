package plugincredential

import (
	"log/slog"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

func newCacheTest(t *testing.T) (*CredentialSyncHelper, *miniredis.Miniredis) {
	t.Helper()
	store := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: store.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	return NewCredentialSyncHelper(nil, redisutil.NewDifyRedis(client), slog.Default()), store
}

func TestRevokeCache_WorkspaceCredentials(t *testing.T) {
	t.Parallel()
	helper, store := newCacheTest(t)
	stale := []string{
		"provider_credentials:v2:tenant_id:a:id:provider",
		"provider_model_credentials:v2:tenant_id:a:id:model",
		"load_balancing_provider_model_credentials:v2:tenant_id:a:id:config",
	}
	keep := []string{
		"provider_credentials:tenant_id:a:id:legacy",
		"provider_credentials:other:tenant_id:a:id:provider",
		"tool_credentials:tenant_id:a:provider:org/tool/tool:credential_id:one",
		"provider_credentials:v2:tenant_id:ab:id:provider",
		"provider_configurations:tenant:ab:source:provider_models:version",
		"provider_configurations:v2:tenant:a:source:provider_models:v:7",
	}
	for _, keys := range [][]string{stale, keep} {
		for _, key := range keys {
			require.NoError(t, store.Set(key, "cached"))
		}
	}
	const version = "provider_configurations:tenant:a:source:provider_models:version"
	require.NoError(t, store.Set(version, "7"))
	store.SetTTL(version, time.Second)

	require.NoError(t, helper.RevokeCache(t.Context(), "a"))
	for _, key := range stale {
		require.False(t, store.Exists(key), key)
	}
	for _, key := range keep {
		value, err := store.Get(key)
		require.NoError(t, err)
		require.Equal(t, "cached", value, key)
	}
	for source, want := range map[string]string{
		"provider_models":                 "8",
		"provider_credentials":            "1",
		"provider_model_credentials":      "1",
		"provider_load_balancing_configs": "1",
	} {
		key := "provider_configurations:tenant:a:source:" + source + ":version"
		value, err := store.Get(key)
		require.NoError(t, err)
		require.Equal(t, want, value, source)
		require.Equal(t, 360*time.Second, store.TTL(key), source)
	}
	require.NoError(t, helper.RevokeCache(t.Context(), "a"))
}

func TestRevokeCache_WildcardOnlyClearsLegacyModels(t *testing.T) {
	t.Parallel()
	helper, store := newCacheTest(t)
	keep := []string{
		"provider_credentials:v2:tenant_id:a:id:provider",
		"tool_credentials:tenant_id:b:provider:tool:credential_id:one",
	}
	for _, key := range keep {
		require.NoError(t, store.Set(key, "cached"))
	}
	require.NoError(t, store.Set("provider_credentials:tenant_id:a:id:provider", "old"))
	require.NoError(t, store.Set("provider_model_credentials:tenant_id:b:id:model", "old"))
	require.NoError(t, store.Set("load_balancing_provider_model_credentials:tenant_id:b:id:config", "old"))
	require.NoError(t, helper.RevokeCache(t.Context(), "*"))
	require.ElementsMatch(t, keep, store.Keys())
}

func TestRevokeCache_VersionFailurePreservesDecryptedCache(t *testing.T) {
	t.Parallel()
	helper, store := newCacheTest(t)
	const key = "provider_model_credentials:v2:tenant_id:a:id:model"
	require.NoError(t, store.Set(key, "cached"))
	require.NoError(t, store.Set("provider_configurations:tenant:a:source:provider_models:version", "invalid"))
	require.Error(t, helper.RevokeCache(t.Context(), "a"))
	require.True(t, store.Exists(key))
}
