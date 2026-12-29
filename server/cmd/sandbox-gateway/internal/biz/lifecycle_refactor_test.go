package biz

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/langgenius/dify-cloud-kit/oss"
	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	ktesting "k8s.io/client-go/testing"
	extfake "sigs.k8s.io/agent-sandbox/clients/k8s/extensions/clientset/versioned/fake"
	sandboxv1beta1 "sigs.k8s.io/agent-sandbox/extensions/api/v1beta1"

	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/sandboxpod"
	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/sandboxruntime"
)

// shortenShutdownTime sets a Claim's ShutdownTime to now+remaining (< SandboxTtl/2)
// so tests genuinely verify whether Reaper.sweep extends or preserves ShutdownTime.
func shortenShutdownTime(t *testing.T, uc *SandboxUsecase, claim *sandboxv1beta1.SandboxClaim, remaining time.Duration) time.Time {
	t.Helper()
	updated := claim.DeepCopy()
	deadline := metav1.NewTime(time.Now().Add(remaining).Truncate(time.Second))
	updated.Spec.Lifecycle = &sandboxv1beta1.Lifecycle{
		ShutdownTime:   &deadline,
		ShutdownPolicy: sandboxv1beta1.ShutdownPolicyDelete,
	}
	res, err := uc.extCS.ExtensionsV1beta1().SandboxClaims(uc.namespace).Update(t.Context(), updated, metav1.UpdateOptions{})
	require.NoError(t, err)
	return res.Spec.Lifecycle.ShutdownTime.Time
}

func TestSuspendFailureRetryableBackoffAndUserRecovery(t *testing.T) {
	var failSave atomic.Bool
	failSave.Store(true)
	var saveCalls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/state/save":
			saveCalls.Add(1)
			if failSave.Load() {
				http.Error(w, "transient runtime error", http.StatusInternalServerError)
				return
			}
			writeStateArchive(w, "recovered-archive", true)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	uc, redis, _ := newLifecycleTestSandbox(t, server)
	uc.inactivity.inactiveTTL = 10 * time.Minute
	ctx := t.Context()

	info, err := uc.CreateSandbox(ctx, "tenant-a", "", nil)
	require.NoError(t, err)
	claim, err := uc.cachedClaim(info.ID)
	require.NoError(t, err)
	require.NotNil(t, claim)
	// Shorten ShutdownTime below ttl/2 (30m) so an active sweep would extend it.
	shortShutdown := shortenShutdownTime(t, uc, claim, 10*time.Minute)

	// Expire inactivity key so the Claim becomes idle.
	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	reaper := NewReaper(uc.inactivity, uc, time.Second, testLogger())
	reaper.sweep(ctx, time.Now())
	require.NoError(t, reaper.suspends.Wait())
	require.NoError(t, reaper.cleanups.Wait())

	// Retryable failure must NOT delete the running Pod and must record backoff:<claimName>.
	stillLive, err := uc.cachedClaim(info.ID)
	require.NoError(t, err)
	require.NotNil(t, stillLive, "running Pod must not be deleted on suspend failure")
	require.Equal(t, int32(1), saveCalls.Load())
	require.Equal(t, shortShutdown, stillLive.Spec.Lifecycle.ShutdownTime.Time,
		"ShutdownTime must not be extended while idle")

	val, err := redis.Get(redisKeyPrefix + info.ID)
	require.NoError(t, err)
	require.Equal(t, activityBackoffPrefix+claim.Name, val)
	backoffTTL := redis.TTL(redisKeyPrefix + info.ID)
	require.Greater(t, backoffTTL, time.Duration(0))
	require.LessOrEqual(t, backoffTTL, 5*time.Minute)

	// While in backoff, another sweep must neither extend ShutdownTime nor retry suspend.
	reaper.sweep(ctx, time.Now())
	require.NoError(t, reaper.suspends.Wait())
	require.Equal(t, int32(1), saveCalls.Load(), "sweep must not re-enqueue while in backoff")
	afterPaused, err := uc.cachedClaim(info.ID)
	require.NoError(t, err)
	require.Equal(t, shortShutdown, afterPaused.Spec.Lifecycle.ShutdownTime.Time,
		"ShutdownTime must not be extended while in backoff")

	// User EnsureAwake auto-recovers backoff:<claimName> back to <claimName>,
	// and the subsequent active sweep MUST extend the shortened ShutdownTime.
	pod, err := uc.EnsureAwake(ctx, info.ID)
	require.NoError(t, err)
	require.NotEmpty(t, pod.Host)
	val, err = redis.Get(redisKeyPrefix + info.ID)
	require.NoError(t, err)
	require.Equal(t, claim.Name, val)

	reaper.sweep(ctx, time.Now())
	require.NoError(t, reaper.suspends.Wait())
	afterRecoveredSweep, err := uc.cachedClaim(info.ID)
	require.NoError(t, err)
	require.True(t, afterRecoveredSweep.Spec.Lifecycle.ShutdownTime.Time.After(shortShutdown),
		"active Claim after user recovery must have ShutdownTime extended")

	// Make it fail again, then fast-forward past backoff TTL with save fixed -> succeeds.
	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	reaper.sweep(ctx, time.Now())
	require.NoError(t, reaper.suspends.Wait())
	require.Equal(t, int32(2), saveCalls.Load())
	val, err = redis.Get(redisKeyPrefix + info.ID)
	require.NoError(t, err)
	require.Equal(t, activityBackoffPrefix+claim.Name, val)

	failSave.Store(false)
	redis.FastForward(5*time.Minute + time.Second)
	reaper.sweep(ctx, time.Now())
	require.NoError(t, reaper.suspends.Wait())
	require.Equal(t, int32(3), saveCalls.Load())

	liveAfterSuccess, err := uc.cachedClaim(info.ID)
	require.NoError(t, err)
	require.Nil(t, liveAfterSuccess)
	require.False(t, redis.Exists(redisKeyPrefix+info.ID))
	got, err := uc.GetSandbox(ctx, info.ID)
	require.NoError(t, err)
	require.Equal(t, StatusSuspended, got.Status)
}

func TestSuspendFailureNonRetryableBlockedAndUserRecovery(t *testing.T) {
	t.Run("size exceeded blocks claim without deleting pod and user recovers", func(t *testing.T) {
		var saveCalls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/state/save" {
				saveCalls.Add(1)
				// Exceed configured max_size_bytes (10 bytes).
				writeStateArchive(w, strings.Repeat("x", 64), true)
				return
			}
			http.NotFound(w, r)
		}))
		t.Cleanup(server.Close)

		uc, redis, _ := newLifecycleTestSandbox(t, server)
		uc.conf.WorkspaceCold.MaxSizeBytes = proto.Int64(10)
		ctx := t.Context()

		info, err := uc.CreateSandbox(ctx, "tenant-a", "", nil)
		require.NoError(t, err)
		claim, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		shortShutdown := shortenShutdownTime(t, uc, claim, 10*time.Minute)

		redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
		reaper := NewReaper(uc.inactivity, uc, time.Second, testLogger())
		reaper.sweep(ctx, time.Now())
		require.NoError(t, reaper.suspends.Wait())

		require.Equal(t, int32(1), saveCalls.Load())
		stillLive, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.NotNil(t, stillLive, "non-retryable suspend failure must not delete running Pod")

		val, err := redis.Get(redisKeyPrefix + info.ID)
		require.NoError(t, err)
		require.Equal(t, activityBlockedPrefix+claim.Name, val)
		blockedTTL := redis.TTL(redisKeyPrefix + info.ID)
		require.Greater(t, blockedTTL, 5*time.Minute, "blocked TTL should cover remaining ShutdownTime")
		require.LessOrEqual(t, blockedTTL, 10*time.Minute)

		// Next sweep does not retry or extend ShutdownTime.
		reaper.sweep(ctx, time.Now())
		require.NoError(t, reaper.suspends.Wait())
		require.Equal(t, int32(1), saveCalls.Load())
		afterSweep, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.Equal(t, shortShutdown, afterSweep.Spec.Lifecycle.ShutdownTime.Time,
			"ShutdownTime must not be extended while blocked")

		// User traffic clears blocked state back to active <claimName>,
		// and a subsequent sweep extends ShutdownTime again.
		pod, err := uc.EnsureAwake(ctx, info.ID)
		require.NoError(t, err)
		require.NotEmpty(t, pod.Host)
		val, err = redis.Get(redisKeyPrefix + info.ID)
		require.NoError(t, err)
		require.Equal(t, claim.Name, val)

		reaper.sweep(ctx, time.Now())
		require.NoError(t, reaper.suspends.Wait())
		afterRecovered, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.True(t, afterRecovered.Spec.Lifecycle.ShutdownTime.Time.After(shortShutdown),
			"active Claim after user recovery from blocked must have ShutdownTime extended")
	})

	t.Run("missing template with missing warmpool marks blocked", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.NotFound(w, r)
		}))
		t.Cleanup(server.Close)

		uc, redis, _ := newLifecycleTestSandbox(t, server)
		ctx := t.Context()

		info, err := uc.CreateSandbox(ctx, "tenant-a", "", nil)
		require.NoError(t, err)
		claim, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)

		// Remove template annotation to simulate a pre-upgrade Claim, and remove WarmPool.
		updated := claim.DeepCopy()
		delete(updated.Annotations, templateAnnotation)
		_, err = uc.extCS.ExtensionsV1beta1().SandboxClaims(uc.namespace).Update(ctx, updated, metav1.UpdateOptions{})
		require.NoError(t, err)
		uc.warmPoolInformer = missingWarmPool{}

		redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
		err = uc.SuspendSandbox(ctx, info.ID, false)
		require.ErrorIs(t, err, ErrWarmPoolNotFound)

		val, err := redis.Get(redisKeyPrefix + info.ID)
		require.NoError(t, err)
		require.Equal(t, activityBlockedPrefix+claim.Name, val)
		stillLive, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.NotNil(t, stillLive)
	})

	t.Run("generation overflow marks blocked", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.NotFound(w, r)
		}))
		t.Cleanup(server.Close)

		uc, redis, _ := newLifecycleTestSandbox(t, server)
		ctx := t.Context()

		info, err := uc.CreateSandbox(ctx, "tenant-a", "", nil)
		require.NoError(t, err)
		claim, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)

		// Seed an existing manifest at generation == math.MaxInt64.
		attempt := coldAttempt{generation: math.MaxInt64, token: "ABCDEFGHIJKLMNOPQRSTUVWXYZ"}
		require.NoError(t, uc.cold.ReserveAttempt(ctx, info.ID, attempt))
		require.NoError(t, uc.cold.WriteManifest(ctx, info.ID, &ColdManifest{
			Version:     coldManifestVersion,
			Template:    "default",
			Generation:  math.MaxInt64,
			Attempt:     attempt.token,
			Parts:       []string{attempt.partName(0)},
			TotalBytes:  5,
			SHA256:      strings.Repeat("a", 64),
			SuspendedAt: time.Now().UTC(),
		}))

		redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
		err = uc.SuspendSandbox(ctx, info.ID, false)
		require.ErrorIs(t, err, errColdGenerationOverflow)

		val, err := redis.Get(redisKeyPrefix + info.ID)
		require.NoError(t, err)
		require.Equal(t, activityBlockedPrefix+claim.Name, val)
		stillLive, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.NotNil(t, stillLive)
	})
}

func TestForceSuspendSkipsPausedClaim(t *testing.T) {
	for _, tc := range []struct {
		name   string
		prefix string
	}{
		{"backoff", activityBackoffPrefix},
		{"blocked", activityBlockedPrefix},
		{"suspending", activitySuspendingPrefix},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var saveCalls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/state/save" {
					saveCalls.Add(1)
					writeStateArchive(w, "should-not-run", true)
					return
				}
				http.NotFound(w, r)
			}))
			t.Cleanup(server.Close)

			uc, redis, _ := newLifecycleTestSandbox(t, server)
			ctx := t.Context()
			info, err := uc.CreateSandbox(ctx, "tenant-paused", "", nil)
			require.NoError(t, err)
			claim, err := uc.cachedClaim(info.ID)
			require.NoError(t, err)

			pausedVal := tc.prefix + claim.Name
			require.NoError(t, redis.Set(redisKeyPrefix+info.ID, pausedVal))

			require.NoError(t, uc.SuspendSandbox(ctx, info.ID, true))
			require.Zero(t, saveCalls.Load(), "force suspend must skip paused Claim without calling /v1/state/save")

			stillLive, err := uc.cachedClaim(info.ID)
			require.NoError(t, err)
			require.NotNil(t, stillLive)
			gotVal, err := redis.Get(redisKeyPrefix + info.ID)
			require.NoError(t, err)
			require.Equal(t, pausedVal, gotVal)
		})
	}
}

