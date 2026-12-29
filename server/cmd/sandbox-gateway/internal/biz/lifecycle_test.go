package biz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/langgenius/dify-cloud-kit/oss"
	"github.com/langgenius/dify-cloud-kit/oss/local"
	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ktesting "k8s.io/client-go/testing"
	"k8s.io/client-go/tools/cache"
	extclientset "sigs.k8s.io/agent-sandbox/clients/k8s/extensions/clientset/versioned"
	extfake "sigs.k8s.io/agent-sandbox/clients/k8s/extensions/clientset/versioned/fake"
	exttyped "sigs.k8s.io/agent-sandbox/clients/k8s/extensions/clientset/versioned/typed/api/v1beta1"
	extlisters "sigs.k8s.io/agent-sandbox/clients/k8s/extensions/listers/api/v1beta1"
	sandboxv1beta1 "sigs.k8s.io/agent-sandbox/extensions/api/v1beta1"

	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/sandboxruntime"
	common "github.com/langgenius/dify-enterprise/pkg/apis/common"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/kube/informers"
	"github.com/langgenius/dify-enterprise/pkg/objstore"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

type staticResource[T runtime.Object] struct {
	informers.GenericInformer[T]
	resource T
}

func (s staticResource[T]) Get(_, _ string) (T, error) { return s.resource, nil }

func newLifecycleTestSandbox(t *testing.T, server *httptest.Server) (*SandboxUsecase, *miniredis.Miniredis, *fakeOSS) {
	t.Helper()
	const namespace = "sandbox-tests"
	index := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{
		cache.NamespaceIndex: cache.MetaNamespaceIndexFunc,
		sandboxIDIndex:       indexSandboxClaim,
	})
	client := extfake.NewSimpleClientset() //nolint:staticcheck // This generated client has no NewClientset.
	tracker, redis := newMiniredisTracker(t)
	var created int
	var version int
	client.PrependReactor("create", "sandboxclaims", func(action ktesting.Action) (bool, runtime.Object, error) {
		claim := action.(ktesting.CreateAction).GetObject().(*sandboxv1beta1.SandboxClaim).DeepCopy()
		created++
		if claim.Name == "" {
			claim.Name = fmt.Sprintf("sandbox-claim-%d", created)
		} else if !redis.Exists(redisKeyPrefix + claim.Name) {
			return true, nil, fmt.Errorf("legacy Claim %s has no activity key at creation", claim.Name)
		}
		if claim.CreationTimestamp.IsZero() {
			claim.CreationTimestamp = metav1.Now()
		}
		claim.UID = types.UID(claim.Name)
		version++
		claim.ResourceVersion = fmt.Sprint(version)
		claim.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionTrue}}
		claim.Status.SandboxStatus.PodIPs = []string{server.Listener.Addr().(*net.TCPAddr).IP.String()}
		if err := client.Tracker().Create(action.GetResource(), claim, namespace); err != nil {
			return true, nil, err
		}
		return true, claim, index.Add(claim.DeepCopy())
	})
	react := ktesting.ObjectReaction(client.Tracker())
	for _, verb := range []string{"patch", "update"} {
		client.PrependReactor(verb, "sandboxclaims", func(action ktesting.Action) (bool, runtime.Object, error) {
			handled, obj, err := react(action)
			if err == nil && handled {
				claim := obj.(*sandboxv1beta1.SandboxClaim).DeepCopy()
				version++
				claim.ResourceVersion = fmt.Sprint(version)
				err = client.Tracker().Update(action.GetResource(), claim, namespace)
				if err == nil {
					err = index.Update(claim.DeepCopy())
				}
				obj = claim
			}
			return handled, obj, err
		})
	}
	client.PrependReactor("delete", "sandboxclaims", func(action ktesting.Action) (bool, runtime.Object, error) {
		request := action.(ktesting.DeleteAction)
		if expected := request.GetDeleteOptions().Preconditions; expected != nil && expected.ResourceVersion != nil {
			obj, err := client.Tracker().Get(action.GetResource(), namespace, request.GetName())
			if err != nil {
				return true, nil, err
			}
			current := obj.(*sandboxv1beta1.SandboxClaim)
			if current.ResourceVersion != *expected.ResourceVersion {
				return true, nil, k8serrors.NewConflict(action.GetResource().GroupResource(), request.GetName(),
					errors.New("Claim resource version precondition failed"))
			}
		}
		handled, obj, err := react(action)
		if err != nil || !handled {
			return handled, obj, err
		}
		key := namespace + "/" + request.GetName()
		cached, exists, err := index.GetByKey(key)
		if err == nil && exists {
			err = index.Delete(cached)
		}
		return handled, obj, err
	})
	store := newFakeOSS()
	cfg := &conf.Server_SandboxGateway{
		Namespace: namespace, DefaultTemplate: "default", WarmPoolName: "test-pool",
		Provision: &conf.Server_SandboxProvision{SandboxTtl: durationpb.New(time.Hour)},
		Runtime:   &conf.Server_Runtime{AuthToken: "test-token"},
		WorkspaceCold: &conf.Server_WorkspaceCold{
			Enabled: proto.Bool(true), MaxSizeBytes: proto.Int64(coldPartSize), Timeout: durationpb.New(3 * time.Second), MaxConcurrent: proto.Int32(2),
			Oss: &conf.Server_WorkspaceColdOSS{
				KeyPrefix: proto.String("cold/"),
			},
		},
	}
	pool := &sandboxv1beta1.SandboxWarmPool{}
	pool.Spec.TemplateRef.Name = cfg.DefaultTemplate
	uc := &SandboxUsecase{
		extCS:            client,
		lister:           extlisters.NewSandboxClaimLister(index).SandboxClaims(namespace),
		claimIndex:       index,
		warmPoolInformer: staticResource[*sandboxv1beta1.SandboxWarmPool]{resource: pool},
		templateInformer: staticResource[*sandboxv1beta1.SandboxTemplate]{resource: &sandboxv1beta1.SandboxTemplate{}},
		resolver:         NewTemplateResolver(&conf.Server{SandboxGateway: cfg}),
		namespace:        namespace,
		conf:             cfg,
		readyTimeout:     time.Second,
		logger:           testLogger(),
		inactivity:       tracker,
		difyRedis:        redisutil.NewDifyRedis(tracker.rdb),
		runtime:          sandboxruntime.New(sandboxruntime.Options{Port: int32(server.Listener.Addr().(*net.TCPAddr).Port)}),
		cold:             &coldStore{storage: store, keyPrefix: cfg.WorkspaceCold.Oss.GetKeyPrefix()},
		coldSlots:        make(chan struct{}, 2),
	}
	return uc, redis, store
}

func lifecycleTestReplica(primary *SandboxUsecase, cfg *conf.Server_SandboxGateway, cold *coldStore) *SandboxUsecase {
	return &SandboxUsecase{
		extCS: primary.extCS, lister: primary.lister, claimIndex: primary.claimIndex,
		warmPoolInformer: primary.warmPoolInformer, templateInformer: primary.templateInformer,
		resolver: primary.resolver, namespace: primary.namespace, conf: cfg,
		readyTimeout: primary.readyTimeout, logger: primary.logger, inactivity: primary.inactivity,
		difyRedis: primary.difyRedis,
		runtime:   primary.runtime, cold: cold, coldSlots: make(chan struct{}, cap(primary.coldSlots)),
	}
}

