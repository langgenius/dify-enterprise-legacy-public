package biz

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/alicebob/miniredis/v2"
	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/langgenius/dify-cloud-kit/oss"
	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/sandboxpod"
	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/sandboxruntime"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway-conf/v1"
	goredis "github.com/redis/go-redis/v9"
)

func testLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// fakeOSS is an in-memory oss.OSS.
type fakeOSS struct {
	mu      sync.RWMutex
	objects map[string][]byte
	saveErr error
}

func newFakeOSS() *fakeOSS { return &fakeOSS{objects: map[string][]byte{}} }

func (f *fakeOSS) Save(key string, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	f.objects[key] = append([]byte(nil), data...)
	return nil
}
func (f *fakeOSS) Load(key string) ([]byte, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	d, ok := f.objects[key]
	if !ok {
		return nil, os.ErrNotExist
	}
	return d, nil
}
func (f *fakeOSS) Exists(key string) (bool, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	_, ok := f.objects[key]
	return ok, nil
}
func (f *fakeOSS) State(key string) (oss.OSSState, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return oss.OSSState{Size: int64(len(f.objects[key]))}, nil
}

// List mirrors the real backends (s3, local): paths are stripped of prefix.
func (f *fakeOSS) List(prefix string) ([]oss.OSSPath, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	var out []oss.OSSPath
	for k := range f.objects {
		if strings.HasPrefix(k, prefix) {
			out = append(out, oss.OSSPath{Path: strings.TrimPrefix(k, prefix)})
		}
	}
	return out, nil
}
func (f *fakeOSS) Delete(key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.objects, key)
	return nil
}
func (f *fakeOSS) Type() string { return "fake" }

// fakeRuntime is an in-memory sandboxruntime.Client.
type fakeRuntime struct {
	sandboxruntime.Client
	archive    []byte
	saveErr    error
	restored   [][]byte
	restoreErr error
	sandboxIDs []string
}

func (f *fakeRuntime) SaveSnapshot(_ context.Context, sandboxID string) (*sandboxruntime.SaveSnapshotResult, error) {
	f.sandboxIDs = append(f.sandboxIDs, sandboxID)
	if f.saveErr != nil {
		return nil, f.saveErr
	}
	sum := sha256.Sum256(f.archive)
	return &sandboxruntime.SaveSnapshotResult{
		Archive: f.archive,
		Bytes:   int64(len(f.archive)),
		SHA256:  hex.EncodeToString(sum[:]),
	}, nil
}

func (f *fakeRuntime) RestoreSnapshot(_ context.Context, sandboxID string, archive io.Reader) (*sandboxruntime.RestoreSnapshotResult, error) {
	f.sandboxIDs = append(f.sandboxIDs, sandboxID)
	if f.restoreErr != nil {
		return nil, f.restoreErr
	}
	data, err := io.ReadAll(archive)
	if err != nil {
		return nil, err
	}
	f.restored = append(f.restored, data)
	return &sandboxruntime.RestoreSnapshotResult{Entries: 1, BytesWritten: int64(len(data))}, nil
}

func snapshotConf(maxSize int64) *conf.Server {
	enabled := true
	return &conf.Server{SandboxGateway: &conf.Server_SandboxGateway{
		HomeSnapshot: &conf.Server_HomeSnapshot{
			Enabled:         &enabled,
			KeyPrefix:       "home-snapshots/",
			MaxSizeBytes:    maxSize,
			SnapshotTimeout: durationpb.New(10 * time.Minute),
			MaxConcurrent:   defaultTestConcurrency,
		},
	}}
}

const defaultTestConcurrency = 4

func snapshotConfConcurrency(maxSize int64, maxConcurrent int32) *conf.Server {
	c := snapshotConf(maxSize)
	c.SandboxGateway.HomeSnapshot.MaxConcurrent = maxConcurrent
	return c
}