func TestSuspendMultiPartSaveStreamPreservesColdStorageError(t *testing.T) {
	payload := strings.Repeat("a", coldPartSize+1024)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/state/save" {
			writeStateArchive(w, payload, true)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)

	uc, redis, baseStore := newLifecycleTestSandbox(t, server)
	uc.conf.WorkspaceCold.MaxSizeBytes = proto.Int64(2 * coldPartSize)
	uc.cold.storage = interceptedOSS{
		OSS: baseStore,
		save: func(key string, data []byte) error {
			if strings.HasSuffix(key, ".zst") {
				return errors.New("oss part upload 503")
			}
			return baseStore.Save(key, data)
		},
	}

	ctx := t.Context()
	info, err := uc.CreateSandbox(ctx, "tenant-multipart", "", nil)
	require.NoError(t, err)
	claim, err := uc.cachedClaim(info.ID)
	require.NoError(t, err)

	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	err = uc.SuspendSandbox(ctx, info.ID, false)
	require.ErrorIs(t, err, errColdStorage, "multi-part SaveStateStream OSS failure must preserve errColdStorage")

	val, err := redis.Get(redisKeyPrefix + info.ID)
	require.NoError(t, err)
	require.Equal(t, activityBackoffPrefix+claim.Name, val, "retryable OSS failure must mark backoff, not blocked")

	stillLive, err := uc.cachedClaim(info.ID)
	require.NoError(t, err)
	require.NotNil(t, stillLive)
}

type missingWarmPool struct {
	staticResource[*sandboxv1beta1.SandboxWarmPool]
}

func (missingWarmPool) Get(_, name string) (*sandboxv1beta1.SandboxWarmPool, error) {
	return nil, k8serrors.NewNotFound(
		schema.GroupResource{Group: sandboxv1beta1.GroupVersion.Group, Resource: "sandboxwarmpools"},
		name,
	)
}

func TestMaxHotLifetimeForceSuspendAndDeleteWithoutTruncation(t *testing.T) {
	t.Run("cold enabled forces suspend even while active without shortening ShutdownTime on failure", func(t *testing.T) {
		var failSave atomic.Bool
		failSave.Store(true)
		var saveCalls atomic.Int32

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/state/save" {
				saveCalls.Add(1)
				if failSave.Load() {
					http.Error(w, "busy", http.StatusInternalServerError)
					return
				}
				writeStateArchive(w, "forced-suspend-archive", true)
				return
			}
			http.NotFound(w, r)
		}))
		t.Cleanup(server.Close)

		uc, redis, _ := newLifecycleTestSandbox(t, server)
		uc.conf.Provision.MaxHotLifetime = durationpb.New(30 * time.Minute)
		ctx := t.Context()

		info, err := uc.CreateSandbox(ctx, "tenant-hot", "", nil)
		require.NoError(t, err)
		claim, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		shortShutdown := shortenShutdownTime(t, uc, claim, 10*time.Minute)

		// Activity key is active (<claimName>), but now is 45m after creation (> 30m max_hot_lifetime).
		futureNow := claim.CreationTimestamp.Add(45 * time.Minute)
		reaper := NewReaper(uc.inactivity, uc, time.Second, testLogger())
		reaper.sweep(ctx, futureNow)
		require.NoError(t, reaper.suspends.Wait())
		require.NoError(t, reaper.cleanups.Wait())

		// Failed forced suspend must NOT delete Pod, must NOT shorten or extend ShutdownTime, and enters backoff.
		require.Equal(t, int32(1), saveCalls.Load())
		live, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.NotNil(t, live)
		require.Equal(t, shortShutdown, live.Spec.Lifecycle.ShutdownTime.Time,
			"ShutdownTime must neither be extended nor shortened when hotExceeded")
		val, err := redis.Get(redisKeyPrefix + info.ID)
		require.NoError(t, err)
		require.Equal(t, activityBackoffPrefix+claim.Name, val)

		// Next sweep while paused must not re-trigger forced suspend.
		reaper.sweep(ctx, futureNow.Add(time.Minute))
		require.NoError(t, reaper.suspends.Wait())
		require.Equal(t, int32(1), saveCalls.Load())

		// After user reactivates and save succeeds, forced suspend completes and clears the activity key.
		failSave.Store(false)
		pod, err := uc.EnsureAwake(ctx, info.ID)
		require.NoError(t, err)
		require.NotEmpty(t, pod.Host)

		reaper.sweep(ctx, futureNow.Add(2*time.Minute))
		require.NoError(t, reaper.suspends.Wait())
		require.Equal(t, int32(2), saveCalls.Load())
		live, err = uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.Nil(t, live)
		require.False(t, redis.Exists(redisKeyPrefix+info.ID), "forced suspend must clear Redis activity key")
		got, err := uc.GetSandbox(ctx, info.ID)
		require.NoError(t, err)
		require.Equal(t, StatusSuspended, got.Status)
	})

	t.Run("cold disabled deletes hot claim exceeding max_hot_lifetime", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.NotFound(w, r)
		}))
		t.Cleanup(server.Close)

		uc, redis, _ := newLifecycleTestSandbox(t, server)
		uc.conf.WorkspaceCold.Enabled = proto.Bool(false)
		uc.cold = nil
		uc.conf.Provision.MaxHotLifetime = durationpb.New(20 * time.Minute)
		ctx := t.Context()

		info, err := uc.CreateSandbox(ctx, "tenant-hot", "", nil)
		require.NoError(t, err)
		claim, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)

		reaper := NewReaper(uc.inactivity, uc, time.Second, testLogger())
		reaper.sweep(ctx, claim.CreationTimestamp.Add(25*time.Minute))

		live, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.Nil(t, live, "active Claim exceeding max_hot_lifetime must be deleted when cold disabled")
		require.False(t, redis.Exists(redisKeyPrefix+info.ID))
	})

	t.Run("cold disabled with storage configured preserves cold-managed claim and deletes non-cold-managed claim non-blockingly", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/state/save":
				writeStateArchive(w, "rollback-archive", true)
			case "/v1/state/restore":
				_, _ = io.Copy(io.Discard, r.Body)
				_, _ = io.WriteString(w, `{"entries":1,"bytes_written":16}`)
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(server.Close)

		uc, redis, store := newLifecycleTestSandbox(t, server)
		uc.conf.Provision.MaxHotLifetime = durationpb.New(20 * time.Minute)
		ctx := t.Context()

		// Create a cold-managed Claim, suspend and resume it so it has both a live
		// cold-managed Claim and an OSS cold archive + index entry.
		managedInfo, err := uc.CreateSandbox(ctx, "tenant-rollback", "", nil)
		require.NoError(t, err)
		redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
		require.NoError(t, uc.SuspendSandbox(ctx, managedInfo.ID, false))
		_, err = uc.EnsureAwake(ctx, managedInfo.ID)
		require.NoError(t, err)
		managedClaim, err := uc.cachedClaim(managedInfo.ID)
		require.NoError(t, err)
		require.NotEmpty(t, managedClaim.Labels[sandboxIDLabel])
		managedShutdown := shortenShutdownTime(t, uc, managedClaim, 10*time.Minute)

		// Toggle enabled=false while keeping uc.cold != nil (rolling enablement / rollback).
		uc.conf.WorkspaceCold.Enabled = proto.Bool(false)

		// Create a non-cold-managed Claim (sandboxIDLabel == "") and seed an OSS object
		// under its prefix to verify expired hot deletion never touches OSS.
		legacyInfo, err := uc.CreateSandbox(ctx, "tenant-legacy", "", nil)
		require.NoError(t, err)
		legacyClaim, err := uc.cachedClaim(legacyInfo.ID)
		require.NoError(t, err)
		require.Empty(t, legacyClaim.Labels[sandboxIDLabel])
		seededKey := uc.cold.sandboxPrefix(legacyInfo.ID) + "keep-untouched"
		require.NoError(t, store.Save(seededKey, []byte("keep")))

		futureNow := legacyClaim.CreationTimestamp.Add(30 * time.Minute)
		reaper := NewReaper(uc.inactivity, uc, time.Second, testLogger())

		// Hold legacyInfo's lifecycle lock: sweep must NOT block waiting for it (non-blocking lock).
		lock := uc.difyRedis.NewDistributedLock(lifecycleLockPrefix+legacyInfo.ID, time.Minute)
		require.NoError(t, lock.Lock(ctx))
		shortCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		reaper.sweep(shortCtx, futureNow)
		require.NoError(t, shortCtx.Err(), "sweep must not block on held per-sandbox lock")
		require.NoError(t, lock.Unlock(ctx))

		// While locked, legacy Claim stayed alive; cold-managed Claim must remain untouched.
		stillLegacy, err := uc.cachedClaim(legacyInfo.ID)
		require.NoError(t, err)
		require.NotNil(t, stillLegacy)

		// Now unlock and sweep again.
		reaper.sweep(ctx, futureNow)

		// Cold-managed Claim: NOT deleted, ShutdownTime NOT extended, OSS archive & index preserved.
		preservedManaged, err := uc.cachedClaim(managedInfo.ID)
		require.NoError(t, err)
		require.NotNil(t, preservedManaged, "disabled replica must not delete cold-managed Claim on max_hot_lifetime")
		require.Equal(t, managedShutdown, preservedManaged.Spec.Lifecycle.ShutdownTime.Time,
			"disabled replica must not extend ShutdownTime for cold-managed Claim exceeding max_hot_lifetime")
		_, manifestExists, err := uc.cold.ReadManifest(ctx, managedInfo.ID)
		require.NoError(t, err)
		require.True(t, manifestExists, "cold-managed OSS archive must not be deleted")
		summaries, err := uc.ossColdIndex().List(ctx)
		require.NoError(t, err)
		require.Contains(t, summaries, managedInfo.ID, "cold-managed index entry must not be removed")

		// Non-cold-managed Claim: hot Claim & Redis activity key deleted, OSS untouched.
		deletedLegacy, err := uc.cachedClaim(legacyInfo.ID)
		require.NoError(t, err)
		require.Nil(t, deletedLegacy, "non-cold-managed Claim exceeding max_hot_lifetime must be deleted")
		require.False(t, redis.Exists(redisKeyPrefix+legacyInfo.ID), "Redis activity key must be cleared")
		data, err := store.Load(seededKey)
		require.NoError(t, err)
		require.Equal(t, []byte("keep"), data, "expired hot Claim deletion must never touch OSS storage")
	})
}

func TestColdManifestFrozenExpiresAtAndLegacyFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/state/save" {
			writeStateArchive(w, "frozen-ttl-archive", true)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)

	uc, redis, _ := newLifecycleTestSandbox(t, server)
	uc.conf.WorkspaceCold.RetentionTtl = durationpb.New(2 * time.Hour)
	ctx := t.Context()

	info, err := uc.CreateSandbox(ctx, "tenant-frozen", "", nil)
	require.NoError(t, err)
	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	require.NoError(t, uc.SuspendSandbox(ctx, info.ID, false))

	manifest, exists, err := uc.cold.ReadManifest(ctx, info.ID)
	require.NoError(t, err)
	require.True(t, exists)
	require.NotNil(t, manifest.ExpiresAt)
	frozenExpiry := *manifest.ExpiresAt
	require.WithinDuration(t, manifest.SuspendedAt.Add(2*time.Hour), frozenExpiry, time.Second)

	// Changing retention_ttl afterwards does NOT affect already-frozen ExpiresAt.
	uc.conf.WorkspaceCold.RetentionTtl = durationpb.New(10 * time.Minute)
	require.False(t, uc.coldArchiveExpired(manifest, manifest.SuspendedAt.Add(30*time.Minute)))
	require.True(t, uc.coldArchiveExpired(manifest, frozenExpiry.Add(time.Second)))

	// Legacy manifest (ExpiresAt == nil) falls back to SuspendedAt + effective retention_ttl.
	legacy := *manifest
	legacy.ExpiresAt = nil
	require.False(t, uc.coldArchiveExpired(&legacy, legacy.SuspendedAt.Add(5*time.Minute)))
	require.True(t, uc.coldArchiveExpired(&legacy, legacy.SuspendedAt.Add(11*time.Minute)))

	// Zero SuspendedAt with nil ExpiresAt never expires.
	legacyZero := legacy
	legacyZero.SuspendedAt = time.Time{}
	require.Nil(t, uc.coldArchiveExpiresAt(&legacyZero))
	require.False(t, uc.coldArchiveExpired(&legacyZero, time.Now().Add(365*24*time.Hour)))
}

