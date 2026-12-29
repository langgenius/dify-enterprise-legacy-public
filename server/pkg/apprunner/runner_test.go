package apprunner

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/app-runner-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
	"github.com/stretchr/testify/require"
)

func TestNewRunnerRequiresControlPlane(t *testing.T) {
	_, err := NewRunner(testRunnerConfig(t), testRunnerLogger(), nil)

	require.ErrorContains(t, err, "control plane client is required")
}

func requireRunError(t *testing.T, err error, code RunFailureCode) {
	t.Helper()
	var runErr *RunError
	require.ErrorAs(t, err, &runErr)
	require.Equal(t, code, runErr.Failure.Code)
}

func TestRunnerStopHonorsContextWhileRunSecretsRefreshInflight(t *testing.T) {
	runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), newFakeControlPlane())
	require.NoError(t, err)
	backgroundCtx, backgroundCancel := context.WithCancel(context.Background())
	runner.mu.Lock()
	runner.backgroundCtx = backgroundCtx
	runner.backgroundCancel = backgroundCancel
	runner.mu.Unlock()
	require.NoError(t, runner.workers.Start(backgroundCtx))

	_, _, err = runner.runSecrets.begin(context.Background(), enterpriseclient.AssignedRevisionRef{
		RevisionID: "revision-1",
	})
	require.NoError(t, err)

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer stopCancel()
	done := make(chan error, 1)
	go func() { done <- runner.Stop(stopCtx) }()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.DeadlineExceeded)
	case <-time.After(2 * time.Second):
		runner.runSecrets.done()
		t.Fatal("Stop did not honor its context deadline")
	}
	runner.runSecrets.done()
}

func testDeployment(generation int64, servingRevisionID, preparingRevisionID string) enterpriseclient.DeploymentAssignment {
	deployment := enterpriseclient.DeploymentAssignment{
		TenantID:          "11111111-1111-4111-8111-111111111111",
		AppID:             "22222222-2222-4222-8222-222222222222",
		EnvironmentID:     "33333333-3333-4333-8333-333333333333",
		DeploymentID:      "44444444-4444-4444-8444-444444444444",
		ControlGeneration: generation,
	}
	if servingRevisionID != "" {
		deployment.Serving = &enterpriseclient.RevisionAssignment{RevisionID: servingRevisionID, Generation: generation}
	}
	if preparingRevisionID != "" {
		deployment.Preparing = &enterpriseclient.RevisionAssignment{RevisionID: preparingRevisionID, Generation: generation}
	}
	return deployment
}

func assignedRevisionRef(
	assignment enterpriseclient.DeploymentAssignment,
	revisionID string,
	generation int64,
) enterpriseclient.AssignedRevisionRef {
	return enterpriseclient.AssignedRevisionRef{
		TenantID:      assignment.TenantID,
		AppID:         assignment.AppID,
		EnvironmentID: assignment.EnvironmentID,
		DeploymentID:  assignment.DeploymentID,
		RevisionID:    revisionID,
		Generation:    generation,
	}
}

func testWorkflowTarget(deployment enterpriseclient.DeploymentAssignment) WorkflowTarget {
	return WorkflowTarget{
		TenantID:         deployment.TenantID,
		AppID:            deployment.AppID,
		EnvironmentID:    deployment.EnvironmentID,
		DeploymentID:     deployment.DeploymentID,
		RevisionID:       deployment.Serving.RevisionID,
		Generation:       deployment.Serving.Generation,
		RequestExpiresAt: time.Now().UTC().Add(time.Minute),
	}
}

func testDebugYAML() string {
	return `app:
  name: test-app
kind: app
version: 0.6.0
dependencies: []
workflow:
  graph:
    edges:
      - source: start
        target: end
    nodes:
      - id: start
        data:
          type: start
      - id: end
        data:
          type: end
          outputs: []
`
}

