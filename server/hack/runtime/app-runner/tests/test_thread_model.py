from __future__ import annotations

import logging
import socket
import struct
import threading
import time
from types import SimpleNamespace
from typing import Any, cast

import pytest
from graphon.dsl import DslImportPlan
from graphon.graph_engine.entities.commands import GraphEngineCommand
from graphon.graph_events.graph import (
    GraphRunAbortedEvent,
    GraphRunStartedEvent,
    GraphRunSucceededEvent,
)
from graphon.model_runtime.entities.llm_entities import LLMUsage
from graphon.runtime import VariablePool

import graphon_runner_server
import protocol
import run_runtime
import telemetry_transport
from frames import LoadedRevision
from graphon_runner_server import GraphonRunnerServer
from protocol import (
    MAX_FRAME_BYTES,
    OutboundQueue,
    json_dumps,
    pack_frame,
    recv_exact,
    recv_frame,
)
from run_secrets import parse_load_plan
from telemetry_transport import (
    DEPTH_EXCEEDED,
    TelemetryPump,
    _truncate_content,
)


def _drain_one(peer: socket.socket) -> dict:
    return recv_frame(peer)


def test_recv_exact_reassembles_split_frame() -> None:
    server_sock, peer = socket.socketpair()
    try:
        payload = b"hello-world-frame"
        sender = threading.Thread(
            target=lambda: _chunked_send(peer, payload),
        )
        sender.start()
        got = recv_exact(server_sock, len(payload))
        sender.join()
        assert got == payload
    finally:
        server_sock.close()
        peer.close()


def _chunked_send(sock: socket.socket, payload: bytes) -> None:
    for byte in payload:
        sock.sendall(bytes([byte]))
        time.sleep(0.001)


def test_serve_exits_when_the_inbound_stream_desynchronizes(monkeypatch) -> None:
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    exit_codes: list[int] = []

    def fake_exit(code: int) -> None:
        exit_codes.append(code)
        raise SystemExit(code)

    monkeypatch.setattr(
        graphon_runner_server,
        "os",
        SimpleNamespace(_exit=fake_exit),
    )
    try:
        peer.sendall(struct.pack(">I", MAX_FRAME_BYTES + 1))
        with pytest.raises(SystemExit):
            server.serve()
        assert exit_codes == [1]
    finally:
        server.outbound.close()
        server.pump.close()
        server_sock.close()
        peer.close()


def test_serve_exits_on_unknown_frame_type(monkeypatch) -> None:
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    exit_codes: list[int] = []

    def fake_exit(code: int) -> None:
        exit_codes.append(code)
        raise SystemExit(code)

    monkeypatch.setattr(graphon_runner_server, "os", SimpleNamespace(_exit=fake_exit))
    try:
        peer.sendall(pack_frame({"type": "not_a_real_type", "request_id": "r1"}))
        with pytest.raises(SystemExit):
            server.serve()
        assert exit_codes == [1]
    finally:
        server.outbound.close()
        server.pump.close()
        server_sock.close()
        peer.close()


def test_serve_exits_when_request_id_is_missing(monkeypatch) -> None:
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    exit_codes: list[int] = []

    def fake_exit(code: int) -> None:
        exit_codes.append(code)
        raise SystemExit(code)

    monkeypatch.setattr(graphon_runner_server, "os", SimpleNamespace(_exit=fake_exit))
    try:
        peer.sendall(pack_frame({"type": "ping"}))
        with pytest.raises(SystemExit):
            server.serve()
        assert exit_codes == [1]
    finally:
        server.outbound.close()
        server.pump.close()
        server_sock.close()
        peer.close()


def test_recv_frame_roundtrip_envelope() -> None:
    server_sock, peer = socket.socketpair()
    try:
        peer.sendall(pack_frame({"type": "ping", "request_id": "r1"}))
        frame = recv_frame(server_sock)
        assert frame == {"type": "ping", "request_id": "r1"}
    finally:
        server_sock.close()
        peer.close()


