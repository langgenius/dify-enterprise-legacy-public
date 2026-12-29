package lock

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

func (s *SpinningDLock) Lock(ctx context.Context, lockName string, ttl time.Duration, timeout time.Duration) LockHandle {
	start := time.Now()
	for {
		if time.Since(start) > timeout {
			return &failedLock{}
		}
		select {
		case <-ctx.Done():
			return &failedLock{}
		default:
			handle := s.l.Lock(ctx, lockName, ttl)
			if handle.IsLocked() {
				return handle
			}
			s.backOff.Wait(ctx)
		}
	}
}

type redisDLock struct {
	redisClient redis.UniversalClient
}

type failedLock struct{}

func (f *failedLock) IsLocked() bool {
	return false
}
func (f *failedLock) Unlock(ctx context.Context) error {
	return nil
}

type redisLockHandle struct {
	err       error
	lockName  string
	clientRef redis.UniversalClient
	lockOwner string
	locked    bool
}

func NewRedisDLockWithClient(redisClient redis.UniversalClient) (DLock, error) {
	return &redisDLock{redisClient: redisClient}, nil
}

func lockKey(lockName string) string {
	return fmt.Sprintf("enterprise:lock:%s", lockName)
}

func (l *redisDLock) Lock(ctx context.Context, lockName string, ttl time.Duration) LockHandle {
	lockOwner := uuid.New().String()
	res := l.redisClient.SetNX(ctx, lockKey(lockName), lockOwner, ttl)

	return &redisLockHandle{
		err:       res.Err(),
		lockName:  lockName,
		clientRef: l.redisClient,
		lockOwner: lockOwner,
		locked:    res.Val(),
	}
}

func (l *redisDLock) WithLock(ctx context.Context, lockName string, ttl time.Duration, fn func() error) error {
	lock := l.Lock(ctx, lockName, ttl)
	if !lock.IsLocked() {
		return ErrorLockNotAcquired
	}
	defer lock.Unlock(ctx)
	return fn()
}

func (l *redisLockHandle) IsLocked() bool {
	return l.locked && l.err == nil
}

func (l *redisLockHandle) Unlock(ctx context.Context) error {
	if !l.IsLocked() {
		return nil
	}

	lockKey := lockKey(l.lockName)

	err := l.clientRef.Watch(ctx, func(tx *redis.Tx) error {
		lock := tx.Get(ctx, lockKey)
		lockOwner, err := lock.Result()
		if err != nil {
			if err == redis.Nil {
				return nil
			}
			return err
		}
		if lockOwner != l.lockOwner {
			return ErrorLockNotOwned
		}

		return tx.Del(ctx, lockKey).Err()
	})
	return err
}
