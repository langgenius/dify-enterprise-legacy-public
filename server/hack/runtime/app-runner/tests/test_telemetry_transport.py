from __future__ import annotations

import socket
import struct
import threading
from datetime import UTC, date, datetime
from decimal import Decimal
from enum import Enum

import telemetry_transport
from protocol import OutboundQueue, json_dumps, pack_frame, recv_exact, recv_frame
from telemetry_layer import TelemetrySink
from telemetry_transport import (
    RequestTelemetryAdapter,
    TelemetryPump,
    attach_telemetry_layer,
)


class _RecordingPump:
    def __init__(self) -> None:
        self.submissions: list[tuple[str, dict]] = []

    def submit(
        self,
        request_id: str,
        frame: dict,
    ) -> None:
        self.submissions.append((request_id, frame))


class _RecordingOutbound:
    def __init__(self) -> None:
        self.events: list[dict] = []
        self.telemetry: list[dict] = []

    def send_event(self, frame: dict) -> None:
        self.events.append(frame)

    def send_telemetry(self, frame: dict) -> None:
        self.telemetry.append(frame)


class _RecordingEngine:
    def __init__(self) -> None:
        self.layers: list[object] = []

    def layer(self, layer: object) -> None:
        self.layers.append(layer)


class _FakeTelemetryLayer:
    def __init__(self, sink: TelemetrySink, *, content_enabled: bool) -> None:
        self.sink = sink
        self.content_enabled = content_enabled


def test_request_telemetry_adapter_binds_the_request() -> None:
    pump = _RecordingPump()
    adapter = RequestTelemetryAdapter(pump, "request-1")
    frame = {"type": "node_telemetry", "node_id": "node-1"}

    adapter.emit(frame)

    assert pump.submissions == [("request-1", frame)]


def test_adapter_close_drops_subsequent_frames() -> None:
    pump = _RecordingPump()
    adapter = RequestTelemetryAdapter(pump, "request-1")

    adapter.emit({"seq": 1})
    adapter.close()
    adapter.emit({"seq": 2})

    assert [frame for _, frame in pump.submissions] == [{"seq": 1}]


def test_attach_telemetry_layer_registers_request_adapter(monkeypatch) -> None:
    monkeypatch.setattr(telemetry_transport, "TelemetryLayer", _FakeTelemetryLayer)
    engine = _RecordingEngine()
    pump = _RecordingPump()

    attach_telemetry_layer(engine, pump, "request-1", True)

    assert len(engine.layers) == 1
    layer = engine.layers[0]
    assert isinstance(layer, _FakeTelemetryLayer)
    assert layer.content_enabled is True
    layer.sink.emit({"type": "node_telemetry"})
    assert pump.submissions == [("request-1", {"type": "node_telemetry"})]


def test_pump_emits_byte_compatible_telemetry_frame() -> None:
    server_sock, peer = socket.socketpair()
    outbound = OutboundQueue(server_sock)
    pump = TelemetryPump(outbound)
    telemetry = {"type": "node_telemetry", "node_id": "node-1", "seq": 1}
    expected = {
        "type": "node_telemetry",
        "request_id": "request-1",
        "data": telemetry,
    }
    try:
        outbound.start()
        pump.start()
        pump.submit("request-1", telemetry)

        header = recv_exact(peer, 4)
        size = struct.unpack(">I", header)[0]
        actual = header + recv_exact(peer, size)
        assert actual == pack_frame(expected)
    finally:
        pump.close()
        outbound.close()
        server_sock.close()
        peer.close()


def test_pump_drains_before_close_and_essential_frames_stay_first() -> None:
    server_sock, peer = socket.socketpair()
    outbound = OutboundQueue(server_sock)
    pump = TelemetryPump(outbound)
    try:
        pump.start()
        pump.submit("request-1", {"type": "node_telemetry", "seq": 1})
        pump.submit("request-1", {"type": "node_telemetry", "seq": 2})
        pump.flush_barrier()
        pump.close()
        outbound.send_control({"type": "pong", "request_id": "request-1"})
        outbound.start()

        frames = [recv_frame(peer) for _ in range(3)]
        assert [frame["type"] for frame in frames] == [
            "pong",
            "node_telemetry",
            "node_telemetry",
        ]
        assert [frame["data"]["seq"] for frame in frames[1:]] == [1, 2]
    finally:
        outbound.close()
        server_sock.close()
        peer.close()