func TestIndexedColdExpiryZeroRootListReplicaLockCooldownAndBackfill(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/state/save" {
			writeStateArchive(w, "indexed-expiry-archive", true)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)

	uc, redis, baseStore := newLifecycleTestSandbox(t, server)
	const firstOrphanID = "a-orphan-first"
	var rootListCalls atomic.Int32
	var firstOrphanLists atomic.Int32
	var cancelAfterFirstOrphan atomic.Pointer[context.CancelFunc]
	uc.cold.storage = interceptedOSS{
		OSS: baseStore,
		list: func(prefix string) ([]oss.OSSPath, error) {
			if prefix == uc.cold.keyPrefix {
				rootListCalls.Add(1)
			}
			if prefix == uc.cold.sandboxPrefix(firstOrphanID) {
				firstOrphanLists.Add(1)
			}
			paths, err := baseStore.List(prefix)
			if prefix == uc.cold.sandboxPrefix(firstOrphanID)+coldAttemptsDir {
				if cancelFn := cancelAfterFirstOrphan.Swap(nil); cancelFn != nil {
					(*cancelFn)()
				}
			}
			return paths, err
		},
	}
	uc.conf.WorkspaceCold.RetentionTtl = durationpb.New(time.Hour)
	uc.conf.WorkspaceCold.OrphanSweepInterval = durationpb.New(30 * time.Minute)
	ctx := t.Context()

	// Create and suspend two sandboxes: one will expire, one stays unexpired for backfill test.
	expInfo, err := uc.CreateSandbox(ctx, "tenant-a", "", nil)
	require.NoError(t, err)
	keepInfo, err := uc.CreateSandbox(ctx, "tenant-b", "", nil)
	require.NoError(t, err)

	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	require.NoError(t, uc.SuspendSandbox(ctx, expInfo.ID, false))
	require.NoError(t, uc.SuspendSandbox(ctx, keepInfo.ID, false))

	expManifest, exists, err := uc.cold.ReadManifest(ctx, expInfo.ID)
	require.NoError(t, err)
	require.True(t, exists)
	idx := uc.ossColdIndex()

	// 1. Pre-acquire orphan cooldown so only high-frequency indexed expiry runs:
	//    must delete expInfo with ZERO root List("cold/") calls.
	acquired, err := idx.TryAcquireOrphanCooldown(ctx, 30*time.Minute)
	require.NoError(t, err)
	require.True(t, acquired)

	// Push keepInfo expiry further into the future so only expInfo is due.
	futureExpiry := expManifest.ExpiresAt.Add(5 * time.Hour)
	keepManifest, _, err := uc.cold.ReadManifest(ctx, keepInfo.ID)
	require.NoError(t, err)
	keepManifest.ExpiresAt = &futureExpiry
	require.NoError(t, uc.cold.WriteManifest(ctx, keepInfo.ID, keepManifest))
	require.NoError(t, idx.Upsert(ctx, keepInfo.ID, ColdSummary{
		TenantID: keepManifest.TenantID, Template: keepManifest.Template, ExpiresAt: keepManifest.ExpiresAt,
	}))

	// 2. While another replica holds lock:expiry, runColdMaintenance skips expiry non-blockingly.
	lock := uc.difyRedis.NewDistributedLock(idx.expiryLockKey(), time.Minute)
	require.NoError(t, lock.Lock(ctx))
	var offset int64
	var orphanAfter string
	uc.runColdMaintenance(ctx, expManifest.ExpiresAt.Add(time.Minute), &offset, &orphanAfter)
	_, exists, err = uc.cold.ReadManifest(ctx, expInfo.ID)
	require.NoError(t, err)
	require.True(t, exists, "replica must skip expiry when lock:expiry is held by another replica")
	require.NoError(t, lock.Unlock(ctx))

	// 3. Release lock:expiry and run maintenance: expInfo expires purely via ZSET with zero root List calls.
	uc.runColdMaintenance(ctx, expManifest.ExpiresAt.Add(time.Minute), &offset, &orphanAfter)
	require.Equal(t, int32(0), rootListCalls.Load(), "indexed expiry must not issue root OSS List calls")
	_, exists, err = uc.cold.ReadManifest(ctx, expInfo.ID)
	require.NoError(t, err)
	require.False(t, exists, "expired archive must be deleted via Redis ZSET")
	summaries, err := idx.List(ctx)
	require.NoError(t, err)
	require.NotContains(t, summaries, expInfo.ID)
	require.Contains(t, summaries, keepInfo.ID)

	// 4. Simulate Redis restart (FlushAll): index & cooldown are gone.
	//    While per-sandbox lock is held on keepInfo, backfill must skip it to prevent
	//    resurrecting a concurrently deleting archive.
	redis.FlushAll()
	keepLock := uc.difyRedis.NewDistributedLock(lifecycleLockPrefix+keepInfo.ID, time.Minute)
	require.NoError(t, keepLock.Lock(ctx))
	uc.backfillColdIndexIfMissing(ctx, keepInfo.ID, time.Now(), uc.coldArchiveExpiresAt(keepManifest) != nil)
	summaries, err = idx.List(ctx)
	require.NoError(t, err)
	require.NotContains(t, summaries, keepInfo.ID, "backfill must not write index while sandbox lifecycle lock is held")
	require.NoError(t, keepLock.Unlock(ctx))

	//    Seed an orphan under firstOrphanID (< keepInfo.ID) and cancel ctx right after
	//    firstOrphanID is processed: runColdMaintenance must persist *orphanAfter = firstOrphanID.
	firstOrphan := coldAttempt{generation: 1, token: "ABCDEFGHIJKLMNOPQRSTUVWXYZ"}
	firstOrphanKey := uc.cold.sandboxPrefix(firstOrphanID) + firstOrphan.partName(0)
	require.NoError(t, baseStore.Save(firstOrphanKey, []byte("orphan")))

	partialCtx, cancelPartial := context.WithCancel(ctx)
	defer cancelPartial()
	cancelAfterFirstOrphan.Store(&cancelPartial)
	uc.runColdMaintenance(partialCtx, time.Now(), &offset, &orphanAfter)
	require.Equal(t, int32(1), rootListCalls.Load(), "orphan sweep should run once after cooldown cleared")
	require.Equal(t, firstOrphanID, orphanAfter, "interrupted orphan sweep must persist last processed sandbox ID cursor")
	require.Equal(t, int32(1), firstOrphanLists.Load())
	_, err = baseStore.Load(firstOrphanKey)
	require.Error(t, err, "orphan part under firstOrphanID must be deleted before cancellation")
	summaries, err = idx.List(ctx)
	require.NoError(t, err)
	require.NotContains(t, summaries, keepInfo.ID, "interrupted sweep must stop before keepInfo")

	//    Expire cooldown:orphan and re-seed firstOrphanKey; resuming from *orphanAfter must
	//    skip firstOrphanID (<= cursor), backfill keepInfo, and reset *orphanAfter to "".
	require.NoError(t, baseStore.Save(firstOrphanKey, []byte("should-be-skipped-by-cursor")))
	redis.FastForward(31 * time.Minute)
	uc.runColdMaintenance(ctx, time.Now(), &offset, &orphanAfter)
	require.Equal(t, int32(2), rootListCalls.Load(), "resumed orphan sweep should scan once after cooldown expires")
	require.Equal(t, int32(1), firstOrphanLists.Load(), "resumed sweep must skip IDs <= persisted *orphanAfter cursor")
	require.Empty(t, orphanAfter, "orphan sweep cursor must reset to empty after completing full scan")

	summaries, err = idx.List(ctx)
	require.NoError(t, err)
	require.Contains(t, summaries, keepInfo.ID, "summary Hash must be backfilled from OSS manifest")
	require.Equal(t, "tenant-b", summaries[keepInfo.ID].TenantID)
	due, err := idx.DueExpired(ctx, futureExpiry.Add(time.Second), 10)
	require.NoError(t, err)
	require.Equal(t, []string{keepInfo.ID}, due, "expiry ZSET must be backfilled from OSS manifest")

	// 5. Subsequent runColdMaintenance within orphan_sweep_interval must NOT issue another root List.
	uc.runColdMaintenance(ctx, time.Now(), &offset, &orphanAfter)
	require.Equal(t, int32(2), rootListCalls.Load(), "cooldown:orphan must prevent repeated root OSS List")
}

func TestAcquireDistributedLockPreservesContextCanceled(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)

	uc, _, _ := newLifecycleTestSandbox(t, server)
	const lockKey = lifecycleLockPrefix + "sbx-canceled"
	holder := uc.difyRedis.NewDistributedLock(lockKey, time.Minute)
	require.NoError(t, holder.Lock(t.Context()))
	defer func() { _ = holder.Unlock(context.Background()) }()

	observer := &lockContentionObserver{key: lockKey, blocked: make(chan struct{})}
	uc.inactivity.rdb.AddHook(observer)

	cancelCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		select {
		case <-observer.blocked:
			cancel()
		case <-t.Context().Done():
		}
	}()

	_, _, _, err := uc.acquireDistributedLock(cancelCtx, lockKey, true)
	require.ErrorIs(t, err, context.Canceled)
	require.NotErrorIs(t, err, errLifecycleLockTimeout)
}

type activityCmdHook struct {
	key  string
	seen chan string
}

func (h *activityCmdHook) DialHook(next goredis.DialHook) goredis.DialHook { return next }
func (h *activityCmdHook) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}
func (h *activityCmdHook) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		err := next(ctx, cmd)
		args := cmd.Args()
		for _, arg := range args[1:] {
			if arg == h.key {
				select {
				case h.seen <- cmd.Name():
				default:
				}
				break
			}
		}
		return err
	}
}

func TestKeepAliveSelfHealsMissingLeaseWithoutOverwritingPausedOrNewerClaim(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)

	uc, redis, _ := newLifecycleTestSandbox(t, server)
	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { _ = mp.Shutdown(context.Background()) })
	uc.metrics = newLifecycleMetrics(mp)

	ctx := t.Context()
	info, err := uc.CreateSandbox(ctx, "tenant-heal", "", nil)
	require.NoError(t, err)
	claim, err := uc.cachedClaim(info.ID)
	require.NoError(t, err)

	// 1. Drive ResolvedPod.KeepAlive ticker end-to-end and verify periodic self-heal & clean stop.
	pod, err := uc.EnsureAwake(ctx, info.ID)
	require.NoError(t, err)
	require.NotNil(t, pod.KeepAlive)

	hook := &activityCmdHook{key: redisKeyPrefix + info.ID, seen: make(chan string, 16)}
	uc.inactivity.rdb.AddHook(hook)

	redis.Del(redisKeyPrefix + info.ID)
	stop := pod.KeepAlive(ctx, 5*time.Millisecond)
	deadline := time.After(2 * time.Second)
	// Wait for the SetNX self-heal write ("set"), then observe at least one subsequent
	// steady-state touchClaim renewal ("evalsha"/"eval") so the post-stop silence check
	// proves both self-heal and steady-state renewal ticks have stopped.
	healed := false
	for !healed {
		select {
		case cmd := <-hook.seen:
			if cmd == "set" {
				got, err := redis.Get(redisKeyPrefix + info.ID)
				require.NoError(t, err)
				require.Equal(t, claim.Name, got)
				healed = true
			}
		case <-deadline:
			t.Fatal("ResolvedPod.KeepAlive did not self-heal missing key in time")
		}
	}
	renewed := false
	for !renewed {
		select {
		case cmd := <-hook.seen:
			if cmd == "evalsha" || cmd == "eval" {
				renewed = true
			}
		case <-deadline:
			t.Fatal("ResolvedPod.KeepAlive did not emit steady-state touchClaim renewal after self-heal")
		}
	}
	stop()

	// Drain any buffered hook notifications from before stop(), then ensure no more ticks fire.
	for len(hook.seen) > 0 {
		<-hook.seen
	}
	select {
	case cmd := <-hook.seen:
		t.Fatalf("unexpected Redis command %q after KeepAlive stop()", cmd)
	case <-time.After(30 * time.Millisecond):
	}

	var rm metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(ctx, &rm))
	require.Equal(t, int64(1), sumInt64Counter(t, rm, "sandbox_keepalive_self_heals_total", nil))

	// 2. Must NOT overwrite backoff:<claimName>, blocked:<claimName>, suspending:<claimName>, or a newer Claim name.
	for _, preserved := range []string{
		activityBackoffPrefix + claim.Name,
		activityBlockedPrefix + claim.Name,
		activitySuspendingPrefix + claim.Name,
		"sandbox-claim-newer",
	} {
		require.NoError(t, redis.Set(redisKeyPrefix+info.ID, preserved))
		uc.touchOrHealClaim(ctx, info.ID, claim.Name)
		got, err := redis.Get(redisKeyPrefix + info.ID)
		require.NoError(t, err)
		require.Equal(t, preserved, got, "SetNX self-heal must not overwrite %q", preserved)
	}

	// 3. Negative self-heal guards: must NOT heal for mismatched claimName, non-Ready Claim, or missing Claim.
	redis.Del(redisKeyPrefix + info.ID)
	uc.touchOrHealClaim(ctx, info.ID, "other-claim-name")
	require.False(t, redis.Exists(redisKeyPrefix+info.ID), "must not self-heal for mismatched claim name")

	notReady := claim.DeepCopy()
	notReady.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionFalse}}
	_, err = uc.extCS.ExtensionsV1beta1().SandboxClaims(uc.namespace).Update(ctx, notReady, metav1.UpdateOptions{})
	require.NoError(t, err)
	uc.touchOrHealClaim(ctx, info.ID, claim.Name)
	require.False(t, redis.Exists(redisKeyPrefix+info.ID), "must not self-heal for non-Ready Claim")

	require.NoError(t, uc.extCS.ExtensionsV1beta1().SandboxClaims(uc.namespace).Delete(ctx, claim.Name, metav1.DeleteOptions{}))
	uc.touchOrHealClaim(ctx, info.ID, claim.Name)
	require.False(t, redis.Exists(redisKeyPrefix+info.ID), "must not self-heal for missing Claim")

	// Self-heal counter must still be 1.
	require.NoError(t, reader.Collect(ctx, &rm))
	require.Equal(t, int64(1), sumInt64Counter(t, rm, "sandbox_keepalive_self_heals_total", nil))
}

