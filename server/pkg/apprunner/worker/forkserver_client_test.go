package worker

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type fakeForkServer struct {
	ln     net.Listener
	handle func(req map[string]any) map[string]any
}

func startFakeForkServer(t *testing.T, handle func(map[string]any) map[string]any) string {
	t.Helper()
	// Short temp path: macOS caps unix socket paths (sun_path) at ~104 chars and
	// t.TempDir() embeds the long test name, overflowing it.
	dir, err := os.MkdirTemp("", "fs")
	if err != nil {
		t.Fatalf("mkdtemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	ctrl := filepath.Join(dir, "c.sock")
	ln, err := net.Listen("unix", ctrl)
	if err != nil {
		t.Fatalf("listen control socket: %v", err)
	}
	f := &fakeForkServer{ln: ln, handle: handle}
	t.Cleanup(func() { _ = ln.Close() })
	go f.accept()
	return ctrl
}

func newForkServerClient(controlSocketPath string) (*forkServerClient, error) {
	return newForkServerClientWithRetry(context.Background(), controlSocketPath, time.Second)
}

func (f *fakeForkServer) accept() {
	conn, err := f.ln.Accept()
	if err != nil {
		return
	}
	defer conn.Close()
	r := bufio.NewReader(conn)
	enc := json.NewEncoder(conn)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		var req map[string]any
		if err := json.Unmarshal(line, &req); err != nil {
			return
		}
		if err := enc.Encode(f.handle(req)); err != nil {
			return
		}
	}
}

func TestForkServerClient_SpawnReturnsPID(t *testing.T) {
	ctrl := startFakeForkServer(t, func(req map[string]any) map[string]any {
		if req["cmd"] != "spawn" {
			return map[string]any{"ok": false, "error": "unexpected cmd"}
		}
		return map[string]any{"ok": true, "pid": 4242, "handle": "fs-1"}
	})

	c, err := newForkServerClient(ctrl)
	if err != nil {
		t.Fatalf("newForkServerClient: %v", err)
	}
	defer c.Close()

	pid, handle, err := c.Spawn(context.Background(), "/tmp/worker-7.sock", 7)
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if pid != 4242 {
		t.Fatalf("Spawn pid = %d, want 4242", pid)
	}
	if handle != "fs-1" {
		t.Fatalf("Spawn handle = %q, want fs-1", handle)
	}
}

func TestForkServerClient_SpawnPropagatesServerError(t *testing.T) {
	ctrl := startFakeForkServer(t, func(req map[string]any) map[string]any {
		return map[string]any{"ok": false, "error": "fork failed: ENOMEM"}
	})

	c, err := newForkServerClient(ctrl)
	if err != nil {
		t.Fatalf("newForkServerClient: %v", err)
	}
	defer c.Close()

	_, _, err = c.Spawn(context.Background(), "/tmp/worker-1.sock", 1)
	if err == nil {
		t.Fatal("Spawn err = nil, want server error propagated")
	}
}

func TestForkServerClient_ReturnsExpiredContextAfterControlLockWait(t *testing.T) {
	tests := map[string]func(context.Context, *forkServerClient) error{
		"spawn": func(ctx context.Context, c *forkServerClient) error {
			_, _, err := c.Spawn(ctx, "/tmp/worker-1.sock", 1)
			return err
		},
		"terminate": func(ctx context.Context, c *forkServerClient) error {
			return c.Terminate(ctx, 1, "handle-1")
		},
	}
	for name, call := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := startFakeForkServer(t, func(map[string]any) map[string]any {
				return map[string]any{"ok": true, "pid": 1, "handle": "handle-1"}
			})
			c, err := newForkServerClient(ctrl)
			if err != nil {
				t.Fatalf("newForkServerClient: %v", err)
			}
			defer c.Close()

			c.mu.Lock()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
			defer cancel()
			errCh := make(chan error, 1)
			go func() {
				errCh <- call(ctx, c)
			}()
			<-ctx.Done()
			c.mu.Unlock()

			select {
			case err := <-errCh:
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("call err = %v, want context deadline exceeded", err)
				}
			case <-time.After(time.Second):
				t.Fatal("call did not return after acquiring control lock")
			}
		})
	}
}

