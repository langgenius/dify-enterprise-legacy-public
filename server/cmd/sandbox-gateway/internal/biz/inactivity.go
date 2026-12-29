package biz

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"golang.org/x/sync/errgroup"
)

const (
	// redisKeyPrefix is the key namespace for sandbox inactivity tracking.
	redisKeyPrefix = "enterprise:sandbox:inactive:"

	// Value prefixes stored in enterprise:sandbox:inactive:<sandbox_id> to
	// distinguish in-flight suspension fences and failure backoff/block states
	// from active leases without adding extra Redis keys or Kubernetes Claim
	// annotations.
	activityBackoffPrefix    = "backoff:"
	activityBlockedPrefix    = "blocked:"
	activitySuspendingPrefix = "suspending:"
)

// activityState classifies a published Claim's Redis inactivity key.
type activityState int

const (
	activityIdle activityState = iota
	activityActive
	activityPaused
)

// InactivityTracker keeps a short-lived activity key for the published Claim.
// Its value distinguishes four states:
//   - "<claimName>": active user lease
//   - "suspending:<claimName>": in-flight suspension fence blocking lock-free
//     EnsureAwake touches and KeepAlive SET NX self-heals until archival
//     completes, transitions to backoff/blocked, or the bounded fence TTL expires
//   - "backoff:<claimName>": retryable suspension failure backoff
//   - "blocked:<claimName>": non-retryable suspension failure block
//
// Storing the Claim name prevents a stale informer entry from renewing a
// deleted Claim, and older gateway replicas using EXISTS still treat
// suspending, backoff, and blocked entries as non-idle during rolling upgrades.
type InactivityTracker struct {
	rdb         goredis.UniversalClient
	inactiveTTL time.Duration
	logger      *slog.Logger
}

// NewInactivityTracker creates a tracker backed by the given Redis client.
func NewInactivityTracker(rdb goredis.UniversalClient, inactiveTTL time.Duration, logger *slog.Logger) *InactivityTracker {
	return &InactivityTracker{
		rdb:         rdb,
		inactiveTTL: inactiveTTL,
		logger:      logger,
	}
}

func (t *InactivityTracker) keepAliveInterval(maxInterval time.Duration) time.Duration {
	if maxInterval <= 0 {
		maxInterval = t.inactiveTTL / 2
	}
	return max(time.Millisecond, min(maxInterval, t.inactiveTTL/2))
}

