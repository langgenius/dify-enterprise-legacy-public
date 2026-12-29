from __future__ import annotations

import socket
from typing import Any

import graphon_runner_server
import run_runtime
from graphon_runner_server import GraphonRunnerServer
from protocol import recv_frame

MINIMAL_WORKFLOW_DSL = """\
kind: app
app:
  name: node-telemetry-gate-test
  mode: workflow
workflow:
  graph:
    nodes:
      - id: start
        data:
          type: start
          variables: []
      - id: end
        data:
          type: end
          outputs:
            - variable: z
              value_selector: ["sys", "user_id"]
    edges:
      - source: start
        target: end
"""


def _run_once(tmp_path, monkeypatch) -> tuple[list[dict[str, Any]], list[Any]]:
    dsl_file = tmp_path / "workflow.yaml"
    dsl_file.write_text(MINIMAL_WORKFLOW_DSL, encoding="utf-8")

    engines: list[Any] = []
    real_build_engine = run_runtime.build_engine

    def recording_build_engine(*args: Any, **kwargs: Any) -> Any:
        engine = real_build_engine(*args, **kwargs)
        engines.append(engine)
        return engine

    monkeypatch.setattr(run_runtime, "build_engine", recording_build_engine)

    server_sock, peer = socket.socketpair()
    server = None
    frames: list[dict[str, Any]] = []
    try:
        peer.settimeout(10.0)
        server = GraphonRunnerServer(server_sock)
        server.outbound.start()
        server.pump.start()
        server.load_revision(
            {
                "request_id": "load-1",
                "data": {
                    "revision_id": "rev-1",
                    "app_id": "app-1",
                    "app_name": "test app",
                    "workspace_name": "test workspace",
                    "source_version_id": "wf-1",
                    "source_version": "1",
                    "dsl_path": str(dsl_file),
                    "load_plan": {
                        "credential_slots": [],
                        "env_vars": [],
                        "secret_env_names": [],
                        "template_secret_env_names": [],
                    },
                },
            },
        )
        assert recv_frame(peer)["data"].get("success") is True

        server.run_task(
            {
                "request_id": "run-1",
                "data": {
                    "task_id": "task-1",
                    "workflow_run_id": "wr-1",
                    "workflow_id": "wf-1",
                    "revision_id": "rev-1",
                    "response_mode": "blocking",
                    "user_id": "user-123",
                    "user_from": "end-user",
                    "invoke_from": "web-app",
                    "content_enabled": True,
                    "payload": {"inputs": {}},
                    "run_secrets": {
                        "secret_env": {},
                        "template_secret_env": [],
                        "credentials": [],
                    },
                },
            },
        )
        while True:
            frame = recv_frame(peer)
            frames.append(frame)
            if frame["type"] in {"task_result", "task_error"}:
                break
    finally:
        if server is not None:
            server.outbound.close()
            server.pump.close()
        peer.close()
        server_sock.close()
    return frames, engines


def _layer_names(engines: list[Any]) -> list[str]:
    assert len(engines) == 1
    return [type(layer).__name__ for layer in engines[0]._layers]


def test_node_telemetry_enabled_by_default(tmp_path, monkeypatch) -> None:
    frames, engines = _run_once(tmp_path, monkeypatch)

    assert "TelemetryLayer" in _layer_names(engines)
    assert any(frame["type"] == "node_telemetry" for frame in frames)
    assert frames[-1]["type"] == "task_result"


def test_node_telemetry_off_skips_layer_and_frames(tmp_path, monkeypatch) -> None:
    monkeypatch.setattr(graphon_runner_server, "NODE_TELEMETRY_ENABLED", False)

    frames, engines = _run_once(tmp_path, monkeypatch)

    assert "TelemetryLayer" not in _layer_names(engines)
    assert not any(frame["type"] == "node_telemetry" for frame in frames)
    assert frames[-1]["type"] == "task_result"


def test_gate_is_frozen_at_import_and_only_off_disables(monkeypatch) -> None:
    monkeypatch.setenv("APPRUNNER_NODE_TELEMETRY", "off")

    assert graphon_runner_server.NODE_TELEMETRY_ENABLED is True
    assert graphon_runner_server.node_telemetry_enabled("off") is False
    assert graphon_runner_server.node_telemetry_enabled(" OFF ") is False
    assert graphon_runner_server.node_telemetry_enabled("") is True
    assert graphon_runner_server.node_telemetry_enabled("on") is True
