from __future__ import annotations

from datetime import UTC, datetime
from decimal import Decimal
from types import SimpleNamespace
from typing import cast

import pytest
from graphon.enums import BuiltinNodeTypes
from graphon.enums import WorkflowNodeExecutionMetadataKey as MK
from graphon.graph_events.node import (
    NodeRunExceptionEvent,
    NodeRunFailedEvent,
    NodeRunStartedEvent,
    NodeRunSucceededEvent,
)
from graphon.model_runtime.entities.llm_entities import LLMUsage
from graphon.node_events.base import NodeRunResult
from graphon.nodes.base.node import Node
from graphon.nodes.tool.entities import ToolNodeData

import telemetry_layer
from telemetry_context import TELEMETRY_CONTEXT_KEY
from telemetry_layer import TelemetryLayer


class _RecordingSink:
    def __init__(self) -> None:
        self.frames: list[dict] = []

    def emit(self, frame: dict) -> None:
        self.frames.append(frame)


class _FakeNode:
    def __init__(
        self,
        *,
        execution_id,
        node_id,
        node_type,
        title,
        workflow_call_depth=0,
        node_data=None,
    ):
        self.execution_id = execution_id
        self._node_id = node_id
        self.node_type = node_type
        self.title = title
        self.workflow_call_depth = workflow_call_depth
        self.node_data = node_data
        self.graph_init_params = SimpleNamespace(
            run_context={
                TELEMETRY_CONTEXT_KEY: {
                    "trace_run_id": "11111111-1111-4111-8111-111111111111",
                    "workflow_run_id": "11111111-1111-4111-8111-111111111111",
                    "app_id": "app-1",
                    "workflow_id": "workflow-1",
                    "workflow_version": "1.0.0",
                    "parent_node_execution_id": "",
                    "parent_workflow_run_id": "",
                    "parent_app_id": "",
                }
            }
        )


def _fake_node(
    *, execution_id, node_id, node_type, title, workflow_call_depth=0, node_data=None
) -> Node:
    return cast(
        Node,
        _FakeNode(
            execution_id=execution_id,
            node_id=node_id,
            node_type=node_type,
            title=title,
            workflow_call_depth=workflow_call_depth,
            node_data=node_data,
        ),
    )


def _dt(epoch_seconds: float) -> datetime:
    return datetime.fromtimestamp(epoch_seconds, tz=UTC)


def _usage(**kw) -> LLMUsage:
    base = {
        "prompt_tokens": 0,
        "prompt_unit_price": Decimal("0.0"),
        "prompt_price_unit": Decimal("0.0"),
        "prompt_price": Decimal("0.0"),
        "completion_tokens": 0,
        "completion_unit_price": Decimal("0.0"),
        "completion_price_unit": Decimal("0.0"),
        "completion_price": Decimal("0.0"),
        "total_tokens": 0,
        "total_price": Decimal("0.0"),
        "currency": "USD",
        "latency": 0.0,
        "time_to_first_token": None,
        "time_to_generate": None,
    }
    base.update(kw)
    return LLMUsage(**base)


def _succeeded_event(*, node_id, node_type, nrr, start, finished):
    return NodeRunSucceededEvent(
        id="uuid-node",
        node_id=node_id,
        node_type=node_type,
        node_run_result=nrr,
        start_at=_dt(start),
        finished_at=_dt(finished),
    )


def _llm_nrr(provider: str = "openai") -> NodeRunResult:
    return NodeRunResult(
        process_data={
            "model_name": "gpt-4o",
            "model_provider": provider,
            "model_mode": "chat",
            "prompts": [{"role": "user", "text": "hi"}],
        },
        outputs={"text": "hello there", "finish_reason": "stop"},
        inputs={"query": "hi"},
        llm_usage=_usage(
            prompt_tokens=10,
            completion_tokens=5,
            total_tokens=15,
            total_price=Decimal("0.0012"),
            currency="USD",
            time_to_first_token=0.3,
        ),
    )


