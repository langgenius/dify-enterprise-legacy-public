from __future__ import annotations

import socket
from collections.abc import Iterator, Sequence
from typing import Any

import pytest
from graphon.graph_events import (
    GraphEngineEvent,
    GraphRunFailedEvent,
    GraphRunStartedEvent,
)

import run_runtime
from graphon_runner_server import GraphonRunnerServer
from protocol import recv_frame

WORKFLOW_DSL = """\
kind: app
app:
  name: failure-contract-test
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

TERMINAL_TYPES = {"task_result", "task_error"}


def stub_engine_run(
    monkeypatch: pytest.MonkeyPatch,
    events: Sequence[GraphEngineEvent],
    error: Exception,
) -> None:
    real_build_engine = run_runtime.build_engine

    def build_engine(*args: Any, **kwargs: Any) -> Any:
        engine = real_build_engine(*args, **kwargs)

        def run() -> Iterator[GraphEngineEvent]:
            yield from events
            raise error

        monkeypatch.setattr(engine, "run", run)
        return engine

    monkeypatch.setattr(run_runtime, "build_engine", build_engine)


def run_and_drain_terminal(
    tmp_path: Any,
    monkeypatch: pytest.MonkeyPatch,
    response_mode: str,
    events: Sequence[GraphEngineEvent],
    error: Exception,
) -> dict[str, Any]:
    dsl_file = tmp_path / "workflow.yaml"
    dsl_file.write_text(WORKFLOW_DSL, encoding="utf-8")

    server_sock, peer = socket.socketpair()
    server = None
    try:
        peer.settimeout(10.0)
        server = GraphonRunnerServer(server_sock)
        server.outbound.start()
        server.pump.start()

        server.load_revision(
            {
                "request_id": "load-1",
                "data": {
                    "revision_id": "inst-1",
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
        load_result = recv_frame(peer)
        assert load_result["data"].get("success") is True, load_result

        stub_engine_run(monkeypatch, events, error)
        server.run_task(
            {
                "request_id": "run-1",
                "data": {
                    "task_id": "task-1",
                    "workflow_run_id": "wr-1",
                    "workflow_id": "wf-1",
                    "revision_id": "inst-1",
                    "response_mode": response_mode,
                    "user_id": "user-123",
                    "user_from": "end-user",
                    "invoke_from": "web-app",
                    "payload": {"inputs": {}},
                    "run_secrets": {
                        "secret_env": {},
                        "template_secret_env": [],
                        "credentials": [],
                    },
                },
            },
        )

        frame = recv_frame(peer)
        while frame["type"] not in TERMINAL_TYPES:
            assert frame["type"] in {"task_event", "node_telemetry"}, frame
            frame = recv_frame(peer)
        return frame
    finally:
        if server is not None:
            server.outbound.close()
            server.pump.close()
        peer.close()
        server_sock.close()


@pytest.mark.parametrize("response_mode", ["blocking", "streaming"])
def test_failed_event_before_reraise_becomes_a_failed_terminal(
    tmp_path, monkeypatch, response_mode: str
) -> None:
    frame = run_and_drain_terminal(
        tmp_path,
        monkeypatch,
        response_mode,
        [
            GraphRunStartedEvent(),
            GraphRunFailedEvent(error="llm node ran out of quota", exceptions_count=2),
        ],
        RuntimeError("llm node ran out of quota"),
    )

    assert frame["type"] == "task_result", frame
    outcome = frame["data"]["outcome"]
    assert outcome["status"] == "failed", frame
    assert outcome["error"] == "llm node ran out of quota", frame
    assert outcome["exceptions_count"] == 2, frame
    assert (
        frame["data"]["public_payload"]["data"]["error"] == "llm node ran out of quota"
    ), frame


@pytest.mark.parametrize("response_mode", ["blocking", "streaming"])
def test_exception_without_a_failed_event_reports_the_type_only(
    tmp_path, monkeypatch, response_mode: str
) -> None:
    frame = run_and_drain_terminal(
        tmp_path,
        monkeypatch,
        response_mode,
        [GraphRunStartedEvent()],
        RuntimeError("worker pool exploded"),
    )

    assert frame["type"] == "task_error", frame
    assert frame["data"]["error"] == {
        "code": "workflow_execute_failed",
        "message": "workflow execution failed: RuntimeError",
    }, frame
    assert "worker pool exploded" not in str(frame), frame


if __name__ == "__main__":
    raise SystemExit(pytest.main([__file__, "-q"]))
