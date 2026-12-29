from __future__ import annotations

import socket

from protocol import OutboundQueue, recv_frame


def test_terminal_follows_accepted_run_frames() -> None:
    reader, writer = socket.socketpair()
    outbound = OutboundQueue(writer)
    try:
        outbound.start()
        for index in range(2):
            outbound.send_event(
                {"type": "task_event", "request_id": "r1", "data": {"event": index}}
            )
        outbound.send_terminal({"type": "task_result", "request_id": "r1", "data": {}})
        frames = [recv_frame(reader) for _ in range(3)]
        assert [frame["type"] for frame in frames] == [
            "task_event",
            "task_event",
            "task_result",
        ]
        assert [frame["data"]["event"] for frame in frames[:-1]] == [0, 1]
    finally:
        outbound.close()
        reader.close()
        writer.close()


def test_control_overtakes_run_frames() -> None:
    reader, writer = socket.socketpair()
    outbound = OutboundQueue(writer)
    try:
        outbound.send_event({"type": "task_event", "request_id": "r1", "data": {}})
        outbound.send_control({"type": "pong", "request_id": "r1"})
        outbound.start()
        assert [recv_frame(reader)["type"] for _ in range(2)] == ["pong", "task_event"]
    finally:
        outbound.close()
        reader.close()
        writer.close()