func mustUsecase(t *testing.T, c *conf.Server, store oss.OSS, rt sandboxruntime.Client) *HomeSnapshotUsecase {
	t.Helper()
	return NewHomeSnapshotUsecase(c, store, rt, fakePodResolver{ip: "127.0.0.1"}, testLogger())
}

func mustRef(t *testing.T) SnapshotRef {
	t.Helper()
	ref, err := NewSnapshotRef("t", "a", "s")
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func TestSavePersistsArchiveUnderZstdKey(t *testing.T) {
	store := newFakeOSS()
	rt := &fakeRuntime{archive: []byte("zstd-bytes")}
	var keepAliveStarted, keepAliveStopped int
	resolver := fakePodResolver{
		ip: "127.0.0.1",
		keepAlive: func(_ context.Context, maxInterval time.Duration) func() {
			if maxInterval <= 0 {
				t.Errorf("keepAlive maxInterval = %v, want > 0", maxInterval)
			}
			keepAliveStarted++
			return func() { keepAliveStopped++ }
		},
	}
	uc := NewHomeSnapshotUsecase(snapshotConf(1<<20), store, rt, resolver, testLogger())
	ref := mustRef(t)
	got, err := uc.Save(context.Background(), "sb-1", ref)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if keepAliveStarted != 1 || keepAliveStopped != 1 {
		t.Fatalf("keepAlive started=%d stopped=%d, want 1/1", keepAliveStarted, keepAliveStopped)
	}
	if got != ref.String() {
		t.Fatalf("ref = %q, want %q", got, ref.String())
	}
	key := ref.ArchiveKey("home-snapshots/")
	if !strings.HasSuffix(key, ".tar.zst") {
		t.Fatalf("key = %q, want a .tar.zst suffix", key)
	}
	if !bytes.Equal(store.objects[key], []byte("zstd-bytes")) {
		t.Fatalf("stored = %q, want %q", store.objects[key], "zstd-bytes")
	}
}

func TestSaveMapsSizeExceeded(t *testing.T) {
	rt := &fakeRuntime{saveErr: sandboxruntime.ErrSizeExceeded}
	uc := mustUsecase(t, snapshotConf(1<<20), newFakeOSS(), rt)
	_, err := uc.Save(context.Background(), "sb-1", mustRef(t))
	if err == nil || !strings.Contains(err.Error(), "snapshot_size_exceeded") {
		t.Fatalf("err = %v, want snapshot_size_exceeded", err)
	}
}

func TestRestoreMapsMalformedArchive(t *testing.T) {
	store := newFakeOSS()
	ref := mustRef(t)
	key := ref.ArchiveKey("home-snapshots")
	store.objects[key] = []byte("garbage")
	rt := &fakeRuntime{restoreErr: sandboxruntime.ErrArchiveMalformed}
	uc := mustUsecase(t, snapshotConf(1<<20), store, rt)
	err := uc.Restore(context.Background(), "sb-1", key)
	if err == nil || !strings.Contains(err.Error(), "snapshot_restore_failed") {
		t.Fatalf("err = %v, want snapshot_restore_failed", err)
	}
}

func TestRuntimeUnreachableMapsToSandboxNotFound(t *testing.T) {
	rt := &fakeRuntime{saveErr: sandboxruntime.ErrUnreachable}
	uc := mustUsecase(t, snapshotConf(1<<20), newFakeOSS(), rt)
	_, err := uc.Save(context.Background(), "sb-1", mustRef(t))
	if err == nil || !strings.Contains(err.Error(), "sandbox_not_found") {
		t.Fatalf("err = %v, want sandbox_not_found", err)
	}
}

// The fake-based tests above drive mapRuntimeErr with a bare sentinel, which
// the real client never returns — it always wraps the sentinel in
// *sandboxruntime.Error. The three tests below go through a real
// sandboxruntime.Client so the errors.Is/errors.As machinery mapRuntimeErr
// depends on (dead weight with the fakes) is actually exercised.

// Guards errors.Is reaching ErrSizeExceeded through a real *Error: a broken
// Unwrap would route this to the default branch (snapshot_save_failed,
// 500) instead of snapshot_size_exceeded/413.
func TestSaveMapsRealSizeExceededError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(bytes.Repeat([]byte("x"), 8192))
	}))
	defer srv.Close()

	addr := srv.Listener.Addr().(*net.TCPAddr)
	rt := sandboxruntime.New(sandboxruntime.Options{
		Port:         int32(addr.Port),
		MaxSaveBytes: 1024,
	})
	store := newFakeOSS()
	uc := mustUsecase(t, snapshotConf(1<<20), store, rt)
	_, err := uc.Save(context.Background(), "sb-1", mustRef(t))
	if err == nil {
		t.Fatal("expected save failure")
	}
	ke := kratoserrors.FromError(err)
	if ke.Reason != reasonSnapshotSizeExceeded || ke.Code != 413 {
		t.Fatalf("reason = %q, code = %d, want %q/413", ke.Reason, ke.Code, reasonSnapshotSizeExceeded)
	}
	if len(store.objects) != 0 {
		t.Fatalf("objects = %v, want nothing persisted from an over-cap stream", store.objects)
	}
}

