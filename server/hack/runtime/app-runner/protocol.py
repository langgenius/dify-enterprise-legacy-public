from __future__ import annotations

import json
import logging
import math
import os
import queue
import socket
import struct
import threading
from typing import Any

from frames import TaskFailureCode

MAX_FRAME_BYTES = 16 * 1024 * 1024
OUTBOUND_QUEUE_MAXSIZE = int(os.environ.get("APPRUNNER_OUTBOUND_QUEUE_MAXSIZE", "256"))
OUTBOUND_OPTIONAL_BYTES_CAP = int(
    os.environ.get("APPRUNNER_OUTBOUND_OPTIONAL_BYTES_CAP", str(64 * 1024 * 1024))
)
OUTBOUND_EVENT_MAX_BYTES = int(
    os.environ.get("APPRUNNER_OUTBOUND_EVENT_MAX_BYTES", str(1024 * 1024))
)
_TRUNCATABLE_CONTROL_TYPES = frozenset({"load_result"})

_log = logging.getLogger(__name__)


class FrameStreamDesyncError(Exception):
    pass


def _finite_float(token: str) -> float:
    value = float(token)
    if not math.isfinite(value):
        raise ValueError("frame numbers must be finite")
    return value


def json_loads(payload: bytes) -> dict[str, Any]:
    try:
        value = json.loads(
            payload.decode("utf-8"),
            parse_float=_finite_float,
            parse_constant=_finite_float,
        )
    except RecursionError as exc:
        raise ValueError("frame exceeds JSON nesting limit") from exc
    if not isinstance(value, dict):
        msg = "frame payload must be a JSON object"
        raise ValueError(msg)
    return value


def json_dumps(value: dict[str, Any]) -> bytes:
    return json.dumps(
        value, ensure_ascii=False, separators=(",", ":"), allow_nan=False
    ).encode("utf-8")


def pack_frame(frame: dict[str, Any]) -> bytes:
    payload = json_dumps(frame)
    return struct.pack(">I", len(payload)) + payload


def task_event_frame(request_id: str, kind: str, public_payload: Any) -> dict[str, Any]:
    return {
        "type": "task_event",
        "request_id": request_id,
        "data": {"kind": kind, "public_payload": public_payload},
    }


def recv_frame(conn: socket.socket) -> dict[str, Any]:
    header = recv_exact(conn, 4)
    if not header:
        msg = "socket closed"
        raise EOFError(msg)
    size = struct.unpack(">I", header)[0]
    if size <= 0:
        msg = f"invalid frame size {size}"
        raise FrameStreamDesyncError(msg)
    if size > MAX_FRAME_BYTES:
        msg = f"inbound frame size {size} exceeds {MAX_FRAME_BYTES}"
        raise FrameStreamDesyncError(msg)
    payload = recv_exact(conn, size)
    if not payload:
        msg = "socket closed"
        raise EOFError(msg)
    return json_loads(payload)


def recv_exact(conn: socket.socket, size: int) -> bytes:
    payload = bytearray(size)
    view = memoryview(payload)
    offset = 0
    while offset < size:
        nread = conn.recv_into(view[offset:], size - offset)
        if nread == 0:
            if offset == 0:
                return b""
            msg = "socket closed"
            raise EOFError(msg)
        offset += nread
    return bytes(payload)


def task_error_frame(
    request_id: str, code: TaskFailureCode, message: str
) -> dict[str, Any]:
    return {
        "type": "task_error",
        "request_id": request_id,
        "data": {"error": {"code": code.value, "message": message}},
    }


def _oversize_terminal(frame: dict[str, Any]) -> bytes:
    if frame.get("type") == "task_error":
        trimmed = _truncated_error_frame(frame)
        if trimmed is not None:
            return trimmed
        message = "task error exceeds frame limit"
    else:
        message = f"task_result frame exceeds {MAX_FRAME_BYTES} byte limit"
    return pack_frame(
        task_error_frame(
            str(frame.get("request_id", "")),
            TaskFailureCode.RESULT_TOO_LARGE,
            message,
        ),
    )