func writeStateArchive(w http.ResponseWriter, archive string, verified bool) {
	w.Header().Set("Trailer", "X-Snapshot-Status, X-Snapshot-Sha256")
	_, _ = io.WriteString(w, archive)
	if verified {
		digest := sha256.Sum256([]byte(archive))
		w.Header().Set("X-Snapshot-Status", "ok")
		w.Header().Set("X-Snapshot-Sha256", hex.EncodeToString(digest[:]))
	}
}

type lockContentionObserver struct {
	key     string
	blocked chan struct{}
	once    sync.Once
}

func (h *lockContentionObserver) DialHook(next goredis.DialHook) goredis.DialHook { return next }

func (h *lockContentionObserver) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}

func (h *lockContentionObserver) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		err := next(ctx, cmd)
		result, ok := cmd.(*goredis.BoolCmd)
		if ok && cmd.Name() == "set" && cmd.Args()[1] == h.key && !result.Val() {
			h.once.Do(func() { close(h.blocked) })
		}
		return err
	}
}

func TestColdLifecycleWaitsForVerifiedRestoreAndDeletesByLogicalID(t *testing.T) {
	const archive = "opaque compressed runtime state"
	restoreStarted := make(chan struct{}, 1)
	restoreGate, allowRestore := context.WithCancel(t.Context())
	defer allowRestore()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/state/save":
			writeStateArchive(w, archive, true)
		case "/v1/state/restore":
			got, err := io.ReadAll(r.Body)
			if err != nil {
				panic(http.ErrAbortHandler)
			}
			if string(got) != archive {
				t.Errorf("restored archive = %q, want %q", got, archive)
			}
			restoreStarted <- struct{}{}
			select {
			case <-restoreGate.Done():
			case <-r.Context().Done():
				return
			}
			_, _ = io.WriteString(w, `{"entries":2,"bytes_written":50}`)
		case "/v1/snapshot/save":
			writeStateArchive(w, "home only", true)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	uc, redis, store := newLifecycleTestSandbox(t, server)
	ctx, cancel := context.WithTimeout(t.Context(), 7*time.Second)
	defer cancel()
	info, err := uc.CreateSandbox(ctx, "tenant", "", nil)
	require.NoError(t, err)
	require.Regexp(t, "^sbx-[[:xdigit:]]{16}$", info.ID)
	hot, err := uc.cachedClaim(info.ID)
	require.NoError(t, err)
	require.NotNil(t, hot)

	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	reaper := NewReaper(uc.inactivity, uc, time.Second, testLogger())
	reaper.sweep(ctx, time.Now())
	require.NoError(t, reaper.cleanups.Wait())
	require.NoError(t, reaper.suspends.Wait())
	client := uc.extCS.ExtensionsV1beta1().SandboxClaims(uc.namespace)
	_, err = client.Get(ctx, hot.Name, metav1.GetOptions{})
	require.True(t, k8serrors.IsNotFound(err))
	manifest, exists, err := uc.cold.ReadManifest(ctx, info.ID)
	require.NoError(t, err)
	require.True(t, exists)
	require.Equal(t, int64(1), manifest.Generation)

	// Inject the previous Ready event to exercise the lagging informer case.
	require.NoError(t, uc.claimIndex.Add(hot.DeepCopy()))
	partKey := uc.cold.sandboxPrefix(info.ID) + manifest.Parts[0]
	store.objects[partKey][0] ^= 1
	_, err = uc.EnsureAwake(ctx, info.ID)
	require.ErrorContains(t, err, "cold archive stream failed integrity verification")
	require.False(t, IsSandboxNotFound(err))
	claims, err := uc.liveClaims(ctx, info.ID)
	require.NoError(t, err)
	require.Empty(t, claims)
	store.objects[partKey][0] ^= 1

	require.NoError(t, uc.claimIndex.Delete(hot))
	awake := make(chan error, 1)
	go func() {
		pod, err := uc.EnsureAwake(ctx, info.ID)
		if err == nil && pod.Host != server.Listener.Addr().(*net.TCPAddr).IP.String() {
			err = fmt.Errorf("restored host = %q", pod.Host)
		}
		awake <- err
	}()
	select {
	case <-restoreStarted:
	case err := <-awake:
		t.Fatalf("wake ended before state restore: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	suspended, err := uc.GetSandbox(ctx, info.ID)
	require.NoError(t, err)
	require.Equal(t, StatusSuspended, suspended.Status)
	claims, err = uc.liveClaims(ctx, info.ID)
	require.NoError(t, err)
	require.Len(t, claims, 1)
	require.NotEqual(t, hot.Name, claims[0].Name)
	require.Equal(t, "default", claims[0].Annotations[templateAnnotation])

	allowRestore()
	require.NoError(t, <-awake)
	running, err := uc.GetSandbox(ctx, info.ID)
	require.NoError(t, err)
	require.Equal(t, StatusRunning, running.Status)
	pod, err := uc.EnsureAwake(ctx, info.ID)
	require.NoError(t, err)
	require.Equal(t, server.Listener.Addr().(*net.TCPAddr).IP.String(), pod.Host)
	snapshotConfig := snapshotConf(1 << 20)
	snapshotStore := newFakeOSS()
	snapshots := NewHomeSnapshotUsecase(snapshotConfig, snapshotStore, uc.runtime, uc, testLogger())
	ref := mustRef(t)
	_, err = snapshots.Save(ctx, info.ID, ref)
	require.NoError(t, err)
	require.Equal(t, "home only", string(snapshotStore.objects[ref.ArchiveKey(snapshotConfig.SandboxGateway.HomeSnapshot.KeyPrefix)]))
	reused, err := uc.liveClaims(ctx, info.ID)
	require.NoError(t, err)
	require.Len(t, reused, 1)
	require.Equal(t, claims[0].UID, reused[0].UID)

	_, _, unlock, err := uc.lockLifecycle(ctx, info.ID, false)
	require.NoError(t, err)
	unlock = sync.OnceFunc(unlock)
	defer unlock()
	observer := &lockContentionObserver{key: lifecycleLockPrefix + info.ID, blocked: make(chan struct{})}
	uc.inactivity.rdb.AddHook(observer)
	deleted := make(chan error, 1)
	go func() { deleted <- uc.DeleteSandbox(ctx, info.ID) }()
	select {
	case err := <-deleted:
		t.Fatalf("delete finished while the lifecycle lock was held: %v", err)
	case <-observer.blocked:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	unlock()
	require.NoError(t, <-deleted)
	require.NoError(t, uc.DeleteSandbox(ctx, info.ID))
	require.Empty(t, store.objects)
	_, err = uc.EnsureAwake(ctx, info.ID)
	require.True(t, IsSandboxNotFound(err))
}

func TestReaperExtendsActiveClaimAndKeepsItAfterUnverifiedSave(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeStateArchive(w, "unverified", false)
	}))
	t.Cleanup(server.Close)
	uc, redis, store := newLifecycleTestSandbox(t, server)
	ctx := t.Context()
	info, err := uc.CreateSandbox(ctx, "tenant", "", nil)
	require.NoError(t, err)
	hot, err := uc.cachedClaim(info.ID)
	require.NoError(t, err)
	require.NotNil(t, hot)
	deadline := metav1.NewTime(time.Now().Add(time.Minute))
	hot = hot.DeepCopy()
	hot.Spec.Lifecycle.ShutdownTime = &deadline
	client := uc.extCS.ExtensionsV1beta1().SandboxClaims(uc.namespace)
	_, err = client.Update(ctx, hot, metav1.UpdateOptions{})
	require.NoError(t, err)
	reaper := NewReaper(uc.inactivity, uc, time.Second, testLogger())
	reaper.sweep(ctx, time.Now())
	require.NoError(t, reaper.cleanups.Wait())

	claim, err := client.Get(ctx, hot.Name, metav1.GetOptions{})
	require.NoError(t, err)
	require.Greater(t, time.Until(claim.Spec.Lifecycle.ShutdownTime.Time), 50*time.Minute)

	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	require.ErrorIs(t, uc.SuspendSandbox(ctx, info.ID, false), sandboxruntime.ErrIntegrity)
	_, err = client.Get(ctx, hot.Name, metav1.GetOptions{})
	require.NoError(t, err)
	require.Empty(t, store.objects)
	require.Equal(t, uc.inactivity.inactiveTTL, redis.TTL(redisKeyPrefix+info.ID))
	val, err := redis.Get(redisKeyPrefix + info.ID)
	require.NoError(t, err)
	require.Equal(t, activityBackoffPrefix+hot.Name, val)
}

