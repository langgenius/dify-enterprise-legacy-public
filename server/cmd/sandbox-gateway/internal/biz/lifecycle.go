package biz

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/sandboxpod"
	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/sandboxruntime"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	sandboxv1beta1 "sigs.k8s.io/agent-sandbox/extensions/api/v1beta1"
)

type awakeClaim struct {
	host      string
	claimName string
}

type deleteMode int

const (
	// deleteFull removes all Claims, Redis activity, OSS cold archives, and cold index entries.
	deleteFull deleteMode = iota
	// deleteInactiveHot non-blockingly deletes an idle non-cold-managed Claim without touching OSS.
	deleteInactiveHot
	// deleteExpiredHot non-blockingly deletes a max_hot_lifetime-exceeded non-cold-managed Claim without touching OSS.
	deleteExpiredHot
)

// coldArchiveExpiresAt returns the archive's effective expiration timestamp,
// preferring the frozen manifest.ExpiresAt and falling back to SuspendedAt +
// effective retention_ttl for legacy archives. A nil result means no expiry.
func (uc *SandboxUsecase) coldArchiveExpiresAt(manifest *ColdManifest) *time.Time {
	if manifest == nil {
		return nil
	}
	if manifest.ExpiresAt != nil {
		exp := manifest.ExpiresAt.UTC()
		return &exp
	}
	ttl := ResolveOSSColdConfig(uc.conf).RetentionTTL
	if ttl > 0 && !manifest.SuspendedAt.IsZero() {
		exp := manifest.SuspendedAt.Add(ttl).UTC()
		return &exp
	}
	return nil
}

// coldArchiveExpired reports whether a suspended archive has outlived its
// frozen ExpiresAt or, for legacy manifests without ExpiresAt, its effective
// retention_ttl. A missing suspension timestamp keeps pre-expiry archives resumable.
func (uc *SandboxUsecase) coldArchiveExpired(manifest *ColdManifest, now time.Time) bool {
	exp := uc.coldArchiveExpiresAt(manifest)
	return exp != nil && !now.Before(*exp)
}

func (uc *SandboxUsecase) resolvedPod(sandboxID, claimName, host string) sandboxpod.ResolvedPod {
	return sandboxpod.ResolvedPod{
		Host: host,
		KeepAlive: func(ctx context.Context, maxInterval time.Duration) func() {
			return uc.keepClaimAlive(ctx, sandboxID, claimName, maxInterval)
		},
	}
}

// keepClaimAlive renews the bound Claim's inactivity lease while a long-lived
// request or snapshot operation runs. If the Redis key was evicted while the
// Claim is still published and Ready in the local informer, it self-heals the
// lease via SET NX so it never overwrites a newer Claim or
// suspending/backoff/blocked state.
func (uc *SandboxUsecase) keepClaimAlive(ctx context.Context, sandboxID, claimName string, maxInterval time.Duration) func() {
	return uc.inactivity.runKeepAlive(ctx, maxInterval, func(tickCtx context.Context) {
		uc.touchOrHealClaim(tickCtx, sandboxID, claimName)
	})
}

func (uc *SandboxUsecase) touchOrHealClaim(ctx context.Context, sandboxID, claimName string) {
	touched, err := uc.inactivity.touchClaim(ctx, sandboxID, claimName)
	if err != nil {
		if ctx.Err() == nil {
			uc.logger.Warn("failed to touch sandbox inactivity key",
				"sandbox_id", sandboxID, "claim", claimName, "error", err)
		}
		return
	}
	if touched {
		return
	}
	claim, err := uc.cachedClaim(sandboxID)
	if err != nil || claim == nil || claim.Name != claimName || !isClaimReady(claim) {
		return
	}
	healed, err := uc.inactivity.healClaim(ctx, sandboxID, claimName)
	if err != nil {
		if ctx.Err() == nil {
			uc.logger.Warn("failed to self-heal sandbox inactivity key",
				"sandbox_id", sandboxID, "claim", claimName, "error", err)
		}
		return
	}
	if healed {
		uc.metrics.recordKeepAliveSelfHeal(ctx)
		uc.logger.Info("self-healed sandbox inactivity key",
			"sandbox_id", sandboxID, "claim", claimName)
	}
}