func TestSandboxUnavailableSubReasons(t *testing.T) {
	t.Run("cold_capacity_exhausted", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/state/save" {
				writeStateArchive(w, "cap-payload", true)
				return
			}
			http.NotFound(w, r)
		}))
		t.Cleanup(server.Close)

		uc, redis, _ := newLifecycleTestSandbox(t, server)
		ctx := t.Context()
		info, err := uc.CreateSandbox(ctx, "tenant-a", "", nil)
		require.NoError(t, err)
		redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
		require.NoError(t, uc.SuspendSandbox(ctx, info.ID, false))

		// Saturate all coldSlots so resume hits ErrColdCapacityExhausted immediately.
		for range cap(uc.coldSlots) {
			uc.coldSlots <- struct{}{}
		}
		defer func() {
			for range cap(uc.coldSlots) {
				<-uc.coldSlots
			}
		}()

		_, err = uc.EnsureAwake(ctx, info.ID)
		requireUnavailableSubReason(t, err, SubReasonColdCapacityExhausted)
	})

	t.Run("lock_timeout", func(t *testing.T) {
		server := httptest.NewServer(http.NotFoundHandler())
		t.Cleanup(server.Close)

		uc, _, _ := newLifecycleTestSandbox(t, server)
		uc.lockWait = 120 * time.Millisecond
		ctx := t.Context()
		const sandboxID = "sbx-lock-timeout"

		lock := uc.difyRedis.NewDistributedLock(lifecycleLockPrefix+sandboxID, time.Minute)
		require.NoError(t, lock.Lock(ctx))
		defer func() { _ = lock.Unlock(context.Background()) }()

		_, err := uc.EnsureAwake(ctx, sandboxID)
		requireUnavailableSubReason(t, err, SubReasonLockTimeout)
	})

	t.Run("cold_storage_error", func(t *testing.T) {
		server := httptest.NewServer(http.NotFoundHandler())
		t.Cleanup(server.Close)

		uc, _, baseStore := newLifecycleTestSandbox(t, server)
		uc.cold.storage = interceptedOSS{
			OSS: baseStore,
			load: func(string) ([]byte, error) {
				return nil, errors.New("oss 503 backend down")
			},
		}

		_, err := uc.EnsureAwake(t.Context(), "sbx-0123456789abcdef")
		requireUnavailableSubReason(t, err, SubReasonColdStorageError)
	})

	t.Run("cold_storage_error_during_restore_stream", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/state/save":
				writeStateArchive(w, "stream-part-payload", true)
			case "/v1/state/restore":
				_, _ = io.Copy(io.Discard, r.Body)
				_, _ = io.WriteString(w, `{"entries":1,"bytes_written":19}`)
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(server.Close)

		uc, redis, baseStore := newLifecycleTestSandbox(t, server)
		ctx := t.Context()
		info, err := uc.CreateSandbox(ctx, "tenant-stream", "", nil)
		require.NoError(t, err)
		redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
		require.NoError(t, uc.SuspendSandbox(ctx, info.ID, false))

		// Allow manifest lookup to succeed, but fail when chunkedOSSReader loads the .zst part.
		uc.cold.storage = interceptedOSS{
			OSS: baseStore,
			load: func(key string) ([]byte, error) {
				if strings.HasSuffix(key, ".zst") {
					return nil, errors.New("oss part download 503")
				}
				return baseStore.Load(key)
			},
		}

		_, err = uc.EnsureAwake(ctx, info.ID)
		requireUnavailableSubReason(t, err, SubReasonColdStorageError)
	})

	t.Run("restore_failed", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/state/save":
				writeStateArchive(w, "restore-fail-payload", true)
			case "/v1/state/restore":
				http.Error(w, "corrupt tar stream", http.StatusInternalServerError)
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(server.Close)

		uc, redis, _ := newLifecycleTestSandbox(t, server)
		ctx := t.Context()
		info, err := uc.CreateSandbox(ctx, "tenant-a", "", nil)
		require.NoError(t, err)
		redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
		require.NoError(t, uc.SuspendSandbox(ctx, info.ID, false))

		_, err = uc.EnsureAwake(ctx, info.ID)
		requireUnavailableSubReason(t, err, SubReasonRestoreFailed)
	})
}

func requireUnavailableSubReason(t *testing.T, err error, wantSubReason string) {
	t.Helper()
	require.Error(t, err)
	se := kratoserrors.FromError(err)
	require.NotNil(t, se)
	require.Equal(t, int32(http.StatusServiceUnavailable), se.Code)
	require.Equal(t, reasonSandboxUnavailable, se.Reason)
	require.Equal(t, wantSubReason, se.Metadata["sub_reason"])
	require.Equal(t, wantSubReason, SandboxUnavailableSubReason(err))
}

func TestLifecycleOTelMetricsRecorded(t *testing.T) {
	const payload = "otel-metrics-archive-payload"
	var saveMode atomic.Int32 // 0=ok, 1=500 (backoff), 2=oversize (blocked)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/state/save":
			switch saveMode.Load() {
			case 1:
				http.Error(w, "transient error", http.StatusInternalServerError)
			case 2:
				writeStateArchive(w, strings.Repeat("x", 128), true)
			default:
				writeStateArchive(w, payload, true)
			}
		case "/v1/state/restore":
			_, _ = io.Copy(io.Discard, r.Body)
			_, _ = io.WriteString(w, `{"entries":1,"bytes_written":28}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	uc, redis, baseStore := newLifecycleTestSandbox(t, server)
	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { _ = mp.Shutdown(context.Background()) })
	uc.metrics = newLifecycleMetrics(mp)
	uc.conf.WorkspaceCold.RetentionTtl = durationpb.New(time.Hour)

	ctx := t.Context()
	// 1. Create -> transition(create, ok) x3
	s1, err := uc.CreateSandbox(ctx, "tenant-m", "", nil)
	require.NoError(t, err)
	s2, err := uc.CreateSandbox(ctx, "tenant-m", "", nil)
	require.NoError(t, err)
	s3, err := uc.CreateSandbox(ctx, "tenant-m", "", nil)
	require.NoError(t, err)

	// 2. Suspend s1 & s2 -> transition(suspend, ok) x2
	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	require.NoError(t, uc.SuspendSandbox(ctx, s1.ID, false))
	require.NoError(t, uc.SuspendSandbox(ctx, s2.ID, false))

	// 3. Suspend s3 failures: first retryable (backoff), then non-retryable size_exceeded (blocked).
	saveMode.Store(1)
	require.Error(t, uc.SuspendSandbox(ctx, s3.ID, false))
	// Recover s3 via EnsureAwake, make idle again, trigger size_exceeded -> blocked.
	_, err = uc.EnsureAwake(ctx, s3.ID)
	require.NoError(t, err)
	uc.conf.WorkspaceCold.MaxSizeBytes = proto.Int64(64)
	saveMode.Store(2)
	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	require.Error(t, uc.SuspendSandbox(ctx, s3.ID, false))
	// Reset save mode and max size.
	saveMode.Store(0)
	uc.conf.WorkspaceCold.MaxSizeBytes = proto.Int64(coldPartSize)

	// 4. Resume s1 -> transition(resume, ok); suspend s1 again -> replaces gen-1 (cold_gc_objects_deleted{kind="replaced"})
	pod, err := uc.EnsureAwake(ctx, s1.ID)
	require.NoError(t, err)
	require.NotEmpty(t, pod.Host)

	// Self-heal s1 -> keepalive_self_heals_total
	claim1, err := uc.cachedClaim(s1.ID)
	require.NoError(t, err)
	redis.Del(redisKeyPrefix + s1.ID)
	uc.touchOrHealClaim(ctx, s1.ID, claim1.Name)

	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	require.NoError(t, uc.SuspendSandbox(ctx, s1.ID, false))

	// 5. Expire s2 -> transition(expire, ok), cold_gc_objects_deleted{kind="expired"}
	m2, exists, err := uc.cold.ReadManifest(ctx, s2.ID)
	require.NoError(t, err)
	require.True(t, exists)
	require.NoError(t, uc.expireColdArchive(ctx, s2.ID, m2.ExpiresAt.Add(time.Second)))

	// 6. Seed an orphan part & a retry_queue entry and sweep both.
	orphan := coldAttempt{generation: 1, token: "ABCDEFGHIJKLMNOPQRSTUVWXYZ"}
	require.NoError(t, baseStore.Save(uc.cold.sandboxPrefix("sbx-orphan-metric")+orphan.partName(0), []byte("orphan")))
	uc.sweepOrphanColdAttempts(ctx, time.Now(), "")

	retryAttempt := coldAttempt{generation: 1, token: "ZYXWVUTSRQPONMLKJIHGFEDCBA"}
	require.NoError(t, baseStore.Save(uc.cold.sandboxPrefix("sbx-retry-metric")+retryAttempt.partName(0), []byte("retry")))
	require.NoError(t, uc.inactivity.rdb.ZAdd(ctx, uc.coldCleanupKey(), goredis.Z{
		Score:  0,
		Member: "sbx-retry-metric/1/" + retryAttempt.token,
	}).Err())
	uc.retryColdAttemptCleanup(ctx, time.Now(), 0)

	// 7. Delete s1 -> transition(delete, ok)
	require.NoError(t, uc.DeleteSandbox(ctx, s1.ID))

	var rm metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(ctx, &rm))

	require.Equal(t, int64(3), sumInt64Counter(t, rm, "sandbox_lifecycle_transitions_total", map[string]string{"action": "create", "result": "ok"}))
	require.Equal(t, int64(3), sumInt64Counter(t, rm, "sandbox_lifecycle_transitions_total", map[string]string{"action": "suspend", "result": "ok"}))
	require.Equal(t, int64(1), sumInt64Counter(t, rm, "sandbox_lifecycle_transitions_total", map[string]string{"action": "suspend", "result": "backoff"}))
	require.Equal(t, int64(1), sumInt64Counter(t, rm, "sandbox_lifecycle_transitions_total", map[string]string{"action": "suspend", "result": "blocked", "reason": "size_exceeded"}))
	require.Equal(t, int64(1), sumInt64Counter(t, rm, "sandbox_lifecycle_transitions_total", map[string]string{"action": "resume", "result": "ok"}))
	require.Equal(t, int64(1), sumInt64Counter(t, rm, "sandbox_lifecycle_transitions_total", map[string]string{"action": "expire", "result": "ok"}))
	require.Equal(t, int64(1), sumInt64Counter(t, rm, "sandbox_lifecycle_transitions_total", map[string]string{"action": "delete", "result": "ok"}))

	require.Equal(t, int64(1), sumInt64Counter(t, rm, "sandbox_keepalive_self_heals_total", nil))
	require.Equal(t, int64(1), sumInt64Counter(t, rm, "sandbox_cold_gc_objects_deleted_total", map[string]string{"kind": "expired"}))
	require.Equal(t, int64(1), sumInt64Counter(t, rm, "sandbox_cold_gc_objects_deleted_total", map[string]string{"kind": "replaced"}))
	require.Equal(t, int64(1), sumInt64Counter(t, rm, "sandbox_cold_gc_objects_deleted_total", map[string]string{"kind": "orphan"}))
	require.Equal(t, int64(1), sumInt64Counter(t, rm, "sandbox_cold_gc_objects_deleted_total", map[string]string{"kind": "retry_queue"}))

	require.Equal(t, uint64(3), countFloat64Histogram(t, rm, "sandbox_cold_operation_duration_seconds", map[string]string{"op": "suspend"}))
	require.Equal(t, uint64(1), countFloat64Histogram(t, rm, "sandbox_cold_operation_duration_seconds", map[string]string{"op": "resume"}))
	require.Equal(t, uint64(1), countFloat64Histogram(t, rm, "sandbox_cold_operation_duration_seconds", map[string]string{"op": "expire"}))

	require.Equal(t, int64(3*len(payload)), sumInt64Histogram(t, rm, "sandbox_cold_archive_bytes", map[string]string{"op": "suspend"}))
	require.Equal(t, int64(len(payload)), sumInt64Histogram(t, rm, "sandbox_cold_archive_bytes", map[string]string{"op": "resume"}))
}

func TestTenantIDPropagationAndListSandboxesHotColdMerge(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/state/save":
			writeStateArchive(w, "tenant-archive", true)
		case "/v1/state/restore":
			_, _ = io.Copy(io.Discard, r.Body)
			_, _ = io.WriteString(w, `{"entries":1,"bytes_written":14}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	uc, redis, _ := newLifecycleTestSandbox(t, server)
	uc.conf.WorkspaceCold.RetentionTtl = durationpb.New(time.Hour)
	ctx := t.Context()

	// Create 6 sandboxes across two tenants.
	s1, err := uc.CreateSandbox(ctx, "tenant-a", "", nil) // stays suspended (tenant-a)
	require.NoError(t, err)
	require.Equal(t, "tenant-a", s1.TenantID)
	require.Equal(t, "default", s1.Template)

	s2, err := uc.CreateSandbox(ctx, "tenant-b", "", nil) // stays hot (tenant-b)
	require.NoError(t, err)
	s3, err := uc.CreateSandbox(ctx, "tenant-a", "", nil) // stays hot (tenant-a)
	require.NoError(t, err)
	s4, err := uc.CreateSandbox(ctx, "tenant-a", "", nil) // suspended & expired in index (tenant-a)
	require.NoError(t, err)
	s5, err := uc.CreateSandbox(ctx, "tenant-a", "", nil) // suspended then resumed (hot + retained backup)
	require.NoError(t, err)
	s6, err := uc.CreateSandbox(ctx, "tenant-b", "", nil) // stays suspended (tenant-b)
	require.NoError(t, err)

	// Suspend s1, s4, s5, s6.
	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	require.NoError(t, uc.SuspendSandbox(ctx, s1.ID, false))
	require.NoError(t, uc.SuspendSandbox(ctx, s4.ID, false))
	require.NoError(t, uc.SuspendSandbox(ctx, s5.ID, false))
	require.NoError(t, uc.SuspendSandbox(ctx, s6.ID, false))

	// GetSandbox on suspended s1 returns TenantID + Template.
	gotS1, err := uc.GetSandbox(ctx, s1.ID)
	require.NoError(t, err)
	require.Equal(t, StatusSuspended, gotS1.Status)
	require.Equal(t, "tenant-a", gotS1.TenantID)
	require.Equal(t, "default", gotS1.Template)

	// Resume s5 -> Claim must preserve tenant-id annotation AND retained backup stays in Redis index.
	_, err = uc.EnsureAwake(ctx, s5.ID)
	require.NoError(t, err)
	gotS5, err := uc.GetSandbox(ctx, s5.ID)
	require.NoError(t, err)
	require.Equal(t, StatusRunning, gotS5.Status)
	require.Equal(t, "tenant-a", gotS5.TenantID)
	require.Equal(t, "default", gotS5.Template)

	// Mark s4 expired in Redis cold summary index (before GC sweeps it).
	past := time.Now().Add(-time.Minute).UTC()
	require.NoError(t, uc.ossColdIndex().Upsert(ctx, s4.ID, ColdSummary{
		TenantID: "tenant-a", Template: "default", ExpiresAt: &past,
	}))

	// 1. Default ListSandboxes (IncludeSuspended=false): hot only (s2, s3, s5).
	hotAll, err := uc.ListSandboxes(ctx, ListSandboxesOptions{})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{s2.ID, s3.ID, s5.ID}, sandboxIDs(hotAll))

	// 2. Tenant-filtered hot only (tenant-a): s3, s5.
	hotTenantA, err := uc.ListSandboxes(ctx, ListSandboxesOptions{TenantID: "tenant-a"})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{s3.ID, s5.ID}, sandboxIDs(hotTenantA))

	// 3. IncludeSuspended=true (all tenants): hot (s2, s3, s5) + unexpired suspended (s1, s6).
	//    s5 must NOT appear twice, and expired s4 must be excluded.
	allMerged, err := uc.ListSandboxes(ctx, ListSandboxesOptions{IncludeSuspended: true})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{s1.ID, s2.ID, s3.ID, s5.ID, s6.ID}, sandboxIDs(allMerged))
	byID := make(map[string]*SandboxInfo, len(allMerged))
	for _, item := range allMerged {
		byID[item.ID] = item
	}
	require.Equal(t, StatusSuspended, byID[s1.ID].Status)
	require.Equal(t, "tenant-a", byID[s1.ID].TenantID)
	require.Equal(t, "default", byID[s1.ID].Template)
	require.Equal(t, StatusSuspended, byID[s6.ID].Status)
	require.Equal(t, "tenant-b", byID[s6.ID].TenantID)
	require.Equal(t, StatusRunning, byID[s5.ID].Status)

	// 4. IncludeSuspended=true + TenantID="tenant-a": s1 (Suspended), s3 (Running), s5 (Running) — excludes tenant-b s6.
	tenantAMerged, err := uc.ListSandboxes(ctx, ListSandboxesOptions{
		IncludeSuspended: true,
		TenantID:         "tenant-a",
	})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{s1.ID, s3.ID, s5.ID}, sandboxIDs(tenantAMerged))

	// 5. IncludeSuspended=true + TenantID="tenant-b": s2 (Running), s6 (Suspended) — excludes tenant-a cold archives.
	tenantBMerged, err := uc.ListSandboxes(ctx, ListSandboxesOptions{
		IncludeSuspended: true,
		TenantID:         "tenant-b",
	})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{s2.ID, s6.ID}, sandboxIDs(tenantBMerged))

	// 6. DeleteSandbox removes s1 from both summary Hash and expiry ZSET.
	require.NoError(t, uc.DeleteSandbox(ctx, s1.ID))
	afterDelete, err := uc.ListSandboxes(ctx, ListSandboxesOptions{IncludeSuspended: true})
	require.NoError(t, err)
	require.NotContains(t, sandboxIDs(afterDelete), s1.ID)
	due, err := uc.ossColdIndex().DueExpired(ctx, time.Now().Add(24*time.Hour), 100)
	require.NoError(t, err)
	require.NotContains(t, due, s1.ID)
}