func TestSandboxIDsStayCompatibleDuringRollingUpgrade(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	uc, _, _ := newLifecycleTestSandbox(t, server)
	uc.conf.WorkspaceCold.Enabled = proto.Bool(false)

	ctx := t.Context()
	legacy, err := uc.CreateSandbox(ctx, "tenant", "", nil)
	require.NoError(t, err)
	client := uc.extCS.ExtensionsV1beta1().SandboxClaims(uc.namespace)
	claim, err := client.Get(ctx, legacy.ID, metav1.GetOptions{})
	require.NoError(t, err)
	require.Empty(t, claim.Labels[sandboxIDLabel])
	inactive, err := uc.inactivity.IsInactive(ctx, claim.Name)
	require.NoError(t, err)
	require.False(t, inactive)

	// A pre-upgrade gateway renews this ID with its original Redis value.
	require.NoError(t, uc.inactivity.rdb.Set(ctx, redisKeyPrefix+claim.Name, "1", uc.inactivity.inactiveTTL).Err())
	_, err = uc.EnsureAwake(ctx, legacy.ID)
	require.NoError(t, err)

	uc.conf.WorkspaceCold.Enabled = proto.Bool(true)
	logical, err := uc.CreateSandbox(ctx, "tenant", "", nil)
	require.NoError(t, err)
	require.Regexp(t, "^sbx-[[:xdigit:]]{16}$", logical.ID)
	list, err := uc.ListSandboxes(ctx, ListSandboxesOptions{})
	require.NoError(t, err)
	require.Len(t, list, 2)
	for _, id := range []string{legacy.ID, logical.ID} {
		found, err := uc.GetSandbox(ctx, id)
		require.NoError(t, err)
		require.Equal(t, id, found.ID)
		require.Equal(t, StatusRunning, found.Status)
	}
	require.ElementsMatch(t, []string{legacy.ID, logical.ID}, []string{list[0].ID, list[1].ID})
}

type interceptClaimDeletes struct {
	extclientset.Interface
	beforeDelete func()
}

func (c interceptClaimDeletes) ExtensionsV1beta1() exttyped.ExtensionsV1beta1Interface {
	return interceptedExtensions{ExtensionsV1beta1Interface: c.Interface.ExtensionsV1beta1(), beforeDelete: c.beforeDelete}
}

type interceptedExtensions struct {
	exttyped.ExtensionsV1beta1Interface
	beforeDelete func()
}

func (c interceptedExtensions) SandboxClaims(namespace string) exttyped.SandboxClaimInterface {
	return interceptedClaims{SandboxClaimInterface: c.ExtensionsV1beta1Interface.SandboxClaims(namespace), beforeDelete: c.beforeDelete}
}

type interceptedClaims struct {
	exttyped.SandboxClaimInterface
	beforeDelete func()
}

func (c interceptedClaims) Delete(ctx context.Context, name string, options metav1.DeleteOptions) error {
	c.beforeDelete()
	return c.SandboxClaimInterface.Delete(ctx, name, options)
}

func TestExpiredIdleDeleteCannotRemoveReactivatedClaim(t *testing.T) {
	for _, suspend := range []bool{true, false} {
		name := "inactive deletion"
		if suspend {
			name = "suspension"
		}
		t.Run(name, func(t *testing.T) {
			runtimeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				writeStateArchive(w, "workspace state", true)
			}))
			t.Cleanup(runtimeServer.Close)
			uc, redis, store := newLifecycleTestSandbox(t, runtimeServer)
			uc.conf.WorkspaceCold.Enabled = proto.Bool(suspend)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			info, err := uc.CreateSandbox(ctx, "tenant", "", nil)
			require.NoError(t, err)
			original, err := uc.cachedClaim(info.ID)
			require.NoError(t, err)
			require.NotNil(t, original)
			redis.FastForward(uc.inactivity.inactiveTTL + time.Second)

			inFlight := make(chan struct{})
			gate, unblock := context.WithCancel(ctx)
			defer unblock()
			uc.extCS = interceptClaimDeletes{Interface: uc.extCS, beforeDelete: sync.OnceFunc(func() {
				close(inFlight)
				<-gate.Done()
			})}
			stale := make(chan error, 1)
			go func() {
				if suspend {
					stale <- uc.SuspendSandbox(ctx, info.ID, false)
				} else {
					stale <- uc.deleteSandbox(ctx, info.ID, deleteInactiveHot, time.Now())
				}
			}()
			select {
			case <-inFlight:
			case err := <-stale:
				t.Fatalf("operation stopped before its Claim Delete: %v", err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			redis.FastForward(lifecycleLockTTL + time.Second)
			pod, err := uc.EnsureAwake(ctx, info.ID)
			require.NoError(t, err)
			require.NotEmpty(t, pod.Host)
			reactivated, err := uc.cachedClaim(info.ID)
			require.NoError(t, err)
			require.NotNil(t, reactivated)
			require.Equal(t, original.UID, reactivated.UID)
			require.NotEqual(t, original.ResourceVersion, reactivated.ResourceVersion)

			unblock()
			err = <-stale
			require.True(t, k8serrors.IsConflict(err), "delayed Delete should get 409 Conflict, got %v", err)
			running, err := uc.GetSandbox(ctx, info.ID)
			require.NoError(t, err)
			require.Equal(t, StatusRunning, running.Status)
			inactive, err := uc.inactivity.IsInactive(ctx, info.ID)
			require.NoError(t, err)
			require.False(t, inactive)
			val, err := redis.Get(redisKeyPrefix + info.ID)
			require.NoError(t, err)
			require.Equal(t, original.Name, val)
			state, err := uc.inactivity.ActivityState(ctx, info.ID, original.Name)
			require.NoError(t, err)
			require.Equal(t, activityActive, state)
			require.Empty(t, store.objects)

			require.NoError(t, uc.DeleteSandbox(ctx, info.ID))
			_, err = uc.GetSandbox(ctx, info.ID)
			require.True(t, IsSandboxNotFound(err))
		})
	}
}

