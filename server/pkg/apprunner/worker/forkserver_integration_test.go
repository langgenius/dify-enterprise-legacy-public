//go:build !action

package worker

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const forkServerTestScript = `
import json, os, socket, struct, sys, time
sys.path.insert(0, %q)
from forkserver import run_fork_server

def _recv_frame(conn):
    header = b""
    while len(header) < 4:
        c = conn.recv(4 - len(header))
        if not c:
            raise EOFError
        header += c
    size = struct.unpack(">I", header)[0]
    payload = b""
    while len(payload) < size:
        c = conn.recv(size - len(payload))
        if not c:
            raise EOFError
        payload += c
    return json.loads(payload.decode())

def _send_frame(conn, frame):
    payload = json.dumps(frame).encode()
    conn.sendall(struct.pack(">I", len(payload)) + payload)

def child_entry(socket_path, worker_id):
    conn = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    for _ in range(100):
        try:
            conn.connect(socket_path)
            break
        except OSError:
            time.sleep(0.02)
    while True:
        try:
            msg = _recv_frame(conn)
        except Exception:
            return
        if msg.get("type") == "ping":
            _send_frame(conn, {"type": "pong", "request_id": msg.get("request_id", "")})

ctrl = sys.argv[sys.argv.index("--control-socket") + 1]
run_fork_server(ctrl, child_entry)
`

func TestSpawnForkServerStopsWhileWaitingReady(t *testing.T) {
	pythonBin, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}

	dir, err := os.MkdirTemp("", "fs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	scriptPath := filepath.Join(dir, "sleep.py")
	startedPath := filepath.Join(dir, "started")
	script := fmt.Sprintf("from pathlib import Path\nimport time\nPath(%q).touch()\ntime.sleep(60)\n", startedPath)
	if err := os.WriteFile(scriptPath, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	forks := newForkServer(forkServerConfig{
		PythonBin:      pythonBin,
		ScriptPath:     scriptPath,
		StartupTimeout: 5 * time.Second,
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	}, &wg)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		_, _, err := forks.spawn(ctx, dir)
		errCh <- err
	}()

	require.Eventually(t, func() bool {
		_, err := os.Stat(startedPath)
		return err == nil
	}, time.Second, time.Millisecond)
	cancel()

	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("spawnForkServer err = %v, want context.Canceled", err)
		}
	case <-time.After(500 * time.Millisecond):
		cancel()
		select {
		case <-errCh:
		case <-time.After(time.Second):
		}
		t.Fatal("spawnForkServer did not observe context cancellation while waiting for ready")
	}
}

func TestForkServerRollbackStartReapsUnsupervisedProcess(t *testing.T) {
	pythonBin, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "forkserver.py")
	script := `
import os
import socket
import sys

ctrl = sys.argv[sys.argv.index("--control-socket") + 1]
try:
    os.remove(ctrl)
except FileNotFoundError:
    pass
server = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
server.bind(ctrl)
server.listen()
print("FORK_SERVER_READY", flush=True)
while True:
    conn, _ = server.accept()
`
	if err := os.WriteFile(scriptPath, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	forks := newForkServer(forkServerConfig{
		PythonBin:      pythonBin,
		ScriptPath:     scriptPath,
		StartupTimeout: 5 * time.Second,
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	}, &wg)
	t.Cleanup(forks.rollbackStart)

	if err := forks.start(context.Background()); err != nil {
		t.Fatalf("start fork-server: %v", err)
	}
	forks.mu.RLock()
	cmd := forks.cmd
	runtimeDir := forks.dir
	forks.mu.RUnlock()

	forks.rollbackStart()

	if cmd == nil || cmd.ProcessState == nil {
		t.Fatal("rollbackStart did not wait for the fork-server process")
	}
	if forks.currentClient() != nil {
		t.Fatal("rollbackStart left the fork-server client published")
	}
	if _, err := os.Stat(runtimeDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fork-server runtime dir still exists: %v", err)
	}
}

func TestForkedWorkerFactory_ForksWorkingWorker(t *testing.T) {
	pythonBin, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	runtimeDir, err := filepath.Abs(filepath.Join("..", "..", "..", "hack", "runtime", "app-runner"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(runtimeDir, "forkserver.py")); err != nil {
		t.Fatalf("forkserver.py not found at %s: %v", runtimeDir, err)
	}

	// Short temp path: macOS caps unix socket paths at ~104 chars.
	dir, err := os.MkdirTemp("", "fs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	scriptPath := filepath.Join(dir, "fstest.py")
	if err := os.WriteFile(scriptPath, fmt.Appendf(nil, forkServerTestScript, runtimeDir), 0o644); err != nil {
		t.Fatal(err)
	}
	ctrl := filepath.Join(dir, "c.sock")

	cmd := exec.Command(pythonBin, scriptPath, "--control-socket", ctrl)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start fork-server: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	ready := make(chan struct{})
	go func() {
		s := bufio.NewScanner(stdout)
		for s.Scan() {
			if strings.Contains(s.Text(), "FORK_SERVER_READY") {
				close(ready)
				return
			}
		}
	}()
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("fork-server did not report ready")
	}

	client, err := newForkServerClientWithRetry(context.Background(), ctrl, 5*time.Second)
	if err != nil {
		t.Fatalf("connect fork-server: %v", err)
	}
	defer client.Close()

	cfg := Config{
		WorkerPoolSize: 1,
		QueueSize:      4,
		StartupTimeout: 10 * time.Second,
	}
	m := newPoolWithFactory(cfg, newFakeWorkerFactory())
	const workerID = 3

	proc, err := m.forkWorker(context.Background(), client, workerID)
	if err != nil {
		t.Fatalf("forkWorker: %v", err)
	}
	python, ok := proc.ipc.(*pythonProcess)
	if !ok {
		t.Fatalf("forked worker ipc = %T, want *pythonProcess", proc.ipc)
	}
	if python.pid <= 0 {
		t.Fatalf("forked worker pid = %d, want > 0", python.pid)
	}
	if python.terminate == nil {
		t.Fatal("forked worker should carry a termination function")
	}
	if proc.handle == "" {
		t.Fatal("forked worker should carry a fork-server handle")
	}

	proc.ipc.Stop()
	if err := client.Terminate(context.Background(), workerID, proc.handle); err != nil {
		t.Fatalf("idempotent terminate after Stop: %v", err)
	}
}