def _truncated_error_frame(frame: dict[str, Any]) -> bytes | None:
    data = frame.get("data")
    if not isinstance(data, dict):
        return None
    error = data.get("error")
    if not isinstance(error, dict) or not isinstance(error.get("message"), str):
        return None
    suffix = " [truncated]"
    message = error["message"]
    while message:
        message = message[: max(len(message) // 2, 1)]
        candidate = dict(frame)
        candidate["data"] = {
            **data,
            "error": {**error, "message": message + suffix},
        }
        packed = pack_frame(candidate)
        if len(packed) <= MAX_FRAME_BYTES:
            return packed
        if len(message) == 1:
            return None
    return None


class OutboundQueue:
    def __init__(
        self,
        conn: socket.socket,
        maxsize: int = OUTBOUND_QUEUE_MAXSIZE,
        *,
        optional_bytes_cap: int = OUTBOUND_OPTIONAL_BYTES_CAP,
        event_max_bytes: int = OUTBOUND_EVENT_MAX_BYTES,
    ) -> None:
        self.conn = conn
        self._optional_bytes_cap = optional_bytes_cap
        self._event_max_bytes = event_max_bytes
        self._control: queue.Queue[bytes | None] = queue.Queue()
        self._run_frames: queue.Queue[tuple[bytes, bool]] = queue.Queue()
        self._optional_slots = threading.BoundedSemaphore(maxsize)
        self._optional_bytes = 0
        self._optional_bytes_lock = threading.Lock()
        self._not_empty = threading.Condition()
        self._closed = False
        self.dropped_telemetry = 0
        self._thread = threading.Thread(
            target=self._run, name="ipc-writer", daemon=True
        )

    def start(self) -> None:
        self._thread.start()

    def _notify(self) -> None:
        with self._not_empty:
            self._not_empty.notify()

    def send_control(self, frame: dict[str, Any]) -> None:
        packed = pack_frame(frame)
        if len(packed) > MAX_FRAME_BYTES:
            frame_type = frame.get("type")
            if frame_type in _TRUNCATABLE_CONTROL_TYPES:
                truncated = _truncated_error_frame(frame)
                if truncated is not None:
                    self._control.put(truncated)
                    _log.error(
                        "control frame type=%s oversized (%d bytes); "
                        "error message truncated to fit",
                        frame_type,
                        len(packed),
                    )
                else:
                    _log.error(
                        "control frame type=%s oversized (%d bytes) with no "
                        "trimmable error; dropped",
                        frame_type,
                        len(packed),
                    )
            else:
                _log.error(
                    "control frame type=%s oversized (%d bytes); dropped",
                    frame_type,
                    len(packed),
                )
            self._notify()
            return
        self._control.put(packed)
        self._notify()

    def send_terminal(self, frame: dict[str, Any]) -> None:
        packed = pack_frame(frame)
        if len(packed) > MAX_FRAME_BYTES:
            packed = _oversize_terminal(frame)
        self._run_frames.put((packed, False))
        self._notify()

    def send_event(self, frame: dict[str, Any]) -> None:
        packed = pack_frame(frame)
        if len(packed) > MAX_FRAME_BYTES:
            message = f"task_event frame exceeds {MAX_FRAME_BYTES} byte limit"
            raise ValueError(message)
        self._run_frames.put((packed, False))
        self._notify()

    def send_telemetry(self, frame: dict[str, Any]) -> None:
        packed = pack_frame(frame)
        if not self._admit_optional(packed):
            self.dropped_telemetry += 1
            return
        self._run_frames.put((packed, True))
        self._notify()

    def _admit_optional(self, packed: bytes) -> bool:
        size = len(packed)
        if size > min(self._event_max_bytes, MAX_FRAME_BYTES):
            return False
        if not self._reserve_optional_bytes(size):
            return False
        if not self._optional_slots.acquire(blocking=False):
            self._release_optional_bytes(size)
            return False
        return True

    def _reserve_optional_bytes(self, size: int) -> bool:
        with self._optional_bytes_lock:
            if self._optional_bytes + size > self._optional_bytes_cap:
                return False
            self._optional_bytes += size
            return True

    def _release_optional_bytes(self, size: int) -> None:
        with self._optional_bytes_lock:
            self._optional_bytes -= size

    def close(self) -> None:
        with self._not_empty:
            self._closed = True
            self._not_empty.notify()
        self._control.put(None)

    def _next(self) -> bytes | tuple[bytes, bool] | None:
        while True:
            try:
                return self._control.get_nowait()
            except queue.Empty:
                pass
            try:
                item = self._run_frames.get_nowait()
            except queue.Empty:
                pass
            else:
                payload, optional = item
                if optional:
                    self._release_optional_bytes(len(payload))
                return item
            with self._not_empty:
                if self._closed:
                    return None
                if self._control.empty() and self._run_frames.empty():
                    self._not_empty.wait()

    def _run(self) -> None:
        while True:
            payload = self._next()
            if payload is None:
                return
            optional = False
            if isinstance(payload, tuple):
                payload, optional = payload
            try:
                self.conn.sendall(payload)
            except OSError:
                return
            if optional:
                self._optional_slots.release()
