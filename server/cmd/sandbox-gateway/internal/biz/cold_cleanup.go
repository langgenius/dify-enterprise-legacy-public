package biz

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/langgenius/dify-cloud-kit/oss"
	goredis "github.com/redis/go-redis/v9"

	"github.com/langgenius/dify-enterprise/pkg/objstore"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

const (
	cleanupSettleWindow     = time.Minute
	cleanupBatchSize        = 16
	expiredCleanupBatchSize = 64
	maxOrphanSweepBudget    = 5 * time.Minute
)

// A fresh retry must survive a sweep that finished its storage check before
// the abandoned write landed, including sweeps on other replicas.
var queueColdAttemptCleanup = goredis.NewScript(`
local retainUntil = tonumber(ARGV[2])
local previous = redis.call("zscore", KEYS[1], ARGV[1])
if previous then
	retainUntil = math.max(retainUntil, tonumber(previous) + 1)
end
return redis.call("zadd", KEYS[1], retainUntil, ARGV[1])`)

var removeSettledColdCleanup = goredis.NewScript(`
local retainUntil = redis.call("zscore", KEYS[1], ARGV[1])
if retainUntil and tonumber(retainUntil) == tonumber(ARGV[2]) then
	return redis.call("zrem", KEYS[1], ARGV[1])
end
return 0`)

func (uc *SandboxUsecase) coldCleanupKey() string {
	return "enterprise:sandbox:cold-attempt-cleanup:" + uc.namespace + ":" + uc.cold.keyPrefix
}

func (uc *SandboxUsecase) orphanSweepBudget() time.Duration {
	interval := ResolveOSSColdConfig(uc.conf).OrphanSweepInterval
	if interval <= 0 {
		interval = DefaultColdOrphanSweepInterval
	}
	return max(time.Second, min(interval/2, maxOrphanSweepBudget))
}

func (uc *SandboxUsecase) coldSummaryFromManifest(manifest *ColdManifest) ColdSummary {
	return ColdSummary{
		TenantID:  manifest.TenantID,
		Template:  manifest.Template,
		ExpiresAt: uc.coldArchiveExpiresAt(manifest),
	}
}

// runColdMaintenance runs the two background OSS maintenance tracks under
// cluster-wide single-replica gates:
//  1. High-frequency (every reap_interval): non-blocking lock:expiry gates
//     retryColdAttemptCleanup and O(expired) indexed cold archive expiration.
//  2. Low-frequency (every orphan_sweep_interval): single-key SET NX PX
//     cooldown:orphan gates bucket-wide orphan cleanup and Redis index backfill.
func (uc *SandboxUsecase) runColdMaintenance(ctx context.Context, now time.Time, cleanupOffset *int64, orphanAfter *string) {
	idx := uc.ossColdIndex()
	if idx == nil {
		return
	}

	lockCtx, _, release, err := uc.acquireDistributedLock(ctx, idx.expiryLockKey(), false)
	if err == nil {
		func() {
			defer release()
			*cleanupOffset = uc.retryColdAttemptCleanup(lockCtx, now, *cleanupOffset)
			uc.sweepExpiredColdArchives(lockCtx, now)
		}()
	} else if !errors.Is(err, redisutil.ErrorLockAlreadyExists) && ctx.Err() == nil {
		uc.logger.Warn("failed to acquire cold expiry maintenance lock", "error", err)
	}

	interval := ResolveOSSColdConfig(uc.conf).OrphanSweepInterval
	acquired, err := idx.TryAcquireOrphanCooldown(ctx, interval)
	if err != nil {
		if ctx.Err() == nil {
			uc.logger.Warn("failed to check cold orphan sweep cooldown", "error", err)
		}
		return
	}
	if acquired {
		*orphanAfter = uc.sweepOrphanColdAttempts(ctx, now, *orphanAfter)
	}
}