def test_pump_survives_poison_log_failure(monkeypatch) -> None:
    class _RaisingModelDump:
        def model_dump(self, *args, **kwargs):
            raise RuntimeError("model_dump blew up")

    server_sock, peer = socket.socketpair()
    outbound = OutboundQueue(server_sock)
    pump = TelemetryPump(outbound)

    def boom(frame) -> None:
        raise RuntimeError("poison logger failed")

    monkeypatch.setattr(pump, "_log_poison", boom)
    try:
        outbound.start()
        pump.start()
        pump.submit("request-1", {"bad": _RaisingModelDump()})
        pump.submit("request-1", {"type": "node_telemetry", "seq": 1})

        peer.settimeout(2.0)
        frame = recv_frame(peer)
        assert frame["data"]["seq"] == 1
        assert pump.poisoned == 1
        assert pump._thread.is_alive()
    finally:
        pump.close()
        outbound.close()
        server_sock.close()
        peer.close()


def _assert_flush_barrier_returns(pump: TelemetryPump) -> None:
    returned = threading.Event()

    def barrier() -> None:
        pump.flush_barrier()
        returned.set()

    thread = threading.Thread(target=barrier, daemon=True)
    thread.start()
    assert returned.wait(1.0)


def test_flush_barrier_returns_when_pump_dead_queue_empty(monkeypatch) -> None:
    monkeypatch.setattr(
        telemetry_transport, "TELEMETRY_FLUSH_TIMEOUT_SEC", 0.05, raising=False
    )
    pump = TelemetryPump(_RecordingOutbound())

    _assert_flush_barrier_returns(pump)


def test_flush_barrier_returns_when_pump_dead_queue_full(monkeypatch) -> None:
    monkeypatch.setattr(
        telemetry_transport, "TELEMETRY_FLUSH_TIMEOUT_SEC", 0.05, raising=False
    )
    monkeypatch.setattr(telemetry_transport, "TELEMETRY_QUEUE_MAXSIZE", 2)
    pump = TelemetryPump(_RecordingOutbound())
    for _ in range(4):
        pump.submit("request-1", {"seq": 0})

    _assert_flush_barrier_returns(pump)


def test_pump_unwraps_models_before_serialising() -> None:
    class Wrapped:
        def model_dump(self, *, mode: str) -> dict:
            assert mode == "python"
            return {"model": "gpt-4o"}

    outbound = _RecordingOutbound()
    pump = TelemetryPump(outbound)
    try:
        pump.start()
        pump.submit(
            "request-1",
            {"type": "node_telemetry", "content": {"inputs": Wrapped()}},
        )
        pump.flush_barrier()

        assert outbound.telemetry[0]["data"]["content"]["inputs"] == {
            "model": "gpt-4o",
        }
    finally:
        pump.close()


def test_pump_converts_every_leaf_orjson_cannot_serialise() -> None:
    class Colour(Enum):
        RED = "red"

    outbound = _RecordingOutbound()
    pump = TelemetryPump(outbound)
    try:
        pump.start()
        pump.submit(
            "request-1",
            {
                "type": "node_telemetry",
                "content": {
                    "price": Decimal("0.0012"),
                    "when": datetime(2026, 8, 7, tzinfo=UTC),
                    "day": date(2026, 8, 7),
                    "colour": Colour.RED,
                    "seen": {"a"},
                },
            },
        )
        pump.flush_barrier()

        assert pump.poisoned == 0, "a leaf was left unconverted and the frame died"
        content = outbound.telemetry[0]["data"]["content"]
        assert content["price"] == 0.0012
        assert content["when"] == "2026-08-07T00:00:00+00:00"
        assert content["day"] == "2026-08-07"
        assert content["colour"] == "red"
        assert content["seen"] == ["a"]
        json_dumps(outbound.telemetry[0])
    finally:
        pump.close()