// EnsureAwake renews the cached Claim's lease or serializes with a lifecycle
// transition. Any missing or non-active lease (including suspending, backoff,
// or blocked markers) makes the lock-free fast path ineligible even while the
// informer still has a Ready object, forcing callers to wait on lockLifecycle.
func (uc *SandboxUsecase) EnsureAwake(ctx context.Context, sandboxID string) (sandboxpod.ResolvedPod, error) {
	if !validSandboxID(sandboxID) {
		return sandboxpod.ResolvedPod{}, ErrSandboxNotFound(sandboxID)
	}
	claim, err := uc.cachedClaim(sandboxID)
	if err != nil {
		return sandboxpod.ResolvedPod{}, errSandboxUnavailable(err)
	}
	if claim != nil && isClaimReady(claim) {
		host, err := uc.claimHost(claim)
		if err != nil {
			return sandboxpod.ResolvedPod{}, errSandboxUnavailable(err)
		}
		touched, err := uc.inactivity.touchClaim(ctx, sandboxID, claim.Name)
		if err != nil {
			return sandboxpod.ResolvedPod{}, errSandboxUnavailable(err)
		}
		if touched {
			return uc.resolvedPod(sandboxID, claim.Name, host), nil
		}
	}

	// A caller can time out while the new Pod is still being provisioned.
	// Share the bounded wake with its other callers and let it finish for
	// their next request if they disconnect.
	result := uc.resumes.DoChan(sandboxID, func() (any, error) {
		timeout := uc.effectiveLockWait() + uc.readyTimeout + ResolveOSSColdConfig(uc.conf).Timeout
		opCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()
		return uc.ensureAwakeLocked(opCtx, sandboxID)
	})
	select {
	case <-ctx.Done():
		return sandboxpod.ResolvedPod{}, errSandboxUnavailable(ctx.Err())
	case res := <-result:
		if res.Err != nil {
			if IsSandboxNotFound(res.Err) {
				return sandboxpod.ResolvedPod{}, res.Err
			}
			return sandboxpod.ResolvedPod{}, errSandboxUnavailable(res.Err)
		}
		resolved := res.Val.(awakeClaim)
		return uc.resolvedPod(sandboxID, resolved.claimName, resolved.host), nil
	}
}

func (uc *SandboxUsecase) ensureAwakeLocked(ctx context.Context, sandboxID string) (awakeClaim, error) {
	ctx, lock, release, err := uc.lockLifecycle(ctx, sandboxID, true)
	if err != nil {
		return awakeClaim{}, err
	}
	defer release()

	claims, err := uc.liveClaims(ctx, sandboxID)
	if err != nil {
		return awakeClaim{}, err
	}
	staging := false
	for _, claim := range claims {
		if isPublishedClaim(claim) {
			if !isClaimReady(claim) {
				return awakeClaim{}, fmt.Errorf("sandbox %s is not ready", sandboxID)
			}
			host, err := uc.claimHost(claim)
			if err != nil {
				return awakeClaim{}, err
			}
			if err := renewLifecycleLock(ctx, lock); err != nil {
				return awakeClaim{}, err
			}
			if err := uc.fenceClaimReactivation(ctx, claim); err != nil {
				return awakeClaim{}, err
			}
			if err := renewLifecycleLock(ctx, lock); err != nil {
				return awakeClaim{}, err
			}
			if err := uc.inactivity.activate(ctx, sandboxID, claim.Name, uc.inactivity.inactiveTTL); err != nil {
				return awakeClaim{}, err
			}
			return awakeClaim{host: host, claimName: claim.Name}, nil
		}
		staging = staging || (claim.DeletionTimestamp == nil && !isClaimExpired(claim))
	}
	if uc.cold != nil {
		timeout := ResolveOSSColdConfig(uc.conf).Timeout
		readCtx, cancel := context.WithTimeout(ctx, timeout)
		started := time.Now()
		manifest, exists, err := uc.cold.ReadManifest(readCtx, sandboxID)
		cancel()
		if err != nil {
			return awakeClaim{}, err
		}
		if exists {
			if uc.coldArchiveExpired(manifest, time.Now()) {
				return awakeClaim{}, ErrSandboxNotFound(sandboxID)
			}
			if strings.TrimSpace(uc.conf.GetRuntime().GetAuthToken()) == "" {
				return awakeClaim{}, fmt.Errorf("resuming a sandbox requires runtime.auth_token")
			}
			remaining := timeout - time.Since(started)
			if remaining <= 0 {
				return awakeClaim{}, context.DeadlineExceeded
			}
			return uc.resumeSandbox(ctx, lock, sandboxID, manifest, claims, remaining)
		}
	}
	if staging {
		return awakeClaim{}, fmt.Errorf("sandbox %s is being initialized", sandboxID)
	}
	return awakeClaim{}, ErrSandboxNotFound(sandboxID)
}