def test_outbound_control_overtakes_run_fifo() -> None:
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock)
    try:
        out.send_telemetry({"type": "node_telemetry", "request_id": "r", "data": {}})
        out.send_event(
            {"type": "task_event", "request_id": "r", "data": {"event": "e"}}
        )
        out.send_control({"type": "pong", "request_id": "r"})
        out.start()

        types = [_drain_one(peer)["type"] for _ in range(3)]
        assert types == ["pong", "node_telemetry", "task_event"]
    finally:
        out.close()
        server_sock.close()
        peer.close()


def test_outbound_telemetry_drops_when_full() -> None:
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock, maxsize=4)
    try:
        for _ in range(10):
            out.send_telemetry(
                {"type": "node_telemetry", "request_id": "r", "data": {}}
            )
        assert out.dropped_telemetry == 6
    finally:
        server_sock.close()
        peer.close()


def test_outbound_essential_never_dropped() -> None:
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock, maxsize=2)
    try:
        for i in range(20):
            out.send_terminal({"type": "task_result", "request_id": f"r{i}"})
        out.start()
        received = set()
        received.update(recv_frame(peer)["request_id"] for _ in range(20))
        assert received == {f"r{i}" for i in range(20)}
    finally:
        out.close()
        server_sock.close()
        peer.close()


def test_outbound_optional_byte_cap_does_not_limit_events() -> None:
    frame = {
        "type": "task_event",
        "request_id": "r",
        "data": {"event": "e", "payload": "x" * 400},
    }
    frame_size = len(pack_frame(frame))
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock, maxsize=1000, optional_bytes_cap=frame_size + 1)
    try:
        for _ in range(3):
            out.send_event(frame)
        assert out._run_frames.qsize() == 3
        out.start()
        peer.settimeout(2.0)
        frames = [recv_frame(peer) for _ in range(3)]
        assert [received["data"]["event"] for received in frames] == ["e"] * 3
    finally:
        out.close()
        server_sock.close()
        peer.close()


def test_outbound_optional_byte_cap_drops_oversized_telemetry() -> None:
    frame = {"type": "node_telemetry", "data": {"payload": "x" * 400}}
    frame_size = len(pack_frame(frame))
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock, maxsize=1000, optional_bytes_cap=frame_size + 1)
    try:
        for _ in range(3):
            out.send_telemetry(frame)
        assert out.dropped_telemetry == 2
        assert out._run_frames.qsize() == 1
    finally:
        server_sock.close()
        peer.close()


def test_outbound_byte_cap_does_not_limit_control_or_terminal_frames() -> None:
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock, optional_bytes_cap=1)
    try:
        out.start()
        out.send_control({"type": "pong", "request_id": "r1"})
        out.send_terminal({"type": "task_result", "request_id": "r2"})
        peer.settimeout(2.0)
        types = {recv_frame(peer)["type"] for _ in range(2)}
        assert types == {"pong", "task_result"}
    finally:
        out.close()
        server_sock.close()
        peer.close()


def test_outbound_events_do_not_use_optional_capacity() -> None:
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock, maxsize=1)
    try:
        out.send_event(
            {"type": "task_event", "request_id": "r", "data": {"event": "e"}}
        )
        out.send_event(
            {"type": "task_event", "request_id": "r", "data": {"event": "e"}}
        )
        assert out._run_frames.qsize() == 2
        assert out._optional_bytes == 0
    finally:
        server_sock.close()
        peer.close()


def test_outbound_telemetry_bytes_accounting_returns_to_zero_after_drain() -> None:
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock, maxsize=100)
    try:
        for i in range(5):
            out.send_telemetry(
                {
                    "type": "node_telemetry",
                    "request_id": "r",
                    "data": {"i": i},
                },
            )
        assert out._optional_bytes > 0
        out.start()
        peer.settimeout(2.0)
        for _ in range(5):
            recv_frame(peer)
        deadline = time.monotonic() + 1.0
        while out._optional_bytes != 0 and time.monotonic() < deadline:
            time.sleep(0.01)
        assert out._optional_bytes == 0
    finally:
        out.close()
        server_sock.close()
        peer.close()


