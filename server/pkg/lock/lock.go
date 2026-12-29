package lock

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v3/errors"
)

var (
	DefaultBackOff       = &fixedIntervalBackOff{duration: 1 * time.Second}
	ErrorLockNotOwned    = errors.NotFound("DISTRIBUTED_LOCK_NOT_OWNED", "lock not owned")
	ErrorLockNotAcquired = errors.NotFound("DISTRIBUTED_LOCK_NOT_ACQUIRED", "lock not acquired")
)

type DLock interface {
	Lock(ctx context.Context, lockName string, ttl time.Duration) LockHandle

	WithLock(ctx context.Context, lockName string, ttl time.Duration, fn func() error) error
}

type LockHandle interface {
	IsLocked() bool
	Unlock(ctx context.Context) error
}

type BackOff interface {
	Wait(ctx context.Context) error
}

type SpinningDLock struct {
	l       DLock
	backOff BackOff
}

type fixedIntervalBackOff struct {
	duration time.Duration
}

func (s *fixedIntervalBackOff) Wait(ctx context.Context) error {
	time.Sleep(s.duration)
	return nil
}

func (s *SpinningDLock) WithLock(ctx context.Context, lockName string, ttl time.Duration, timeout time.Duration, fn func() error) error {
	lh := s.Lock(ctx, lockName, ttl, timeout)
	if !lh.IsLocked() {
		return ErrorLockNotAcquired
	}
	defer lh.Unlock(ctx)
	return fn()
}
func NewSpinningDLock(l DLock, options ...func(*SpinningDLock)) *SpinningDLock {
	ret := &SpinningDLock{
		l:       l,
		backOff: DefaultBackOff,
	}
	for _, option := range options {
		option(ret)
	}
	return ret
}
