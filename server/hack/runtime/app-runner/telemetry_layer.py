from __future__ import annotations

import logging
import threading
from datetime import datetime
from typing import TYPE_CHECKING, Any, Protocol, override

from graphon.enums import BuiltinNodeTypes
from graphon.enums import WorkflowNodeExecutionMetadataKey as MetadataKey
from graphon.graph_engine.layers.base import GraphEngineLayer
from graphon.graph_events.base import GraphEngineEvent
from graphon.graph_events.node import (
    NodeRunExceptionEvent,
    NodeRunFailedEvent,
    NodeRunStartedEvent,
    NodeRunSucceededEvent,
)
from graphon.nodes.tool.entities import ToolNodeData

from telemetry_context import WorkflowTelemetryContext

if TYPE_CHECKING:  # pragma: no cover - typing only
    from graphon.graph_events.base import GraphNodeEventBase
    from graphon.nodes.base.node import Node


logger = logging.getLogger(__name__)

TELEMETRY_CONTENT_FIELD_MAX_BYTES = 64 * 1024
CONTENT_TRUNCATION_SUFFIX = " [truncated]"
_CONTENT_MAX_DEPTH = 8
_NON_BUSINESS_NODE_TYPES = {
    BuiltinNodeTypes.ITERATION_START,
    BuiltinNodeTypes.LOOP_START,
}


def cap_content(value: Any, depth: int = 0) -> Any:
    if isinstance(value, str):
        if len(value) <= TELEMETRY_CONTENT_FIELD_MAX_BYTES:
            return value
        return value[:TELEMETRY_CONTENT_FIELD_MAX_BYTES] + CONTENT_TRUNCATION_SUFFIX
    if depth >= _CONTENT_MAX_DEPTH:
        return value
    if isinstance(value, dict):
        return {key: cap_content(item, depth + 1) for key, item in value.items()}
    if isinstance(value, (list, tuple)):
        return [cap_content(item, depth + 1) for item in value]
    return value


def _decimal_str(value: Any) -> str | None:
    if value is None:
        return None
    return str(value)


def _epoch_ns(dt: datetime | None) -> int | None:
    if dt is None:
        return None
    return int(dt.timestamp() * 1_000_000_000)


class TelemetrySink(Protocol):
    def emit(self, frame: dict[str, Any]) -> None: ...