func TestExplicitDeleteLosingLockAfterWakeRequiresRetry(t *testing.T) {
	runtimeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/state/save":
			writeStateArchive(w, "workspace state", true)
		case "/v1/state/restore":
			data, err := io.ReadAll(r.Body)
			if err != nil || string(data) != "workspace state" {
				http.Error(w, "unexpected state", http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"entries":1,"bytes_written":15}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(runtimeServer.Close)
	uc, redis, _ := newLifecycleTestSandbox(t, runtimeServer)
	store := newLifecycleObjectStore(t)
	uc.cold.storage = store
	replica := lifecycleTestReplica(uc, uc.conf, &coldStore{keyPrefix: uc.cold.keyPrefix, storage: store})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	info, err := uc.CreateSandbox(ctx, "tenant", "", nil)
	require.NoError(t, err)
	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	require.NoError(t, uc.SuspendSandbox(ctx, info.ID, false))

	started := make(chan struct{})
	gate, unblock := context.WithCancel(ctx)
	defer unblock()
	firstDelete := sync.OnceFunc(func() {
		close(started)
		<-gate.Done()
	})
	uc.cold.storage = interceptedOSS{OSS: store, remove: func(key string) error {
		firstDelete()
		return store.Delete(key)
	}}
	deleted := make(chan error, 1)
	go func() { deleted <- uc.DeleteSandbox(ctx, info.ID) }()
	select {
	case <-started:
	case err := <-deleted:
		t.Fatalf("explicit Delete finished before entering cold cleanup: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	redis.FastForward(lifecycleLockTTL + time.Second)
	pod, err := replica.EnsureAwake(ctx, info.ID)
	require.NoError(t, err)
	require.NotEmpty(t, pod.Host)
	claims, err := replica.liveClaims(ctx, info.ID)
	require.NoError(t, err)
	require.Len(t, claims, 1)
	require.True(t, isClaimReady(claims[0]))
	unblock()
	select {
	case err := <-deleted:
		require.ErrorIs(t, err, errLifecycleLockLost)
		require.Equal(t, http.StatusServiceUnavailable, kratoserrors.Code(err))
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	running, err := replica.GetSandbox(ctx, info.ID)
	require.NoError(t, err)
	require.Equal(t, StatusRunning, running.Status)

	require.NoError(t, replica.DeleteSandbox(ctx, info.ID))
	claims, err = replica.liveClaims(ctx, info.ID)
	require.NoError(t, err)
	require.Empty(t, claims)
	remaining, err := store.List(uc.cold.sandboxPrefix(info.ID))
	require.NoError(t, err)
	require.Empty(t, remaining)
}

func TestColdArchivesRemainAccessibleWithSuspensionDisabled(t *testing.T) {
	var restores atomic.Int32
	runtimeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/state/save":
			writeStateArchive(w, "workspace state", true)
		case "/v1/state/restore":
			data, err := io.ReadAll(r.Body)
			if err != nil || string(data) != "workspace state" {
				http.Error(w, "unexpected state", http.StatusBadRequest)
				return
			}
			restores.Add(1)
			_, _ = io.WriteString(w, "{\"entries\":1,\"bytes_written\":15}")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(runtimeServer.Close)
	enabled, redis, _ := newLifecycleTestSandbox(t, runtimeServer)
	enabled.conf.HomeSnapshot = &conf.Server_HomeSnapshot{Storage: &common.ObjectStorage{
		Type: oss.OSS_TYPE_LOCAL, Local: &common.ObjectStorage_Local{Path: t.TempDir()},
	}}
	var err error
	enabled.cold, err = NewColdStore(&conf.Server{SandboxGateway: enabled.conf}, enabled.logger, NewColdStorageLoader())
	require.NoError(t, err)
	disabledConfig := proto.CloneOf(enabled.conf)
	disabledConfig.WorkspaceCold.Enabled = proto.Bool(false)
	disabledConfig.Runtime.AuthToken = ""
	cold, err := NewColdStore(&conf.Server{SandboxGateway: disabledConfig}, enabled.logger, NewColdStorageLoader())
	require.NoError(t, err)
	require.NotNil(t, cold)
	disabled := lifecycleTestReplica(enabled, disabledConfig, cold)
	ctx := t.Context()
	managed, err := enabled.CreateSandbox(ctx, "tenant", "", nil)
	require.NoError(t, err)
	legacy, err := disabled.CreateSandbox(ctx, "tenant", "", nil)
	require.NoError(t, err)

	claim, err := enabled.cachedClaim(managed.ID)
	require.NoError(t, err)
	require.NotNil(t, claim)
	claim = claim.DeepCopy()
	deadline := metav1.NewTime(time.Now().Add(time.Minute))
	claim.Spec.Lifecycle.ShutdownTime = &deadline
	claims := enabled.extCS.ExtensionsV1beta1().SandboxClaims(enabled.namespace)
	_, err = claims.Update(ctx, claim, metav1.UpdateOptions{})
	require.NoError(t, err)

	reaper := NewReaper(disabled.inactivity, disabled, time.Second, testLogger())
	redis.FastForward(enabled.inactivity.inactiveTTL + time.Second)
	reaper.sweep(ctx, time.Now())
	require.NoError(t, reaper.cleanups.Wait())
	preserved, err := claims.Get(ctx, claim.Name, metav1.GetOptions{})
	require.NoError(t, err)
	require.True(t, preserved.Spec.Lifecycle.ShutdownTime.Equal(&deadline), "disabled replica must neither delete nor extend an idle cold-managed Claim")
	_, err = disabled.GetSandbox(ctx, legacy.ID)
	require.True(t, IsSandboxNotFound(err))

	require.NoError(t, enabled.SuspendSandbox(ctx, managed.ID, false))
	suspended, err := disabled.GetSandbox(ctx, managed.ID)
	require.NoError(t, err)
	require.Equal(t, StatusSuspended, suspended.Status)
	_, err = disabled.EnsureAwake(ctx, managed.ID)
	require.ErrorContains(t, err, "runtime.auth_token")
	require.False(t, IsSandboxNotFound(err))
	require.Zero(t, restores.Load())
	disabledConfig.Runtime.AuthToken = enabled.conf.Runtime.AuthToken
	_, err = disabled.EnsureAwake(ctx, managed.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, restores.Load())
	running, err := disabled.GetSandbox(ctx, managed.ID)
	require.NoError(t, err)
	require.Equal(t, StatusRunning, running.Status)

	redis.FastForward(enabled.inactivity.inactiveTTL + time.Second)
	require.NoError(t, enabled.SuspendSandbox(ctx, managed.ID, false))
	require.NoError(t, disabled.DeleteSandbox(ctx, managed.ID))
	remaining, err := cold.storage.List(cold.sandboxPrefix(managed.ID))
	require.NoError(t, err)
	require.Empty(t, remaining)
	_, err = enabled.GetSandbox(ctx, managed.ID)
	require.True(t, IsSandboxNotFound(err))
}

func TestColdStoreMayBeUnconfiguredWhenSuspensionIsDisabled(t *testing.T) {
	cfg := &conf.Server{SandboxGateway: &conf.Server_SandboxGateway{}}
	cold, err := NewColdStore(cfg, testLogger(), NewColdStorageLoader())
	require.NoError(t, err)
	require.Nil(t, cold)
}

func TestInvalidColdStorageOnlyBlocksStartupWhenSuspensionIsEnabled(t *testing.T) {
	cfg := &conf.Server{SandboxGateway: &conf.Server_SandboxGateway{
		Runtime: &conf.Server_Runtime{AuthToken: "test-token"},
		HomeSnapshot: &conf.Server_HomeSnapshot{
			Enabled: proto.Bool(false),
			Storage: &common.ObjectStorage{Type: "aws_s3"},
		},
		WorkspaceCold: &conf.Server_WorkspaceCold{Enabled: proto.Bool(false), Oss: &conf.Server_WorkspaceColdOSS{KeyPrefix: proto.String("cold/")}},
	}}
	for _, config := range []struct{ prefix, reason string }{
		{"cold/", "S3 bucket and region are required"},
		{"/invalid", "workspace_cold.oss.key_prefix must be a relative object key prefix"},
	} {
		t.Run(config.prefix, func(t *testing.T) {
			cfg.SandboxGateway.WorkspaceCold.Oss.KeyPrefix = proto.String(config.prefix)
			cfg.SandboxGateway.WorkspaceCold.Enabled = proto.Bool(false)
			cold, err := NewColdStore(cfg, testLogger(), NewColdStorageLoader())
			require.NoError(t, err)
			require.Nil(t, cold)

			cfg.SandboxGateway.WorkspaceCold.Enabled = proto.Bool(true)
			cold, err = NewColdStore(cfg, testLogger(), NewColdStorageLoader())
			require.ErrorContains(t, err, config.reason)
			require.ErrorIs(t, err, objstore.ErrInvalidConfig)
			require.Nil(t, cold)
		})
	}
}

func TestDisabledColdStoreRecoversAfterStorageBecomesAccessible(t *testing.T) {
	runtimeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeStateArchive(w, "workspace state", true)
	}))
	t.Cleanup(runtimeServer.Close)
	uc, redis, _ := newLifecycleTestSandbox(t, runtimeServer)
	storagePath := filepath.Join(t.TempDir(), "objects")
	uc.conf.WorkspaceCold.Oss.Storage = &common.ObjectStorage{
		Type: oss.OSS_TYPE_LOCAL, Local: &common.ObjectStorage_Local{Path: storagePath},
	}
	cfg := &conf.Server{SandboxGateway: uc.conf}
	var err error
	uc.cold, err = NewColdStore(cfg, uc.logger, NewColdStorageLoader())
	require.NoError(t, err)
	ctx := t.Context()
	info, err := uc.CreateSandbox(ctx, "tenant", "", nil)
	require.NoError(t, err)
	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	require.NoError(t, uc.SuspendSandbox(ctx, info.ID, false))
	_, saved := readColdArchive(t, uc.cold, info.ID)
	require.Equal(t, "workspace state", saved)

	offline := storagePath + "-offline"
	require.NoError(t, os.Rename(storagePath, offline))
	require.NoError(t, os.WriteFile(storagePath, nil, 0o600))
	uc.conf.WorkspaceCold.Enabled = proto.Bool(false)
	uc.cold, err = NewColdStore(cfg, uc.logger, NewColdStorageLoader())
	require.NoError(t, err)
	require.NotNil(t, uc.cold)

	_, err = uc.GetSandbox(ctx, info.ID)
	require.Equal(t, http.StatusServiceUnavailable, kratoserrors.Code(err))
	_, err = uc.EnsureAwake(ctx, info.ID)
	require.Equal(t, http.StatusServiceUnavailable, kratoserrors.Code(err))
	require.Equal(t, http.StatusServiceUnavailable, kratoserrors.Code(uc.DeleteSandbox(ctx, info.ID)))

	require.NoError(t, os.Remove(storagePath))
	require.NoError(t, os.Rename(offline, storagePath))
	suspended, err := uc.GetSandbox(ctx, info.ID)
	require.NoError(t, err)
	require.Equal(t, StatusSuspended, suspended.Status)
	require.NoError(t, uc.DeleteSandbox(ctx, info.ID))
	_, err = os.Stat(filepath.Join(storagePath, uc.cold.sandboxPrefix(info.ID)))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestColdLookupDeadlineDuringSharedStorageInitialization(t *testing.T) {
	runtimeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeStateArchive(w, "workspace state", true)
	}))
	t.Cleanup(runtimeServer.Close)
	uc, redis, _ := newLifecycleTestSandbox(t, runtimeServer)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	info, err := uc.CreateSandbox(ctx, "tenant", "", nil)
	require.NoError(t, err)
	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	require.NoError(t, uc.SuspendSandbox(ctx, info.ID, false))
	storage := uc.cold.storage
	started, finished := make(chan struct{}), make(chan struct{})
	gate, unblock := context.WithCancel(ctx)
	var calls atomic.Int32
	uc.cold = &coldStore{keyPrefix: uc.cold.keyPrefix, open: func() (oss.OSS, error) {
		if calls.Add(1) == 1 {
			close(started)
			defer close(finished)
		}
		<-gate.Done()
		return storage, nil
	}}

	reaper := NewReaper(uc.inactivity, uc, time.Second, testLogger())
	reaper.sweep(ctx, time.Now())
	defer func() {
		unblock()
		_ = reaper.cleanups.Wait()
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("storage initialization did not start")
	}
	short, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	result := make(chan error, 1)
	go func() {
		_, err := uc.GetSandbox(short, info.ID)
		result <- err
	}()
	select {
	case err := <-result:
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Equal(t, http.StatusServiceUnavailable, kratoserrors.Code(err))
	case <-ctx.Done():
		t.Fatal("lookup waited for the shared initializer past its deadline")
	}
	select {
	case <-finished:
		t.Fatal("the request returned only after initialization completed")
	default:
	}
	unblock()
	sandbox, err := uc.GetSandbox(ctx, info.ID)
	require.NoError(t, err)
	require.Equal(t, StatusSuspended, sandbox.Status)
	require.EqualValues(t, 1, calls.Load())
}