func (uc *SandboxUsecase) resumeSandbox(ctx context.Context, lock *redisutil.DistributedLock, sandboxID string, manifest *ColdManifest, oldClaims []*sandboxv1beta1.SandboxClaim, timeout time.Duration) (res awakeClaim, retErr error) {
	started := time.Now()
	defer func() {
		if retErr != nil {
			uc.metrics.recordTransition(ctx, "resume", "error", transitionErrorReason(retErr))
			return
		}
		uc.metrics.recordTransition(ctx, "resume", "ok", "")
		uc.metrics.recordColdOpDuration(ctx, "resume", time.Since(started))
		uc.metrics.recordColdArchiveBytes(ctx, "resume", manifest.TotalBytes)
	}()

	select {
	case uc.coldSlots <- struct{}{}:
		defer func() { <-uc.coldSlots }()
	default:
		return awakeClaim{}, errColdCapacityExhausted
	}

	// A crashed restorer may have left an unpublished Claim. Always restore
	// on a fresh runtime so no partial extraction becomes visible.
	for _, old := range oldClaims {
		if old.DeletionTimestamp == nil {
			if err := uc.deleteClaim(ctx, old, false); err != nil {
				return awakeClaim{}, err
			}
		}
	}
	claim, err := uc.provisionClaim(ctx, sandboxID, manifest.TenantID, manifest.Template, nil, true)
	if err != nil {
		return awakeClaim{}, err
	}
	published := false
	defer func() {
		if !published {
			uc.discardInitializingClaim(ctx, claim)
		}
	}()

	host, err := uc.claimHost(claim)
	if err != nil {
		return awakeClaim{}, err
	}
	restoreCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	src, err := uc.cold.NewChunkReader(restoreCtx, sandboxID, manifest)
	if err != nil {
		return awakeClaim{}, err
	}
	if _, err := uc.runtime.RestoreStateStream(restoreCtx, host, src); err != nil {
		// sandboxruntime wraps http.Client.Do reader errors as ErrUnreachable,
		// so consult src.Err() first to preserve errColdStorage / errColdRestoreFailed.
		if srcErr := src.Err(); errors.Is(srcErr, errColdStorage) || errors.Is(srcErr, errColdRestoreFailed) {
			return awakeClaim{}, fmt.Errorf("restore sandbox state: %w", srcErr)
		}
		if errors.Is(err, errColdStorage) || errors.Is(err, errColdRestoreFailed) {
			return awakeClaim{}, fmt.Errorf("restore sandbox state: %w", err)
		}
		return awakeClaim{}, fmt.Errorf("%w: restore sandbox state: %w", errColdRestoreFailed, err)
	}
	if !src.verified.Load() {
		return awakeClaim{}, fmt.Errorf("%w: sandbox runtime did not read the complete cold archive", errColdRestoreFailed)
	}
	if err := renewLifecycleLock(restoreCtx, lock); err != nil {
		return awakeClaim{}, err
	}
	if err := uc.publishClaim(restoreCtx, claim); err != nil {
		return awakeClaim{}, err
	}
	published = true
	uc.logger.Info("sandbox resumed", "sandbox_id", sandboxID, "claim", claim.Name, "generation", manifest.Generation)
	return awakeClaim{host: host, claimName: claim.Name}, nil
}