// Guards errors.Is reaching ErrUnreachable through a real *Error: a broken
// Unwrap would route this to the default branch (snapshot_save_failed,
// 500) instead of sandbox_not_found/404.
func TestSaveMapsRealUnreachableError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	addr := srv.Listener.Addr().(*net.TCPAddr)
	rt := sandboxruntime.New(sandboxruntime.Options{Port: int32(addr.Port)})
	uc := mustUsecase(t, snapshotConf(1<<20), newFakeOSS(), rt)
	_, err := uc.Save(context.Background(), "sb-1", mustRef(t))
	if err == nil {
		t.Fatal("expected save failure")
	}
	ke := kratoserrors.FromError(err)
	if ke.Reason != reasonSandboxNotFound || ke.Code != 404 {
		t.Fatalf("reason = %q, code = %d, want %q/404", ke.Reason, ke.Code, reasonSandboxNotFound)
	}
}

// Guards the errors.As branch itself: mapRuntimeErr must prefer
// re.Detail() (the bare runtime message) over err.Error() (which decorates
// it with a "sandbox <id>:" prefix, an "(http 409)" suffix, and
// "reason=<code>"). If the errors.As block were deleted, detail would stay
// err.Error() and all three decorations would leak into the gateway
// message alongside the real message text.
func TestSaveMapsRealRuntimeErrorDetail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":{"code":"snapshot_busy","message":"another operation is in flight"}}`))
	}))
	defer srv.Close()

	addr := srv.Listener.Addr().(*net.TCPAddr)
	rt := sandboxruntime.New(sandboxruntime.Options{Port: int32(addr.Port)})
	uc := mustUsecase(t, snapshotConf(1<<20), newFakeOSS(), rt)
	_, err := uc.Save(context.Background(), "sb-1", mustRef(t))
	if err == nil || !strings.Contains(err.Error(), reasonSnapshotSaveFailed) {
		t.Fatalf("err = %v, want wrapped as %s", err, reasonSnapshotSaveFailed)
	}
	if !strings.Contains(err.Error(), "another operation is in flight") {
		t.Fatalf("err = %v, want the runtime's own message text", err)
	}
	for _, leaked := range []string{"reason=", "(http 409)", "sandbox 127.0.0.1:"} {
		if strings.Contains(err.Error(), leaked) {
			t.Fatalf("err = %v, must not leak raw runtime Error() text %q — detail fell back to err.Error()", err, leaked)
		}
	}
}