type interceptedOSS struct {
	oss.OSS
	save   func(string, []byte) error
	load   func(string) ([]byte, error)
	remove func(string) error
	list   func(string) ([]oss.OSSPath, error)
}

func (s interceptedOSS) Load(key string) ([]byte, error) {
	if s.load != nil {
		return s.load(key)
	}
	return s.OSS.Load(key)
}

func (s interceptedOSS) Save(key string, data []byte) error {
	if s.save != nil {
		return s.save(key, data)
	}
	return s.OSS.Save(key, data)
}

func (s interceptedOSS) Delete(key string) error {
	if s.remove != nil {
		return s.remove(key)
	}
	return s.OSS.Delete(key)
}

func (s interceptedOSS) List(prefix string) ([]oss.OSSPath, error) {
	if s.list != nil {
		return s.list(prefix)
	}
	return s.OSS.List(prefix)
}

func newLifecycleObjectStore(t *testing.T) oss.OSS {
	t.Helper()
	store, err := local.NewLocalStorage(oss.OSSArgs{Local: &oss.Local{Path: t.TempDir()}})
	require.NoError(t, err)
	return store
}

func readColdArchive(t *testing.T, cold *coldStore, sandboxID string) (*ColdManifest, string) {
	t.Helper()
	manifest, exists, err := cold.ReadManifest(t.Context(), sandboxID)
	require.NoError(t, err)
	require.True(t, exists)
	reader, err := cold.NewChunkReader(t.Context(), sandboxID, manifest)
	require.NoError(t, err)
	data, err := io.ReadAll(reader)
	require.NoError(t, err)
	return manifest, string(data)
}