// sweepExpiredColdArchives pops due sandbox IDs from the Redis expiry ZSET and
// expires each archive without issuing any bucket-wide OSS List calls.
func (uc *SandboxUsecase) sweepExpiredColdArchives(ctx context.Context, now time.Time) {
	ids, err := uc.ossColdIndex().DueExpired(ctx, now, expiredCleanupBatchSize)
	if err != nil {
		uc.logger.Warn("failed to query due expired cold archives", "error", err)
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if err := uc.expireColdArchive(ctx, id, now); err != nil {
			uc.logger.Warn("failed to expire indexed cold sandbox archive", "sandbox_id", id, "error", err)
		}
	}
}

// deleteColdAttempt uses a fresh context for cleanup. An exhausted transfer
// budget defers object I/O to the reaper so the lifecycle slot can be released.
func (uc *SandboxUsecase) deleteColdAttempt(ctx context.Context, sandboxID string, attempt coldAttempt, ambiguous bool, gcKind string) {
	if ctx.Err() == nil {
		timeout := cleanupTimeout
		if deadline, ok := ctx.Deadline(); ok {
			timeout = min(timeout, time.Until(deadline))
		}
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		err := uc.cold.DeleteAttempt(cleanupCtx, sandboxID, attempt)
		cancel()
		if err == nil && !ambiguous {
			if gcKind != "" {
				uc.metrics.recordColdGCDeleted(context.WithoutCancel(ctx), gcKind, 1)
			}
			return
		}
		if err != nil {
			uc.logger.Warn("failed to clean cold archive attempt",
				"sandbox_id", sandboxID, "attempt", attempt.name(), "error", err)
		}
	}

	var retainUntil int64
	if ambiguous {
		// The store can commit an interrupted upload after cleanup succeeds.
		window := max(cleanupSettleWindow, ResolveOSSColdConfig(uc.conf).Timeout)
		retainUntil = time.Now().Add(window).UnixMilli()
	}

	queueCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	entry := fmt.Sprintf("%s/%d/%s", sandboxID, attempt.generation, attempt.token)
	if err := queueColdAttemptCleanup.Run(queueCtx, uc.inactivity.rdb, []string{uc.coldCleanupKey()}, entry, retainUntil).Err(); err != nil {
		uc.logger.Error("failed to queue cold archive cleanup",
			"sandbox_id", sandboxID, "attempt", attempt.name(), "error", err)
	}
}

// retryColdAttemptCleanup advances past each attempted entry, including
// failures. It wraps at the end so failed entries are retried without
// blocking newer work. The offset belongs to the Reaper's cleanup worker.
func (uc *SandboxUsecase) retryColdAttemptCleanup(ctx context.Context, now time.Time, offset int64) int64 {
	ctx, cancel := context.WithTimeout(ctx, cleanupTimeout)
	defer cancel()
	key := uc.coldCleanupKey()
	rdb := uc.inactivity.rdb
	entries, err := rdb.ZRangeWithScores(ctx, key, offset, offset+cleanupBatchSize-1).Result()
	if err == nil && len(entries) == 0 && offset > 0 {
		offset = 0
		entries, err = rdb.ZRangeWithScores(ctx, key, 0, cleanupBatchSize-1).Result()
	}
	if err != nil {
		uc.logger.Warn("failed to read cold archive cleanup queue", "error", err)
		return offset
	}
	for _, record := range entries {
		if ctx.Err() != nil {
			break
		}
		offset++
		entry := record.Member.(string) // Redis sorted set members are strings.
		sandboxID, attempt, valid := parseColdCleanupEntry(entry)
		var removed int64
		if valid {
			if err := uc.cold.DeleteAttempt(ctx, sandboxID, attempt); err != nil {
				uc.logger.Warn("failed to retry cold archive cleanup", "entry", entry, "error", err)
				continue
			}
			if record.Score > float64(now.UnixMilli()) {
				continue
			}
			removed, err = removeSettledColdCleanup.Run(ctx, rdb, []string{key}, entry, record.Score).Int64()
			if err == nil && removed > 0 {
				uc.metrics.recordColdGCDeleted(ctx, "retry_queue", removed)
			}
		} else {
			uc.logger.Warn("discarding malformed cold archive cleanup entry", "entry", entry)
			removed, err = rdb.ZRem(ctx, key, entry).Result()
		}
		if err != nil {
			uc.logger.Warn("failed to remove cold archive cleanup entry", "entry", entry, "error", err)
		}
		offset -= removed
	}
	return offset
}