// SuspendSandbox commits a verified cold archive before releasing the Pod.
// Under the lifecycle lock it atomically fences the Claim's Redis activity key
// to "suspending:<claimName>" before reading runtime state so neither the
// lock-free EnsureAwake fast path nor KeepAlive SET NX self-heals can reopen
// access to the Pod during archival. When force is true (max_hot_lifetime
// exceeded), suspension bypasses the active-lease check so active sandboxes
// still archive best-effort before release, while still honoring paused
// (suspending/backoff/blocked) states so failed or in-flight Claims do not
// thrash.
func (uc *SandboxUsecase) SuspendSandbox(ctx context.Context, sandboxID string, force bool) error {
	if !uc.suspensionEnabled() || !validSandboxID(sandboxID) {
		return nil
	}
	select {
	case uc.coldSlots <- struct{}{}:
		defer func() { <-uc.coldSlots }()
	default:
		return nil
	}
	ctx, lock, release, err := uc.lockLifecycle(ctx, sandboxID, false)
	if errors.Is(err, redisutil.ErrorLockAlreadyExists) {
		return nil
	}
	if err != nil {
		return err
	}
	defer release()
	claims, err := uc.liveClaims(ctx, sandboxID)
	if err != nil {
		return err
	}
	effective := ResolveOSSColdConfig(uc.conf)
	for _, claim := range claims {
		if isPublishedClaim(claim) && isClaimReady(claim) {
			if err := renewLifecycleLock(ctx, lock); err != nil {
				return err
			}
			fenceTTL := max(time.Millisecond, effective.Timeout+cleanupTimeout)
			fenced, err := uc.inactivity.beginSuspend(ctx, sandboxID, claim.Name, force, fenceTTL)
			if err != nil {
				return err
			}
			if !fenced {
				return nil
			}
			saveCtx, cancel := context.WithTimeout(ctx, effective.Timeout)
			defer cancel()
			return uc.suspendClaim(saveCtx, lock, claim, effective)
		}
	}
	return nil
}

func classifyNonRetryableSuspendError(err error) (string, bool) {
	switch {
	case errors.Is(err, sandboxruntime.ErrSizeExceeded):
		return "size_exceeded", true
	case errors.Is(err, ErrWarmPoolNotFound):
		return "warm_pool_not_found", true
	case errors.Is(err, errColdGenerationOverflow):
		return "generation_overflow", true
	default:
		return "", false
	}
}

func transitionErrorReason(err error) string {
	if sub := classifyUnavailableSubReason(err); sub != "" {
		return sub
	}
	if reason, ok := classifyNonRetryableSuspendError(err); ok {
		return reason
	}
	switch {
	case errors.Is(err, sandboxruntime.ErrBusy):
		return "runtime_busy"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, errLifecycleLockLost):
		return "lock_lost"
	default:
		return "error"
	}
}

func (uc *SandboxUsecase) suspendBackoffTTL() time.Duration {
	backoffTTL := min(uc.inactivity.inactiveTTL, 5*time.Minute)
	if backoffTTL <= 0 {
		return time.Minute
	}
	return backoffTTL
}