func TestExpiredSuspensionCannotReplaceNewerPartsOrReviveDeletedArchive(t *testing.T) {
	for _, test := range []struct {
		name   string
		suffix string
		delete bool
	}{
		{name: "part after newer suspend", suffix: ".zst"},
		{name: "manifest after newer suspend", suffix: ".json"},
		{name: "manifest after delete", suffix: ".json", delete: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var saves atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				writeStateArchive(w, fmt.Sprintf("state %d", saves.Add(1)), true)
			}))
			t.Cleanup(server.Close)
			uc, redis, _ := newLifecycleTestSandbox(t, server)
			store := newLifecycleObjectStore(t)
			ctx, cancel := context.WithTimeout(t.Context(), 7*time.Second)
			defer cancel()
			writeInFlight := make(chan struct{})
			written := make(chan struct{})
			allowWrite, finishWrite := context.WithCancel(ctx)
			defer finishWrite()
			allowReturn, finishReturn := context.WithCancel(ctx)
			defer finishReturn()
			var blocked atomic.Bool
			uc.cold.storage = interceptedOSS{OSS: store, save: func(key string, data []byte) error {
				if !strings.HasSuffix(key, test.suffix) || !blocked.CompareAndSwap(false, true) {
					return store.Save(key, data)
				}
				close(writeInFlight)
				<-allowWrite.Done()
				err := store.Save(key, data)
				close(written)
				<-allowReturn.Done()
				return err
			}}
			info, err := uc.CreateSandbox(ctx, "tenant", "", nil)
			require.NoError(t, err)
			redis.FastForward(uc.inactivity.inactiveTTL + time.Second)

			stale := make(chan error, 1)
			go func() { stale <- uc.SuspendSandbox(ctx, info.ID, false) }()
			select {
			case <-writeInFlight:
			case err := <-stale:
				t.Fatalf("first suspension ended before the object write: %v", err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			redis.FastForward(lifecycleLockTTL + time.Second)
			if test.delete {
				require.NoError(t, uc.DeleteSandbox(ctx, info.ID))
			} else {
				require.NoError(t, uc.SuspendSandbox(ctx, info.ID, false))
			}

			finishWrite()
			select {
			case <-written:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if test.delete {
				// The delayed manifest is now in storage, but its
				// reservation disappeared when Delete completed.
				_, err := uc.EnsureAwake(ctx, info.ID)
				require.True(t, IsSandboxNotFound(err))
			} else {
				manifest, archive := readColdArchive(t, uc.cold, info.ID)
				require.Equal(t, int64(2), manifest.Generation)
				require.Equal(t, "state 2", archive)
			}
			finishReturn()
			require.ErrorIs(t, <-stale, errLifecycleLockLost)
			if !test.delete {
				manifest, archive := readColdArchive(t, uc.cold, info.ID)
				require.Equal(t, int64(2), manifest.Generation)
				require.Equal(t, "state 2", archive)
			} else {
				objects, err := store.List(uc.cold.sandboxPrefix(info.ID))
				require.NoError(t, err)
				for _, object := range objects {
					require.True(t, object.IsDir, "leftover cold object %s", object.Path)
				}
			}
		})
	}
}

func TestManifestPutFailureAfterMultipartSavePreservesPriorArchive(t *testing.T) {
	var saves atomic.Int32
	newArchive := strings.Repeat("a", coldPartSize) + "new tail"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/state/restore" {
			if _, err := io.Copy(io.Discard, r.Body); err != nil {
				panic(http.ErrAbortHandler)
			}
			_, _ = io.WriteString(w, `{"entries":1,"bytes_written":8}`)
		} else if saves.Add(1) == 1 {
			writeStateArchive(w, "old archive", true)
		} else {
			writeStateArchive(w, newArchive, true)
		}
	}))
	t.Cleanup(server.Close)
	uc, redis, _ := newLifecycleTestSandbox(t, server)
	uc.conf.WorkspaceCold.MaxSizeBytes = proto.Int64(int64(len(newArchive)))
	store := newLifecycleObjectStore(t)
	uc.cold.storage = store
	ctx := t.Context()
	info, err := uc.CreateSandbox(ctx, "tenant", "", nil)
	require.NoError(t, err)
	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	require.NoError(t, uc.SuspendSandbox(ctx, info.ID, false))
	previous, _ := readColdArchive(t, uc.cold, info.ID)
	_, err = uc.EnsureAwake(ctx, info.ID)
	require.NoError(t, err)

	errManifestPut := errors.New("manifest write reply lost")
	failedWrites := make(chan ColdManifest, 1)
	prefix := uc.cold.sandboxPrefix(info.ID)
	uc.cold.storage = interceptedOSS{OSS: store, save: func(key string, data []byte) error {
		if err := store.Save(key, data); err != nil {
			return err
		}
		if strings.HasSuffix(key, ".json") {
			var failed ColdManifest
			if err := json.Unmarshal(data, &failed); err != nil {
				return err
			}
			for _, part := range failed.Parts {
				exists, err := store.Exists(prefix + part)
				if err != nil {
					return err
				}
				if !exists {
					return fmt.Errorf("part %s was absent at manifest upload", part)
				}
			}
			failedWrites <- failed
			return errManifestPut
		}
		return nil
	}}
	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	require.ErrorIs(t, uc.SuspendSandbox(ctx, info.ID, false), errManifestPut)
	failed := <-failedWrites
	require.Len(t, failed.Parts, 2)
	running, err := uc.GetSandbox(ctx, info.ID)
	require.NoError(t, err)
	require.Equal(t, StatusRunning, running.Status)
	manifest, archive := readColdArchive(t, uc.cold, info.ID)
	require.Equal(t, previous.Attempt, manifest.Attempt)
	require.Equal(t, "old archive", archive)
	for _, key := range append(failed.Parts, failed.attempt().reservationKey(), failed.attempt().manifestKey()) {
		exists, err := store.Exists(prefix + key)
		require.NoError(t, err)
		require.False(t, exists, "failed attempt object %s", key)
	}

	uc.cold.storage = store
	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	require.NoError(t, uc.SuspendSandbox(ctx, info.ID, false))
	manifest, archive = readColdArchive(t, uc.cold, info.ID)
	require.Equal(t, previous.Generation+1, manifest.Generation)
	require.NotEqual(t, failed.Attempt, manifest.Attempt)
	require.Equal(t, sha256.Sum256([]byte(newArchive)), sha256.Sum256([]byte(archive)))
	for _, key := range append(previous.Parts, previous.attempt().reservationKey(), previous.attempt().manifestKey()) {
		exists, err := store.Exists(prefix + key)
		require.NoError(t, err)
		require.False(t, exists, "replaced generation object %s", key)
	}
}

