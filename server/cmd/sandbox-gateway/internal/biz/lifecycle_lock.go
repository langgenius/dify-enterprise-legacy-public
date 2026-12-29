package biz

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

const (
	lifecycleLockPrefix = "enterprise:sandbox:lock:"
	lifecycleLockTTL    = 30 * time.Second
	lifecycleLockWait   = 25 * time.Second
	cleanupTimeout      = 10 * time.Second
)

var (
	errLifecycleLockLost    = errors.New("sandbox lifecycle lock ownership lost")
	errLifecycleLockTimeout = errors.New("waiting for sandbox lifecycle lock timed out")
)

func (uc *SandboxUsecase) effectiveLockWait() time.Duration {
	if uc.lockWait > 0 {
		return uc.lockWait
	}
	return lifecycleLockWait
}

// lockLifecycle serializes per-sandbox lifecycle mutations across gateway
// replicas. Lock renewal outlives cancellation of the operation until its
// cleanup completes.
func (uc *SandboxUsecase) lockLifecycle(ctx context.Context, sandboxID string, wait bool) (context.Context, *redisutil.DistributedLock, func(), error) {
	return uc.acquireDistributedLock(ctx, lifecycleLockPrefix+sandboxID, wait)
}

func (uc *SandboxUsecase) acquireDistributedLock(ctx context.Context, key string, wait bool) (context.Context, *redisutil.DistributedLock, func(), error) {
	lock := uc.difyRedis.NewDistributedLock(key, lifecycleLockTTL)
	waitCtx, stopWaiting := context.WithTimeout(ctx, uc.effectiveLockWait())
	defer stopWaiting()
	for {
		err := lock.Lock(waitCtx)
		if err == nil {
			break
		}
		if wait && errors.Is(err, context.DeadlineExceeded) && errors.Is(waitCtx.Err(), context.DeadlineExceeded) {
			return nil, nil, nil, fmt.Errorf("%w: %w", errLifecycleLockTimeout, waitCtx.Err())
		}
		if !wait || !errors.Is(err, redisutil.ErrorLockAlreadyExists) {
			return nil, nil, nil, err
		}
		select {
		case <-waitCtx.Done():
			if errors.Is(waitCtx.Err(), context.DeadlineExceeded) {
				return nil, nil, nil, fmt.Errorf("%w: %w", errLifecycleLockTimeout, waitCtx.Err())
			}
			return nil, nil, nil, waitCtx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}

	opCtx, cancel := context.WithCancelCause(ctx)
	renewCtx, stopRenewing := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(lifecycleLockTTL / 3)
		defer ticker.Stop()
		for {
			select {
			case <-renewCtx.Done():
				return
			case <-ticker.C:
				if err := renewLifecycleLock(renewCtx, lock); err != nil {
					cancel(err)
					return
				}
			}
		}
	}()
	release := func() {
		stopRenewing()
		<-done
		cancel(nil)
		clCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
		defer stop()
		if err := lock.Unlock(clCtx); err != nil {
			uc.logger.Warn("failed to unlock distributed lock", "lock_key", key, "error", err)
		}
	}
	return opCtx, lock, release, nil
}

func renewLifecycleLock(ctx context.Context, lock *redisutil.DistributedLock) error {
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ok, err := lock.ExtendWithOwnership(checkCtx, lifecycleLockTTL)
	if err != nil {
		return fmt.Errorf("renew sandbox lifecycle lock: %w", err)
	}
	if !ok {
		return errLifecycleLockLost
	}
	return nil
}
