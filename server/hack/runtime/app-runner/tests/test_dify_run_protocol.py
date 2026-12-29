from __future__ import annotations

from datetime import datetime
from decimal import Decimal
from typing import Any, ClassVar

from graphon.enums import BuiltinNodeTypes, WorkflowNodeExecutionStatus
from graphon.enums import WorkflowNodeExecutionMetadataKey as MetadataKey
from graphon.graph_events import (
    GraphRunStartedEvent,
    GraphRunSucceededEvent,
    NodeRunFailedEvent,
    NodeRunReasoningChunkEvent,
    NodeRunRetryEvent,
    NodeRunStartedEvent,
    NodeRunStreamChunkEvent,
    NodeRunSucceededEvent,
)
from graphon.model_runtime.entities import (
    SystemPromptMessage,
    UserPromptMessage,
)
from graphon.model_runtime.entities.llm_entities import LLMUsage
from graphon.node_events import NodeRunResult

from dify_run_protocol import DifyRunResponseContext, DifyRunResponseConverter
from dify_run_protocol.models import (
    NodeFinished,
    NodeStarted,
    ReasoningChunk,
    TextChunk,
)
from dify_run_protocol.values import truncated_prompt_file

NOW = datetime(2026, 8, 4, 9, 0, 0)


class RuntimeState:
    outputs: ClassVar[dict[str, str]] = {"answer": "done"}
    llm_usage = LLMUsage.empty_usage()
    total_tokens = 7
    node_run_steps = 1


def new_converter(
    response_mode: str = "streaming",
    *,
    invoke_from: str = "service-api",
) -> DifyRunResponseConverter:
    return DifyRunResponseConverter(
        DifyRunResponseContext(
            task_id="task-1",
            workflow_run_id="run-1",
            workflow_id="workflow-1",
            environment_id="environment-1",
            response_mode=response_mode,
            inputs={"query": "hello"},
            system_inputs={
                "files": [],
                "user_id": "user-1",
                "app_id": "app-1",
                "workflow_id": "workflow-1",
                "workflow_run_id": "run-1",
            },
            user_id="user-1",
            request_started_at_unix_nano=1_000_000_000,
            invoke_from=invoke_from,
        ),
        now=lambda: NOW,
    )


def test_workflow_stream_contract() -> None:
    converter = new_converter()

    started = converter.consume_event(GraphRunStartedEvent())
    assert started is not None
    assert started.model_dump(mode="json") == {
        "event": "workflow_started",
        "task_id": "task-1",
        "workflow_run_id": "run-1",
        "data": {
            "id": "run-1",
            "workflow_id": "workflow-1",
            "inputs": {
                "query": "hello",
                "sys.files": [],
                "sys.user_id": "user-1",
                "sys.app_id": "app-1",
                "sys.workflow_id": "workflow-1",
                "sys.workflow_run_id": "run-1",
            },
            "created_at": int(NOW.timestamp()),
            "reason": "initial",
        },
    }

    chunk = converter.consume_event(
        NodeRunStreamChunkEvent(
            id="node-run-1",
            node_id="llm",
            node_type=BuiltinNodeTypes.LLM,
            chunk="hello",
            selector=["llm", "text"],
            is_final=False,
        )
    )
    assert isinstance(chunk, TextChunk)
    assert chunk.data.text == "hello"
    assert chunk.data.from_variable_selector == ["llm", "text"]

    terminal = converter.terminal_response(
        GraphRunSucceededEvent(outputs={"answer": "done"}),
        RuntimeState(),
    )
    payload = terminal.public_payload.model_dump(mode="json")
    assert payload["event"] == "workflow_finished"
    assert payload["data"]["outputs"] == {"answer": "done"}
    assert payload["data"]["total_tokens"] == 7
    assert terminal.outcome.status == "succeeded"