func (t *InactivityTracker) runKeepAlive(ctx context.Context, maxInterval time.Duration, onTick func(context.Context)) func() {
	if t == nil {
		return func() {}
	}
	interval := t.keepAliveInterval(maxInterval)
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				onTick(ctx)
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// touch renews an existing lease. Only lifecycle operations can create one.
func (t *InactivityTracker) touch(ctx context.Context, sandboxID string) {
	key := redisKeyPrefix + sandboxID
	if err := t.rdb.PExpire(ctx, key, t.inactiveTTL).Err(); err != nil {
		t.logger.Warn("failed to touch sandbox inactivity key",
			"sandbox_id", sandboxID, "error", err)
	}
}

// KeepAlive unconditionally refreshes the inactivity key's TTL via PExpire
// while pre-ready provisioning or a non-cold-managed legacy Claim operation runs.
// Callers that have already resolved a live Claim should prefer
// ResolvedPod.KeepAlive returned by SandboxUsecase.EnsureAwake, which binds
// renewals to the specific Claim name and self-heals evicted leases via SET NX.
// Its stop function joins the renewal loop before returning.
func (t *InactivityTracker) KeepAlive(ctx context.Context, sandboxID string, maxInterval time.Duration) func() {
	return t.runKeepAlive(ctx, maxInterval, func(tickCtx context.Context) {
		t.touch(tickCtx, sandboxID)
	})
}

var touchPublishedClaim = goredis.NewScript(`
if redis.call("get", KEYS[1]) == ARGV[1] then
	return redis.call("pexpire", KEYS[1], ARGV[2])
end
return 0`)

func (t *InactivityTracker) touchClaim(ctx context.Context, sandboxID, claimName string) (bool, error) {
	n, err := touchPublishedClaim.Run(ctx, t.rdb, []string{redisKeyPrefix + sandboxID},
		claimName, max(1, t.inactiveTTL.Milliseconds())).Int64()
	return n == 1, err
}

// healClaim atomically recreates a missing inactivity lease for a still-live
// Claim after Redis eviction or restart. SET NX guarantees it never overwrites
// a newer Claim's lease or an active suspending/backoff/blocked state.
func (t *InactivityTracker) healClaim(ctx context.Context, sandboxID, claimName string) (bool, error) {
	return t.rdb.SetNX(ctx, redisKeyPrefix+sandboxID, claimName, t.inactiveTTL).Result()
}

func (t *InactivityTracker) activate(ctx context.Context, sandboxID, claimName string, ttl time.Duration) error {
	return t.rdb.Set(ctx, redisKeyPrefix+sandboxID, claimName, ttl).Err()
}

// beginSuspendScript atomically fences the Claim's inactivity key to
// "suspending:<claimName>" before archival begins so neither lock-free
// EnsureAwake touches nor KeepAlive SET NX self-heals can reopen access to the
// Pod being archived. Paused states (backoff, blocked, suspending) are never
// overwritten; when force is false, an active "<claimName>" lease also aborts
// suspension.
var beginSuspendScript = goredis.NewScript(`
local v = redis.call("get", KEYS[1])
if v == ARGV[2] or v == ARGV[3] or v == ARGV[4] then
	return 0
end
if ARGV[5] ~= "1" and v == ARGV[1] then
	return 0
end
redis.call("set", KEYS[1], ARGV[4], "PX", ARGV[6])
return 1`)

func (t *InactivityTracker) beginSuspend(ctx context.Context, sandboxID, claimName string, force bool, ttl time.Duration) (bool, error) {
	forceFlag := "0"
	if force {
		forceFlag = "1"
	}
	n, err := beginSuspendScript.Run(ctx, t.rdb, []string{redisKeyPrefix + sandboxID},
		claimName,
		activityBackoffPrefix+claimName,
		activityBlockedPrefix+claimName,
		activitySuspendingPrefix+claimName,
		forceFlag,
		max(int64(1), ttl.Milliseconds()),
	).Int64()
	if err != nil {
		return false, fmt.Errorf("failed to fence sandbox suspension %s: %w", sandboxID, err)
	}
	return n == 1, nil
}

func (t *InactivityTracker) markBackoff(ctx context.Context, sandboxID, claimName string, ttl time.Duration) error {
	return t.rdb.Set(ctx, redisKeyPrefix+sandboxID, activityBackoffPrefix+claimName, ttl).Err()
}

var markBackoffIfSuspendingScript = goredis.NewScript(`
if redis.call("get", KEYS[1]) == ARGV[1] then
	redis.call("set", KEYS[1], ARGV[2], "PX", ARGV[3])
	return 1
end
return 0`)

// markBackoffIfSuspending transitions an in-flight suspending fence to backoff
// only if the key still holds "suspending:<claimName>", preserving any
// concurrent reactivation or newer Claim lease.
func (t *InactivityTracker) markBackoffIfSuspending(ctx context.Context, sandboxID, claimName string, ttl time.Duration) (bool, error) {
	n, err := markBackoffIfSuspendingScript.Run(ctx, t.rdb, []string{redisKeyPrefix + sandboxID},
		activitySuspendingPrefix+claimName,
		activityBackoffPrefix+claimName,
		max(int64(1), ttl.Milliseconds()),
	).Int64()
	return n == 1, err
}

func (t *InactivityTracker) markBlocked(ctx context.Context, sandboxID, claimName string, ttl time.Duration) error {
	return t.rdb.Set(ctx, redisKeyPrefix+sandboxID, activityBlockedPrefix+claimName, ttl).Err()
}

var clearClaimActivityScript = goredis.NewScript(`
local v = redis.call("get", KEYS[1])
if v == ARGV[1] or v == ARGV[2] or v == ARGV[3] or v == ARGV[4] then
	return redis.call("del", KEYS[1])
end
return 0`)

func (t *InactivityTracker) clearClaimActivity(ctx context.Context, sandboxID, claimName string) error {
	return clearClaimActivityScript.Run(ctx, t.rdb, []string{redisKeyPrefix + sandboxID},
		claimName,
		activityBackoffPrefix+claimName,
		activityBlockedPrefix+claimName,
		activitySuspendingPrefix+claimName,
	).Err()
}

func (t *InactivityTracker) remove(ctx context.Context, sandboxID string) error {
	return t.rdb.Del(ctx, redisKeyPrefix+sandboxID).Err()
}

// ActivityState reads the inactivity key once and classifies the Claim as
// active, paused (suspending/backoff/blocked), or idle.
func (t *InactivityTracker) ActivityState(ctx context.Context, sandboxID, claimName string) (activityState, error) {
	val, err := t.rdb.Get(ctx, redisKeyPrefix+sandboxID).Result()
	if errors.Is(err, goredis.Nil) {
		return activityIdle, nil
	}
	if err != nil {
		return activityIdle, fmt.Errorf("failed to read sandbox inactivity key %s: %w", sandboxID, err)
	}
	switch val {
	case claimName:
		return activityActive, nil
	case activityBackoffPrefix + claimName, activityBlockedPrefix + claimName, activitySuspendingPrefix + claimName:
		return activityPaused, nil
	default:
		return activityIdle, nil
	}
}

// IsInactive returns true when the sandbox's inactivity key has expired
// (i.e. the key no longer exists in Redis).
func (t *InactivityTracker) IsInactive(ctx context.Context, sandboxID string) (bool, error) {
	key := redisKeyPrefix + sandboxID
	n, err := t.rdb.Exists(ctx, key).Result()
	if err != nil {
		return false, fmt.Errorf("failed to check sandbox inactivity key %s: %w", sandboxID, err)
	}
	return n == 0, nil
}

// Reaper extends active claims and reaps inactive claims. Archive IO runs
// outside the scan so a slow storage operation cannot delay Claim renewals.
type Reaper struct {
	tracker   *InactivityTracker
	sandboxes *SandboxUsecase
	interval  time.Duration
	logger    *slog.Logger
	suspends  errgroup.Group
	cleanups  errgroup.Group
	// cleanupOffset and orphanAfter belong to the single cleanup worker.
	cleanupOffset int64
	orphanAfter   string
}

// NewReaper creates a new Reaper.
func NewReaper(
	tracker *InactivityTracker,
	sandboxes *SandboxUsecase,
	interval time.Duration,
	logger *slog.Logger,
) *Reaper {
	r := &Reaper{
		tracker:   tracker,
		sandboxes: sandboxes,
		interval:  interval,
		logger:    logger,
	}
	r.suspends.SetLimit(cap(sandboxes.coldSlots))
	r.cleanups.SetLimit(1)
	return r
}

// Run starts the reaper loop. It blocks until ctx is cancelled.
func (r *Reaper) Run(ctx context.Context) {
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	defer func() { _ = r.suspends.Wait() }()
	defer func() { _ = r.cleanups.Wait() }()

	r.logger.Info("inactivity reaper started",
		"interval", r.interval,
		"inactive_ttl", r.tracker.inactiveTTL,
	)

	for {
		select {
		case <-ctx.Done():
			r.logger.Info("inactivity reaper stopped")
			return
		case now := <-ticker.C:
			r.sweep(ctx, now)
		}
	}
}

func (r *Reaper) sweep(ctx context.Context, now time.Time) {
	if r.sandboxes.cold != nil {
		r.cleanups.TryGo(func() error {
			r.sandboxes.runColdMaintenance(ctx, now, &r.cleanupOffset, &r.orphanAfter)
			return nil
		})
	}
	claims, err := r.sandboxes.listClaims()
	if err != nil {
		r.logger.Warn("reaper: failed to list sandboxes", "error", err)
		return
	}

	enabled := r.sandboxes.suspensionEnabled()
	maxHotLifetime, hasMaxHotLifetime := EffectiveMaxHotLifetime(r.sandboxes.conf)
	for _, claim := range claims {
		if !isPublishedClaim(claim) || !isClaimReady(claim) {
			continue
		}
		id := logicalSandboxID(claim)
		state, err := r.tracker.ActivityState(ctx, id, claim.Name)
		if err != nil {
			r.logger.Warn("reaper: failed to check inactivity",
				"sandbox_id", id, "error", err)
			continue
		}
		coldManaged := claim.Labels[sandboxIDLabel] != ""
		hotExceeded := hasMaxHotLifetime && !claim.CreationTimestamp.IsZero() &&
			now.Sub(claim.CreationTimestamp.Time) >= maxHotLifetime

		if hotExceeded {
			// Stop extending ShutdownTime without truncating it early so the
			// remaining window can absorb forced suspension and failure backoff.
			if enabled {
				if state == activityPaused {
					continue
				}
				r.suspends.TryGo(func() error {
					if err := r.sandboxes.SuspendSandbox(ctx, id, true); err != nil {
						r.logger.Warn("reaper: failed to force-suspend hot-lifetime sandbox",
							"sandbox_id", id, "error", err)
					}
					return nil
				})
			} else if !coldManaged {
				// During rolling enablement/rollback (enabled=false), never delete
				// cold-managed Claims or touch OSS cold archives: leave them for
				// enabled replicas to suspend or for ShutdownTime to expire naturally.
				if err := r.sandboxes.deleteSandbox(ctx, id, deleteExpiredHot, now); err != nil {
					r.logger.Warn("reaper: failed to delete hot-lifetime sandbox",
						"sandbox_id", id, "error", err)
				}
			}
			continue
		}

		switch state {
		case activityActive:
			if err := r.sandboxes.ExtendShutdownTime(ctx, claim); err != nil {
				r.logger.Warn("reaper: failed to extend sandbox shutdown time", "sandbox_id", id, "error", err)
			}
		case activityPaused:
			// Suspending, backoff, or blocked: neither extend ShutdownTime nor
			// enqueue duplicate suspension attempts.
		case activityIdle:
			// Never extend ShutdownTime for idle Claims (eliminates zombie Pods
			// on repeated suspension failures and during cold rollback).
			if enabled {
				r.suspends.TryGo(func() error {
					if err := r.sandboxes.SuspendSandbox(ctx, id, false); err != nil {
						r.logger.Warn("reaper: failed to suspend inactive sandbox", "sandbox_id", id, "error", err)
					}
					return nil
				})
			} else if !coldManaged {
				if err := r.sandboxes.deleteSandbox(ctx, id, deleteInactiveHot, now); err != nil {
					r.logger.Warn("reaper: failed to delete inactive sandbox", "sandbox_id", id, "error", err)
				}
			}
		}
	}
}