func parseColdCleanupEntry(entry string) (string, coldAttempt, bool) {
	fields := strings.SplitN(entry, "/", 3)
	if len(fields) == 3 && validSandboxID(fields[0]) {
		generation, err := strconv.ParseInt(fields[1], 10, 64)
		if err == nil && generation > 0 && (fields[2] == "" || validColdAttemptToken(fields[2])) {
			return fields[0], coldAttempt{generation: generation, token: fields[2]}, true
		}
	}
	return "", coldAttempt{}, false
}

// sweepOrphanColdAttempts scans the cold prefix at low frequency to clean
// orphaned objects and uncommitted attempts, expire past-due manifests, and
// backfill missing Redis expiry/summary index entries after a Redis restart.
func (uc *SandboxUsecase) sweepOrphanColdAttempts(ctx context.Context, now time.Time, after string) string {
	ctx, cancel := context.WithTimeout(ctx, uc.orphanSweepBudget())
	defer cancel()

	storage, err := uc.cold.ensureStorage(ctx)
	if err != nil {
		uc.logger.Warn("failed to open storage for cold orphan sweep", "error", err)
		return after
	}
	objects, err := uc.cold.listObjects(ctx, storage, uc.cold.keyPrefix)
	if err != nil {
		uc.logger.Warn("failed to list cold sandbox prefixes", "error", err)
		return after
	}
	ids := make(map[string]struct{})
	for _, object := range objects {
		rel := object.Path
		if object.IsDir && storage.Type() == oss.OSS_TYPE_TENCENT_COS {
			// COS reports directory entries as full keys.
			rel = strings.TrimPrefix(rel, uc.cold.keyPrefix)
		}
		rel = strings.TrimSuffix(rel, "/")
		if rel == "" {
			continue
		}
		id, _, nested := strings.Cut(rel, "/")
		if (object.IsDir || nested) && validSandboxID(id) {
			ids[id] = struct{}{}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		if id <= after {
			continue
		}
		if ctx.Err() != nil {
			return after
		}
		uc.removeOrphanColdAttempts(ctx, storage, id)
		manifest, exists, err := uc.cold.ReadManifest(ctx, id)
		if err != nil {
			uc.logger.Warn("failed to read cold manifest during orphan sweep", "sandbox_id", id, "error", err)
		} else if exists {
			if uc.coldArchiveExpired(manifest, now) {
				if err := uc.expireColdArchive(ctx, id, now); err != nil {
					uc.logger.Warn("failed to expire cold sandbox archive", "sandbox_id", id, "error", err)
				}
			} else {
				uc.backfillColdIndexIfMissing(ctx, id, now, uc.coldArchiveExpiresAt(manifest) != nil)
			}
		}
		after = id
	}
	return ""
}

// backfillColdIndexIfMissing checks Redis read-only in steady state (zero locks)
// and acquires the per-sandbox lifecycle lock before writing when an entry is
// missing, preventing resurrection of an archive concurrently deleted by DeleteSandbox.
func (uc *SandboxUsecase) backfillColdIndexIfMissing(ctx context.Context, id string, now time.Time, hasExpiry bool) {
	idx := uc.ossColdIndex()
	missing, err := idx.NeedsBackfill(ctx, id, hasExpiry)
	if err != nil {
		uc.logger.Warn("failed to check cold archive index backfill", "sandbox_id", id, "error", err)
		return
	}
	if !missing {
		return
	}
	lockCtx, _, release, err := uc.lockLifecycle(ctx, id, false)
	if errors.Is(err, redisutil.ErrorLockAlreadyExists) {
		return
	}
	if err != nil {
		uc.logger.Warn("failed to lock sandbox for cold archive index backfill", "sandbox_id", id, "error", err)
		return
	}
	defer release()

	manifest, exists, err := uc.cold.ReadManifest(lockCtx, id)
	if err != nil {
		uc.logger.Warn("failed to re-read cold manifest for index backfill", "sandbox_id", id, "error", err)
		return
	}
	if !exists || uc.coldArchiveExpired(manifest, now) {
		return
	}
	if err := idx.Upsert(lockCtx, id, uc.coldSummaryFromManifest(manifest)); err != nil {
		uc.logger.Warn("failed to backfill cold archive index", "sandbox_id", id, "error", err)
	}
}

// expireColdArchive deletes a committed cold archive once it expires, unless a
// still-staging Claim is currently restoring from it. Published hot Claims no
// longer shield an already-expired backup generation because EnsureAwake cannot
// wake from it; deleting it prevents stale ZSET entries from spinning every sweep.
func (uc *SandboxUsecase) expireColdArchive(ctx context.Context, id string, now time.Time) error {
	started := time.Now()
	idx := uc.ossColdIndex()

	ctx, lock, release, err := uc.lockLifecycle(ctx, id, false)
	if errors.Is(err, redisutil.ErrorLockAlreadyExists) {
		return nil
	}
	if err != nil {
		return err
	}
	defer release()

	manifest, exists, err := uc.cold.ReadManifest(ctx, id)
	if err != nil {
		uc.metrics.recordTransition(ctx, "expire", "error", transitionErrorReason(err))
		return err
	}
	if !exists {
		_ = idx.Remove(ctx, id)
		return nil
	}
	if !uc.coldArchiveExpired(manifest, now) {
		_ = idx.Upsert(ctx, id, uc.coldSummaryFromManifest(manifest))
		return nil
	}

	claims, err := uc.liveClaims(ctx, id)
	if err != nil {
		uc.metrics.recordTransition(ctx, "expire", "error", transitionErrorReason(err))
		return err
	}
	for _, claim := range claims {
		if isStagingClaim(claim) {
			return nil
		}
	}
	if err := renewLifecycleLock(ctx, lock); err != nil {
		uc.metrics.recordTransition(ctx, "expire", "error", transitionErrorReason(err))
		return err
	}
	uc.deleteColdAttempt(ctx, id, manifest.attempt(), false, "expired")
	if err := idx.Remove(ctx, id); err != nil {
		uc.logger.Warn("failed to remove expired sandbox from cold index", "sandbox_id", id, "error", err)
	}
	uc.metrics.recordTransition(ctx, "expire", "ok", "")
	uc.metrics.recordColdOpDuration(ctx, "expire", time.Since(started))
	return nil
}

func (uc *SandboxUsecase) removeOrphanColdAttempts(ctx context.Context, storage oss.OSS, id string) {
	prefix := uc.cold.sandboxPrefix(id)
	objects, err := uc.cold.listObjects(ctx, storage, prefix)
	if err != nil {
		uc.logger.Warn("failed to list cold sandbox objects", "sandbox_id", id, "error", err)
		return
	}
	for attempt := range unreservedColdAttempts(objects) {
		if ctx.Err() != nil {
			return
		}
		// A listing can straddle a reservation and its part upload. A fresh
		// read after seeing the uploaded object can confirm absence because
		// the writer reserves first and each attempt token is unique.
		_, err := uc.cold.loadObject(ctx, storage, prefix+attempt.reservationKey())
		if objstore.IsObjectMissing(err) {
			if err := uc.cold.DeleteAttempt(ctx, id, attempt); err != nil {
				uc.logger.Warn("failed to delete orphan cold attempt", "sandbox_id", id, "attempt", attempt.name(), "error", err)
			} else {
				uc.metrics.recordColdGCDeleted(ctx, "orphan", 1)
			}
		} else if err != nil {
			uc.logger.Warn("failed to confirm orphan cold attempt", "sandbox_id", id, "attempt", attempt.name(), "error", err)
		}
	}
	if len(uncommittedColdAttempts(objects, coldAttemptsDir)) > 0 {
		uc.removeUncommittedColdAttempts(ctx, storage, id)
	}
}

func unreservedColdAttempts(objects []oss.OSSPath) map[coldAttempt]struct{} {
	attempts := make(map[coldAttempt]struct{})
	reservations := make(map[coldAttempt]struct{})
	for _, object := range objects {
		if object.IsDir {
			continue
		}
		if attempt, reserved, ok := parseColdAttemptObject(object.Path); ok {
			if reserved {
				reservations[attempt] = struct{}{}
			} else {
				attempts[attempt] = struct{}{}
			}
		}
	}
	for attempt := range reservations {
		delete(attempts, attempt)
	}
	return attempts
}

func parseColdAttemptObject(object string) (attempt coldAttempt, reservation, valid bool) {
	name, tail, nested := strings.Cut(object, "/")
	if !nested || tail == "" {
		return coldAttempt{}, false, false
	}
	if name+"/" == coldAttemptsDir {
		if attempt, ok := parseColdReservation(tail); ok {
			return attempt, true, true
		}
		var manifest bool
		name, manifest = strings.CutSuffix(tail, ".json")
		if !manifest {
			return coldAttempt{}, false, false
		}
	}
	attempt, valid = parseColdAttemptName(name)
	return attempt, false, valid
}

func (uc *SandboxUsecase) removeUncommittedColdAttempts(ctx context.Context, storage oss.OSS, id string) {
	lockCtx, lock, release, err := uc.lockLifecycle(ctx, id, false)
	if errors.Is(err, redisutil.ErrorLockAlreadyExists) {
		return
	}
	if err != nil {
		uc.logger.Warn("failed to lock sandbox for cold reservation cleanup", "sandbox_id", id, "error", err)
		return
	}
	defer release()

	// A suspender may have published its manifest since the initial listing.
	objects, err := uc.cold.listObjects(lockCtx, storage, uc.cold.sandboxPrefix(id)+coldAttemptsDir)
	if err != nil {
		uc.logger.Warn("failed to confirm uncommitted cold reservations", "sandbox_id", id, "error", err)
		return
	}
	for _, attempt := range uncommittedColdAttempts(objects, "") {
		if err := renewLifecycleLock(lockCtx, lock); err != nil {
			uc.logger.Warn("failed to renew lock for cold reservation cleanup", "sandbox_id", id, "error", err)
			return
		}
		if err := uc.cold.DeleteAttempt(lockCtx, id, attempt); err != nil {
			uc.logger.Warn("failed to delete uncommitted cold attempt", "sandbox_id", id, "attempt", attempt.name(), "error", err)
		} else {
			uc.metrics.recordColdGCDeleted(lockCtx, "orphan", 1)
		}
	}
}

func uncommittedColdAttempts(objects []oss.OSSPath, metadataPrefix string) []coldAttempt {
	metadata := make(map[string]struct{})
	for _, object := range objects {
		if name, ok := strings.CutPrefix(object.Path, metadataPrefix); ok && !object.IsDir {
			metadata[name] = struct{}{}
		}
	}
	var attempts []coldAttempt
	for name := range metadata {
		if attempt, ok := parseColdReservation(name); ok {
			if _, committed := metadata[attempt.name()+".json"]; !committed {
				attempts = append(attempts, attempt)
			}
		}
	}
	return attempts
}