func TestReaperRetriesCleanupOfLatePartAfterDelete(t *testing.T) {
	runtimeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeStateArchive(w, "late archive part", true)
	}))
	t.Cleanup(runtimeServer.Close)
	uc, redis, _ := newLifecycleTestSandbox(t, runtimeServer)
	store := newLifecycleObjectStore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	inFlight := make(chan struct{})
	writeGate, unblock := context.WithCancel(ctx)
	defer unblock()
	var failCleanup atomic.Bool
	uc.cold.storage = interceptedOSS{
		OSS: store,
		save: func(key string, data []byte) error {
			if strings.HasSuffix(key, ".zst") {
				close(inFlight)
				<-writeGate.Done()
			}
			return store.Save(key, data)
		},
		remove: func(key string) error {
			if failCleanup.CompareAndSwap(true, false) {
				return errors.New("transient delete failure")
			}
			return store.Delete(key)
		},
	}
	info, err := uc.CreateSandbox(ctx, "tenant", "", nil)
	require.NoError(t, err)
	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	stale := make(chan error, 1)
	go func() { stale <- uc.SuspendSandbox(ctx, info.ID, false) }()
	select {
	case <-inFlight:
	case err := <-stale:
		t.Fatalf("first suspension failed before uploading the part: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	redis.FastForward(lifecycleLockTTL + time.Second)
	require.NoError(t, uc.DeleteSandbox(ctx, info.ID))
	failCleanup.Store(true)
	unblock()
	require.ErrorIs(t, <-stale, errLifecycleLockLost)
	require.False(t, failCleanup.Load())
	objects, err := store.List(uc.cold.sandboxPrefix(info.ID))
	require.NoError(t, err)
	require.True(t, slices.ContainsFunc(objects, func(object oss.OSSPath) bool {
		return !object.IsDir && strings.HasSuffix(object.Path, ".zst")
	}))
	require.True(t, redis.Exists(uc.coldCleanupKey()))

	reaper := NewReaper(uc.inactivity, uc, time.Second, testLogger())
	reaper.sweep(ctx, time.Now())
	require.NoError(t, reaper.cleanups.Wait())
	objects, err = store.List(uc.cold.sandboxPrefix(info.ID))
	require.NoError(t, err)
	require.Empty(t, objects)
	require.True(t, redis.Exists(uc.coldCleanupKey()))
	reaper.sweep(ctx, time.Now().Add(2*cleanupSettleWindow))
	require.NoError(t, reaper.cleanups.Wait())
	require.False(t, redis.Exists(uc.coldCleanupKey()))
}

type observedClaimList struct {
	extlisters.SandboxClaimNamespaceLister
	listed func()
}

func (l observedClaimList) List(selector labels.Selector) ([]*sandboxv1beta1.SandboxClaim, error) {
	claims, err := l.SandboxClaimNamespaceLister.List(selector)
	l.listed()
	return claims, err
}

func TestReaperExtendsActiveClaimWhileCleanupIsBlocked(t *testing.T) {
	runtimeServer := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(runtimeServer.Close)
	uc, _, store := newLifecycleTestSandbox(t, runtimeServer)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	info, err := uc.CreateSandbox(ctx, "tenant", "", nil)
	require.NoError(t, err)
	claim, err := uc.cachedClaim(info.ID)
	require.NoError(t, err)
	require.NotNil(t, claim)
	listed := make(chan struct{})
	uc.lister = observedClaimList{
		SandboxClaimNamespaceLister: uc.lister,
		listed:                      sync.OnceFunc(func() { close(listed) }),
	}

	cleanupStarted, deleteReturned := make(chan struct{}), make(chan struct{})
	gate, unblock := context.WithCancel(ctx)
	firstDelete := sync.OnceFunc(func() {
		close(cleanupStarted)
		<-gate.Done()
		close(deleteReturned)
	})
	uc.cold.storage = interceptedOSS{OSS: store, remove: func(key string) error {
		firstDelete()
		return store.Delete(key)
	}}
	queue := uc.inactivity.rdb
	require.NoError(t, queue.ZAdd(ctx, uc.coldCleanupKey(), goredis.Z{
		Member: "sbx-0123456789abcdef/1/ABCDEFGHIJKLMNOPQRSTUVWXYZ",
	}).Err())

	patched := make(chan struct{})
	patchStarted := sync.OnceFunc(func() { close(patched) })
	client := uc.extCS.(*extfake.Clientset)
	client.PrependReactor("patch", "sandboxclaims", func(action ktesting.Action) (bool, runtime.Object, error) {
		if action.(ktesting.PatchAction).GetName() == claim.Name {
			patchStarted()
		}
		return false, nil, nil
	})
	reaper := NewReaper(uc.inactivity, uc, 5*time.Millisecond, testLogger())
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		reaper.Run(runCtx)
		close(done)
	}()
	defer func() {
		unblock()
		stop()
		<-done
	}()
	select {
	case <-cleanupStarted:
	case <-ctx.Done():
		t.Fatal("cold cleanup never reached storage")
	}
	select {
	case <-listed:
	case <-ctx.Done():
		t.Fatal("the reaper never read the active Claim")
	}

	// The first scan read the original Claim before this update. A later
	// scan must see the shortened deadline while storage is still blocked.
	expiring := claim.DeepCopy()
	shortDeadline := metav1.NewTime(time.Now().Add(time.Minute))
	expiring.Spec.Lifecycle.ShutdownTime = &shortDeadline
	claims := client.ExtensionsV1beta1().SandboxClaims(uc.namespace)
	_, err = claims.Update(ctx, expiring, metav1.UpdateOptions{})
	require.NoError(t, err)
	select {
	case <-patched:
	case <-ctx.Done():
		t.Fatal("the reaper did not renew a Claim while archive cleanup was blocked")
	}
	renewed, err := claims.Get(ctx, claim.Name, metav1.GetOptions{})
	require.NoError(t, err)
	require.True(t, renewed.Spec.Lifecycle.ShutdownTime.After(shortDeadline.Time))
	select {
	case <-deleteReturned:
		t.Fatal("the storage delete had already finished")
	default:
	}
}

func TestReaperRootSweepKeepsStorageAvailableForColdLookups(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeStateArchive(w, "workspace state", true)
	}))
	t.Cleanup(server.Close)
	uc, redis, store := newLifecycleTestSandbox(t, server)
	var rootLists atomic.Int32
	uc.cold.storage = interceptedOSS{
		OSS: store,
		list: func(prefix string) ([]oss.OSSPath, error) {
			if prefix == uc.cold.keyPrefix {
				rootLists.Add(1)
			}
			return store.List(prefix)
		},
	}
	ctx := t.Context()
	info, err := uc.CreateSandbox(ctx, "tenant", "", nil)
	require.NoError(t, err)
	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	require.NoError(t, uc.SuspendSandbox(ctx, info.ID, false))

	reaper := NewReaper(uc.inactivity, uc, time.Second, testLogger())
	for range 2 {
		reaper.sweep(ctx, time.Now())
		require.NoError(t, reaper.cleanups.Wait())
		cold, err := uc.GetSandbox(ctx, info.ID)
		require.NoError(t, err)
		require.Equal(t, "Suspended", cold.Status)
	}
	require.Positive(t, rootLists.Load())
}

func TestReaperSweepsOrphanWithoutCleanupRecord(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	uc, redis, store := newLifecycleTestSandbox(t, server)
	ctx := t.Context()
	const orphanID, neighborID = "sbx-0123456789abcdef", "sbx-neighbor"
	orphan := coldAttempt{generation: 1, token: "ABCDEFGHIJKLMNOPQRSTUVWXYZ"}
	orphanKey := uc.cold.sandboxPrefix(orphanID) + orphan.partName(0)
	require.NoError(t, store.Save(orphanKey, []byte("late")))
	require.False(t, redis.Exists(uc.coldCleanupKey()))

	// A committed neighbor archive under its own prefix must be left alone.
	neighbor := coldAttempt{generation: 1, token: "ZYXWVUTSRQPONMLKJIHGFEDCBA"}
	kept := []byte("neighbor archive")
	require.NoError(t, uc.cold.ReserveAttempt(ctx, neighborID, neighbor))
	require.NoError(t, store.Save(uc.cold.sandboxPrefix(neighborID)+neighbor.partName(0), kept))
	require.NoError(t, uc.cold.WriteManifest(ctx, neighborID, &ColdManifest{
		Version: coldManifestVersion, Template: "default", Generation: neighbor.generation,
		Attempt: neighbor.token, Parts: []string{neighbor.partName(0)},
		TotalBytes: int64(len(kept)), SHA256: fmt.Sprintf("%x", sha256.Sum256(kept)),
	}))

	uc.sweepOrphanColdAttempts(ctx, time.Now(), "")

	_, err := store.Load(orphanKey)
	require.ErrorIs(t, err, os.ErrNotExist, "orphan part still present")
	_, archive := readColdArchive(t, uc.cold, neighborID)
	require.Equal(t, string(kept), archive)
}