def _oversized_task_result(
    request_id: str = "req-1", workflow_run_id: str = "wr-1"
) -> dict:
    filler = "x" * (protocol.MAX_FRAME_BYTES + 1)
    outcome = {
        "id": workflow_run_id,
        "workflow_id": "wf-1",
        "status": "succeeded",
        "outputs": {"result": filler},
        "error": None,
        "elapsed_time": 1.0,
        "total_tokens": 0,
        "total_steps": 1,
        "created_at": 0,
        "finished_at": 1,
    }
    return {
        "type": "task_result",
        "request_id": request_id,
        "data": {"public_payload": {"outputs": {"result": filler}}, "outcome": outcome},
    }


def test_oversized_task_result_demoted_to_task_error(monkeypatch) -> None:
    monkeypatch.setattr(protocol, "MAX_FRAME_BYTES", 4096)
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock)
    try:
        out.start()
        out.send_terminal(_oversized_task_result("req-x", "wr-x"))

        peer.settimeout(2.0)
        frame = recv_frame(peer)
        assert frame["type"] == "task_error"
        assert frame["request_id"] == "req-x"
        assert frame["data"] == {
            "error": {
                "code": "result_too_large",
                "message": (
                    f"task_result frame exceeds {protocol.MAX_FRAME_BYTES} byte limit"
                ),
            }
        }
        assert len(json_dumps(frame)) < protocol.MAX_FRAME_BYTES
    finally:
        out.close()
        server_sock.close()
        peer.close()


def test_oversized_task_result_does_not_break_subsequent_frames(monkeypatch) -> None:
    monkeypatch.setattr(protocol, "MAX_FRAME_BYTES", 4096)
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock)
    try:
        out.start()
        out.send_terminal(_oversized_task_result())
        out.send_control({"type": "pong", "request_id": "req-2"})

        peer.settimeout(2.0)
        first = recv_frame(peer)
        second = recv_frame(peer)
        assert first == {"type": "pong", "request_id": "req-2"}
        assert second["type"] == "task_error"
    finally:
        out.close()
        server_sock.close()
        peer.close()


def test_oversized_control_without_trimmable_error_is_dropped(monkeypatch) -> None:
    monkeypatch.setattr(protocol, "MAX_FRAME_BYTES", 4096)
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock)
    try:
        out.start()
        oversized = {
            "type": "load_result",
            "request_id": "req-oversized",
            "data": {"success": True, "padding": "z" * (protocol.MAX_FRAME_BYTES + 1)},
        }
        out.send_control(oversized)
        out.send_control({"type": "pong", "request_id": "req-after"})

        peer.settimeout(2.0)
        frame = recv_frame(peer)
        assert frame == {"type": "pong", "request_id": "req-after"}
    finally:
        out.close()
        server_sock.close()
        peer.close()


def test_oversized_load_error_truncated_not_dropped(monkeypatch) -> None:
    monkeypatch.setattr(protocol, "MAX_FRAME_BYTES", 4096)
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock)
    try:
        out.start()
        oversized = {
            "type": "load_result",
            "request_id": "req-load-err",
            "data": {
                "success": False,
                "error": {
                    "kind": "internal",
                    "message": "boom " * (protocol.MAX_FRAME_BYTES // 2),
                },
            },
        }
        out.send_control(oversized)

        peer.settimeout(2.0)
        frame = recv_frame(peer)
        assert frame["type"] == "load_result"
        assert frame["request_id"] == "req-load-err"
        assert frame["data"]["success"] is False
        assert frame["data"]["error"]["kind"] == "internal"
        assert frame["data"]["error"]["message"].endswith(" [truncated]")
        assert len(json_dumps(frame)) <= protocol.MAX_FRAME_BYTES
    finally:
        out.close()
        server_sock.close()
        peer.close()


def test_oversized_load_error_truncation_does_not_break_following_frames(
    monkeypatch,
) -> None:
    monkeypatch.setattr(protocol, "MAX_FRAME_BYTES", 4096)
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock)
    try:
        out.start()
        out.send_control(
            {
                "type": "load_result",
                "request_id": "req-load-err",
                "data": {
                    "success": False,
                    "error": {
                        "kind": "internal",
                        "message": "x" * (protocol.MAX_FRAME_BYTES + 1),
                    },
                },
            }
        )
        out.send_control({"type": "pong", "request_id": "req-after"})

        peer.settimeout(2.0)
        first = recv_frame(peer)
        second = recv_frame(peer)
        assert first["type"] == "load_result"
        assert first["data"]["success"] is False
        assert second == {"type": "pong", "request_id": "req-after"}
    finally:
        out.close()
        server_sock.close()
        peer.close()