def test_build_node_frame_llm_succeeded():
    node = _fake_node(
        execution_id="uuid-node",
        node_id="llm1",
        node_type=BuiltinNodeTypes.LLM,
        title="LLM",
    )
    ev = _succeeded_event(
        node_id="llm1",
        node_type=BuiltinNodeTypes.LLM,
        nrr=_llm_nrr(),
        start=1000,
        finished=2000,
    )

    layer = TelemetryLayer(_RecordingSink(), content_enabled=False)
    f = layer._build_frame(node, error=None, event=ev, predecessor=None, node_index=1)

    assert f["type"] == "node_telemetry"
    assert f["node_exec_id"] == "uuid-node"
    assert f["node_id"] == "llm1"
    assert f["node_type"] == BuiltinNodeTypes.LLM
    assert f["node_title"] == "LLM"
    assert f["node_index"] == 1
    assert f["status"] == "succeeded"
    assert f["failed"] is False
    assert f["error"] is None

    assert f["model"] == "gpt-4o"
    assert f["provider"] == "openai"
    assert f["model_mode"] == "chat"

    assert f["prompt_tokens"] == 10
    assert f["completion_tokens"] == 5
    assert f["total_tokens"] == 15
    assert f["total_price"] == "0.0012"
    assert isinstance(f["total_price"], str)
    assert f["currency"] == "USD"

    assert f["finish_reason"] == "stop"
    assert f["completion_start_ns"] is not None
    assert f["completion_start_ns"] == f["start_ns"] + int(0.3 * 1_000_000_000)

    assert f["start_ns"] == 1000 * 1_000_000_000
    assert f["end_ns"] == 2000 * 1_000_000_000

    assert "content" not in f


def test_build_node_frame_preserves_the_full_model_provider_id() -> None:
    provider = "langgenius/openai/openai"
    node = _fake_node(
        execution_id="uuid-node",
        node_id="llm1",
        node_type=BuiltinNodeTypes.LLM,
        title="LLM",
    )
    event = _succeeded_event(
        node_id="llm1",
        node_type=BuiltinNodeTypes.LLM,
        nrr=_llm_nrr(provider),
        start=1000,
        finished=2000,
    )

    frame = TelemetryLayer(_RecordingSink(), content_enabled=False)._build_frame(
        node,
        error=None,
        event=event,
        predecessor=None,
        node_index=1,
    )

    assert frame["provider"] == provider


def test_content_gating_on_keeps_prompts():
    node = _fake_node(
        execution_id="uuid-node",
        node_id="llm1",
        node_type=BuiltinNodeTypes.LLM,
        title="LLM",
    )
    ev = _succeeded_event(
        node_id="llm1",
        node_type=BuiltinNodeTypes.LLM,
        nrr=_llm_nrr(),
        start=1000,
        finished=2000,
    )

    layer = TelemetryLayer(_RecordingSink(), content_enabled=True)
    f = layer._build_frame(node, error=None, event=ev, predecessor=None, node_index=1)

    assert "content" in f
    c = f["content"]
    assert c["prompts"] == [{"role": "user", "text": "hi"}]
    assert c["completion"] == "hello there"
    assert c["inputs"] == {"query": "hi"}
    assert c["outputs"]["text"] == "hello there"
    assert c["process_data"]["model_name"] == "gpt-4o"


def test_oversized_content_is_capped_on_the_engine_thread():
    huge = "z" * (4 * 1024 * 1024)
    cap = telemetry_layer.TELEMETRY_CONTENT_FIELD_MAX_BYTES
    ceiling = cap + len(telemetry_layer.CONTENT_TRUNCATION_SUFFIX)
    nrr = NodeRunResult(
        process_data={"prompts": [{"role": "user", "text": huge}]},
        outputs={"text": huge},
        inputs={"query": huge},
    )
    node = _fake_node(
        execution_id="uuid-node",
        node_id="llm1",
        node_type=BuiltinNodeTypes.LLM,
        title="LLM",
    )
    ev = _succeeded_event(
        node_id="llm1",
        node_type=BuiltinNodeTypes.LLM,
        nrr=nrr,
        start=1000,
        finished=2000,
    )

    layer = TelemetryLayer(_RecordingSink(), content_enabled=True)
    content = layer._build_frame(
        node, error=None, event=ev, predecessor=None, node_index=1
    )["content"]

    assert len(content["completion"]) <= ceiling
    assert content["completion"].endswith(telemetry_layer.CONTENT_TRUNCATION_SUFFIX)
    assert len(content["inputs"]["query"]) <= ceiling
    assert len(content["outputs"]["text"]) <= ceiling
    assert len(content["prompts"][0]["text"]) <= ceiling
    assert len(content["process_data"]["prompts"][0]["text"]) <= ceiling
    assert len(nrr.outputs["text"]) == len(huge)


def test_non_llm_node_omits_usage_trio():
    node = _fake_node(
        execution_id="uuid-code",
        node_id="code1",
        node_type=BuiltinNodeTypes.CODE,
        title="Code",
    )
    nrr = NodeRunResult(
        process_data={},
        outputs={"result": 42},
        inputs={"x": 1},
    )
    ev = _succeeded_event(
        node_id="code1",
        node_type=BuiltinNodeTypes.CODE,
        nrr=nrr,
        start=1000,
        finished=1001,
    )

    layer = TelemetryLayer(_RecordingSink(), content_enabled=False)
    f = layer._build_frame(node, error=None, event=ev, predecessor=None, node_index=1)

    assert f["node_type"] == BuiltinNodeTypes.CODE
    assert f["status"] == "succeeded"
    assert "prompt_tokens" not in f
    assert "completion_tokens" not in f
    assert "total_tokens" not in f
    assert "total_price" not in f
    assert f["model"] is None
    assert f["provider"] is None