class TelemetryLayer(GraphEngineLayer):
    # graphon invokes these callbacks on the engine thread, so this class only
    # extracts scalars and size-caps content; the deep walk is the pump's job.

    def __init__(
        self,
        sink: TelemetrySink,
        *,
        content_enabled: bool,
    ) -> None:
        super().__init__()
        self._sink = sink
        self._content_enabled = content_enabled
        self._predecessors: dict[str, str | None] = {}
        self._node_indexes: dict[str, int] = {}
        self._node_sequence = 0
        self._lock = threading.Lock()
        self._build_error_logged = False

    @override
    def on_graph_start(self) -> None:
        return

    @override
    def on_graph_end(self, error: Exception | None) -> None:
        return

    @override
    def on_event(self, event: GraphEngineEvent) -> None:
        try:
            if isinstance(event, NodeRunStartedEvent):
                with self._lock:
                    self._predecessors[event.id] = event.predecessor_node_id
        except Exception:
            return

    @override
    def on_node_run_start(self, node: Node) -> None:
        if not _is_business_node(node):
            return
        with self._lock:
            self._node_sequence += 1
            self._node_indexes[node.execution_id] = self._node_sequence

    @override
    def on_node_run_end(
        self,
        node: Node,
        error: Exception | None,
        result_event: GraphNodeEventBase | None = None,
    ) -> None:
        try:
            execution_id = node.execution_id
            if not _is_business_node(node):
                with self._lock:
                    self._node_indexes.pop(execution_id, None)
                    self._predecessors.pop(execution_id, None)
                return
            with self._lock:
                node_index = self._node_indexes.pop(execution_id)
                predecessor = self._predecessors.pop(execution_id, None)
            frame = self._build_frame(
                node,
                error,
                result_event,
                predecessor=predecessor,
                node_index=node_index,
            )
        except Exception:
            if not self._build_error_logged:
                self._build_error_logged = True
                logger.exception("TelemetryLayer: node telemetry frame build failed")
            return
        self._sink.emit(frame)

    def _build_frame(
        self,
        node: Node,
        error: Exception | None,
        event: GraphNodeEventBase | None,
        *,
        predecessor: str | None,
        node_index: int,
    ) -> dict[str, Any]:
        execution_id = node.execution_id
        run_result = getattr(event, "node_run_result", None)

        succeeded = isinstance(event, NodeRunSucceededEvent)
        failed_event = isinstance(event, NodeRunFailedEvent)
        exception_event = isinstance(event, NodeRunExceptionEvent)

        frame: dict[str, Any] = {
            "type": "node_telemetry",
            **WorkflowTelemetryContext.from_run_context(
                node.graph_init_params.run_context
            ).as_frame_fields(),
            "node_exec_id": execution_id,
            "node_id": getattr(event, "node_id", "") or getattr(node, "_node_id", ""),
            "node_type": str(node.node_type),
            "node_title": node.title,
            "node_index": node_index,
            "failed": error is not None or failed_event or exception_event,
            "status": "succeeded"
            if succeeded
            else "failed"
            if failed_event
            else "exception"
            if exception_event
            else "unknown",
            "error": str(error)
            if error is not None
            else (event.error if failed_event or exception_event else None),
            "start_ns": _epoch_ns(getattr(event, "start_at", None)),
            "end_ns": _epoch_ns(getattr(event, "finished_at", None)),
            "completion_start_ns": None,
            "model": None,
            "provider": None,
            "model_mode": None,
            "finish_reason": None,
            "predecessor_node_id": predecessor,
        }

        usage = getattr(run_result, "llm_usage", None)
        if usage is not None and (getattr(usage, "total_tokens", 0) or 0) > 0:
            frame["prompt_tokens"] = getattr(usage, "prompt_tokens", None)
            frame["completion_tokens"] = getattr(usage, "completion_tokens", None)
            frame["total_tokens"] = getattr(usage, "total_tokens", None)
            frame["total_price"] = _decimal_str(getattr(usage, "total_price", None))
            frame["currency"] = getattr(usage, "currency", None)
            ttft = getattr(usage, "time_to_first_token", None)
            start_ns = frame["start_ns"]
            if start_ns is not None and ttft is not None:
                frame["completion_start_ns"] = start_ns + int(ttft * 1_000_000_000)

        process_data = getattr(run_result, "process_data", None)
        outputs = getattr(run_result, "outputs", None)
        process_map = process_data if isinstance(process_data, dict) else {}
        output_map = outputs if isinstance(outputs, dict) else {}

        frame["model"] = process_map.get("model_name")
        provider = process_map.get("model_provider")
        frame["provider"] = str(provider) if provider is not None else None
        frame["model_mode"] = process_map.get("model_mode")
        finish_reason = output_map.get("finish_reason")
        if finish_reason is None:
            finish_reason = process_map.get("finish_reason")
        frame["finish_reason"] = finish_reason

        tool_data = node.node_data
        if isinstance(tool_data, ToolNodeData):
            frame["tool_name"] = tool_data.tool_name

        metadata = getattr(run_result, "metadata", None)
        if metadata is not None:
            in_iteration = getattr(event, "in_iteration_id", None)
            in_loop = getattr(event, "in_loop_id", None)
            frame["iteration_id"] = in_iteration or metadata.get(
                MetadataKey.ITERATION_ID
            )
            frame["iteration_index"] = metadata.get(MetadataKey.ITERATION_INDEX)
            frame["loop_id"] = in_loop or metadata.get(MetadataKey.LOOP_ID)
            frame["loop_index"] = metadata.get(MetadataKey.LOOP_INDEX)
            frame["parallel_id"] = metadata.get(MetadataKey.PARALLEL_ID)
            tool_info = metadata.get(MetadataKey.TOOL_INFO)
            if isinstance(tool_info, dict):
                plugin_name = tool_info.get("plugin_unique_identifier")
                if isinstance(plugin_name, str) and plugin_name:
                    frame["plugin_name"] = plugin_name

        if self._content_enabled:
            frame["content"] = cap_content(
                {
                    "prompts": process_map.get("prompts"),
                    "completion": output_map.get("text"),
                    "inputs": getattr(run_result, "inputs", None),
                    "outputs": outputs,
                    "process_data": process_data,
                },
            )

        return frame


def _is_business_node(node: Node) -> bool:
    return node.node_type not in _NON_BUSINESS_NODE_TYPES