func TestColdArchiveExpiresAfterSuspendedTTL(t *testing.T) {
	const archive = "cold payload"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/state/save" {
			writeStateArchive(w, archive, true)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)
	uc, redis, store := newLifecycleTestSandbox(t, server)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	ttl := uc.conf.GetProvision().GetSandboxTtl().AsDuration()

	info, err := uc.CreateSandbox(ctx, "tenant", "", nil)
	require.NoError(t, err)
	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	reaper := NewReaper(uc.inactivity, uc, time.Second, testLogger())
	reaper.sweep(ctx, time.Now())
	require.NoError(t, reaper.cleanups.Wait())
	require.NoError(t, reaper.suspends.Wait())
	manifest, exists, err := uc.cold.ReadManifest(ctx, info.ID)
	require.NoError(t, err)
	require.True(t, exists)

	// One nanosecond before the boundary the archive is still retained.
	require.NoError(t, uc.expireColdArchive(ctx, info.ID, manifest.SuspendedAt.Add(ttl).Add(-time.Nanosecond)))
	_, exists, err = uc.cold.ReadManifest(ctx, info.ID)
	require.NoError(t, err)
	require.True(t, exists)

	// A held lifecycle lock defers expiry instead of deleting the archive.
	_, _, release, err := uc.lockLifecycle(ctx, info.ID, false)
	require.NoError(t, err)
	require.NoError(t, uc.expireColdArchive(ctx, info.ID, manifest.SuspendedAt.Add(ttl)))
	release()
	_, exists, err = uc.cold.ReadManifest(ctx, info.ID)
	require.NoError(t, err)
	require.True(t, exists)

	// Once the archive outlives its frozen ExpiresAt, reads and resumes
	// report the sandbox as gone, and the indexed expiry sweep deletes it.
	expiredAt := time.Now().Add(-ttl).UTC()
	manifest.SuspendedAt = expiredAt.Add(-ttl)
	manifest.ExpiresAt = &expiredAt
	require.NoError(t, uc.cold.WriteManifest(ctx, info.ID, manifest))
	require.NoError(t, uc.ossColdIndex().Upsert(ctx, info.ID, ColdSummary{
		TenantID:  manifest.TenantID,
		Template:  manifest.Template,
		ExpiresAt: manifest.ExpiresAt,
	}))
	_, err = uc.GetSandbox(ctx, info.ID)
	require.True(t, IsSandboxNotFound(err), "GetSandbox err = %v", err)
	_, err = uc.EnsureAwake(ctx, info.ID)
	require.True(t, IsSandboxNotFound(err), "EnsureAwake err = %v", err)

	reaper.sweep(ctx, time.Now())
	require.NoError(t, reaper.cleanups.Wait())
	require.NoError(t, reaper.suspends.Wait())
	_, exists, err = uc.cold.ReadManifest(ctx, info.ID)
	require.NoError(t, err)
	require.False(t, exists)
	_, err = store.Load(uc.cold.sandboxPrefix(info.ID) + manifest.Parts[0])
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestColdArchiveExpiryShieldsStagingClaimOnly(t *testing.T) {
	const archive = "cold payload"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/state/save":
			writeStateArchive(w, archive, true)
		case "/v1/state/restore":
			got, err := io.ReadAll(r.Body)
			if err != nil {
				panic(http.ErrAbortHandler)
			}
			require.Equal(t, archive, string(got))
			_, _ = io.WriteString(w, `{"entries":1,"bytes_written":12}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	uc, redis, _ := newLifecycleTestSandbox(t, server)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	ttl := uc.conf.GetProvision().GetSandboxTtl().AsDuration()

	info, err := uc.CreateSandbox(ctx, "tenant", "", nil)
	require.NoError(t, err)
	redis.FastForward(uc.inactivity.inactiveTTL + time.Second)
	reaper := NewReaper(uc.inactivity, uc, time.Second, testLogger())
	reaper.sweep(ctx, time.Now())
	require.NoError(t, reaper.cleanups.Wait())
	require.NoError(t, reaper.suspends.Wait())

	pod, err := uc.EnsureAwake(ctx, info.ID)
	require.NoError(t, err)
	require.NotEmpty(t, pod.Host)

	// Unexpired retained backup stays available as DR fallback behind the hot Claim.
	suspended, exists, err := uc.cold.ReadManifest(ctx, info.ID)
	require.NoError(t, err)
	require.True(t, exists)
	reaper.sweep(ctx, time.Now())
	require.NoError(t, reaper.cleanups.Wait())
	_, exists, err = uc.cold.ReadManifest(ctx, info.ID)
	require.NoError(t, err)
	require.True(t, exists, "unexpired backup must stay retained while hot Claim runs")

	// Backdate the retained manifest past expiry and simulate a staging Claim:
	// a staging Claim still restoring from the archive must shield it.
	expiredAt := time.Now().Add(-ttl).UTC()
	suspended.SuspendedAt = expiredAt.Add(-ttl)
	suspended.ExpiresAt = &expiredAt
	require.NoError(t, uc.cold.WriteManifest(ctx, info.ID, suspended))
	require.NoError(t, uc.ossColdIndex().Upsert(ctx, info.ID, ColdSummary{
		TenantID:  suspended.TenantID,
		Template:  suspended.Template,
		ExpiresAt: suspended.ExpiresAt,
	}))

	client := uc.extCS.ExtensionsV1beta1().SandboxClaims(uc.namespace)
	live, err := uc.cachedClaim(info.ID)
	require.NoError(t, err)
	require.NotNil(t, live)
	staging := live.DeepCopy()
	staging.Annotations[initializingAnnotation] = "true"
	_, err = client.Update(ctx, staging, metav1.UpdateOptions{})
	require.NoError(t, err)
	require.NoError(t, uc.expireColdArchive(ctx, info.ID, time.Now()))
	_, exists, err = uc.cold.ReadManifest(ctx, info.ID)
	require.NoError(t, err)
	require.True(t, exists, "staging Claim must shield archive from expiry")

	// Once the Claim is published again, the already-expired old backup cannot be
	// woken by EnsureAwake and must be deleted and removed from the cold index.
	published := staging.DeepCopy()
	delete(published.Annotations, initializingAnnotation)
	_, err = client.Update(ctx, published, metav1.UpdateOptions{})
	require.NoError(t, err)
	reaper.sweep(ctx, time.Now())
	require.NoError(t, reaper.cleanups.Wait())
	_, exists, err = uc.cold.ReadManifest(ctx, info.ID)
	require.NoError(t, err)
	require.False(t, exists, "expired backup behind published hot Claim must be cleaned up")
	summaries, err := uc.ossColdIndex().List(ctx)
	require.NoError(t, err)
	require.NotContains(t, summaries, info.ID, "expired backup must be removed from cold summary Hash")
	due, err := uc.ossColdIndex().DueExpired(ctx, time.Now().Add(time.Hour), 10)
	require.NoError(t, err)
	require.NotContains(t, due, info.ID, "expired backup must be removed from cold expiry ZSET")
	got, err := uc.GetSandbox(ctx, info.ID)
	require.NoError(t, err)
	require.Equal(t, StatusRunning, got.Status)
}
