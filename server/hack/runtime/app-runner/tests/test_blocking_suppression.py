from __future__ import annotations

import socket
from collections.abc import Iterator
from datetime import datetime
from typing import Any, ClassVar, cast

import pytest
from graphon.enums import BuiltinNodeTypes, WorkflowNodeExecutionStatus
from graphon.graph_engine.graph_engine import GraphEngine
from graphon.graph_events import (
    GraphEngineEvent,
    GraphRunStartedEvent,
    GraphRunSucceededEvent,
    NodeRunStartedEvent,
    NodeRunSucceededEvent,
)
from graphon.model_runtime.entities.llm_entities import LLMUsage
from graphon.node_events import NodeRunResult

from dify_run_protocol import (
    DifyRunResponseContext,
    DifyRunResponseConverter,
    UnsupportedDifyRunEventError,
)
from frames import RunTaskRequest
from graphon_runner_server import GraphonRunnerServer
from protocol import OutboundQueue, recv_frame
from run_runtime import stream_run_events

NOW = datetime(2026, 8, 19, 9, 0, 0)

MINIMAL_WORKFLOW_DSL = """\
kind: app
app:
  name: blocking-suppression-test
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


class RuntimeState:
    outputs: ClassVar[dict[str, str]] = {"answer": "done"}
    llm_usage = LLMUsage.empty_usage()
    total_tokens = 3
    node_run_steps = 2


class RecordingOutbound:
    def __init__(self) -> None:
        self.events: list[dict[str, Any]] = []

    def send_event(self, frame: dict[str, Any]) -> None:
        self.events.append(frame)


class StubEngine:
    def __init__(self, events: list[GraphEngineEvent]) -> None:
        self._events = events

    def run(self) -> Iterator[GraphEngineEvent]:
        return iter(self._events)


class UnknownGraphonEvent(GraphEngineEvent):
    pass


def new_converter(response_mode: str) -> DifyRunResponseConverter:
    return DifyRunResponseConverter(
        DifyRunResponseContext(
            task_id="task-1",
            workflow_run_id="run-1",
            workflow_id="workflow-1",
            environment_id="environment-1",
            response_mode=response_mode,
            inputs={},
            system_inputs={
                "files": [],
                "user_id": "user-1",
                "app_id": "app-1",
                "workflow_id": "workflow-1",
                "workflow_run_id": "run-1",
            },
            user_id="user-1",
            request_started_at_unix_nano=1_000_000_000,
        ),
        now=lambda: NOW,
    )


def blocking_request() -> RunTaskRequest:
    return RunTaskRequest.from_frame(
        {
            "type": "run_task",
            "request_id": "request-1",
            "data": {"response_mode": "blocking"},
        }
    )


def one_node_run() -> list[GraphEngineEvent]:
    return [
        GraphRunStartedEvent(),
        NodeRunStartedEvent(
            id="node-run-1",
            node_id="llm",
            node_type=BuiltinNodeTypes.LLM,
            node_title="LLM",
            start_at=NOW,
        ),
        NodeRunSucceededEvent(
            id="node-run-1",
            node_id="llm",
            node_type=BuiltinNodeTypes.LLM,
            start_at=NOW,
            finished_at=NOW,
            node_run_result=NodeRunResult(
                status=WorkflowNodeExecutionStatus.SUCCEEDED,
                outputs={"text": "done"},
            ),
        ),
        GraphRunSucceededEvent(outputs={"answer": "done"}),
    ]


def run_blocking(
    events: list[GraphEngineEvent],
) -> tuple[DifyRunResponseConverter, RecordingOutbound, GraphEngineEvent | None]:
    converter = new_converter("blocking")
    outbound = RecordingOutbound()
    final_event = stream_run_events(
        blocking_request(),
        cast(GraphEngine, StubEngine(events)),
        converter,
        cast(OutboundQueue, outbound),
    )
    return converter, outbound, final_event


def test_a_blocking_run_sends_no_event() -> None:
    _, outbound, final_event = run_blocking(one_node_run())

    assert outbound.events == []
    assert isinstance(final_event, GraphRunSucceededEvent)


def test_a_blocking_run_still_accumulates_its_terminal_state() -> None:
    converter, _, final_event = run_blocking(one_node_run())
    assert final_event is not None

    terminal = converter.terminal_response(final_event, RuntimeState())

    assert terminal.outcome.created_at == int(NOW.timestamp())
    assert terminal.outcome.elapsed_time == 0.0
    assert terminal.outcome.total_steps == 2
    assert terminal.outcome.outputs == {"answer": "done"}


def test_a_blocking_run_still_fails_on_an_unknown_graphon_event() -> None:
    with pytest.raises(UnsupportedDifyRunEventError):
        run_blocking([GraphRunStartedEvent(), UnknownGraphonEvent()])


def run_task(
    server: GraphonRunnerServer,
    peer: socket.socket,
    *,
    request_id: str,
    response_mode: str,
) -> list[dict[str, Any]]:
    try:
        server.run_task(
            {
                "request_id": request_id,
                "data": {
                    "task_id": f"task-{request_id}",
                    "workflow_run_id": f"wr-{request_id}",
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
    finally:
        server.run_lane.release(request_id)
    frames = []
    while True:
        frame = recv_frame(peer)
        frames.append(frame)
        if frame["type"] in {"task_result", "task_error"}:
            return frames


def task_event_kinds(frames: list[dict[str, Any]]) -> list[str]:
    return [frame["data"]["kind"] for frame in frames if frame["type"] == "task_event"]


def test_a_blocking_run_reports_what_a_streaming_run_reports(tmp_path) -> None:
    dsl_file = tmp_path / "workflow.yaml"
    dsl_file.write_text(MINIMAL_WORKFLOW_DSL, encoding="utf-8")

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

        blocking = run_task(server, peer, request_id="run-b", response_mode="blocking")
        streaming = run_task(
            server, peer, request_id="run-s", response_mode="streaming"
        )
    finally:
        if server is not None:
            server.outbound.close()
            server.pump.close()
        peer.close()
        server_sock.close()

    assert task_event_kinds(blocking) == []
    assert "workflow_started" in task_event_kinds(streaming)
    assert "node_finished" in task_event_kinds(streaming)

    blocking_result = blocking[-1]
    streaming_result = streaming[-1]
    assert blocking_result["type"] == "task_result", blocking_result
    assert streaming_result["type"] == "task_result", streaming_result

    blocking_outcome = blocking_result["data"]["outcome"]
    streaming_outcome = streaming_result["data"]["outcome"]
    for field in ("status", "outputs", "error", "exceptions_count", "total_steps"):
        assert blocking_outcome[field] == streaming_outcome[field], field
    assert blocking_outcome["created_at"] > 0
    assert blocking_outcome["finished_at"] >= blocking_outcome["created_at"]
    assert blocking_outcome["elapsed_time"] >= 0

    blocking_payload = blocking_result["data"]["public_payload"]["data"]
    assert blocking_payload["outputs"] == streaming_outcome["outputs"]
    assert blocking_payload["total_steps"] == streaming_outcome["total_steps"]
    assert blocking_payload["created_at"] == blocking_outcome["created_at"]
    assert blocking_payload["elapsed_time"] == blocking_outcome["elapsed_time"]