func testRunnerConfig(t *testing.T) *conf.Server {
	t.Helper()

	root := t.TempDir()
	pythonBin, err := exec.LookPath("python3")
	require.NoError(t, err)
	scriptPath := filepath.Join(t.TempDir(), "fake_graphon_worker.py")
	require.NoError(t, os.WriteFile(scriptPath, []byte(fakeRunnerPythonWorkerScript), 0o644))
	return &conf.Server{
		RuntimeListenAddr: ":8080",
		DebugListenAddr:   ":8081",
		ControlPlane: &conf.Server_ControlPlane{
			GrpcEndpoint: "enterprise.dify.local:9000",
			JoinToken:    "join-token",
		},
		DslCache: &conf.Server_DSLCache{Dir: root + "/dsl"},
		PluginDaemon: &conf.Server_PluginDaemon{
			BaseUrl: "http://127.0.0.1:5002",
		},
		Runtime: &conf.Server_Runtime{
			MaxParallelLoads:     2,
			InflightRequestLimit: 8,
		},
		Advanced: &conf.Server_Advanced{
			Polling: &conf.Server_Advanced_Polling{ReconcileIntervalSec: 3600},
			Graphon: &conf.Server_Advanced_Graphon{
				PythonBin:        pythonBin,
				ScriptPath:       scriptPath,
				StartupTimeoutMs: 2000,
				CancelGraceMs:    5000,
				WorkerPoolSize:   1,
				SlimMode:         slimModeRemote,
			},
		},
	}
}

func TestNewRunnerAllowsGraphonScriptOverride(t *testing.T) {
	overridePath := filepath.Join(t.TempDir(), "override_graphon_worker.py")
	require.NoError(t, os.WriteFile(overridePath, []byte(fakeRunnerPythonWorkerScript), 0o644))
	t.Setenv(graphonRunnerScriptPathEnv, overridePath)

	runner, err := NewDebugRunner(testRunnerConfig(t), testRunnerLogger())
	require.NoError(t, err)
	require.NoError(t, runner.workers.Start(t.Context()))
	t.Cleanup(runner.workers.Stop)
}

func testRunnerLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