def test_tool_frame_uses_graphon_tool_metadata():
    tool_data = ToolNodeData.model_validate(
        {
            "type": "tool",
            "title": "Search",
            "provider_id": "langgenius/search/search",
            "provider_type": "plugin",
            "provider_name": "search",
            "tool_name": "run",
            "tool_label": "Run",
            "tool_configurations": {},
            "tool_parameters": {},
            "plugin_unique_identifier": "langgenius/search:1.0@test",
            "credential_id": "dsl-credential-id",
        }
    )
    node = _fake_node(
        execution_id="uuid-tool",
        node_id="tool1",
        node_type=BuiltinNodeTypes.TOOL,
        title="Search",
        node_data=tool_data,
    )
    nrr = NodeRunResult(
        metadata={
            MK.TOOL_INFO: {
                "provider_type": "plugin",
                "provider_id": "langgenius/search/search",
                "plugin_unique_identifier": "langgenius/search:1.0@test",
            }
        }
    )
    ev = _succeeded_event(
        node_id="tool1",
        node_type=BuiltinNodeTypes.TOOL,
        nrr=nrr,
        start=1000,
        finished=1001,
    )

    layer = TelemetryLayer(_RecordingSink(), content_enabled=False)
    frame = layer._build_frame(
        node, error=None, event=ev, predecessor=None, node_index=1
    )

    assert frame["tool_name"] == "run"
    assert frame["plugin_name"] == "langgenius/search:1.0@test"
    assert "credential_id" not in frame


def test_node_without_a_result_event_reports_unknown_status():
    node = _fake_node(
        execution_id="uuid-x",
        node_id="x1",
        node_type=BuiltinNodeTypes.LLM,
        title="Boom",
    )
    layer = TelemetryLayer(_RecordingSink(), content_enabled=False)
    f = layer._build_frame(
        node,
        error=RuntimeError("kaboom"),
        event=None,
        predecessor=None,
        node_index=1,
    )

    assert f["status"] == "unknown"
    assert f["failed"] is True
    assert f["error"] == "kaboom"
    assert f["start_ns"] is None
    assert f["end_ns"] is None
    assert "total_tokens" not in f
    assert f["model"] is None


def test_failed_event_status_and_error():
    node = _fake_node(
        execution_id="uuid-f",
        node_id="f1",
        node_type=BuiltinNodeTypes.LLM,
        title="Fail",
    )
    ev = NodeRunFailedEvent(
        id="uuid-f",
        node_id="f1",
        node_type=BuiltinNodeTypes.LLM,
        error="model refused",
        start_at=_dt(10),
        finished_at=_dt(11),
    )
    layer = TelemetryLayer(_RecordingSink(), content_enabled=False)
    f = layer._build_frame(node, error=None, event=ev, predecessor=None, node_index=1)

    assert f["status"] == "failed"
    assert f["failed"] is True
    assert f["error"] == "model refused"


def test_exception_event_status_and_error():
    node = _fake_node(
        execution_id="uuid-exception",
        node_id="exception1",
        node_type=BuiltinNodeTypes.CODE,
        title="Exception",
    )
    ev = NodeRunExceptionEvent(
        id="uuid-exception",
        node_id="exception1",
        node_type=BuiltinNodeTypes.CODE,
        error="using default value",
        start_at=_dt(10),
        finished_at=_dt(11),
    )
    layer = TelemetryLayer(_RecordingSink(), content_enabled=False)
    f = layer._build_frame(node, error=None, event=ev, predecessor=None, node_index=1)

    assert f["status"] == "exception"
    assert f["failed"] is True
    assert f["error"] == "using default value"


@pytest.mark.parametrize(
    "node_type",
    [
        BuiltinNodeTypes.ITERATION_START,
        BuiltinNodeTypes.LOOP_START,
    ],
)
def test_non_business_nodes_do_not_emit_telemetry(node_type):
    node = _fake_node(
        execution_id="internal-execution",
        node_id="internal-node",
        node_type=node_type,
        title="Internal",
        workflow_call_depth=0,
    )
    sink = _RecordingSink()
    layer = TelemetryLayer(sink, content_enabled=False)

    layer.on_node_run_start(node)
    layer.on_event(
        NodeRunStartedEvent(
            id="internal-execution",
            node_id="internal-node",
            node_type=node_type,
            node_title="Internal",
            predecessor_node_id=None,
            start_at=_dt(1),
        )
    )
    layer.on_node_run_end(
        node,
        error=None,
        result_event=_succeeded_event(
            node_id="internal-node",
            node_type=node_type,
            nrr=NodeRunResult(),
            start=1,
            finished=2,
        ),
    )

    assert sink.frames == []


