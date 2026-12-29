from __future__ import annotations

import threading
from typing import NamedTuple

from graphon.graph_engine.command_channels import CommandChannel


class RunLaneState(NamedTuple):
    active_request_id: str | None
    accepted_request_id: str | None
    has_active_channel: bool
    pending_cancel_request_id: str | None


class RunLane:
    def __init__(self) -> None:
        self._lock = threading.Lock()
        self._active_request_id: str | None = None
        self._active_channel: CommandChannel | None = None
        self._accepted_request_id: str | None = None
        self._pending_cancel_request_id: str | None = None

    def accept(self, request_id: str) -> bool:
        with self._lock:
            if self._accepted_request_id is not None:
                return False
            self._accepted_request_id = request_id
            return True

    def cancel(self, request_id: str) -> tuple[bool, CommandChannel | None]:
        with self._lock:
            if self._active_request_id == request_id:
                return True, self._active_channel
            if self._accepted_request_id == request_id:
                self._pending_cancel_request_id = request_id
                return True, None
            return False, None

    def register(self, request_id: str, channel: CommandChannel) -> bool:
        with self._lock:
            if self._active_request_id is not None:
                raise RuntimeError("run lane already has an active request")
            if (
                self._accepted_request_id is not None
                and self._accepted_request_id != request_id
            ):
                raise RuntimeError(
                    "run lane request identity changed before registration"
                )
            self._accepted_request_id = None
            self._active_request_id = request_id
            self._active_channel = channel
            cancel_requested = self._pending_cancel_request_id == request_id
            if cancel_requested:
                self._pending_cancel_request_id = None
            return cancel_requested

    def release(self, request_id: str) -> None:
        with self._lock:
            if self._active_request_id == request_id:
                self._active_request_id = None
                self._active_channel = None
            if self._accepted_request_id == request_id:
                self._accepted_request_id = None
            if self._pending_cancel_request_id == request_id:
                self._pending_cancel_request_id = None

    def snapshot(self) -> RunLaneState:
        with self._lock:
            return RunLaneState(
                self._active_request_id,
                self._accepted_request_id,
                self._active_channel is not None,
                self._pending_cancel_request_id,
            )