const fakeRunnerPythonWorkerScript = `
import argparse
import json
import os
import socket
import struct
import subprocess
import sys
import time


def recv_frame(conn):
    header = conn.recv(4)
    if not header:
        raise EOFError("socket closed")
    size = struct.unpack(">I", header)[0]
    payload = b""
    while len(payload) < size:
        chunk = conn.recv(size - len(payload))
        if not chunk:
            raise EOFError("socket closed")
        payload += chunk
    return json.loads(payload.decode("utf-8"))


def send_frame(conn, frame):
    payload = json.dumps(frame, separators=(",", ":")).encode("utf-8")
    conn.sendall(struct.pack(">I", len(payload)) + payload)


def write_control(conn, response):
    conn.sendall((json.dumps(response, separators=(",", ":")) + "\n").encode("utf-8"))


def run_fork_server(control_socket):
    children = {}
    sequence = 0
    try:
        os.unlink(control_socket)
    except FileNotFoundError:
        pass
    listener = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    listener.bind(control_socket)
    listener.listen(16)
    print("FORK_SERVER_READY", flush=True)
    while True:
        conn, _ = listener.accept()
        with conn:
            buffer = b""
            while True:
                chunk = conn.recv(65536)
                if not chunk:
                    break
                buffer += chunk
                while b"\n" in buffer:
                    line, buffer = buffer.split(b"\n", 1)
                    if not line.strip():
                        continue
                    request = json.loads(line)
                    command = request.get("cmd")
                    worker_id = int(request.get("worker_id"))
                    if command == "spawn":
                        process = subprocess.Popen(
                            [sys.executable, __file__, "--socket", request.get("socket"), "--worker-id", str(worker_id)],
                            stdout=subprocess.DEVNULL,
                            stderr=subprocess.DEVNULL,
                        )
                        sequence += 1
                        handle = str(os.getpid()) + "-" + str(sequence)
                        children[worker_id] = {"process": process, "handle": handle}
                        write_control(conn, {"ok": True, "pid": process.pid, "handle": handle})
                    elif command == "terminate":
                        record = children.pop(worker_id, None)
                        if record is not None and record["process"].poll() is None:
                            record["process"].kill()
                            record["process"].wait()
                        write_control(conn, {"ok": True, "status": "killed"})
                    else:
                        write_control(conn, {"ok": False, "error": "unknown cmd"})


def run_worker(socket_path, worker_id):
    conn = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    for _ in range(50):
        try:
            conn.connect(socket_path)
            break
        except OSError:
            time.sleep(0.02)
    while True:
        message = recv_frame(conn)
        frame_type = message.get("type")
        request_id = message.get("request_id", "")
        data = message.get("data") or {}
        if frame_type == "ping":
            send_frame(conn, {"type": "pong", "request_id": request_id})
            if os.environ.get("APPRUNNER_TEST_DIE_WORKER") == str(worker_id):
                time.sleep(0.05)
                os._exit(0)
        elif frame_type == "load_revision":
            if not data.get("source_version_id"):
                send_frame(conn, {
                    "type": "load_result",
                    "request_id": request_id,
                    "data": {
                        "success": False,
                        "error": {"kind": "internal", "message": "source_version_id is required"},
                    },
                })
                continue
            dsl_path = data.get("dsl_path", "")
            dsl_text = ""
            if dsl_path and os.path.exists(dsl_path):
                with open(dsl_path) as dsl_file:
                    dsl_text = dsl_file.read()
            if "app:" not in dsl_text:
                send_frame(conn, {
                    "type": "load_result",
                    "request_id": request_id,
                    "data": {
                        "success": False,
                        "error": {"kind": "revision_invalid", "message": "dsl app.name is required"},
                    },
                })
                continue
            pause_file = os.environ.get("APPRUNNER_TEST_LOAD_PAUSE_FILE")
            if pause_file:
                with open(pause_file + ".entered", "w"):
                    pass
                while not os.path.exists(pause_file):
                    time.sleep(0.01)
            send_frame(conn, {"type": "load_result", "request_id": request_id, "data": {"success": True}})
        elif frame_type == "unload_revision":
            send_frame(conn, {"type": "ack", "request_id": request_id})
        elif frame_type == "run_task":
            payload = data.get("payload") or {}
            pause_file = os.environ.get("APPRUNNER_TEST_RUN_PAUSE_FILE")
            if pause_file:
                with open(pause_file + ".entered", "w"):
                    pass
                while not os.path.exists(pause_file):
                    time.sleep(0.01)
            send_frame(conn, {
                "type": "task_result",
                "request_id": request_id,
                "data": {
                    "effective_inputs": {},
                    "public_payload": {
                        "task_id": data.get("task_id", ""),
                        "workflow_run_id": data.get("workflow_run_id", ""),
                        "data": {
                            "id": data.get("workflow_run_id", ""),
                            "workflow_id": data.get("workflow_id", ""),
                            "status": "succeeded",
                            "outputs": payload,
                            "error": None,
                            "elapsed_time": 0,
                            "total_tokens": 0,
                            "total_steps": 0,
                            "created_at": int(time.time()),
                            "finished_at": int(time.time()),
                        },
                    },
                    "outcome": {
                        "id": data.get("workflow_run_id", ""),
                        "workflow_id": data.get("workflow_id", ""),
                        "status": "succeeded",
                        "outputs": payload,
                        "error": None,
                        "elapsed_time": 0,
                        "total_tokens": 0,
                        "total_steps": 0,
                        "created_at": int(time.time()),
                        "finished_at": int(time.time()),
                    },
                },
            })


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--fork-server", action="store_true")
    parser.add_argument("--control-socket")
    parser.add_argument("--socket")
    parser.add_argument("--worker-id")
    args = parser.parse_args()
    if args.fork_server:
        run_fork_server(args.control_socket)
    else:
        run_worker(args.socket, args.worker_id)


if __name__ == "__main__":
    main()
`

func TestSSRFProxyFromConfigReadsTheRunnersOwnSection(t *testing.T) {
	require.False(t, ssrfProxyFromConfig(&conf.Server{}).Configured())

	proxy := ssrfProxyFromConfig(&conf.Server{SsrfProxy: &conf.Server_SsrfProxy{
		HttpUrl:  " http://ssrf-proxy:3128 ",
		HttpsUrl: "http://ssrf-proxy:3129",
	}})

	require.Equal(t, appdeploy.SSRFProxy{
		HTTPURL:  "http://ssrf-proxy:3128",
		HTTPSURL: "http://ssrf-proxy:3129",
	}, proxy)
	require.True(t, proxy.Configured())
}