func (uc *SandboxUsecase) suspendClaim(ctx context.Context, lock *redisutil.DistributedLock, claim *sandboxv1beta1.SandboxClaim, effective OSSColdConfig) (retErr error) {
	started := time.Now()
	sandboxID := logicalSandboxID(claim)
	var attempt coldAttempt
	var previous *ColdManifest
	var committed, deleteAttempted bool
	defer func() {
		if retErr == nil {
			return
		}
		// This attempt owns its objects even after losing the lease. Revoke
		// its reservation before cleanup so an ambiguous Put stays invisible.
		if attempt.token != "" && !committed {
			uc.deleteColdAttempt(ctx, sandboxID, attempt, true, "")
		}
		stateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
		defer cancel()

		handleDeleteFailure := func(err error) {
			uc.metrics.recordTransition(stateCtx, "suspend", "error", transitionErrorReason(err))
			// deleteClaim failed (RV conflict or transient K8s error): never clear
			// or overwrite a lease another replica may have reactivated after lock
			// loss. Only if we still own the lock and our suspending fence is still
			// present, transition it into bounded backoff so the Claim neither
			// becomes a zombie Pod nor remains marked suspending for the full
			// archive timeout.
			if lockErr := renewLifecycleLock(stateCtx, lock); lockErr == nil {
				if _, backoffErr := uc.inactivity.markBackoffIfSuspending(stateCtx, sandboxID, claim.Name, uc.suspendBackoffTTL()); backoffErr != nil {
					uc.logger.Warn("failed to back off sandbox suspension after delete failure",
						"sandbox_id", sandboxID, "claim", claim.Name, "error", backoffErr)
				}
			}
		}

		if deleteAttempted {
			handleDeleteFailure(retErr)
			return
		}

		reason, nonRetryable := classifyNonRetryableSuspendError(retErr)
		if !nonRetryable {
			uc.metrics.recordTransition(stateCtx, "suspend", "backoff", transitionErrorReason(retErr))
			if err := renewLifecycleLock(stateCtx, lock); err != nil {
				return
			}
			if err := uc.inactivity.markBackoff(stateCtx, sandboxID, claim.Name, uc.suspendBackoffTTL()); err != nil {
				uc.logger.Warn("failed to back off sandbox suspension", "sandbox_id", sandboxID, "error", err)
			}
			return
		}

		if effective.Enabled && ResolveWorkspaceColdFailurePolicy(uc.conf) == ColdFailurePolicyDelete {
			if err := renewLifecycleLock(stateCtx, lock); err != nil {
				return
			}
			if delErr := uc.deleteClaim(stateCtx, claim, true); delErr != nil {
				retErr = delErr
				handleDeleteFailure(delErr)
				return
			}
			if err := uc.inactivity.clearClaimActivity(stateCtx, sandboxID, claim.Name); err != nil {
				uc.logger.Warn("failed to clear activity key after non-retryable suspend deletion",
					"sandbox_id", sandboxID, "claim", claim.Name, "error", err)
			}
			if previous != nil {
				uc.deleteColdAttempt(stateCtx, sandboxID, previous.attempt(), false, "")
				if err := uc.ossColdIndex().Remove(stateCtx, sandboxID); err != nil {
					uc.logger.Warn("failed to remove cold archive index after non-retryable suspend deletion",
						"sandbox_id", sandboxID, "claim", claim.Name, "error", err)
				}
			}
			uc.metrics.recordTransition(stateCtx, "suspend", "deleted", reason)
			uc.logger.Warn("deleted sandbox claim after non-retryable suspension error",
				"sandbox_id", sandboxID, "claim", claim.Name, "reason", reason, "error", retErr)
			return
		}

		uc.metrics.recordTransition(stateCtx, "suspend", "blocked", reason)
		if err := renewLifecycleLock(stateCtx, lock); err != nil {
			return
		}
		blockTTL := EffectiveSandboxTTL(uc.conf)
		if claim.Spec.Lifecycle != nil && claim.Spec.Lifecycle.ShutdownTime != nil {
			blockTTL = time.Until(claim.Spec.Lifecycle.ShutdownTime.Time)
		}
		blockTTL = max(time.Minute, blockTTL)
		uc.logger.Warn("blocking sandbox suspension after non-retryable error; retaining running pod until revisit or shutdown_time",
			"sandbox_id", sandboxID, "claim", claim.Name, "reason", reason, "block_ttl", blockTTL, "error", retErr)
		if err := uc.inactivity.markBlocked(stateCtx, sandboxID, claim.Name, blockTTL); err != nil {
			uc.logger.Warn("failed to mark sandbox suspension blocked", "sandbox_id", sandboxID, "error", err)
		}
	}()

	host, err := uc.claimHost(claim)
	if err != nil {
		return err
	}
	template := claim.Annotations[templateAnnotation]
	if template == "" {
		// Pre-upgrade Claims carry only the WarmPool association.
		pool, err := uc.warmPoolInformer.Get(uc.namespace, claim.Spec.WarmPoolRef.Name)
		if err != nil {
			if k8serrors.IsNotFound(err) {
				return fmt.Errorf("resolve the sandbox's original template: %w: %w", ErrWarmPoolNotFound, err)
			}
			return fmt.Errorf("resolve the sandbox's original template: %w", err)
		}
		template = pool.Spec.TemplateRef.Name
	}

	var generation int64
	previous, generation, err = uc.cold.readArchiveIndex(ctx, sandboxID)
	if err != nil {
		return err
	}
	if generation == math.MaxInt64 {
		return errColdGenerationOverflow
	}
	if err := renewLifecycleLock(ctx, lock); err != nil {
		return err
	}
	attempt = coldAttempt{generation: generation + 1, token: rand.Text()}
	if err := uc.cold.ReserveAttempt(ctx, sandboxID, attempt); err != nil {
		return fmt.Errorf("reserve cold archive attempt: %w", err)
	}
	if err := renewLifecycleLock(ctx, lock); err != nil {
		return err
	}
	writer, err := uc.cold.NewChunkWriter(ctx, sandboxID, attempt)
	if err != nil {
		return err
	}
	meta, err := uc.runtime.SaveStateStream(ctx, host, effective.MaxSizeBytes, writer)
	if err != nil {
		// Preserve non-retryable ErrSizeExceeded first; otherwise inspect
		// writer.Err() so multi-part OSS write errors aren't masked as ErrIntegrity.
		if !errors.Is(err, sandboxruntime.ErrSizeExceeded) {
			if writerErr := writer.Err(); writerErr != nil {
				return fmt.Errorf("save sandbox state: %w", writerErr)
			}
		}
		return fmt.Errorf("save sandbox state: %w", err)
	}
	if err := writer.Close(); err != nil {
		return err
	}
	suspendedAt := time.Now().UTC()
	var expiresAt *time.Time
	if effective.RetentionTTL > 0 {
		exp := suspendedAt.Add(effective.RetentionTTL)
		expiresAt = &exp
	}
	tenantID := claim.Annotations[tenantIDAnnotation]
	manifest := &ColdManifest{
		Version:     coldManifestVersion,
		Template:    template,
		TenantID:    tenantID,
		Generation:  attempt.generation,
		Attempt:     attempt.token,
		Parts:       writer.parts,
		TotalBytes:  meta.Bytes,
		SHA256:      meta.SHA256,
		SuspendedAt: suspendedAt,
		ExpiresAt:   expiresAt,
	}
	if err := renewLifecycleLock(ctx, lock); err != nil {
		return err
	}
	if err := uc.cold.WriteManifest(ctx, sandboxID, manifest); err != nil {
		return fmt.Errorf("publish cold manifest: %w", err)
	}
	if err := renewLifecycleLock(ctx, lock); err != nil {
		return err
	}
	committed = true
	deleteAttempted = true
	if err := uc.deleteClaim(ctx, claim, true); err != nil {
		// A conflict confirms that Kubernetes retained the Claim. An
		// ambiguous failure must retain its backup for a possible wake.
		committed = !k8serrors.IsConflict(err)
		return err
	}

	postCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	if err := uc.inactivity.clearClaimActivity(postCtx, sandboxID, claim.Name); err != nil {
		uc.logger.Warn("failed to clear suspended sandbox activity key", "sandbox_id", sandboxID, "error", err)
	}
	if err := uc.ossColdIndex().Upsert(postCtx, sandboxID, uc.coldSummaryFromManifest(manifest)); err != nil {
		uc.logger.Warn("failed to update cold archive index", "sandbox_id", sandboxID, "error", err)
	}
	if previous != nil {
		uc.deleteColdAttempt(ctx, sandboxID, previous.attempt(), false, "replaced")
	}
	uc.metrics.recordTransition(postCtx, "suspend", "ok", "")
	uc.metrics.recordColdOpDuration(postCtx, "suspend", time.Since(started))
	uc.metrics.recordColdArchiveBytes(postCtx, "suspend", meta.Bytes)
	uc.logger.Info("sandbox suspended", "sandbox_id", sandboxID, "generation", attempt.generation, "bytes", meta.Bytes)
	return nil
}