def test_truncate_content_caps_large_field(monkeypatch) -> None:
    monkeypatch.setattr(telemetry_transport, "TELEMETRY_CONTENT_FIELD_MAX_BYTES", 1024)
    big = "x" * (telemetry_transport.TELEMETRY_CONTENT_FIELD_MAX_BYTES * 2)
    frame: dict[str, Any] = {"content": {"prompts": big, "completion": "short"}}
    _truncate_content(frame)
    content = frame["content"]
    assert isinstance(content, dict)
    prompts = content["prompts"]
    assert isinstance(prompts, dict)
    assert prompts["truncated"] is True
    assert (
        len(prompts["preview"]) <= telemetry_transport.TELEMETRY_CONTENT_FIELD_MAX_BYTES
    )
    assert content["completion"] == "short"


def test_pump_drops_when_queue_full() -> None:
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock)
    pump = TelemetryPump(out, maxsize=4)
    try:
        for _ in range(10):
            pump.submit("r", {"type": "node_telemetry"})
        assert pump.dropped == 6
    finally:
        server_sock.close()
        peer.close()


def test_pump_forwards_the_record_and_truncates_content(monkeypatch) -> None:
    monkeypatch.setattr(telemetry_transport, "TELEMETRY_CONTENT_FIELD_MAX_BYTES", 1024)
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock)
    pump = TelemetryPump(out)
    try:
        out.start()
        pump.start()
        big = "y" * (telemetry_transport.TELEMETRY_CONTENT_FIELD_MAX_BYTES * 2)
        pump.submit(
            "req-1",
            {"type": "node_telemetry", "node_id": "n1", "content": {"outputs": big}},
        )
        frame = recv_frame(peer)
        assert frame["type"] == "node_telemetry"
        assert frame["request_id"] == "req-1"
        assert frame["data"]["node_id"] == "n1"
        assert frame["data"]["content"]["outputs"]["truncated"] is True
    finally:
        pump.close()
        out.close()
        server_sock.close()
        peer.close()


def test_pump_flush_barrier_drains_before_release() -> None:
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock)
    pump = TelemetryPump(out)
    try:
        out.start()
        pump.start()
        for i in range(5):
            pump.submit("r", {"type": "node_telemetry", "seq": i})
        pump.flush_barrier()
        peer.settimeout(0.5)
        seqs = [recv_frame(peer)["data"]["seq"] for _ in range(5)]
        assert seqs == [0, 1, 2, 3, 4]
    finally:
        pump.close()
        out.close()
        server_sock.close()
        peer.close()


class _RaisingModelDump:
    def model_dump(self, *args, **kwargs):
        raise RuntimeError("model_dump blew up")


class _MutatingDict(dict):
    def items(self):
        for key, value in super().items():
            self[f"{key}-grown"] = 1
            yield key, value


def _circular_content_frame() -> dict:
    circular: list = []
    circular.append(circular)
    return {"type": "node_telemetry", "node_id": "n3", "content": {"prompts": circular}}


_POISON_FRAMES = {
    "model_dump_raises": {
        "type": "node_telemetry",
        "node_id": "n1",
        "bad": _RaisingModelDump(),
    },
    "mutated_mid_walk": {
        "type": "node_telemetry",
        "node_id": "n2",
        "x": _MutatingDict({"a": 1, "b": 2}),
    },
}