def test_node_contract() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())
    started = converter.consume_event(
        NodeRunStartedEvent(
            id="node-run-1",
            node_id="llm",
            node_type=BuiltinNodeTypes.LLM,
            node_title="LLM",
            start_at=NOW,
        )
    )
    assert isinstance(started, NodeStarted)
    assert started.data.index == 1
    assert started.data.inputs is None

    finished = converter.consume_event(
        NodeRunSucceededEvent(
            id="node-run-1",
            node_id="llm",
            node_type=BuiltinNodeTypes.LLM,
            start_at=NOW,
            finished_at=NOW,
            node_run_result=NodeRunResult(
                status=WorkflowNodeExecutionStatus.SUCCEEDED,
                inputs={"query": "hello"},
                process_data={
                    "model_mode": "chat",
                    "prompts": [
                        SystemPromptMessage(content="Follow instructions."),
                        UserPromptMessage(content="hello"),
                    ],
                },
                outputs={"text": "done"},
                metadata={MetadataKey.TOTAL_PRICE: Decimal("0.001")},
            ),
        )
    )
    assert isinstance(finished, NodeFinished)
    assert finished.data.title == "LLM"
    assert finished.data.status == "succeeded"
    assert finished.data.process_data == {
        "model_mode": "chat",
        "prompts": [
            {
                "role": "system",
                "text": "Follow instructions.",
                "files": [],
            },
            {"role": "user", "text": "hello", "files": []},
        ],
    }
    assert finished.data.outputs == {"text": "done"}
    assert finished.data.execution_metadata == {"total_price": "0.001"}


def test_start_node_exposes_only_request_inputs() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())
    converter.consume_event(
        NodeRunStartedEvent(
            id="node-run-1",
            node_id="start",
            node_type=BuiltinNodeTypes.START,
            node_title="User Input",
            start_at=NOW,
        )
    )

    finished = converter.consume_event(
        NodeRunSucceededEvent(
            id="node-run-1",
            node_id="start",
            node_type=BuiltinNodeTypes.START,
            start_at=NOW,
            finished_at=NOW,
            node_run_result=NodeRunResult(
                status=WorkflowNodeExecutionStatus.SUCCEEDED,
                inputs={"files": [], "user_id": "user-1"},
                outputs={"query": "hello", "sys.app_id": "app-1"},
            ),
        )
    )

    assert isinstance(finished, NodeFinished)
    assert finished.data.inputs == {"query": "hello"}
    assert finished.data.outputs == {"query": "hello"}


def test_blocking_terminal_has_no_stream_event_name() -> None:
    converter = new_converter("blocking")
    converter.consume_event(GraphRunStartedEvent())

    terminal = converter.terminal_response(GraphRunSucceededEvent(), RuntimeState())

    assert "event" not in terminal.public_payload.model_dump(mode="json")


def test_node_finished_without_a_start_event_still_closes_the_node() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())

    finished = converter.consume_event(
        NodeRunSucceededEvent(
            id="node-run-1",
            node_id="llm",
            node_type=BuiltinNodeTypes.LLM,
            start_at=NOW,
            finished_at=NOW,
            node_run_result=NodeRunResult(
                status=WorkflowNodeExecutionStatus.SUCCEEDED,
            ),
        )
    )

    assert isinstance(finished, NodeFinished)
    assert finished.data.id == "node-run-1"
    assert finished.data.title == "llm"
    assert finished.data.created_at == int(NOW.timestamp())


def test_process_data_without_model_mode_keeps_every_prompt() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())
    converter.consume_event(
        NodeRunStartedEvent(
            id="node-run-1",
            node_id="llm",
            node_type=BuiltinNodeTypes.LLM,
            node_title="LLM",
            start_at=NOW,
        )
    )

    finished = converter.consume_event(
        NodeRunSucceededEvent(
            id="node-run-1",
            node_id="llm",
            node_type=BuiltinNodeTypes.LLM,
            start_at=NOW,
            finished_at=NOW,
            node_run_result=NodeRunResult(
                status=WorkflowNodeExecutionStatus.SUCCEEDED,
                process_data={
                    "prompts": [
                        SystemPromptMessage(content="Follow instructions."),
                        UserPromptMessage(content="hello"),
                    ],
                },
            ),
        )
    )

    assert isinstance(finished, NodeFinished)
    assert finished.data.process_data is not None
    prompts = finished.data.process_data["prompts"]
    assert [prompt["text"] for prompt in prompts] == ["Follow instructions.", "hello"]


def test_short_prompt_file_is_left_intact() -> None:
    assert truncated_prompt_file("abc") == "abc"
    assert truncated_prompt_file("x" * 20) == "x" * 20
    assert truncated_prompt_file("y" * 21) == "y" * 10 + "...[TRUNCATED]..." + "y" * 10


def _reasoning(chunk: str, *, is_final: bool = False) -> NodeRunReasoningChunkEvent:
    return NodeRunReasoningChunkEvent(
        id="node-run-1",
        node_id="llm",
        node_type=BuiltinNodeTypes.LLM,
        chunk=chunk,
        selector=["llm", "reasoning_content"],
        is_final=is_final,
    )


