from __future__ import annotations

import json
import logging
import os
import queue
import threading
import time
from contextlib import suppress
from dataclasses import dataclass
from datetime import date, datetime
from decimal import Decimal
from enum import Enum
from typing import Any, Protocol

from graphon.file import File

from telemetry_layer import TELEMETRY_CONTENT_FIELD_MAX_BYTES, TelemetryLayer

TELEMETRY_QUEUE_MAXSIZE = int(
    os.environ.get("APPRUNNER_TELEMETRY_QUEUE_MAXSIZE", "256")
)
TELEMETRY_POISON_LOG_INTERVAL_SEC = 5.0
TELEMETRY_FLUSH_TIMEOUT_SEC = 1.0

MAX_WALK_DEPTH = 64
DEPTH_EXCEEDED = "[depth limit exceeded]"

_log = logging.getLogger(__name__)


@dataclass(frozen=True, slots=True)
class _Record:
    request_id: str
    frame: dict[str, Any]


@dataclass(frozen=True, slots=True)
class _Barrier:
    reached: threading.Event


@dataclass(frozen=True, slots=True)
class _Stop:
    pass


type _PumpItem = _Record | _Barrier | _Stop


class _TelemetryOutbound(Protocol):
    def send_telemetry(self, frame: dict[str, Any]) -> None: ...


class _TelemetrySubmitter(Protocol):
    def submit(self, request_id: str, frame: dict[str, Any]) -> None: ...


class _LayerRegistrar(Protocol):
    def layer(self, layer: TelemetryLayer) -> object: ...


class TelemetryPump:
    def __init__(
        self,
        outbound: _TelemetryOutbound,
        maxsize: int = TELEMETRY_QUEUE_MAXSIZE,
    ) -> None:
        self.outbound = outbound
        self._q: queue.Queue[_PumpItem] = queue.Queue(maxsize)
        self.dropped = 0
        self._dropped_lock = threading.Lock()
        self.poisoned = 0
        self._last_poison_log = float("-inf")
        self._thread = threading.Thread(
            target=self._run,
            name="telemetry-pump",
            daemon=True,
        )

    def start(self) -> None:
        self._thread.start()

    def submit(self, request_id: str, frame: dict[str, Any]) -> None:
        try:
            self._q.put_nowait(_Record(request_id, frame))
        except queue.Full:
            with self._dropped_lock:
                self.dropped += 1

    def flush_barrier(self) -> None:
        reached = threading.Event()
        deadline = time.monotonic() + TELEMETRY_FLUSH_TIMEOUT_SEC
        try:
            self._q.put(_Barrier(reached), timeout=TELEMETRY_FLUSH_TIMEOUT_SEC)
        except queue.Full:
            return
        reached.wait(max(deadline - time.monotonic(), 0.0))

    def close(self) -> None:
        self._q.put(_Stop())

    def _run(self) -> None:
        while True:
            match self._q.get():
                case _Stop():
                    return
                case _Barrier(reached):
                    reached.set()
                case _Record() as record:
                    self._forward_or_count(record)

    def _forward_or_count(self, record: _Record) -> None:
        try:
            self._forward(record.request_id, record.frame)
        except Exception:
            self.poisoned += 1
            with suppress(Exception):
                self._log_poison(record.frame)

    def _forward(self, request_id: str, frame: Any) -> None:
        data = json_safe(frame, include_file_urls=False)
        frame_type = data.get("type") if isinstance(data, dict) else None
        if frame_type not in {"node_telemetry", "workflow_telemetry"}:
            raise ValueError("unknown telemetry frame type")
        _truncate_content(data)
        self.outbound.send_telemetry(
            {
                "type": frame_type,
                "request_id": request_id,
                "data": data,
            },
        )

    def _log_poison(self, frame: Any) -> None:
        now = time.monotonic()
        if now - self._last_poison_log < TELEMETRY_POISON_LOG_INTERVAL_SEC:
            return
        self._last_poison_log = now
        node_id = frame.get("node_id") if isinstance(frame, dict) else None
        _log.exception(
            "telemetry pump dropped poison frame (node_id=%s, poisoned=%d)",
            node_id,
            self.poisoned,
        )


class RequestTelemetryAdapter:
    def __init__(self, pump: _TelemetrySubmitter, request_id: str) -> None:
        self._pump = pump
        self._request_id = request_id
        self._closed = False

    def close(self) -> None:
        # Engine worker threads abandoned by graphon's bounded pool join keep
        # emitting after the run finished; their frames must not reach Go.
        self._closed = True

    def emit(self, frame: dict[str, Any]) -> None:
        if self._closed:
            return
        self._pump.submit(self._request_id, frame)


def attach_telemetry_layer(
    engine: _LayerRegistrar,
    pump: _TelemetrySubmitter,
    request_id: str,
    content_enabled: bool,
) -> RequestTelemetryAdapter:
    adapter = RequestTelemetryAdapter(pump, request_id)
    engine.layer(TelemetryLayer(adapter, content_enabled=content_enabled))
    return adapter


def _truncate_content(frame: dict[str, Any]) -> None:
    content = frame.get("content")
    if not isinstance(content, dict):
        return
    for key, value in content.items():
        if value is None:
            continue
        encoded = json.dumps(
            value, default=str, ensure_ascii=False, separators=(",", ":")
        ).encode("utf-8")
        if len(encoded) <= TELEMETRY_CONTENT_FIELD_MAX_BYTES:
            continue
        content[key] = {
            "truncated": True,
            "preview": encoded[:TELEMETRY_CONTENT_FIELD_MAX_BYTES].decode(
                "utf-8", "replace"
            ),
        }


def json_safe(value: Any, *, include_file_urls: bool = True) -> Any:
    def walk(item: Any, depth: int) -> Any:
        if depth >= MAX_WALK_DEPTH:
            return DEPTH_EXCEEDED

        if isinstance(item, File):
            file_id = item.id
            data: dict[str, Any] = {
                "dify_model_identity": item.dify_model_identity,
                "id": file_id,
                "related_id": file_id,
                "upload_file_id": file_id,
                "type": item.type,
                "transfer_method": item.transfer_method,
                "filename": item.filename,
                "extension": item.extension,
                "mime_type": item.mime_type,
                "size": item.size,
            }
            if include_file_urls:
                data["remote_url"] = item.remote_url
                data["url"] = item.generate_url()
            return walk(data, depth + 1)
        if hasattr(item, "model_dump"):
            return walk(item.model_dump(mode="python"), depth + 1)
        if isinstance(item, dict):
            return {str(key): walk(child, depth + 1) for key, child in item.items()}
        if isinstance(item, (list, tuple, set)):
            return [walk(child, depth + 1) for child in item]

        if isinstance(item, (datetime, date)):
            return item.isoformat()
        if isinstance(item, Decimal):
            return float(item)
        if isinstance(item, Enum):
            return item.value
        return item

    return walk(value, 0)