def test_pump_delivers_circular_content_truncated_rather_than_dropping_it() -> None:
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock)
    pump = TelemetryPump(out)
    try:
        out.start()
        pump.start()
        pump.submit("req-1", _circular_content_frame())

        peer.settimeout(2.0)
        frame = recv_frame(peer)
        assert frame["data"]["node_id"] == "n3"
        assert pump.poisoned == 0
        assert DEPTH_EXCEEDED in json_dumps(frame).decode()
    finally:
        pump.close()
        out.close()
        server_sock.close()
        peer.close()


@pytest.mark.parametrize("name", sorted(_POISON_FRAMES))
def test_pump_poison_frame_dropped_then_pump_survives(name: str) -> None:
    poison = _POISON_FRAMES[name]
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock)
    pump = TelemetryPump(out)
    try:
        out.start()
        pump.start()
        pump.submit("req-1", poison)
        pump.submit(
            "req-1",
            {"type": "node_telemetry", "node_id": "good", "seq": 7},
        )
        peer.settimeout(2.0)
        frame = recv_frame(peer)
        assert frame["data"]["node_id"] == "good"
        assert frame["data"]["seq"] == 7
        assert pump.poisoned == 1
    finally:
        pump.close()
        out.close()
        server_sock.close()
        peer.close()


def test_pump_poison_frame_does_not_starve_flush_barrier() -> None:
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock)
    pump = TelemetryPump(out)
    try:
        out.start()
        pump.start()
        pump.submit(
            "req-1",
            _POISON_FRAMES["model_dump_raises"],
        )
        start = time.monotonic()
        pump.flush_barrier()
        elapsed = time.monotonic() - start
        assert elapsed < 1.0
        assert pump.poisoned == 1
    finally:
        pump.close()
        out.close()
        server_sock.close()
        peer.close()


def test_pump_poison_log_is_rate_limited(monkeypatch) -> None:
    monkeypatch.setattr("telemetry_transport.TELEMETRY_POISON_LOG_INTERVAL_SEC", 60.0)
    calls: list[tuple] = []
    monkeypatch.setattr(
        "telemetry_transport._log.exception",
        lambda *args, **kwargs: calls.append(args),
    )
    server_sock, peer = socket.socketpair()
    out = OutboundQueue(server_sock)
    pump = TelemetryPump(out)
    try:
        out.start()
        pump.start()
        for _ in range(20):
            pump.submit(
                "req-1",
                {"type": "node_telemetry", "node_id": "n", "bad": _RaisingModelDump()},
            )
        pump.flush_barrier()
        assert pump.poisoned == 20
        assert len(calls) == 1
    finally:
        pump.close()
        out.close()
        server_sock.close()
        peer.close()


class _RecordingChannel:
    def __init__(self) -> None:
        self.commands: list[GraphEngineCommand] = []

    def fetch_commands(self) -> list[GraphEngineCommand]:
        commands = self.commands.copy()
        self.commands.clear()
        return commands

    def send_command(self, command: GraphEngineCommand) -> None:
        self.commands.append(command)


def test_cancel_parks_only_for_accepted_runs() -> None:
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    try:
        server._handle_cancel("does-not-exist")
        assert server.run_lane.snapshot() == (None, None, False, None)

        assert server.run_lane.accept("queued-run")
        server._handle_cancel("queued-run")
        assert server.run_lane.snapshot() == (
            None,
            "queued-run",
            False,
            "queued-run",
        )
    finally:
        server_sock.close()
        peer.close()


def test_cancel_injects_abort_into_registered_channel() -> None:
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    channel = _RecordingChannel()
    try:
        assert server.run_lane.accept("req-1")
        assert server.run_lane.register("req-1", channel) is False
        server._handle_cancel("req-1")
        assert len(channel.commands) == 1
        assert channel.commands[0].command_type == "abort"
    finally:
        server_sock.close()
        peer.close()


def test_run_lane_registers_direct_execution_when_idle() -> None:
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    channel = _RecordingChannel()
    try:
        assert server.run_lane.register("req-1", channel) is False
        assert server.run_lane.snapshot() == ("req-1", None, True, None)
    finally:
        server_sock.close()
        peer.close()