def test_separated_reasoning_streams_beside_the_answer() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())

    event = converter.consume_event(_reasoning("think"))

    assert isinstance(event, ReasoningChunk)
    assert converter.encode(event) == {
        "event": "reasoning_chunk",
        "task_id": "task-1",
        "workflow_run_id": "run-1",
        "data": {
            "message_id": None,
            "reasoning": "think",
            "node_id": "llm",
            "is_final": False,
        },
    }


def test_the_thinking_finished_marker_survives_an_empty_chunk() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())

    assert converter.consume_event(_reasoning("")) is None

    final = converter.consume_event(_reasoning("", is_final=True))
    assert isinstance(final, ReasoningChunk)
    assert final.data.is_final


def _node_events(converter: DifyRunResponseConverter) -> tuple[Any, Any]:
    converter.consume_event(GraphRunStartedEvent())
    started = converter.consume_event(
        NodeRunStartedEvent(
            id="node-run-1",
            node_id="llm",
            node_type=BuiltinNodeTypes.LLM,
            node_title="LLM",
            start_at=NOW,
        )
    )
    finished = converter.consume_event(
        NodeRunFailedEvent(
            id="node-run-1",
            node_id="llm",
            node_type=BuiltinNodeTypes.LLM,
            start_at=NOW,
            finished_at=NOW,
            error="node blew up",
            node_run_result=NodeRunResult(
                status=WorkflowNodeExecutionStatus.FAILED,
                inputs={"query": "hello"},
                process_data={"model_mode": "chat"},
                outputs={"text": "half"},
                error="node blew up",
                metadata={MetadataKey.TOTAL_PRICE: Decimal("0.001")},
            ),
        )
    )
    assert started is not None
    assert finished is not None
    return started, finished


def test_a_webapp_reads_a_node_without_its_detail() -> None:
    converter = new_converter(invoke_from="web-app")

    started, finished = _node_events(converter)

    assert converter.encode(started)["data"] == {
        "id": "node-run-1",
        "node_id": "llm",
        "node_type": "llm",
        "title": "LLM",
        "index": 1,
        "predecessor_node_id": None,
        "inputs": None,
        "created_at": int(NOW.timestamp()),
        "extras": {},
        "iteration_id": None,
        "loop_id": None,
    }
    assert converter.encode(finished)["data"] == {
        "id": "node-run-1",
        "node_id": "llm",
        "node_type": "llm",
        "title": "LLM",
        "index": 1,
        "predecessor_node_id": None,
        "inputs": None,
        "process_data": None,
        "outputs": None,
        "status": "failed",
        "error": None,
        "elapsed_time": 0.0,
        "execution_metadata": None,
        "created_at": int(NOW.timestamp()),
        "finished_at": int(NOW.timestamp()),
        "files": [],
        "iteration_id": None,
        "loop_id": None,
    }


def test_the_service_api_reads_every_node_field() -> None:
    converter = new_converter()

    started, finished = _node_events(converter)

    started_data = converter.encode(started)["data"]
    assert started_data["inputs_truncated"] is False
    assert started_data["agent_strategy"] is None
    finished_data = converter.encode(finished)["data"]
    assert finished_data["inputs"] == {"query": "hello"}
    assert finished_data["process_data"] == {"model_mode": "chat"}
    assert finished_data["outputs"] == {"text": "half"}
    assert finished_data["error"] == "node blew up"
    assert finished_data["execution_metadata"] == {"total_price": "0.001"}
    assert finished_data["outputs_truncated"] is False


def test_a_webapp_keeps_the_detail_of_a_node_retry() -> None:
    converter = new_converter(invoke_from="web-app")
    converter.consume_event(GraphRunStartedEvent())

    retry = converter.consume_event(
        NodeRunRetryEvent(
            id="node-run-1",
            node_id="llm",
            node_type=BuiltinNodeTypes.LLM,
            node_title="LLM",
            start_at=NOW,
            error="first attempt failed",
            retry_index=1,
            node_run_result=NodeRunResult(
                status=WorkflowNodeExecutionStatus.RETRY,
                inputs={"query": "hello"},
                error="first attempt failed",
            ),
        )
    )
    assert retry is not None

    # Dify trims node_started and node_finished only; a retry keeps its detail
    # whoever asked for the run.
    data = converter.encode(retry)["data"]
    assert data["inputs"] == {"query": "hello"}
    assert data["error"] == "first attempt failed"
