package data

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

type redisLeaseProvider struct {
	redis *redisutil.DifyRedis
}

type redisLease struct {
	lock *redisutil.DistributedLock
}

func NewRedisLeaseProvider(redis *redisutil.DifyRedis) (biz.LeaseProvider, error) {
	if redis == nil {
		return nil, fmt.Errorf("redis lease provider: redis is required")
	}
	return redisLeaseProvider{redis: redis}, nil
}

func (p redisLeaseProvider) TryAcquire(ctx context.Context, key string, ttl time.Duration) (biz.Lease, bool, error) {
	lock := p.redis.NewDistributedLock(key, ttl)
	if err := lock.Lock(ctx); err != nil {
		if errors.Is(err, redisutil.ErrorLockAlreadyExists) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("acquire redis lease %q: %w", key, err)
	}
	return redisLease{lock: lock}, true, nil
}

func (l redisLease) Extend(ctx context.Context, ttl time.Duration) error {
	extended, err := l.lock.ExtendWithOwnership(ctx, ttl)
	if err != nil {
		return fmt.Errorf("extend redis lease: %w", err)
	}
	if !extended {
		return biz.ErrLeaseLost
	}
	return nil
}

func (l redisLease) Release(ctx context.Context) error {
	return l.lock.Unlock(ctx)
}