def test_cancel_after_run_deregistered_does_not_reach_channel() -> None:
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    channel = _RecordingChannel()
    try:
        assert server.run_lane.accept("req-1")
        assert server.run_lane.register("req-1", channel) is False
        server.run_lane.release("req-1")
        server._handle_cancel("req-1")
        assert channel.commands == []
    finally:
        server_sock.close()
        peer.close()


class _AbortAwareEngine:
    def __init__(self, command_channel: _RecordingChannel) -> None:
        self.command_channel = command_channel
        self.graph_runtime_state = SimpleNamespace(
            variable_pool=VariablePool(),
            outputs={},
            total_tokens=0,
            llm_usage=LLMUsage.empty_usage(),
            node_run_steps=1,
        )

    def layer(self, _layer) -> None:
        return None

    def run(self):
        yield GraphRunStartedEvent()
        aborted = any(
            command.command_type == "abort" for command in self.command_channel.commands
        )
        if aborted:
            yield GraphRunAbortedEvent(outputs={}, reason="cancelled by client")
        else:
            yield GraphRunSucceededEvent(outputs={})


def test_cancel_before_registration_parks_then_aborts_run(monkeypatch) -> None:
    server_sock, peer = socket.socketpair()
    server = None
    try:
        peer.settimeout(2.0)
        server = GraphonRunnerServer(server_sock)
        server.outbound.start()
        server.pump.start()

        monkeypatch.setattr(run_runtime, "InMemoryChannel", _RecordingChannel)
        engines: list[_AbortAwareEngine] = []

        def fake_build_engine(*_args, command_channel, **_kwargs):
            engine = _AbortAwareEngine(command_channel)
            engines.append(engine)
            return engine

        monkeypatch.setattr(run_runtime, "build_engine", fake_build_engine)

        server.revisions.load(
            "inst-1",
            LoadedRevision(
                app_id="app-1",
                app_name="App One",
                environment_id="env-1",
                tenant_id="tenant-1",
                workspace_name="Workspace One",
                source_version_id="sv-1",
                source_version="1.0.0",
                deployment_id="dep-1",
                plan=cast(DslImportPlan, None),
                load_plan=parse_load_plan(
                    {
                        "credential_slots": [],
                        "env_vars": [],
                        "secret_env_names": [],
                        "template_secret_env_names": [],
                    },
                ),
            ),
        )

        assert server.run_lane.accept("run-1")
        server._handle_cancel("run-1")
        assert server.run_lane.snapshot() == (None, "run-1", False, "run-1")

        server.run_task(
            {
                "request_id": "run-1",
                "data": {
                    "task_id": "task-1",
                    "workflow_run_id": "wr-1",
                    "workflow_id": "wf-1",
                    "revision_id": "inst-1",
                    "response_mode": "blocking",
                    "payload": {"inputs": {}},
                    "run_secrets": {
                        "secret_env": {},
                        "template_secret_env": [],
                        "credentials": [],
                    },
                },
            },
        )

        [engine] = engines
        commands = engine.command_channel.commands
        assert [command.command_type for command in commands] == ["abort"]

        frame = recv_frame(peer)
        while frame["type"] not in {"task_result", "task_error"}:
            frame = recv_frame(peer)
        assert frame["type"] == "task_result", frame
        assert frame["data"]["outcome"]["status"] == "stopped", frame

        server.run_lane.release("run-1")
        assert server.run_lane.snapshot() == (None, None, False, None)
    finally:
        if server is not None:
            server.outbound.close()
            server.pump.close()
        peer.close()
        server_sock.close()


def test_run_task_accepts_one_request() -> None:
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    try:
        server._accept_run_task({"request_id": "req-1", "data": {}}, "req-1")
        assert server.run_lane.snapshot() == (None, "req-1", False, None)
        assert server._run_q.get_nowait() == {"request_id": "req-1", "data": {}}
    finally:
        server_sock.close()
        peer.close()