// DeleteSandbox removes the physical Claims and every cold generation under
// the logical ID. Absence is a successful outcome.
func (uc *SandboxUsecase) DeleteSandbox(ctx context.Context, sandboxID string) error {
	if err := uc.deleteSandbox(ctx, sandboxID, deleteFull, time.Now()); err != nil {
		return errSandboxUnavailable(err)
	}
	return nil
}

func (uc *SandboxUsecase) deleteSandbox(ctx context.Context, sandboxID string, mode deleteMode, now time.Time) (retErr error) {
	if !validSandboxID(sandboxID) {
		return nil
	}
	full := mode == deleteFull
	ctx, lock, release, err := uc.lockLifecycle(ctx, sandboxID, full)
	if !full && errors.Is(err, redisutil.ErrorLockAlreadyExists) {
		return nil
	}
	if err != nil {
		uc.metrics.recordTransition(ctx, "delete", "error", transitionErrorReason(err))
		return err
	}
	defer release()

	var maxHotLifetime time.Duration
	switch mode {
	case deleteInactiveHot:
		inactive, err := uc.inactivity.IsInactive(ctx, sandboxID)
		if err != nil || !inactive {
			return err
		}
	case deleteExpiredHot:
		var ok bool
		maxHotLifetime, ok = EffectiveMaxHotLifetime(uc.conf)
		if !ok {
			return nil
		}
	}

	defer func() {
		if retErr != nil {
			uc.metrics.recordTransition(ctx, "delete", "error", transitionErrorReason(retErr))
			return
		}
		uc.metrics.recordTransition(ctx, "delete", "ok", "")
	}()
	claims, err := uc.liveClaims(ctx, sandboxID)
	if err != nil {
		return err
	}
	if full {
		if err := uc.inactivity.remove(ctx, sandboxID); err != nil {
			return fmt.Errorf("remove sandbox activity: %w", err)
		}
	}
	for _, claim := range claims {
		if claim.DeletionTimestamp != nil {
			continue
		}
		if !full {
			if !isPublishedClaim(claim) || claim.Labels[sandboxIDLabel] != "" {
				continue
			}
			if mode == deleteExpiredHot && (claim.CreationTimestamp.IsZero() || now.Sub(claim.CreationTimestamp.Time) < maxHotLifetime) {
				continue
			}
		}
		if err := renewLifecycleLock(ctx, lock); err != nil {
			return err
		}
		if err := uc.deleteClaim(ctx, claim, !full); err != nil {
			return err
		}
		if mode == deleteExpiredHot {
			if err := uc.inactivity.clearClaimActivity(ctx, sandboxID, claim.Name); err != nil {
				uc.logger.Warn("failed to clear expired hot sandbox activity key", "sandbox_id", sandboxID, "error", err)
			}
		}
	}
	if full && uc.cold != nil {
		if err := renewLifecycleLock(ctx, lock); err != nil {
			return err
		}
		deleteCtx, cancel := context.WithTimeout(ctx, ResolveOSSColdConfig(uc.conf).Timeout)
		defer cancel()
		if err := uc.cold.DeletePrefix(deleteCtx, sandboxID); err != nil {
			return fmt.Errorf("delete sandbox cold archive: %w", err)
		}
		if err := uc.ossColdIndex().Remove(ctx, sandboxID); err != nil {
			uc.logger.Warn("failed to remove deleted sandbox from cold index", "sandbox_id", sandboxID, "error", err)
		}
	}
	if full {
		if err := renewLifecycleLock(ctx, lock); err != nil {
			return err
		}
	}
	uc.logger.Info("sandbox deleted", "sandbox_id", sandboxID)
	return nil
}