// A runtime that is up but cannot find $HOME must surface as
// snapshot_save_failed with its own message, not sandbox_not_found: the pod
// answered, so this is not an addressing failure.
func TestSaveMapsHomeUnavailableToSaveFailedNotSandboxNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"code":"home_unavailable","message":"$HOME is not a directory"}}`))
	}))
	defer srv.Close()

	addr := srv.Listener.Addr().(*net.TCPAddr)
	rt := sandboxruntime.New(sandboxruntime.Options{Port: int32(addr.Port)})
	uc := mustUsecase(t, snapshotConf(1<<20), newFakeOSS(), rt)
	_, err := uc.Save(context.Background(), "sb-1", mustRef(t))
	if err == nil {
		t.Fatal("expected save failure")
	}
	ke := kratoserrors.FromError(err)
	if ke.Reason != reasonSnapshotSaveFailed || ke.Code != 500 {
		t.Fatalf("reason = %q, code = %d, want %q/500", ke.Reason, ke.Code, reasonSnapshotSaveFailed)
	}
	if !strings.Contains(err.Error(), "$HOME is not a directory") {
		t.Fatalf("err = %v, want the runtime's own message", err)
	}
}

type fakePodResolver struct {
	ip        string
	keepAlive func(ctx context.Context, maxInterval time.Duration) func()
}

func (f fakePodResolver) EnsureAwake(_ context.Context, _ string) (sandboxpod.ResolvedPod, error) {
	return sandboxpod.ResolvedPod{Host: f.ip, KeepAlive: f.keepAlive}, nil
}

func TestSaveStoreFailureLeavesNoObject(t *testing.T) {
	// fakeOSS.Save is atomic (errors before writing to the map), matching the
	// real backends: Save must propagate the error and must not attempt any
	// cleanup delete (which could remove a prior, unrelated, GOOD archive).
	store := newFakeOSS()
	store.saveErr = errors.New("s3 down")
	rt := &fakeRuntime{archive: []byte("TARBYTES")}
	uc := mustUsecase(t, snapshotConf(1<<20), store, rt)
	if _, err := uc.Save(context.Background(), "sb-1", mustRef(t)); err == nil {
		t.Fatal("expected error when Save fails")
	}
	if len(store.objects) != 0 {
		t.Fatal("no partial object may survive")
	}
}

func TestDisabledFeatureErrors(t *testing.T) {
	c := snapshotConf(1 << 20)
	disabled := false
	c.SandboxGateway.HomeSnapshot.Enabled = &disabled
	uc := mustUsecase(t, c, newFakeOSS(), &fakeRuntime{})
	if _, err := uc.Save(context.Background(), "sb-1", mustRef(t)); err == nil {
		t.Fatal("save must fail when disabled")
	}
	if err := uc.Delete(context.Background(), "t/a/s"); err == nil {
		t.Fatal("delete must fail when disabled")
	}
}

func TestNilStoreErrors(t *testing.T) {
	uc := mustUsecase(t, snapshotConf(1<<20), nil, &fakeRuntime{})
	if uc.Enabled() {
		t.Fatal("Enabled() must be false with nil store")
	}
	if _, err := uc.Save(context.Background(), "sb-1", mustRef(t)); err == nil {
		t.Fatal("save must fail without a store")
	}
}

// ResolveArchive and Restore gate on Enabled() just like Save and
// Delete; unlike those two, they previously had no direct coverage.
func TestResolveArchiveAndRestoreGatedWhenDisabled(t *testing.T) {
	c := snapshotConf(1 << 20)
	disabled := false
	c.SandboxGateway.HomeSnapshot.Enabled = &disabled
	uc := mustUsecase(t, c, newFakeOSS(), &fakeRuntime{})
	if _, err := uc.ResolveArchive(mustRef(t)); err == nil || !strings.Contains(err.Error(), "snapshot_storage_not_configured") {
		t.Fatalf("ResolveArchive err = %v, want snapshot_storage_not_configured", err)
	}
	if err := uc.Restore(context.Background(), "sb-1", "home-snapshots/t/a/s/home.tar.zst"); err == nil || !strings.Contains(err.Error(), "snapshot_storage_not_configured") {
		t.Fatalf("Restore err = %v, want snapshot_storage_not_configured", err)
	}
}

func TestResolveArchiveAndRestoreGatedWithNilStore(t *testing.T) {
	uc := mustUsecase(t, snapshotConf(1<<20), nil, &fakeRuntime{})
	if _, err := uc.ResolveArchive(mustRef(t)); err == nil {
		t.Fatal("ResolveArchive must fail without a store")
	}
	if err := uc.Restore(context.Background(), "sb-1", "home-snapshots/t/a/s/home.tar.zst"); err == nil {
		t.Fatal("Restore must fail without a store")
	}
}

func TestDeleteRemovesWholeNamespaceOnly(t *testing.T) {
	store := newFakeOSS()
	store.objects["home-snapshots/t/a/s/home.tar.zst"] = []byte("x")
	store.objects["home-snapshots/t/a/s/manifest.json"] = []byte("m")
	store.objects["home-snapshots/t/a/s.x/home.tar.zst"] = []byte("neighbor")
	uc := mustUsecase(t, snapshotConf(1<<20), store, &fakeRuntime{})
	if err := uc.Delete(context.Background(), "t/a/s"); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if len(store.objects) != 1 {
		t.Fatalf("objects left = %v", store.objects)
	}
	if _, ok := store.objects["home-snapshots/t/a/s.x/home.tar.zst"]; !ok {
		t.Fatal("dot-adjacent neighbor must survive")
	}
}

func TestDeleteAbsentIsSuccess(t *testing.T) {
	uc := mustUsecase(t, snapshotConf(1<<20), newFakeOSS(), &fakeRuntime{})
	if err := uc.Delete(context.Background(), "t/a/gone"); err != nil {
		t.Fatalf("delete of absent snapshot must succeed, got %v", err)
	}
}

func TestResolveArchiveMissing(t *testing.T) {
	uc := mustUsecase(t, snapshotConf(1<<20), newFakeOSS(), &fakeRuntime{})
	if _, err := uc.ResolveArchive(mustRef(t)); err == nil || !strings.Contains(err.Error(), "snapshot_not_found") {
		t.Fatalf("err = %v, want snapshot_not_found", err)
	}
}

func TestRestoreStreamsArchiveToRuntime(t *testing.T) {
	store := newFakeOSS()
	store.objects["home-snapshots/t/a/s/home.tar.zst"] = []byte("TARBYTES")
	rt := &fakeRuntime{}
	var keepAliveStarted, keepAliveStopped int
	resolver := fakePodResolver{
		ip: "127.0.0.1",
		keepAlive: func(_ context.Context, maxInterval time.Duration) func() {
			if maxInterval <= 0 {
				t.Errorf("keepAlive maxInterval = %v, want > 0", maxInterval)
			}
			keepAliveStarted++
			return func() { keepAliveStopped++ }
		},
	}
	uc := NewHomeSnapshotUsecase(snapshotConf(1<<20), store, rt, resolver, testLogger())
	if err := uc.Restore(context.Background(), "sb-2", "home-snapshots/t/a/s/home.tar.zst"); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if keepAliveStarted != 1 || keepAliveStopped != 1 {
		t.Fatalf("keepAlive started=%d stopped=%d, want 1/1", keepAliveStarted, keepAliveStopped)
	}
	if len(rt.restored) != 1 || string(rt.restored[0]) != "TARBYTES" {
		t.Fatalf("restored = %v", rt.restored)
	}
	if len(rt.sandboxIDs) != 1 || rt.sandboxIDs[0] != "127.0.0.1" {
		t.Fatalf("sandboxIDs = %v", rt.sandboxIDs)
	}
}

// Mirrors TestRuntimeUnreachableMapsToSandboxNotFound for Restore: the
// sandbox can vanish (reaper, restart) between ready-wait and restore,
// and that must surface as 404 sandbox_not_found, not 500
// snapshot_restore_failed.
func TestRestoreUnreachableMapsToSandboxNotFound(t *testing.T) {
	store := newFakeOSS()
	store.objects["home-snapshots/t/a/s/home.tar.zst"] = []byte("TARBYTES")
	rt := &fakeRuntime{restoreErr: sandboxruntime.ErrUnreachable}
	uc := mustUsecase(t, snapshotConf(1<<20), store, rt)
	err := uc.Restore(context.Background(), "sb-2", "home-snapshots/t/a/s/home.tar.zst")
	if err == nil {
		t.Fatal("expected restore failure")
	}
	if !errors.Is(err, ErrSandboxNotFound("sb-2")) {
		t.Fatalf("err = %v, want a typed ErrSandboxNotFound", err)
	}
	ke := kratoserrors.FromError(err)
	if ke.Reason != reasonSandboxNotFound || ke.Code != 404 {
		t.Fatalf("reason = %q, code = %d, want %q/404", ke.Reason, ke.Code, reasonSandboxNotFound)
	}
	if strings.Contains(err.Error(), reasonSnapshotRestoreFailed) {
		t.Fatalf("err = %v, must not be wrapped as %s", err, reasonSnapshotRestoreFailed)
	}
}

type blockingRuntime struct {
	sandboxruntime.Client
	release chan struct{}
	started chan struct{}
}

func newMiniredisTracker(t *testing.T) (*InactivityTracker, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return NewInactivityTracker(rdb, time.Minute, testLogger()), mr
}

func newBlockingRuntime() *blockingRuntime {
	return &blockingRuntime{release: make(chan struct{}), started: make(chan struct{}, 1)}
}

// startBlockedSave launches a Save and returns once it is parked inside the
// runtime call, so the caller can observe mid-operation state.
func startBlockedSave(t *testing.T, uc *HomeSnapshotUsecase, rt *blockingRuntime, sandboxID string) chan error {
	t.Helper()
	ref := mustRef(t)
	done := make(chan error, 1)
	go func() {
		_, err := uc.Save(context.Background(), sandboxID, ref)
		done <- err
	}()
	<-rt.started
	return done
}

type blockedRefreshHook struct {
	started, canceled chan struct{}
	release           <-chan struct{}
	calls             atomic.Int32
}

func (*blockedRefreshHook) DialHook(next goredis.DialHook) goredis.DialHook { return next }

func (*blockedRefreshHook) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}

func (h *blockedRefreshHook) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		firstRefresh := cmd.Name() == "pexpire" && h.calls.Add(1) == 1
		err := next(ctx, cmd)
		if firstRefresh {
			close(h.started)
			<-ctx.Done()
			close(h.canceled)
			<-h.release
		}
		return err
	}
}

func TestKeepAliveRefreshesUntilTheOperationEnds(t *testing.T) {
	tracker, mr := newMiniredisTracker(t)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	key := redisKeyPrefix + "sb-1"
	if err := tracker.activate(ctx, "sb-1", "claim-1", time.Minute); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	hook := &blockedRefreshHook{started: make(chan struct{}), canceled: make(chan struct{}), release: release}
	tracker.rdb.AddHook(hook)
	mr.FastForward(30 * time.Second)
	const tick = 5 * time.Millisecond
	stop := tracker.KeepAlive(ctx, "sb-1", tick)
	defer func() {
		unblock()
		stop()
	}()
	select {
	case <-hook.started:
	case <-ctx.Done():
		t.Fatal("KeepAlive did not renew activity")
	}
	if got := mr.TTL(key); got != time.Minute {
		t.Fatalf("renewed TTL = %v, want %v", got, time.Minute)
	}

	stopped := make(chan struct{})
	go func() {
		stop()
		close(stopped)
	}()
	select {
	case <-hook.canceled:
	case <-ctx.Done():
		t.Fatal("stop did not cancel the in-flight refresh")
	}
	select {
	case <-stopped:
		t.Fatal("stop returned while a refresh was still in flight")
	case <-time.After(2 * tick):
	}
	unblock()
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("stop did not return after the refresh finished")
	}

	calls := hook.calls.Load()
	mr.FastForward(30 * time.Second)
	time.Sleep(4 * tick)
	if got := hook.calls.Load(); got != calls {
		t.Fatalf("KeepAlive called PExpire %d times after stop returned", got-calls)
	}
	if mr.TTL(key) != 30*time.Second {
		t.Fatal("KeepAlive refreshed the TTL after the operation finished")
	}
}

func (b *blockingRuntime) SaveSnapshot(_ context.Context, _ string) (*sandboxruntime.SaveSnapshotResult, error) {
	b.started <- struct{}{}
	<-b.release
	return &sandboxruntime.SaveSnapshotResult{Archive: []byte("x"), Bytes: 1, SHA256: "x"}, nil
}

func (b *blockingRuntime) RestoreSnapshot(_ context.Context, _ string, _ io.Reader) (*sandboxruntime.RestoreSnapshotResult, error) {
	b.started <- struct{}{}
	<-b.release
	return &sandboxruntime.RestoreSnapshotResult{Entries: 1, BytesWritten: 1}, nil
}

func assertBusy(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected the operation to be rejected")
	}
	ke := kratoserrors.FromError(err)
	if ke.Reason != reasonSnapshotBusy || ke.Code != 429 {
		t.Fatalf("reason = %q, code = %d, want %q/429", ke.Reason, ke.Code, reasonSnapshotBusy)
	}
}

func TestSaveRejectsWhenAtMaxConcurrent(t *testing.T) {
	rt := newBlockingRuntime()
	uc := mustUsecase(t, snapshotConfConcurrency(1<<20, 1), newFakeOSS(), rt)
	done := startBlockedSave(t, uc, rt, "sb-1")

	_, err := uc.Save(context.Background(), "sb-2", mustRef(t))
	assertBusy(t, err)
	if len(rt.started) != 0 {
		t.Fatal("the rejected op still reached the runtime")
	}

	close(rt.release)
	if err := <-done; err != nil {
		t.Fatalf("Save: %v", err)
	}
}

func TestRestoreSharesTheSaveConcurrencyBudget(t *testing.T) {
	rt := newBlockingRuntime()
	uc := mustUsecase(t, snapshotConfConcurrency(1<<20, 1), newFakeOSS(), rt)
	done := startBlockedSave(t, uc, rt, "sb-1")

	assertBusy(t, uc.Restore(context.Background(), "sb-2", "home-snapshots/t/a/s/home.tar.zst"))

	close(rt.release)
	if err := <-done; err != nil {
		t.Fatalf("Save: %v", err)
	}
}

func TestSlotIsReleasedWhenTheOperationEnds(t *testing.T) {
	rt := newBlockingRuntime()
	uc := mustUsecase(t, snapshotConfConcurrency(1<<20, 1), newFakeOSS(), rt)
	done := startBlockedSave(t, uc, rt, "sb-1")
	close(rt.release)
	if err := <-done; err != nil {
		t.Fatalf("Save: %v", err)
	}

	if _, err := uc.Save(context.Background(), "sb-2", mustRef(t)); err != nil {
		t.Fatalf("second Save after the slot freed: %v", err)
	}
}

func TestSaveReleasesTheSlotOnFailure(t *testing.T) {
	rt := &fakeRuntime{saveErr: errors.New("boom")}
	uc := mustUsecase(t, snapshotConfConcurrency(1<<20, 1), newFakeOSS(), rt)

	if _, err := uc.Save(context.Background(), "sb-1", mustRef(t)); err == nil {
		t.Fatal("expected the save to fail")
	}
	if _, err := uc.Save(context.Background(), "sb-2", mustRef(t)); err == nil {
		t.Fatal("expected the second save to fail too")
	} else {
		assertNotBusy(t, err)
	}
}

func assertNotBusy(t *testing.T, err error) {
	t.Helper()
	if kratoserrors.FromError(err).Reason == reasonSnapshotBusy {
		t.Fatalf("slot leaked after a failed operation: %v", err)
	}
}
