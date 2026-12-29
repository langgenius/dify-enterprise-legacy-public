from __future__ import annotations

import socket
import struct

import pytest

import protocol
from protocol import (
    FrameStreamDesyncError,
    OutboundQueue,
    pack_frame,
    recv_frame,
)


def test_recv_frame_raises_eoferror_on_close_at_body_boundary() -> None:
    server_conn, peer_conn = socket.socketpair()
    try:
        peer_conn.sendall(struct.pack(">I", 10))
        peer_conn.close()

        with pytest.raises(EOFError):
            recv_frame(server_conn)
    finally:
        server_conn.close()


def test_recv_frame_raises_on_oversized_length_prefix(monkeypatch) -> None:
    monkeypatch.setattr(protocol, "MAX_FRAME_BYTES", 16)
    server_conn, peer_conn = socket.socketpair()
    try:
        peer_conn.sendall(struct.pack(">I", 4096))

        with pytest.raises(FrameStreamDesyncError):
            recv_frame(server_conn)
    finally:
        server_conn.close()
        peer_conn.close()


def test_pack_frame_preserves_wire_bytes() -> None:
    frame = {
        "type": "task_event",
        "request_id": "request-1",
        "data": {"event": "workflow_started", "data": {"id": "run-1"}},
    }
    payload = (
        b'{"type":"task_event","request_id":"request-1","data":'
        b'{"event":"workflow_started","data":{"id":"run-1"}}}'
    )

    assert pack_frame(frame) == struct.pack(">I", len(payload)) + payload


def test_send_event_fails_on_oversized_frame(monkeypatch) -> None:
    monkeypatch.setattr(protocol, "MAX_FRAME_BYTES", 256)
    server_conn, peer_conn = socket.socketpair()
    outbound = OutboundQueue(server_conn)
    try:
        with pytest.raises(ValueError, match="task_event frame exceeds 256 byte limit"):
            outbound.send_event({"type": "task_event", "data": {"payload": "x" * 512}})

        assert outbound._run_frames.empty()
    finally:
        server_conn.close()
        peer_conn.close()


def test_send_event_is_unbounded_and_preserves_order() -> None:
    server_conn, peer_conn = socket.socketpair()
    outbound = OutboundQueue(server_conn, maxsize=1)
    try:
        for index in range(742):
            outbound.send_event(
                {
                    "type": "task_event",
                    "request_id": "run-a",
                    "data": {"event": "text_chunk", "index": index},
                }
            )
        assert outbound._run_frames.qsize() == 742
        outbound.start()

        peer_conn.settimeout(2.0)
        frames = [recv_frame(peer_conn) for _ in range(742)]
        assert [frame["data"]["index"] for frame in frames] == list(range(742))
    finally:
        outbound.close()
        server_conn.close()
        peer_conn.close()


def test_send_telemetry_rejects_oversized_frame(monkeypatch) -> None:
    monkeypatch.setattr(protocol, "MAX_FRAME_BYTES", 256)
    server_conn, peer_conn = socket.socketpair()
    outbound = OutboundQueue(server_conn)
    try:
        outbound.send_telemetry(
            {"type": "node_telemetry", "data": {"payload": "x" * 512}},
        )

        assert outbound.dropped_telemetry == 1
        assert outbound._run_frames.empty()
    finally:
        server_conn.close()
        peer_conn.close()


def test_event_max_bytes_only_limits_telemetry() -> None:
    server_conn, peer_conn = socket.socketpair()
    outbound = OutboundQueue(server_conn, event_max_bytes=256)
    try:
        outbound.send_event(
            {
                "type": "task_event",
                "request_id": "run-a",
                "data": {"payload": "x" * 512},
            }
        )
        outbound.send_telemetry(
            {"type": "node_telemetry", "data": {"payload": "x" * 512}},
        )
        assert outbound.dropped_telemetry == 1
        assert outbound._run_frames.qsize() == 1
    finally:
        outbound.close()
        server_conn.close()
        peer_conn.close()


def test_terminal_over_event_cap_still_passes() -> None:
    server_conn, peer_conn = socket.socketpair()
    outbound = OutboundQueue(server_conn, event_max_bytes=256)
    try:
        outbound.send_terminal(
            {
                "type": "task_result",
                "request_id": "run-a",
                "data": {"task_id": "t", "outputs": "x" * 512},
            },
        )
        outbound.start()

        peer_conn.settimeout(2.0)
        frame = recv_frame(peer_conn)
        assert frame["type"] == "task_result"
        assert frame["data"]["outputs"] == "x" * 512
    finally:
        outbound.close()
        server_conn.close()
        peer_conn.close()