def test_run_task_rejected_as_worker_busy_when_queue_full() -> None:
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    try:
        peer.settimeout(2.0)
        server.outbound.start()
        server.pump.start()
        server._run_q.put_nowait({"request_id": "req-1", "data": {}})
        assert server.run_lane.accept("req-1")

        server._accept_run_task(
            {
                "request_id": "req-2",
                "data": {"task_id": "task-2", "workflow_run_id": "wr-2"},
            },
            "req-2",
        )

        frame = recv_frame(peer)
        assert frame["type"] == "task_error"
        assert frame["request_id"] == "req-2"
        assert frame["data"]["error"]["code"] == "worker_busy"
        assert server.run_lane.snapshot() == (None, "req-1", False, None)
    finally:
        server.outbound.close()
        server.pump.close()
        server_sock.close()
        peer.close()


def test_run_loop_cleanup_covers_run_task_early_return() -> None:
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    try:
        peer.settimeout(2.0)
        server.outbound.start()
        server.pump.start()
        server._run_thread.start()

        assert server.run_lane.accept("run-1")
        server._handle_cancel("run-1")
        assert server.run_lane.snapshot() == (None, "run-1", False, "run-1")

        server._run_q.put_nowait(
            {
                "request_id": "run-1",
                "data": {
                    "task_id": "task-1",
                    "workflow_run_id": "wr-1",
                    "revision_id": "does-not-exist",
                    "payload": {"inputs": {}},
                },
            },
        )

        frame = recv_frame(peer)
        assert frame["type"] == "task_error", frame

        deadline = time.monotonic() + 1.0
        while server.run_lane.snapshot() != (None, None, False, None):
            assert time.monotonic() < deadline, "slot did not clear in time"
            time.sleep(0.01)
    finally:
        server.outbound.close()
        server.pump.close()
        server_sock.close()
        peer.close()


def test_delayed_release_does_not_clear_next_run_cancel() -> None:
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    try:
        channel = _RecordingChannel()
        assert server.run_lane.accept("run-1")
        assert server.run_lane.register("run-1", channel) is False

        assert server.run_lane.accept("run-2")
        server._handle_cancel("run-2")
        assert server.run_lane.snapshot() == (
            "run-1",
            "run-2",
            True,
            "run-2",
        )

        server.run_lane.release("run-1")
        assert server.run_lane.snapshot() == (None, "run-2", False, "run-2")
        assert server.run_lane.register("run-2", channel) is True
        assert server.run_lane.snapshot() == ("run-2", None, True, None)
    finally:
        server_sock.close()
        peer.close()


def test_release_clears_its_own_unregistered_state() -> None:
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    try:
        assert server.run_lane.accept("run-1")
        server._handle_cancel("run-1")
        assert server.run_lane.snapshot() == (None, "run-1", False, "run-1")

        server.run_lane.release("run-1")

        assert server.run_lane.snapshot() == (None, None, False, None)
    finally:
        server_sock.close()
        peer.close()


def test_serve_returns_cleanly_on_peer_close() -> None:
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    try:
        peer.sendall(pack_frame({"type": "ping", "request_id": "r1"}))
        peer.close()

        assert server.serve() is None
    finally:
        server.outbound.close()
        server.pump.close()
        server_sock.close()


def test_serve_logs_and_raises_on_malformed_frame(monkeypatch) -> None:
    errors: list = []
    monkeypatch.setattr(
        graphon_runner_server.logger,
        "exception",
        lambda *args, **kwargs: errors.append(args),
    )
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    try:
        payload = b"not-json!!"
        peer.sendall(struct.pack(">I", len(payload)) + payload)

        with pytest.raises(ValueError):
            server.serve()
        assert errors
    finally:
        server.outbound.close()
        server.pump.close()
        server_sock.close()
        peer.close()


class _FinishingEngine:
    def __init__(self) -> None:
        self.graph_runtime_state = SimpleNamespace(
            variable_pool=VariablePool(),
            outputs={},
            total_tokens=0,
            llm_usage=LLMUsage.empty_usage(),
            node_run_steps=1,
        )

    def layer(self, _layer) -> None:
        return None

    def run(self):
        yield GraphRunSucceededEvent(outputs={})