def test_predecessor_is_stashed_on_start_and_consumed_once():
    node = _fake_node(
        execution_id="exec-7",
        node_id="n7",
        node_type=BuiltinNodeTypes.LLM,
        title="LLM",
    )
    sink = _RecordingSink()
    layer = TelemetryLayer(sink, content_enabled=False)

    started = NodeRunStartedEvent(
        id="exec-7",
        node_id="n7",
        node_type=BuiltinNodeTypes.LLM,
        node_title="LLM",
        predecessor_node_id="n6",
        start_at=_dt(5),
    )
    layer.on_node_run_start(node)
    layer.on_event(started)

    ev = _succeeded_event(
        node_id="n7",
        node_type=BuiltinNodeTypes.LLM,
        nrr=_llm_nrr(),
        start=5,
        finished=6,
    )
    layer.on_node_run_end(node, error=None, result_event=ev)
    (frame,) = sink.frames
    assert frame["predecessor_node_id"] == "n6"
    assert frame["node_index"] == 1


def test_node_index_follows_start_order():
    sink = _RecordingSink()
    layer = TelemetryLayer(sink, content_enabled=False)
    nodes = [
        _fake_node(
            execution_id=f"exec-{index}",
            node_id=f"node-{index}",
            node_type=BuiltinNodeTypes.CODE,
            title=f"Node {index}",
        )
        for index in (1, 2)
    ]
    for node in nodes:
        layer.on_node_run_start(node)
    for index in (1, 2):
        layer.on_event(
            NodeRunStartedEvent(
                id=f"exec-{index}",
                node_id=f"node-{index}",
                node_type=BuiltinNodeTypes.CODE,
                node_title=f"Node {index}",
                predecessor_node_id=None,
                start_at=_dt(index),
            )
        )
    for index, node in reversed(list(enumerate(nodes, start=1))):
        layer.on_node_run_end(
            node,
            error=None,
            result_event=_succeeded_event(
                node_id=f"node-{index}",
                node_type=BuiltinNodeTypes.CODE,
                nrr=NodeRunResult(),
                start=index,
                finished=index + 1,
            ),
        )

    assert {frame["node_exec_id"]: frame["node_index"] for frame in sink.frames} == {
        "exec-1": 1,
        "exec-2": 2,
    }


def test_on_node_run_end_emits_frame():
    node = _fake_node(
        execution_id="uuid-node",
        node_id="llm1",
        node_type=BuiltinNodeTypes.LLM,
        title="LLM",
    )
    ev = _succeeded_event(
        node_id="llm1",
        node_type=BuiltinNodeTypes.LLM,
        nrr=_llm_nrr(),
        start=1000,
        finished=2000,
    )
    sink = _RecordingSink()
    layer = TelemetryLayer(sink, content_enabled=False)
    layer.on_node_run_start(node)
    layer.on_event(
        NodeRunStartedEvent(
            id="uuid-node",
            node_id="llm1",
            node_type=BuiltinNodeTypes.LLM,
            node_title="LLM",
            predecessor_node_id=None,
            start_at=_dt(1000),
        )
    )

    layer.on_node_run_end(node, error=None, result_event=ev)

    (frame,) = sink.frames
    assert frame["type"] == "node_telemetry"
    assert frame["node_exec_id"] == "uuid-node"
    assert frame["total_tokens"] == 15


def test_iteration_metadata_flattened():
    node = _fake_node(
        execution_id="uuid-it",
        node_id="it-child",
        node_type=BuiltinNodeTypes.CODE,
        title="Child",
    )
    nrr = NodeRunResult(
        metadata={
            MK.ITERATION_ID: "iter-1",
            MK.ITERATION_INDEX: 2,
            MK.PARALLEL_ID: "par-1",
        },
    )
    ev = NodeRunSucceededEvent(
        id="uuid-it",
        node_id="it-child",
        node_type=BuiltinNodeTypes.CODE,
        node_run_result=nrr,
        start_at=_dt(1),
        finished_at=_dt(2),
        in_iteration_id="iter-1",
    )
    layer = TelemetryLayer(_RecordingSink(), content_enabled=False)
    f = layer._build_frame(node, error=None, event=ev, predecessor=None, node_index=1)

    assert f["iteration_id"] == "iter-1"
    assert f["iteration_index"] == 2
    assert f["parallel_id"] == "par-1"


if __name__ == "__main__":
    raise SystemExit(pytest.main([__file__, "-q"]))