type failKeyEvalHook struct {
	key string
	err error
}

func (h *failKeyEvalHook) DialHook(next goredis.DialHook) goredis.DialHook { return next }
func (h *failKeyEvalHook) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}
func (h *failKeyEvalHook) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		if cmd.Name() == "eval" || cmd.Name() == "evalsha" {
			for _, arg := range cmd.Args()[1:] {
				if arg == h.key {
					return h.err
				}
			}
		}
		return next(ctx, cmd)
	}
}

type suspendFenceScenario struct {
	force          bool
	tenantID       string
	archivePayload string
	prepare        func(t *testing.T, ctx context.Context, uc *SandboxUsecase, redis *miniredis.Miniredis, info *SandboxInfo, origClaim *sandboxv1beta1.SandboxClaim)
	whileSaving    func(t *testing.T, ctx context.Context, uc *SandboxUsecase, redis *miniredis.Miniredis, info *SandboxInfo, origClaim *sandboxv1beta1.SandboxClaim)
}

// assertSuspendFencesEnsureAwakeUntilColdResume verifies that an in-flight
// SuspendSandbox writes suspending:<claimName> before SaveStateStream runs,
// forces a concurrent EnsureAwake to bypass the lock-free fast path and wait on
// lockLifecycle, and lets EnsureAwake resume from the newly committed cold
// archive once suspension finishes.
func assertSuspendFencesEnsureAwakeUntilColdResume(t *testing.T, sc suspendFenceScenario) {
	t.Helper()

	saveStarted := make(chan struct{})
	releaseSave := make(chan struct{})
	var saveOnce sync.Once
	var restoreCalls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/state/save":
			saveOnce.Do(func() { close(saveStarted) })
			select {
			case <-releaseSave:
			case <-r.Context().Done():
				return
			}
			writeStateArchive(w, sc.archivePayload, true)
		case "/v1/state/restore":
			restoreCalls.Add(1)
			_, _ = io.Copy(io.Discard, r.Body)
			_, _ = io.WriteString(w, `{"entries":1,"bytes_written":23}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	uc, redis, _ := newLifecycleTestSandbox(t, server)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	info, err := uc.CreateSandbox(ctx, sc.tenantID, "", nil)
	require.NoError(t, err)
	origClaim, err := uc.cachedClaim(info.ID)
	require.NoError(t, err)
	require.NotNil(t, origClaim)

	if sc.prepare != nil {
		sc.prepare(t, ctx, uc, redis, info, origClaim)
	}

	observer := &lockContentionObserver{key: lifecycleLockPrefix + info.ID, blocked: make(chan struct{})}
	uc.inactivity.rdb.AddHook(observer)

	suspendErr := make(chan error, 1)
	go func() {
		suspendErr <- uc.SuspendSandbox(ctx, info.ID, sc.force)
	}()

	select {
	case <-saveStarted:
	case err := <-suspendErr:
		t.Fatalf("SuspendSandbox exited before SaveStateStream: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	// During SaveStateStream, the activity key must already be fenced to
	// suspending:<claimName>.
	val, err := redis.Get(redisKeyPrefix + info.ID)
	require.NoError(t, err)
	require.Equal(t, activitySuspendingPrefix+origClaim.Name, val)

	if sc.whileSaving != nil {
		sc.whileSaving(t, ctx, uc, redis, info, origClaim)
	}

	// Concurrent EnsureAwake must NOT hit the lock-free fast path; it must fall
	// back to ensureAwakeLocked and block on lockLifecycle.
	type awakeResult struct {
		pod sandboxpod.ResolvedPod
		err error
	}
	awakeDone := make(chan awakeResult, 1)
	go func() {
		pod, err := uc.EnsureAwake(ctx, info.ID)
		awakeDone <- awakeResult{pod: pod, err: err}
	}()

	select {
	case <-observer.blocked:
	case res := <-awakeDone:
		t.Fatalf("EnsureAwake bypassed lifecycle lock during suspend(force=%v): pod=%+v err=%v", sc.force, res.pod, res.err)
	case <-ctx.Done():
		t.Fatal("timed out waiting for EnsureAwake to serialize on lockLifecycle")
	}
	select {
	case res := <-awakeDone:
		t.Fatalf("EnsureAwake returned while SaveStateStream was still in flight: pod=%+v err=%v", res.pod, res.err)
	default:
	}

	close(releaseSave)
	require.NoError(t, <-suspendErr)

	res := <-awakeDone
	require.NoError(t, res.err)
	require.NotEmpty(t, res.pod.Host)
	require.Equal(t, int32(1), restoreCalls.Load(), "EnsureAwake must resume from the newly committed cold archive")

	resumedClaim, err := uc.cachedClaim(info.ID)
	require.NoError(t, err)
	require.NotNil(t, resumedClaim)
	require.NotEqual(t, origClaim.Name, resumedClaim.Name)
	val, err = redis.Get(redisKeyPrefix + info.ID)
	require.NoError(t, err)
	require.Equal(t, resumedClaim.Name, val)
}

func TestForceSuspendFencesEnsureAwakeFastPathUntilColdResume(t *testing.T) {
	assertSuspendFencesEnsureAwakeUntilColdResume(t, suspendFenceScenario{
		force:          true,
		tenantID:       "tenant-force-fence",
		archivePayload: "force-suspended-archive",
		prepare: func(t *testing.T, _ context.Context, _ *SandboxUsecase, redis *miniredis.Miniredis, info *SandboxInfo, origClaim *sandboxv1beta1.SandboxClaim) {
			// Confirm the sandbox currently has an active lease (<claimName>).
			val, err := redis.Get(redisKeyPrefix + info.ID)
			require.NoError(t, err)
			require.Equal(t, origClaim.Name, val)
		},
		whileSaving: func(t *testing.T, _ context.Context, uc *SandboxUsecase, redis *miniredis.Miniredis, info *SandboxInfo, _ *sandboxv1beta1.SandboxClaim) {
			fenceTTL := redis.TTL(redisKeyPrefix + info.ID)
			maxFenceTTL := ResolveOSSColdConfig(uc.conf).Timeout + cleanupTimeout
			require.Greater(t, fenceTTL, time.Duration(0))
			require.LessOrEqual(t, fenceTTL, maxFenceTTL)
		},
	})
}

func TestIdleSuspendFencesKeepAliveSelfHealAndEnsureAwake(t *testing.T) {
	var reader *sdkmetric.ManualReader
	assertSuspendFencesEnsureAwakeUntilColdResume(t, suspendFenceScenario{
		force:          false,
		tenantID:       "tenant-idle-fence",
		archivePayload: "idle-suspended-archive",
		prepare: func(t *testing.T, _ context.Context, uc *SandboxUsecase, redis *miniredis.Miniredis, info *SandboxInfo, _ *sandboxv1beta1.SandboxClaim) {
			reader = sdkmetric.NewManualReader()
			mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
			t.Cleanup(func() { _ = mp.Shutdown(context.Background()) })
			uc.metrics = newLifecycleMetrics(mp)

			// Expire inactivity key so the Claim is idle while still published and Ready in cache.
			redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
			require.False(t, redis.Exists(redisKeyPrefix+info.ID))
		},
		whileSaving: func(t *testing.T, ctx context.Context, uc *SandboxUsecase, redis *miniredis.Miniredis, info *SandboxInfo, origClaim *sandboxv1beta1.SandboxClaim) {
			state, err := uc.inactivity.ActivityState(ctx, info.ID, origClaim.Name)
			require.NoError(t, err)
			require.Equal(t, activityPaused, state)

			// KeepAlive healClaim (SET NX) and touchOrHealClaim must NOT reopen <claimName>.
			healed, err := uc.inactivity.healClaim(ctx, info.ID, origClaim.Name)
			require.NoError(t, err)
			require.False(t, healed)
			uc.touchOrHealClaim(ctx, info.ID, origClaim.Name)
			val, err := redis.Get(redisKeyPrefix + info.ID)
			require.NoError(t, err)
			require.Equal(t, activitySuspendingPrefix+origClaim.Name, val)

			var rm metricdata.ResourceMetrics
			require.NoError(t, reader.Collect(ctx, &rm))
			require.Zero(t, sumInt64Counter(t, rm, "sandbox_keepalive_self_heals_total", nil))
		},
	})
}

func TestSuspendFenceStateTransitionsAndExitPaths(t *testing.T) {
	t.Run("beginSuspend atomic transitions, ActivityState, clearClaimActivity, and markBackoffIfSuspending", func(t *testing.T) {
		tracker, redis := newMiniredisTracker(t)
		ctx := t.Context()
		const (
			sandboxID = "sbx-fence-atomic"
			claimName = "sandbox-claim-1"
			fenceTTL  = 2 * time.Minute
		)
		key := redisKeyPrefix + sandboxID

		// 1. Missing key (idle) -> beginSuspend(force=false) succeeds and sets suspending:<claimName>.
		ok, err := tracker.beginSuspend(ctx, sandboxID, claimName, false, fenceTTL)
		require.NoError(t, err)
		require.True(t, ok)
		got, err := redis.Get(key)
		require.NoError(t, err)
		require.Equal(t, activitySuspendingPrefix+claimName, got)
		require.Greater(t, redis.TTL(key), time.Duration(0))
		require.LessOrEqual(t, redis.TTL(key), fenceTTL)

		// ActivityState classifies suspending:<claimName> as activityPaused.
		state, err := tracker.ActivityState(ctx, sandboxID, claimName)
		require.NoError(t, err)
		require.Equal(t, activityPaused, state)

		// 2. Stale value (older Claim / legacy "1") -> beginSuspend(force=false) succeeds.
		for _, stale := range []string{"sandbox-claim-0", "1"} {
			require.NoError(t, redis.Set(key, stale))
			ok, err = tracker.beginSuspend(ctx, sandboxID, claimName, false, fenceTTL)
			require.NoError(t, err)
			require.True(t, ok, "stale value %q must be fenceable", stale)
			got, err = redis.Get(key)
			require.NoError(t, err)
			require.Equal(t, activitySuspendingPrefix+claimName, got)
		}

		// 3. Active <claimName> -> force=false must abort without overwriting; force=true must fence.
		require.NoError(t, redis.Set(key, claimName))
		ok, err = tracker.beginSuspend(ctx, sandboxID, claimName, false, fenceTTL)
		require.NoError(t, err)
		require.False(t, ok)
		got, err = redis.Get(key)
		require.NoError(t, err)
		require.Equal(t, claimName, got)

		ok, err = tracker.beginSuspend(ctx, sandboxID, claimName, true, fenceTTL)
		require.NoError(t, err)
		require.True(t, ok)
		got, err = redis.Get(key)
		require.NoError(t, err)
		require.Equal(t, activitySuspendingPrefix+claimName, got)

		// 4. Paused values (backoff, blocked, suspending) -> neither force=false nor force=true overwrites.
		for _, paused := range []string{
			activityBackoffPrefix + claimName,
			activityBlockedPrefix + claimName,
			activitySuspendingPrefix + claimName,
		} {
			for _, force := range []bool{false, true} {
				require.NoError(t, redis.Set(key, paused))
				ok, err = tracker.beginSuspend(ctx, sandboxID, claimName, force, fenceTTL)
				require.NoError(t, err)
				require.False(t, ok, "beginSuspend(force=%v) must not overwrite %q", force, paused)
				got, err = redis.Get(key)
				require.NoError(t, err)
				require.Equal(t, paused, got)
			}
		}

		// 5. clearClaimActivity clears suspending/active/backoff/blocked for claimName,
		//    and preserves a newer Claim's lease.
		for _, clearable := range []string{
			claimName,
			activityBackoffPrefix + claimName,
			activityBlockedPrefix + claimName,
			activitySuspendingPrefix + claimName,
		} {
			require.NoError(t, redis.Set(key, clearable))
			require.NoError(t, tracker.clearClaimActivity(ctx, sandboxID, claimName))
			require.False(t, redis.Exists(key), "clearClaimActivity must delete %q", clearable)
		}
		require.NoError(t, redis.Set(key, "sandbox-claim-newer"))
		require.NoError(t, tracker.clearClaimActivity(ctx, sandboxID, claimName))
		got, err = redis.Get(key)
		require.NoError(t, err)
		require.Equal(t, "sandbox-claim-newer", got)

		// 6. markBackoffIfSuspending transitions suspending:<claimName> -> backoff:<claimName>
		//    without overwriting <claimName> or a newer Claim's lease.
		require.NoError(t, redis.Set(key, activitySuspendingPrefix+claimName))
		updated, err := tracker.markBackoffIfSuspending(ctx, sandboxID, claimName, time.Minute)
		require.NoError(t, err)
		require.True(t, updated)
		got, err = redis.Get(key)
		require.NoError(t, err)
		require.Equal(t, activityBackoffPrefix+claimName, got)
		require.Greater(t, redis.TTL(key), time.Duration(0))
		require.LessOrEqual(t, redis.TTL(key), time.Minute)

		for _, preserved := range []string{claimName, "sandbox-claim-newer"} {
			require.NoError(t, redis.Set(key, preserved))
			updated, err = tracker.markBackoffIfSuspending(ctx, sandboxID, claimName, time.Minute)
			require.NoError(t, err)
			require.False(t, updated)
			got, err = redis.Get(key)
			require.NoError(t, err)
			require.Equal(t, preserved, got)
		}
	})

	t.Run("non-force SuspendSandbox aborts when active lease is present", func(t *testing.T) {
		var saveCalls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/state/save" {
				saveCalls.Add(1)
				writeStateArchive(w, "must-not-run", true)
				return
			}
			http.NotFound(w, r)
		}))
		t.Cleanup(server.Close)

		uc, redis, _ := newLifecycleTestSandbox(t, server)
		ctx := t.Context()
		info, err := uc.CreateSandbox(ctx, "tenant-active-abort", "", nil)
		require.NoError(t, err)
		claim, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)

		require.NoError(t, uc.SuspendSandbox(ctx, info.ID, false))
		require.Zero(t, saveCalls.Load(), "non-force SuspendSandbox must abort when Claim lease is active")
		stillLive, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.NotNil(t, stillLive)
		val, err := redis.Get(redisKeyPrefix + info.ID)
		require.NoError(t, err)
		require.Equal(t, claim.Name, val)
		state, err := uc.inactivity.ActivityState(ctx, info.ID, claim.Name)
		require.NoError(t, err)
		require.Equal(t, activityActive, state)
	})

	t.Run("SuspendSandbox aborts before beginSuspend when lock is lost during liveClaims", func(t *testing.T) {
		var saveCalls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/state/save" {
				saveCalls.Add(1)
				writeStateArchive(w, "must-not-run", true)
				return
			}
			http.NotFound(w, r)
		}))
		t.Cleanup(server.Close)

		uc, redis, _ := newLifecycleTestSandbox(t, server)
		ctx := t.Context()
		info, err := uc.CreateSandbox(ctx, "tenant-list-lock-lost", "", nil)
		require.NoError(t, err)
		claim, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)

		var expireOnce sync.Once
		uc.extCS.(*extfake.Clientset).PrependReactor("list", "sandboxclaims", func(ktesting.Action) (bool, runtime.Object, error) {
			expireOnce.Do(func() {
				redis.FastForward(lifecycleLockTTL + time.Second)
				_ = redis.Set(redisKeyPrefix+info.ID, claim.Name)
				redis.SetTTL(redisKeyPrefix+info.ID, uc.inactivity.inactiveTTL)
			})
			return false, nil, nil
		})

		err = uc.SuspendSandbox(ctx, info.ID, true)
		require.ErrorIs(t, err, errLifecycleLockLost)
		require.Zero(t, saveCalls.Load(), "SuspendSandbox must abort before SaveStateStream when lock is lost before beginSuspend")
		val, err := redis.Get(redisKeyPrefix + info.ID)
		require.NoError(t, err)
		require.Equal(t, claim.Name, val, "lost lock must not overwrite active lease with suspending:<claimName>")
		stillLive, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.NotNil(t, stillLive)
	})

	t.Run("pre-delete failure transitions suspending fence to backoff and blocked", func(t *testing.T) {
		var mode atomic.Int32 // 0=retryable 500, 1=non-retryable oversize
		var saveCalls atomic.Int32
		var observedDuringSave atomic.Value
		var inspectRedis atomic.Pointer[func() string]

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/state/save" {
				http.NotFound(w, r)
				return
			}
			saveCalls.Add(1)
			if fn := inspectRedis.Load(); fn != nil {
				observedDuringSave.Store((*fn)())
			}
			if mode.Load() == 0 {
				http.Error(w, "transient error", http.StatusInternalServerError)
				return
			}
			writeStateArchive(w, strings.Repeat("x", 64), true)
		}))
		t.Cleanup(server.Close)

		uc, redis, _ := newLifecycleTestSandbox(t, server)
		uc.conf.WorkspaceCold.MaxSizeBytes = proto.Int64(10)
		ctx := t.Context()

		info, err := uc.CreateSandbox(ctx, "tenant-predelete", "", nil)
		require.NoError(t, err)
		claim, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		key := redisKeyPrefix + info.ID
		fn := func() string {
			v, _ := redis.Get(key)
			return v
		}
		inspectRedis.Store(&fn)

		// Retryable 500 failure from suspending -> backoff:<claimName>.
		err = uc.SuspendSandbox(ctx, info.ID, true)
		require.ErrorIs(t, err, sandboxruntime.ErrFailed)
		var rtErr *sandboxruntime.Error
		require.ErrorAs(t, err, &rtErr)
		require.Equal(t, http.StatusInternalServerError, rtErr.StatusCode)
		_, nonRetryable := classifyNonRetryableSuspendError(err)
		require.False(t, nonRetryable)
		require.Equal(t, int32(1), saveCalls.Load())
		require.Equal(t, activitySuspendingPrefix+claim.Name, observedDuringSave.Load())
		val, err := redis.Get(key)
		require.NoError(t, err)
		require.Equal(t, activityBackoffPrefix+claim.Name, val)

		// Recover via EnsureAwake, reset observer, then trigger non-retryable size_exceeded -> blocked:<claimName>.
		_, err = uc.EnsureAwake(ctx, info.ID)
		require.NoError(t, err)
		observedDuringSave.Store("")
		mode.Store(1)
		err = uc.SuspendSandbox(ctx, info.ID, true)
		require.ErrorIs(t, err, sandboxruntime.ErrSizeExceeded)
		require.Equal(t, int32(2), saveCalls.Load())
		require.Equal(t, activitySuspendingPrefix+claim.Name, observedDuringSave.Load())
		val, err = redis.Get(key)
		require.NoError(t, err)
		require.Equal(t, activityBlockedPrefix+claim.Name, val)
	})

	t.Run("pre-delete failure after lock loss does not overwrite reactivated lease", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			oversize bool
		}{
			{name: "retryable_500", oversize: false},
			{name: "non_retryable_size_exceeded", oversize: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var onSave atomic.Pointer[func()]
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/v1/state/save" {
						http.NotFound(w, r)
						return
					}
					if fn := onSave.Load(); fn != nil {
						(*fn)()
					}
					if tc.oversize {
						writeStateArchive(w, strings.Repeat("x", 64), true)
						return
					}
					http.Error(w, "transient error", http.StatusInternalServerError)
				}))
				t.Cleanup(server.Close)

				uc, redis, _ := newLifecycleTestSandbox(t, server)
				uc.conf.WorkspaceCold.MaxSizeBytes = proto.Int64(10)
				ctx := t.Context()

				info, err := uc.CreateSandbox(ctx, "tenant-lock-lost-predelete", "", nil)
				require.NoError(t, err)
				claim, err := uc.cachedClaim(info.ID)
				require.NoError(t, err)

				// Expire lifecycle lock during SaveStateStream and simulate another
				// replica taking over and reactivating the Claim lease (<claimName>).
				simulateTakeover := func() {
					redis.FastForward(lifecycleLockTTL + time.Second)
					_ = redis.Set(redisKeyPrefix+info.ID, claim.Name)
					redis.SetTTL(redisKeyPrefix+info.ID, uc.inactivity.inactiveTTL)
				}
				onSave.Store(&simulateTakeover)

				err = uc.SuspendSandbox(ctx, info.ID, true)
				if tc.oversize {
					require.ErrorIs(t, err, sandboxruntime.ErrSizeExceeded)
				} else {
					require.ErrorIs(t, err, sandboxruntime.ErrFailed)
					_, nonRetryable := classifyNonRetryableSuspendError(err)
					require.False(t, nonRetryable)
				}

				val, err := redis.Get(redisKeyPrefix + info.ID)
				require.NoError(t, err)
				require.Equal(t, claim.Name, val, "pre-delete defer after lock loss must not overwrite reactivated <claimName>")
				state, err := uc.inactivity.ActivityState(ctx, info.ID, claim.Name)
				require.NoError(t, err)
				require.Equal(t, activityActive, state)
				stillLive, err := uc.cachedClaim(info.ID)
				require.NoError(t, err)
				require.NotNil(t, stillLive)
			})
		}
	})

	t.Run("beginSuspend Redis error aborts immediately without calling SaveStateStream", func(t *testing.T) {
		var saveCalls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/state/save" {
				saveCalls.Add(1)
				writeStateArchive(w, "must-not-run", true)
				return
			}
			http.NotFound(w, r)
		}))
		t.Cleanup(server.Close)

		uc, redis, _ := newLifecycleTestSandbox(t, server)
		ctx := t.Context()
		info, err := uc.CreateSandbox(ctx, "tenant-redis-err", "", nil)
		require.NoError(t, err)

		injectedErr := errors.New("redis eval unavailable")
		uc.inactivity.rdb.AddHook(&failKeyEvalHook{key: redisKeyPrefix + info.ID, err: injectedErr})

		err = uc.SuspendSandbox(ctx, info.ID, true)
		require.ErrorIs(t, err, injectedErr)
		require.Zero(t, saveCalls.Load(), "SuspendSandbox must never run SaveStateStream when beginSuspend fails")

		redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
		err = uc.SuspendSandbox(ctx, info.ID, false)
		require.ErrorIs(t, err, injectedErr)
		require.Zero(t, saveCalls.Load())
	})

	t.Run("deleteClaim failure while holding lock backs off suspending fence without deleting pod", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/state/save" {
				writeStateArchive(w, "delete-fail-archive", true)
				return
			}
			http.NotFound(w, r)
		}))
		t.Cleanup(server.Close)

		uc, redis, _ := newLifecycleTestSandbox(t, server)
		ctx := t.Context()
		info, err := uc.CreateSandbox(ctx, "tenant-delete-fail", "", nil)
		require.NoError(t, err)
		claim, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		shortShutdown := shortenShutdownTime(t, uc, claim, 10*time.Minute)

		var deleteCalls atomic.Int32
		uc.extCS.(*extfake.Clientset).PrependReactor("delete", "sandboxclaims", func(ktesting.Action) (bool, runtime.Object, error) {
			deleteCalls.Add(1)
			return true, nil, k8serrors.NewServiceUnavailable("apiserver unavailable")
		})

		redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
		err = uc.SuspendSandbox(ctx, info.ID, false)
		require.True(t, k8serrors.IsServiceUnavailable(err), "expected 503 ServiceUnavailable from deleteClaim, got %v", err)
		require.Equal(t, int32(1), deleteCalls.Load())

		// Pod must remain alive, key must transition from suspending -> backoff, and
		// Reaper must not extend ShutdownTime (no zombie Pod).
		stillLive, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.NotNil(t, stillLive)
		val, err := redis.Get(redisKeyPrefix + info.ID)
		require.NoError(t, err)
		require.Equal(t, activityBackoffPrefix+claim.Name, val)

		reaper := NewReaper(uc.inactivity, uc, time.Second, testLogger())
		reaper.sweep(ctx, time.Now())
		require.NoError(t, reaper.suspends.Wait())
		afterSweep, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.Equal(t, shortShutdown, afterSweep.Spec.Lifecycle.ShutdownTime.Time)

		// User EnsureAwake recovers the live Claim back to active <claimName>.
		pod, err := uc.EnsureAwake(ctx, info.ID)
		require.NoError(t, err)
		require.NotEmpty(t, pod.Host)
		val, err = redis.Get(redisKeyPrefix + info.ID)
		require.NoError(t, err)
		require.Equal(t, claim.Name, val)
	})
}

func attachTestMetrics(t *testing.T, uc *SandboxUsecase) *sdkmetric.ManualReader {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { _ = mp.Shutdown(context.Background()) })
	uc.metrics = newLifecycleMetrics(mp)
	return reader
}

func prepareResumedSandboxWithPreviousArchive(
	t *testing.T,
	ctx context.Context,
	uc *SandboxUsecase,
	redis *miniredis.Miniredis,
	baseStore *fakeOSS,
	tenant string,
) (*SandboxInfo, *sandboxv1beta1.SandboxClaim, []oss.OSSPath) {
	t.Helper()
	info, err := uc.CreateSandbox(ctx, tenant, "", nil)
	require.NoError(t, err)

	// First suspend succeeds -> gen-1 stored in OSS and indexed in Redis.
	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	require.NoError(t, uc.SuspendSandbox(ctx, info.ID, false))
	_, exists, err := uc.cold.ReadManifest(ctx, info.ID)
	require.NoError(t, err)
	require.True(t, exists)
	prevPaths, err := baseStore.List(uc.cold.sandboxPrefix(info.ID))
	require.NoError(t, err)
	require.NotEmpty(t, prevPaths)
	summaries, err := uc.ossColdIndex().List(ctx)
	require.NoError(t, err)
	require.Contains(t, summaries, info.ID)

	// Resume -> hot Claim runs while gen-1 stays as DR fallback.
	pod, err := uc.EnsureAwake(ctx, info.ID)
	require.NoError(t, err)
	require.NotEmpty(t, pod.Host)
	claim, err := uc.cachedClaim(info.ID)
	require.NoError(t, err)
	require.NotNil(t, claim)
	return info, claim, prevPaths
}

func assertPreviousArchivePreserved(
	t *testing.T,
	ctx context.Context,
	uc *SandboxUsecase,
	baseStore *fakeOSS,
	sandboxID string,
	prevPaths []oss.OSSPath,
) {
	t.Helper()
	_, exists, err := uc.cold.ReadManifest(ctx, sandboxID)
	require.NoError(t, err)
	require.True(t, exists, "previous cold manifest must remain intact")
	paths, err := baseStore.List(uc.cold.sandboxPrefix(sandboxID))
	require.NoError(t, err)
	require.ElementsMatch(t, prevPaths, paths, "previous cold archive objects must remain intact and failed attempt must be cleaned")
	summaries, err := uc.ossColdIndex().List(ctx)
	require.NoError(t, err)
	require.Contains(t, summaries, sandboxID, "cold summary index must remain intact")
	due, err := uc.ossColdIndex().DueExpired(ctx, time.Now().Add(48*time.Hour), 10)
	require.NoError(t, err)
	require.Contains(t, due, sandboxID, "cold expiry index must remain intact")
}

func TestSuspendNonRetryableFailurePolicyDelete(t *testing.T) {
	t.Run("first suspend without previous deletes claim, clears activity, revokes attempt, records deleted metric, and returns not_found", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/state/save" {
				writeStateArchive(w, strings.Repeat("x", 64), true)
				return
			}
			http.NotFound(w, r)
		}))
		t.Cleanup(server.Close)

		uc, redis, baseStore := newLifecycleTestSandbox(t, server)
		reader := attachTestMetrics(t, uc)
		uc.conf.WorkspaceCold.FailurePolicy = proto.String(string(ColdFailurePolicyDelete))
		uc.conf.WorkspaceCold.MaxSizeBytes = proto.Int64(10)

		ctx := t.Context()
		info, err := uc.CreateSandbox(ctx, "tenant-delete-first", "", nil)
		require.NoError(t, err)
		claim, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.NotNil(t, claim)

		var sawUID, sawRV string
		uc.extCS.(*extfake.Clientset).PrependReactor("delete", "sandboxclaims", func(action ktesting.Action) (bool, runtime.Object, error) {
			del := action.(ktesting.DeleteAction)
			if opts := del.GetDeleteOptions(); opts.Preconditions != nil {
				if opts.Preconditions.UID != nil {
					sawUID = string(*opts.Preconditions.UID)
				}
				if opts.Preconditions.ResourceVersion != nil {
					sawRV = *opts.Preconditions.ResourceVersion
				}
			}
			return false, nil, nil
		})

		redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
		err = uc.SuspendSandbox(ctx, info.ID, false)
		require.ErrorIs(t, err, sandboxruntime.ErrSizeExceeded)

		require.Equal(t, string(claim.UID), sawUID, "DELETE policy must pass UID precondition")
		require.Equal(t, claim.ResourceVersion, sawRV, "DELETE policy must pass ResourceVersion precondition")

		stillLive, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.Nil(t, stillLive, "Claim must be deleted under DELETE policy")
		require.False(t, redis.Exists(redisKeyPrefix+info.ID), "activity key must be cleared")

		paths, err := baseStore.List(uc.cold.sandboxPrefix(info.ID))
		require.NoError(t, err)
		require.Empty(t, paths, "uncommitted attempt objects must be revoked and cleaned")

		_, err = uc.EnsureAwake(ctx, info.ID)
		require.True(t, IsSandboxNotFound(err), "EnsureAwake after DELETE must return sandbox_not_found, got %v", err)

		var rm metricdata.ResourceMetrics
		require.NoError(t, reader.Collect(ctx, &rm))
		require.Equal(t, int64(1), sumInt64Counter(t, rm, "sandbox_lifecycle_transitions_total", map[string]string{
			"action": "suspend", "result": "deleted", "reason": "size_exceeded",
		}))
		require.Equal(t, int64(0), sumInt64Counter(t, rm, "sandbox_lifecycle_transitions_total", map[string]string{
			"action": "suspend", "result": "blocked",
		}))
		require.Equal(t, int64(0), sumInt64Counter(t, rm, "sandbox_cold_gc_objects_deleted_total", nil))
	})

	t.Run("re-suspend with previous archive deletes claim, previous archive, and cold index so EnsureAwake returns not_found", func(t *testing.T) {
		var oversize atomic.Bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/state/save":
				if oversize.Load() {
					writeStateArchive(w, strings.Repeat("y", 128), true)
					return
				}
				writeStateArchive(w, "gen-1-ok", true)
			case "/v1/state/restore":
				_, _ = io.Copy(io.Discard, r.Body)
				_, _ = io.WriteString(w, `{"entries":1,"bytes_written":8}`)
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(server.Close)

		uc, redis, baseStore := newLifecycleTestSandbox(t, server)
		reader := attachTestMetrics(t, uc)
		uc.conf.WorkspaceCold.FailurePolicy = proto.String(string(ColdFailurePolicyDelete))
		uc.conf.WorkspaceCold.MaxSizeBytes = proto.Int64(64)

		ctx := t.Context()
		info, _, _ := prepareResumedSandboxWithPreviousArchive(t, ctx, uc, redis, baseStore, "tenant-delete-prev")

		// Trigger non-retryable ErrSizeExceeded on second suspend under DELETE policy.
		oversize.Store(true)
		redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
		err := uc.SuspendSandbox(ctx, info.ID, false)
		require.ErrorIs(t, err, sandboxruntime.ErrSizeExceeded)

		stillLive, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.Nil(t, stillLive)
		require.False(t, redis.Exists(redisKeyPrefix+info.ID))

		// Previous gen-1 archive and Redis cold index must both be removed.
		_, exists, err := uc.cold.ReadManifest(ctx, info.ID)
		require.NoError(t, err)
		require.False(t, exists, "previous cold archive must be removed on DELETE")
		paths, err := baseStore.List(uc.cold.sandboxPrefix(info.ID))
		require.NoError(t, err)
		require.Empty(t, paths)
		summaries, err := uc.ossColdIndex().List(ctx)
		require.NoError(t, err)
		require.NotContains(t, summaries, info.ID, "cold summary index must be removed")
		due, err := uc.ossColdIndex().DueExpired(ctx, time.Now().Add(48*time.Hour), 10)
		require.NoError(t, err)
		require.NotContains(t, due, info.ID, "cold expiry index must be removed")

		// Next EnsureAwake / GetSandbox must return sandbox_not_found rather than rolling back to gen-1.
		_, err = uc.EnsureAwake(ctx, info.ID)
		require.True(t, IsSandboxNotFound(err), "EnsureAwake must return sandbox_not_found, got %v", err)
		_, err = uc.GetSandbox(ctx, info.ID)
		require.True(t, IsSandboxNotFound(err), "GetSandbox must return sandbox_not_found, got %v", err)

		var rm metricdata.ResourceMetrics
		require.NoError(t, reader.Collect(ctx, &rm))
		require.Equal(t, int64(1), sumInt64Counter(t, rm, "sandbox_lifecycle_transitions_total", map[string]string{
			"action": "suspend", "result": "deleted", "reason": "size_exceeded",
		}))
		require.Equal(t, int64(0), sumInt64Counter(t, rm, "sandbox_cold_gc_objects_deleted_total", nil),
			"DELETE previous archive cleanup must not introduce a new GC metric kind")
	})

	t.Run("lock lost during DELETE protects claim, activity key, previous archive, and does not record deleted", func(t *testing.T) {
		var oversize atomic.Bool
		var onSave atomic.Pointer[func()]
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/state/save":
				if fn := onSave.Load(); fn != nil {
					(*fn)()
				}
				if oversize.Load() {
					writeStateArchive(w, strings.Repeat("z", 128), true)
					return
				}
				writeStateArchive(w, "gen-1-ok", true)
			case "/v1/state/restore":
				_, _ = io.Copy(io.Discard, r.Body)
				_, _ = io.WriteString(w, `{"entries":1,"bytes_written":8}`)
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(server.Close)

		uc, redis, baseStore := newLifecycleTestSandbox(t, server)
		reader := attachTestMetrics(t, uc)
		uc.conf.WorkspaceCold.FailurePolicy = proto.String(string(ColdFailurePolicyDelete))
		uc.conf.WorkspaceCold.MaxSizeBytes = proto.Int64(64)

		ctx := t.Context()
		info, claim, prevPaths := prepareResumedSandboxWithPreviousArchive(t, ctx, uc, redis, baseStore, "tenant-delete-lock-lost")

		oversize.Store(true)
		simulateTakeover := func() {
			redis.FastForward(lifecycleLockTTL + time.Second)
			_ = redis.Set(redisKeyPrefix+info.ID, claim.Name)
			redis.SetTTL(redisKeyPrefix+info.ID, uc.inactivity.inactiveTTL)
		}
		onSave.Store(&simulateTakeover)

		err := uc.SuspendSandbox(ctx, info.ID, true)
		require.ErrorIs(t, err, sandboxruntime.ErrSizeExceeded)

		stillLive, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.NotNil(t, stillLive, "lost lock must protect Claim from deletion")
		val, err := redis.Get(redisKeyPrefix + info.ID)
		require.NoError(t, err)
		require.Equal(t, claim.Name, val, "lost lock must preserve reactivated lease")
		assertPreviousArchivePreserved(t, ctx, uc, baseStore, info.ID, prevPaths)

		var rm metricdata.ResourceMetrics
		require.NoError(t, reader.Collect(ctx, &rm))
		require.Equal(t, int64(0), sumInt64Counter(t, rm, "sandbox_lifecycle_transitions_total", map[string]string{
			"action": "suspend", "result": "deleted",
		}))
	})

	t.Run("deleteClaim 409 conflict on DELETE preserves concurrent wake lease, previous archive, and records error", func(t *testing.T) {
		var oversize atomic.Bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/state/save":
				if oversize.Load() {
					writeStateArchive(w, strings.Repeat("c", 128), true)
					return
				}
				writeStateArchive(w, "gen-1-ok", true)
			case "/v1/state/restore":
				_, _ = io.Copy(io.Discard, r.Body)
				_, _ = io.WriteString(w, `{"entries":1,"bytes_written":8}`)
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(server.Close)

		uc, redis, baseStore := newLifecycleTestSandbox(t, server)
		reader := attachTestMetrics(t, uc)
		uc.conf.WorkspaceCold.FailurePolicy = proto.String(string(ColdFailurePolicyDelete))
		uc.conf.WorkspaceCold.MaxSizeBytes = proto.Int64(64)

		ctx := t.Context()
		info, claim, prevPaths := prepareResumedSandboxWithPreviousArchive(t, ctx, uc, redis, baseStore, "tenant-delete-conflict")

		// Simulate concurrent reactivation advancing Claim RV and restoring active lease <claimName>.
		uc.extCS.(*extfake.Clientset).PrependReactor("delete", "sandboxclaims", func(ktesting.Action) (bool, runtime.Object, error) {
			_ = redis.Set(redisKeyPrefix+info.ID, claim.Name)
			redis.SetTTL(redisKeyPrefix+info.ID, uc.inactivity.inactiveTTL)
			return true, nil, k8serrors.NewConflict(
				schema.GroupResource{Group: sandboxv1beta1.GroupVersion.Group, Resource: "sandboxclaims"},
				claim.Name,
				errors.New("resourceVersion mismatch"),
			)
		})

		oversize.Store(true)
		redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
		err := uc.SuspendSandbox(ctx, info.ID, false)
		require.True(t, k8serrors.IsConflict(err), "expected 409 Conflict from deleteClaim, got %v", err)

		stillLive, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.NotNil(t, stillLive)
		val, err := redis.Get(redisKeyPrefix + info.ID)
		require.NoError(t, err)
		require.Equal(t, claim.Name, val, "shared deleteClaim fallback must preserve reactivated <claimName> lease")
		assertPreviousArchivePreserved(t, ctx, uc, baseStore, info.ID, prevPaths)

		var rm metricdata.ResourceMetrics
		require.NoError(t, reader.Collect(ctx, &rm))
		require.Equal(t, int64(1), sumInt64Counter(t, rm, "sandbox_lifecycle_transitions_total", map[string]string{
			"action": "suspend", "result": "error",
		}))
		require.Equal(t, int64(0), sumInt64Counter(t, rm, "sandbox_lifecycle_transitions_total", map[string]string{
			"action": "suspend", "result": "deleted",
		}))
	})

	t.Run("deleteClaim transient K8s error on DELETE transitions suspending fence to backoff, preserves previous archive, and records error", func(t *testing.T) {
		var oversize atomic.Bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/state/save":
				if oversize.Load() {
					writeStateArchive(w, strings.Repeat("e", 128), true)
					return
				}
				writeStateArchive(w, "gen-1-ok", true)
			case "/v1/state/restore":
				_, _ = io.Copy(io.Discard, r.Body)
				_, _ = io.WriteString(w, `{"entries":1,"bytes_written":8}`)
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(server.Close)

		uc, redis, baseStore := newLifecycleTestSandbox(t, server)
		reader := attachTestMetrics(t, uc)
		uc.conf.WorkspaceCold.FailurePolicy = proto.String(string(ColdFailurePolicyDelete))
		uc.conf.WorkspaceCold.MaxSizeBytes = proto.Int64(64)

		ctx := t.Context()
		info, claim, prevPaths := prepareResumedSandboxWithPreviousArchive(t, ctx, uc, redis, baseStore, "tenant-delete-503")

		uc.extCS.(*extfake.Clientset).PrependReactor("delete", "sandboxclaims", func(ktesting.Action) (bool, runtime.Object, error) {
			return true, nil, k8serrors.NewServiceUnavailable("apiserver unavailable")
		})

		oversize.Store(true)
		redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
		err := uc.SuspendSandbox(ctx, info.ID, false)
		require.True(t, k8serrors.IsServiceUnavailable(err), "expected 503 ServiceUnavailable, got %v", err)

		stillLive, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.NotNil(t, stillLive)
		val, err := redis.Get(redisKeyPrefix + info.ID)
		require.NoError(t, err)
		require.Equal(t, activityBackoffPrefix+claim.Name, val, "shared deleteClaim fallback must transition suspending -> backoff")
		assertPreviousArchivePreserved(t, ctx, uc, baseStore, info.ID, prevPaths)

		var rm metricdata.ResourceMetrics
		require.NoError(t, reader.Collect(ctx, &rm))
		require.Equal(t, int64(1), sumInt64Counter(t, rm, "sandbox_lifecycle_transitions_total", map[string]string{
			"action": "suspend", "result": "error",
		}))
		require.Equal(t, int64(0), sumInt64Counter(t, rm, "sandbox_lifecycle_transitions_total", map[string]string{
			"action": "suspend", "result": "deleted",
		}))
	})

	t.Run("retryable error under DELETE still uses backoff and does not delete claim", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/state/save" {
				http.Error(w, "transient error", http.StatusInternalServerError)
				return
			}
			http.NotFound(w, r)
		}))
		t.Cleanup(server.Close)

		uc, redis, _ := newLifecycleTestSandbox(t, server)
		reader := attachTestMetrics(t, uc)
		uc.conf.WorkspaceCold.FailurePolicy = proto.String(string(ColdFailurePolicyDelete))

		ctx := t.Context()
		info, err := uc.CreateSandbox(ctx, "tenant-delete-retryable", "", nil)
		require.NoError(t, err)
		claim, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)

		redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
		err = uc.SuspendSandbox(ctx, info.ID, false)
		require.ErrorIs(t, err, sandboxruntime.ErrFailed)

		stillLive, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.NotNil(t, stillLive, "retryable error must not delete Claim even under DELETE policy")
		val, err := redis.Get(redisKeyPrefix + info.ID)
		require.NoError(t, err)
		require.Equal(t, activityBackoffPrefix+claim.Name, val)

		var rm metricdata.ResourceMetrics
		require.NoError(t, reader.Collect(ctx, &rm))
		require.Equal(t, int64(1), sumInt64Counter(t, rm, "sandbox_lifecycle_transitions_total", map[string]string{
			"action": "suspend", "result": "backoff",
		}))
		require.Equal(t, int64(0), sumInt64Counter(t, rm, "sandbox_lifecycle_transitions_total", map[string]string{
			"action": "suspend", "result": "deleted",
		}))
	})

	t.Run("cold disabled with DELETE policy falls back to RETAIN for cold-managed claims", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.NotFound(w, r)
		}))
		t.Cleanup(server.Close)

		uc, redis, _ := newLifecycleTestSandbox(t, server)
		uc.conf.Provision.MaxHotLifetime = durationpb.New(20 * time.Minute)
		ctx := t.Context()

		// Create a cold-managed Claim while enabled=true.
		info, err := uc.CreateSandbox(ctx, "tenant-disabled-delete-policy", "", nil)
		require.NoError(t, err)
		claim, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.NotEmpty(t, claim.Labels[sandboxIDLabel])
		shortShutdown := shortenShutdownTime(t, uc, claim, 10*time.Minute)

		// Disable suspension while failure_policy=DELETE.
		uc.conf.WorkspaceCold.Enabled = proto.Bool(false)
		uc.conf.WorkspaceCold.FailurePolicy = proto.String(string(ColdFailurePolicyDelete))

		reaper := NewReaper(uc.inactivity, uc, time.Second, testLogger())

		// Idle sweep: must neither delete nor extend ShutdownTime.
		redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
		reaper.sweep(ctx, time.Now())
		require.NoError(t, reaper.suspends.Wait())
		afterIdle, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.NotNil(t, afterIdle, "disabled replica with DELETE policy must not delete idle cold-managed Claim")
		require.Equal(t, shortShutdown, afterIdle.Spec.Lifecycle.ShutdownTime.Time,
			"disabled replica must not extend ShutdownTime for idle cold-managed Claim")

		// max_hot_lifetime exceeded sweep: must also neither delete nor extend ShutdownTime.
		reaper.sweep(ctx, claim.CreationTimestamp.Add(30*time.Minute))
		require.NoError(t, reaper.suspends.Wait())
		afterHot, err := uc.cachedClaim(info.ID)
		require.NoError(t, err)
		require.NotNil(t, afterHot, "disabled replica with DELETE policy must not delete hot-expired cold-managed Claim")
		require.Equal(t, shortShutdown, afterHot.Spec.Lifecycle.ShutdownTime.Time)
	})
}
func sandboxIDs(items []*SandboxInfo) []string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids
}

func attrsMatch(set attribute.Set, want map[string]string) bool {
	for k, v := range want {
		val, ok := set.Value(attribute.Key(k))
		if !ok || val.AsString() != v {
			return false
		}
	}
	return true
}

func sumInt64Counter(t *testing.T, rm metricdata.ResourceMetrics, name string, wantAttrs map[string]string) int64 {
	t.Helper()
	var total int64
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
			sum, ok := m.Data.(metricdata.Sum[int64])
			require.True(t, ok, "metric %s is not Sum[int64]", name)
			for _, dp := range sum.DataPoints {
				if attrsMatch(dp.Attributes, wantAttrs) {
					total += dp.Value
				}
			}
		}
	}
	return total
}

func countFloat64Histogram(t *testing.T, rm metricdata.ResourceMetrics, name string, wantAttrs map[string]string) uint64 {
	t.Helper()
	var total uint64
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
			hist, ok := m.Data.(metricdata.Histogram[float64])
			require.True(t, ok, "metric %s is not Histogram[float64]", name)
			for _, dp := range hist.DataPoints {
				if attrsMatch(dp.Attributes, wantAttrs) {
					total += dp.Count
				}
			}
		}
	}
	return total
}

func sumInt64Histogram(t *testing.T, rm metricdata.ResourceMetrics, name string, wantAttrs map[string]string) int64 {
	t.Helper()
	var total int64
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
			hist, ok := m.Data.(metricdata.Histogram[int64])
			require.True(t, ok, "metric %s is not Histogram[int64]", name)
			for _, dp := range hist.DataPoints {
				if attrsMatch(dp.Attributes, wantAttrs) {
					total += dp.Sum
				}
			}
		}
	}
	return total
}