// liveClaims reads Kubernetes directly under the lifecycle lock. A cache miss
// alone cannot distinguish a suspended sandbox from a newly restored Claim.
func (uc *SandboxUsecase) liveClaims(ctx context.Context, sandboxID string) ([]*sandboxv1beta1.SandboxClaim, error) {
	client := uc.extCS.ExtensionsV1beta1().SandboxClaims(uc.namespace)
	selector := labels.SelectorFromSet(labels.Set{sandboxIDLabel: sandboxID})
	list, err := client.List(ctx, metav1.ListOptions{LabelSelector: selector.String()})
	if err != nil {
		return nil, fmt.Errorf("list sandbox claims: %w", err)
	}
	if len(list.Items) > 0 {
		claims := make([]*sandboxv1beta1.SandboxClaim, 0, len(list.Items))
		for i := range list.Items {
			claims = append(claims, &list.Items[i])
		}
		return claims, nil
	}
	claim, err := client.Get(ctx, sandboxID, metav1.GetOptions{})
	if k8serrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get legacy sandbox claim: %w", err)
	}
	if claim.Labels[sandboxIDLabel] == "" {
		return []*sandboxv1beta1.SandboxClaim{claim}, nil
	}
	return nil, nil
}

// fenceClaimReactivation advances the Claim's version before publishing
// renewed activity, invalidating idle deletes issued under an expired lock.
func (uc *SandboxUsecase) fenceClaimReactivation(ctx context.Context, claim *sandboxv1beta1.SandboxClaim) error {
	patch, err := json.Marshal(map[string]any{"metadata": map[string]any{
		"uid":             claim.UID,
		"resourceVersion": claim.ResourceVersion,
		"annotations":     map[string]string{"sandbox.dify.ai/reactivation-epoch": rand.Text()},
	}})
	if err != nil {
		return err
	}
	_, err = uc.extCS.ExtensionsV1beta1().SandboxClaims(uc.namespace).Patch(ctx, claim.Name, types.MergePatchType, patch, metav1.PatchOptions{})
	return err
}