class _ClosedProbePump:
    def __init__(self) -> None:
        self.submissions: list = []

    def submit(self, *args, **kwargs) -> None:
        self.submissions.append(args)


def test_run_task_closes_telemetry_adapter_on_finish(monkeypatch) -> None:
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    adapters: list = []
    real_attach = run_runtime.attach_telemetry_layer

    def recording_attach(*args, **kwargs):
        adapter = real_attach(*args, **kwargs)
        adapters.append(adapter)
        return adapter

    try:
        server.pump.start()
        monkeypatch.setattr(run_runtime, "attach_telemetry_layer", recording_attach)
        monkeypatch.setattr(
            run_runtime, "build_engine", lambda *a, **k: _FinishingEngine()
        )
        server.revisions.load(
            "inst-1",
            LoadedRevision(
                app_id="app-1",
                app_name="App One",
                environment_id="env-1",
                tenant_id="tenant-1",
                workspace_name="Workspace One",
                source_version_id="sv-1",
                source_version="1.0.0",
                deployment_id="dep-1",
                plan=cast(DslImportPlan, None),
                load_plan=parse_load_plan(
                    {
                        "credential_slots": [],
                        "env_vars": [],
                        "secret_env_names": [],
                        "template_secret_env_names": [],
                    },
                ),
            ),
        )
        assert server.run_lane.accept("run-1")
        server.run_task(
            {
                "request_id": "run-1",
                "data": {
                    "task_id": "task-1",
                    "workflow_run_id": "wr-1",
                    "workflow_id": "wf-1",
                    "revision_id": "inst-1",
                    "payload": {"inputs": {}},
                    "run_secrets": {
                        "secret_env": {},
                        "template_secret_env": [],
                        "credentials": [],
                    },
                },
            },
        )

        [adapter] = adapters
        probe = _ClosedProbePump()
        adapter._pump = probe
        adapter.emit({"type": "node_telemetry", "seq": 1})
        assert probe.submissions == []
    finally:
        server.outbound.close()
        server.pump.close()
        server_sock.close()
        peer.close()


def test_run_task_keeps_exception_content_off_the_wire(monkeypatch, caplog) -> None:
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    try:
        peer.settimeout(2.0)
        server.outbound.start()
        server.revisions.load(
            "inst-1",
            LoadedRevision(
                app_id="app-1",
                app_name="App One",
                environment_id="env-1",
                tenant_id="tenant-1",
                workspace_name="Workspace One",
                source_version_id="sv-1",
                source_version="1.0.0",
                deployment_id="dep-1",
                plan=cast(DslImportPlan, None),
                load_plan=parse_load_plan(
                    {
                        "credential_slots": [],
                        "env_vars": [],
                        "secret_env_names": [],
                        "template_secret_env_names": [],
                    },
                ),
            ),
        )

        def fail_parse(*_args, **_kwargs):
            raise RuntimeError("provider connection refused")

        monkeypatch.setattr(graphon_runner_server, "parse_run_secrets", fail_parse)
        with caplog.at_level(logging.ERROR, logger=graphon_runner_server.__name__):
            server.run_task(
                {
                    "request_id": "run-1",
                    "data": {
                        "task_id": "task-1",
                        "workflow_run_id": "wr-1",
                        "workflow_id": "wf-1",
                        "revision_id": "inst-1",
                        "payload": {"inputs": {}},
                        "run_secrets": {
                            "secret_env": {},
                            "template_secret_env": [],
                            "credentials": [],
                        },
                    },
                },
            )

        frame = _drain_one(peer)
        assert frame["data"]["error"] == {
            "code": "workflow_execute_failed",
            "message": "workflow execution failed: RuntimeError",
        }
        assert "provider connection refused" not in str(frame)
        assert "run-1" in caplog.text
        assert "RuntimeError" in caplog.text
        assert "Traceback" in caplog.text
    finally:
        server.outbound.close()
        server_sock.close()
        peer.close()


if __name__ == "__main__":
    raise SystemExit(pytest.main([__file__, "-q"]))