// The interleaving under test: Spawn#1 times out while the fork-server withholds
// its response; the response is only then written to conn1, which stays open; a
// second Spawn must therefore reach the server's second Accept rather than read
// conn1's stale line.
func TestForkServerClient_ReadTimeoutInvalidatesConn(t *testing.T) {
	dir, err := os.MkdirTemp("", "fs")
	if err != nil {
		t.Fatalf("mkdtemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	ctrl := filepath.Join(dir, "c.sock")
	ln, err := net.Listen("unix", ctrl)
	if err != nil {
		t.Fatalf("listen control socket: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	releaseStale := make(chan struct{})
	staleWriteDone := make(chan struct{})
	secondConnReq := make(chan map[string]any, 1)

	go func() {
		conn1, err := ln.Accept()
		if err != nil {
			return
		}
		line, err := bufio.NewReader(conn1).ReadBytes('\n')
		if err != nil {
			return
		}
		var req1 map[string]any
		_ = json.Unmarshal(line, &req1)
		if req1["cmd"] != "spawn" || req1["worker_id"] != float64(1) {
			return
		}

		<-releaseStale
		_, _ = conn1.Write([]byte(`{"ok":true,"pid":1111,"handle":"stale-1"}` + "\n"))
		close(staleWriteDone)

		conn2, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn2.Close()
		line2, err := bufio.NewReader(conn2).ReadBytes('\n')
		if err != nil {
			return
		}
		var req2 map[string]any
		_ = json.Unmarshal(line2, &req2)
		secondConnReq <- req2
		_ = json.NewEncoder(conn2).Encode(map[string]any{"ok": true, "pid": 2222, "handle": "fresh-2"})
	}()

	c, err := newForkServerClient(ctrl)
	if err != nil {
		t.Fatalf("newForkServerClient: %v", err)
	}
	defer c.Close()

	spawnCtx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, _, err := c.Spawn(spawnCtx, "/tmp/worker-1.sock", 1); err == nil {
		t.Fatal("Spawn#1 err = nil, want deadline error")
	}

	close(releaseStale)
	<-staleWriteDone

	pid, handle, err := c.Spawn(context.Background(), "/tmp/worker-2.sock", 2)
	if err != nil {
		t.Fatalf("Spawn#2: %v", err)
	}
	if pid != 2222 || handle != "fresh-2" {
		t.Fatalf("Spawn#2 = (%d, %q), want (2222, \"fresh-2\"): consumed Spawn#1's stale response instead of a fresh connection's own response", pid, handle)
	}

	select {
	case req2 := <-secondConnReq:
		if req2["worker_id"] != float64(2) {
			t.Fatalf("second conn worker_id = %v, want 2", req2["worker_id"])
		}
	case <-time.After(time.Second):
		t.Fatal("Spawn#2 did not dial a new connection to the fork-server")
	}
}

func TestForkServerClientRetryStops(t *testing.T) {
	dir, err := os.MkdirTemp("", "fs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	start := time.Now()
	_, err = newForkServerClientWithRetry(ctx, filepath.Join(dir, "missing.sock"), time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("newForkServerClientWithRetry err = %v, want context.Canceled", err)
	}
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("retry returned after %s, want prompt stop", elapsed)
	}
}

func TestForkWorkerAppliesSpawnDeadline(t *testing.T) {
	release := make(chan struct{})
	ctrl := startFakeForkServer(t, func(req map[string]any) map[string]any {
		if req["cmd"] == "spawn" {
			<-release
			return map[string]any{"ok": true, "pid": 4242, "handle": "fs-blocked"}
		}
		return map[string]any{"ok": false, "error": "unexpected cmd"}
	})
	c, err := newForkServerClient(ctrl)
	if err != nil {
		t.Fatalf("newForkServerClient: %v", err)
	}

	m := newPoolWithFactory(Config{
		WorkerPoolSize: 1,
		QueueSize:      1,
		StartupTimeout: 50 * time.Millisecond,
	}, newFakeWorkerFactory())
	errCh := make(chan error, 1)
	go func() {
		proc, err := m.forkWorker(context.Background(), c, 9)
		if proc != nil {
			proc.ipc.Stop()
		}
		errCh <- err
	}()

	select {
	case err := <-errCh:
		close(release)
		_ = c.Close()
		if err == nil {
			t.Fatal("forkWorker err = nil, want spawn deadline error")
		}
	case <-time.After(500 * time.Millisecond):
		close(release)
		_ = c.Close()
		select {
		case <-errCh:
		case <-time.After(time.Second):
		}
		t.Fatal("forkWorker did not bound fork-server Spawn")
	}
}

func TestForkServerClient_Terminate(t *testing.T) {
	got := make(chan map[string]any, 1)
	ctrl := startFakeForkServer(t, func(req map[string]any) map[string]any {
		got <- req
		return map[string]any{"ok": true}
	})

	c, err := newForkServerClient(ctrl)
	if err != nil {
		t.Fatalf("newForkServerClient: %v", err)
	}
	defer c.Close()

	if err := c.Terminate(context.Background(), 7, "fs-3"); err != nil {
		t.Fatalf("Terminate: %v", err)
	}
	request := <-got
	if request["cmd"] != "terminate" {
		t.Fatalf("cmd = %v, want terminate", request["cmd"])
	}
	if request["worker_id"] != float64(7) { // JSON numbers decode to float64
		t.Fatalf("worker_id = %v, want 7", request["worker_id"])
	}
	if request["handle"] != "fs-3" {
		t.Fatalf("handle = %v, want fs-3", request["handle"])
	}
}

func TestForkServerClient_TerminatePropagatesError(t *testing.T) {
	ctrl := startFakeForkServer(t, func(req map[string]any) map[string]any {
		return map[string]any{"ok": false, "error": "boom"}
	})

	c, err := newForkServerClient(ctrl)
	if err != nil {
		t.Fatalf("newForkServerClient: %v", err)
	}
	defer c.Close()

	if err := c.Terminate(context.Background(), 1, "fs-1"); err == nil {
		t.Fatal("Terminate err = nil, want server error propagated")
	}
}

func TestPythonWorker_StopForkedRoutesThroughTerminate(t *testing.T) {
	terminated := false
	p := &pythonProcess{
		id:     5,
		logger: slog.Default(),
		pid:    999999,
		terminate: func() error {
			terminated = true
			return nil
		},
	}

	p.Stop()

	if !terminated {
		t.Fatal("forked worker Stop did not route through the terminate closure")
	}
}