func (uc *SandboxUsecase) deleteClaim(ctx context.Context, claim *sandboxv1beta1.SandboxClaim, checkResourceVersion bool) error {
	options := metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &claim.UID}}
	if checkResourceVersion {
		options.Preconditions.ResourceVersion = &claim.ResourceVersion
	}
	err := uc.extCS.ExtensionsV1beta1().SandboxClaims(uc.namespace).Delete(ctx, claim.Name, options)
	if err != nil && !k8serrors.IsNotFound(err) {
		return fmt.Errorf("delete sandbox claim %s: %w", claim.Name, err)
	}
	return nil
}

func (uc *SandboxUsecase) discardClaim(ctx context.Context, claim *sandboxv1beta1.SandboxClaim) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	if err := uc.deleteClaim(ctx, claim, false); err != nil {
		uc.logger.Warn("failed to discard new sandbox claim", "claim", claim.Name, "error", err)
	}
}

func (uc *SandboxUsecase) discardInitializingClaim(ctx context.Context, claim *sandboxv1beta1.SandboxClaim) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	current, err := uc.extCS.ExtensionsV1beta1().SandboxClaims(uc.namespace).Get(ctx, claim.Name, metav1.GetOptions{})
	if err == nil && current.UID == claim.UID && current.Annotations[initializingAnnotation] != "" {
		err = uc.deleteClaim(ctx, current, false)
	}
	if err != nil && !k8serrors.IsNotFound(err) {
		uc.logger.Warn("failed to discard initializing sandbox claim", "claim", claim.Name, "error", err)
	}
}

// ExtendShutdownTime slides the controller's deadline when less than half of
// the effective hot Claim TTL remains.
func (uc *SandboxUsecase) ExtendShutdownTime(ctx context.Context, claim *sandboxv1beta1.SandboxClaim) error {
	ttl := EffectiveSandboxTTL(uc.conf)
	if claim.Spec.Lifecycle == nil || claim.Spec.Lifecycle.ShutdownTime == nil ||
		time.Until(claim.Spec.Lifecycle.ShutdownTime.Time) >= ttl/2 {
		return nil
	}
	patch, err := json.Marshal(map[string]any{
		"metadata": map[string]any{"uid": claim.UID, "resourceVersion": claim.ResourceVersion},
		"spec": map[string]any{"lifecycle": map[string]any{
			"shutdownTime": metav1.NewTime(time.Now().Add(ttl)),
		}},
	})
	if err != nil {
		return err
	}
	_, err = uc.extCS.ExtensionsV1beta1().SandboxClaims(uc.namespace).Patch(ctx, claim.Name, types.MergePatchType, patch, metav1.PatchOptions{})
	// Another replica or the controller advanced the Claim. A later sweep
	// will read its new deadline instead of shortening it from a stale cache.
	if k8serrors.IsNotFound(err) || k8serrors.IsConflict(err) {
		return nil
	}
	return err
}
