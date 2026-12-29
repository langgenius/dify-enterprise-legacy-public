package data

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

func TestRedisLeaseProvider_AcquireExtendReleaseAndReacquire(t *testing.T) {
	mr := miniredis.RunT(t)
	provider, err := NewRedisLeaseProvider(redisutil.NewDifyRedis(goredis.NewClient(&goredis.Options{Addr: mr.Addr()})))
	require.NoError(t, err)

	const key = "appdeploy:env:bootstrap:lock:test"
	lease, acquired, err := provider.TryAcquire(context.Background(), key, time.Minute)
	require.NoError(t, err)
	require.True(t, acquired)
	require.NotNil(t, lease)
	require.Equal(t, time.Minute, mr.TTL(key))

	require.NoError(t, lease.Extend(context.Background(), 2*time.Minute))
	require.Equal(t, 2*time.Minute, mr.TTL(key))

	require.NoError(t, lease.Release(context.Background()))
	require.False(t, mr.Exists(key))

	lease, acquired, err = provider.TryAcquire(context.Background(), key, time.Minute)
	require.NoError(t, err)
	require.True(t, acquired)
	require.NotNil(t, lease)
}

func TestRedisLeaseProvider_ReportsContentionWithoutError(t *testing.T) {
	mr := miniredis.RunT(t)
	provider, err := NewRedisLeaseProvider(redisutil.NewDifyRedis(goredis.NewClient(&goredis.Options{Addr: mr.Addr()})))
	require.NoError(t, err)

	lease, acquired, err := provider.TryAcquire(context.Background(), "lock", time.Minute)
	require.NoError(t, err)
	require.True(t, acquired)
	require.NotNil(t, lease)

	lease, acquired, err = provider.TryAcquire(context.Background(), "lock", time.Minute)
	require.NoError(t, err)
	require.False(t, acquired)
	require.Nil(t, lease)
}

func TestRedisLeaseProvider_ExtendReportsLeaseLost(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*miniredis.Miniredis, string)
	}{
		{
			name: "deleted",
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
			provider, err := NewRedisLeaseProvider(redisutil.NewDifyRedis(goredis.NewClient(&goredis.Options{Addr: mr.Addr()})))
			require.NoError(t, err)

			lease, acquired, err := provider.TryAcquire(context.Background(), "lock", time.Minute)
			require.NoError(t, err)
			require.True(t, acquired)

			tt.mutate(mr, "lock")
			err = lease.Extend(context.Background(), time.Minute)
			require.True(t, errors.Is(err, biz.ErrLeaseLost))
		})
	}
}

func TestRedisLeaseProvider_ExtendWrapsInfrastructureErrors(t *testing.T) {
	mr := miniredis.RunT(t)
	provider, err := NewRedisLeaseProvider(redisutil.NewDifyRedis(goredis.NewClient(&goredis.Options{Addr: mr.Addr()})))
	require.NoError(t, err)

	lease, acquired, err := provider.TryAcquire(context.Background(), "lock", time.Minute)
	require.NoError(t, err)
	require.True(t, acquired)

	mr.Close()
	err = lease.Extend(context.Background(), time.Minute)
	require.Error(t, err)
	require.ErrorContains(t, err, "extend redis lease")
	require.NotNil(t, errors.Unwrap(err))
	require.False(t, errors.Is(err, biz.ErrLeaseLost))
}

func TestRedisLeaseProvider_RejectsNilRedis(t *testing.T) {
	provider, err := NewRedisLeaseProvider(nil)
	require.Error(t, err)
	require.Nil(t, provider)
}

func TestRedisLeaseProvider_WrapsInfrastructureErrors(t *testing.T) {
	provider, err := NewRedisLeaseProvider(redisutil.NewDifyRedis(goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:0"})))
	require.NoError(t, err)

	lease, acquired, err := provider.TryAcquire(context.Background(), "lock", time.Minute)
	require.Error(t, err)
	require.Contains(t, err.Error(), "acquire redis lease")
	require.False(t, acquired)
	require.Nil(t, lease)
	require.NotErrorIs(t, err, redisutil.ErrorLockAlreadyExists)
}
