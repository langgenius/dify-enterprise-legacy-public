from __future__ import annotations

from datetime import datetime, timedelta
from typing import Any

from graphon.enums import BuiltinNodeTypes, WorkflowNodeExecutionStatus
from graphon.file import FILE_MODEL_IDENTITY
from graphon.graph_events import (
    GraphRunAbortedEvent,
    GraphRunFailedEvent,
    GraphRunStartedEvent,
    GraphRunSucceededEvent,
    NodeRunExceptionEvent,
    NodeRunReasoningChunkEvent,
    NodeRunStreamChunkEvent,
    NodeRunSucceededEvent,
    NodeRunVariableUpdatedEvent,
)
from graphon.model_runtime.entities.llm_entities import LLMUsage
from graphon.node_events import NodeRunResult
from graphon.variables.variables import StringVariable

from dify_run_protocol import DifyRunResponseContext, DifyRunResponseConverter
from dify_run_protocol.models import (
    ChatReasoningChunk,
    Message,
    MessageEnd,
    TextChunk,
)

NOW = datetime(2026, 8, 20, 9, 0, 0)
CONVERSATION_ID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
MESSAGE_ID = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"


def _utc_unix_nano(value: datetime) -> int:
    elapsed = value - datetime(1970, 1, 1)
    return (
        elapsed.days * 86_400 + elapsed.seconds
    ) * 1_000_000_000 + elapsed.microseconds * 1_000


class RuntimeState:
    llm_usage = LLMUsage.empty_usage()
    total_tokens = 7
    node_run_steps = 1

    def __init__(self, outputs: dict[str, Any] | None = None) -> None:
        self.outputs = outputs if outputs is not None else {"answer": "done"}


def new_converter(
    response_mode: str = "streaming",
    *,
    chat: bool = True,
    invoke_from: str = "service-api",
) -> DifyRunResponseConverter:
    return DifyRunResponseConverter(
        DifyRunResponseContext(
            task_id="task-1",
            workflow_run_id="run-1",
            workflow_id="workflow-1",
            environment_id="environment-1",
            response_mode=response_mode,
            inputs={},
            system_inputs={
                "files": [],
                "user_id": "user-1",
                "app_id": "app-1",
                "workflow_id": "workflow-1",
                "workflow_run_id": "run-1",
            },
            user_id="user-1",
            request_started_at_unix_nano=_utc_unix_nano(NOW),
            conversation_id=CONVERSATION_ID if chat else "",
            message_id=MESSAGE_ID if chat else "",
            invoke_from=invoke_from,
        ),
        now=lambda: NOW,
    )


def _chunk() -> NodeRunStreamChunkEvent:
    return NodeRunStreamChunkEvent(
        id="node-run-1",
        node_id="llm",
        node_type=BuiltinNodeTypes.LLM,
        chunk="hel",
        selector=["llm", "text"],
        is_final=False,
    )


def _reasoning(chunk: str, *, is_final: bool = False) -> NodeRunReasoningChunkEvent:
    return NodeRunReasoningChunkEvent(
        id="node-run-1",
        node_id="llm",
        node_type=BuiltinNodeTypes.LLM,
        chunk=chunk,
        selector=["llm", "reasoning_content"],
        is_final=is_final,
    )


def _file(file_id: str) -> dict[str, Any]:
    return {
        "dify_model_identity": FILE_MODEL_IDENTITY,
        "type": "image",
        "transfer_method": "tool_file",
        "related_id": file_id,
        "filename": f"{file_id}.png",
        "extension": ".png",
        "mime_type": "image/png",
        "size": 11,
    }


def _succeeded(
    node_type: str,
    outputs: dict[str, Any],
    *,
    in_iteration_id: str | None = None,
) -> NodeRunSucceededEvent:
    return NodeRunSucceededEvent(
        id=f"node-run-{node_type}",
        node_id=node_type,
        node_type=node_type,
        start_at=NOW,
        finished_at=NOW,
        in_iteration_id=in_iteration_id,
        node_run_result=NodeRunResult(
            status=WorkflowNodeExecutionStatus.SUCCEEDED,
            outputs=outputs,
        ),
    )


def _variable_updated(selector: list[str]) -> NodeRunVariableUpdatedEvent:
    return NodeRunVariableUpdatedEvent(
        id="node-run-2",
        node_id="assigner",
        node_type=BuiltinNodeTypes.VARIABLE_ASSIGNER,
        variable=StringVariable(
            name=selector[-1],
            value="cats",
            selector=selector,
        ),
    )


def test_chat_streams_message_instead_of_text_chunk() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())

    event = converter.consume_event(_chunk())

    assert isinstance(event, Message)
    assert converter.encode(event) == {
        "event": "message",
        "task_id": "task-1",
        "id": MESSAGE_ID,
        "answer": "hel",
        "from_variable_selector": ["llm", "text"],
        "conversation_id": CONVERSATION_ID,
        "message_id": MESSAGE_ID,
        "created_at": int(NOW.timestamp()),
    }


def test_chat_outcome_uses_stream_boundaries_for_message_timing() -> None:
    times = iter(
        [
            NOW,
            NOW + timedelta(milliseconds=400),
            NOW + timedelta(milliseconds=900),
            NOW + timedelta(seconds=2),
        ]
    )
    converter = DifyRunResponseConverter(
        DifyRunResponseContext(
            task_id="task-1",
            workflow_run_id="run-1",
            workflow_id="workflow-1",
            environment_id="environment-1",
            response_mode="streaming",
            inputs={},
            system_inputs={
                "files": [],
                "user_id": "user-1",
                "app_id": "app-1",
                "workflow_id": "workflow-1",
                "workflow_run_id": "run-1",
            },
            user_id="user-1",
            request_started_at_unix_nano=_utc_unix_nano(NOW),
            conversation_id=CONVERSATION_ID,
            message_id=MESSAGE_ID,
            invoke_from="service-api",
        ),
        now=lambda: next(times),
    )

    converter.consume_event(GraphRunStartedEvent())
    converter.consume_event(_chunk())
    converter.consume_event(_chunk().model_copy(update={"chunk": "lo"}))
    terminal = converter.terminal_response(
        GraphRunSucceededEvent(outputs={"answer": "hello"}), RuntimeState()
    )

    assert terminal.chat is not None
    started_at = terminal.chat["request_started_at_unix_nano"]
    assert started_at == _utc_unix_nano(NOW)
    assert terminal.chat["request_finished_at_unix_nano"] - started_at == 2_000_000_000
    assert terminal.chat["first_output_at_unix_nano"] - started_at == 400_000_000
    assert terminal.chat["last_output_at_unix_nano"] - started_at == 900_000_000


def test_chat_outcome_omits_token_boundaries_without_streamed_text() -> None:
    times = iter([NOW, NOW + timedelta(seconds=1)])
    converter = DifyRunResponseConverter(
        DifyRunResponseContext(
            task_id="task-1",
            workflow_run_id="run-1",
            workflow_id="workflow-1",
            environment_id="environment-1",
            response_mode="streaming",
            inputs={},
            system_inputs={
                "files": [],
                "user_id": "user-1",
                "app_id": "app-1",
                "workflow_id": "workflow-1",
                "workflow_run_id": "run-1",
            },
            user_id="user-1",
            request_started_at_unix_nano=_utc_unix_nano(NOW),
            conversation_id=CONVERSATION_ID,
            message_id=MESSAGE_ID,
            invoke_from="service-api",
        ),
        now=lambda: next(times),
    )

    converter.consume_event(GraphRunStartedEvent())
    converter.consume_event(_chunk().model_copy(update={"chunk": "   "}))
    terminal = converter.terminal_response(
        GraphRunSucceededEvent(outputs={"answer": ""}), RuntimeState()
    )

    assert terminal.chat is not None
    assert "first_output_at_unix_nano" not in terminal.chat
    assert "last_output_at_unix_nano" not in terminal.chat


def test_workflow_profile_keeps_text_chunk_and_no_envelope() -> None:
    converter = new_converter(chat=False)
    converter.consume_event(GraphRunStartedEvent())

    event = converter.consume_event(_chunk())

    assert isinstance(event, TextChunk)
    assert "conversation_id" not in converter.encode(event)


# Dify's consumer stops reading at workflow_finished, so a client that follows
# its semantics never sees a message_end sent after it -- and loses the answer's
# usage and files with it.
def test_chat_terminal_sends_message_end_before_workflow_finished() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())

    terminal = converter.terminal_response(
        GraphRunSucceededEvent(outputs={"answer": "done"}), RuntimeState()
    )

    assert [converter.encode(model)["event"] for model in terminal.stream_events] == [
        "message_end"
    ]
    assert isinstance(terminal.stream_events[0], MessageEnd)
    leading = converter.encode(terminal.stream_events[0])
    assert leading["id"] == MESSAGE_ID
    assert leading["conversation_id"] == CONVERSATION_ID
    assert leading["metadata"]["usage"]["total_tokens"] == 0
    assert converter.encode(terminal.public_payload)["event"] == "workflow_finished"
    assert terminal.outcome.status == "succeeded"


def test_workflow_terminal_keeps_a_single_workflow_finished() -> None:
    converter = new_converter(chat=False)
    converter.consume_event(GraphRunStartedEvent())

    terminal = converter.terminal_response(
        GraphRunSucceededEvent(outputs={"answer": "done"}), RuntimeState()
    )

    assert terminal.stream_events == ()
    assert terminal.chat is None
    assert converter.encode(terminal.public_payload)["event"] == "workflow_finished"


def test_blocking_chat_leaves_the_envelope_to_the_runner() -> None:
    converter = new_converter("blocking")
    converter.consume_event(GraphRunStartedEvent())
    converter.consume_event(_chunk())

    terminal = converter.terminal_response(
        GraphRunSucceededEvent(outputs={"answer": "done"}), RuntimeState()
    )

    assert "conversation_id" not in converter.encode(terminal.public_payload)
    assert terminal.chat is not None
    assert terminal.chat["first_output_at_unix_nano"] == _utc_unix_nano(NOW)
    assert terminal.chat["last_output_at_unix_nano"] == _utc_unix_nano(NOW)


def test_conversation_writes_reach_the_commit_and_never_the_stream() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())

    assert converter.consume_event(_variable_updated(["conversation", "topic"])) is None
    assert converter.consume_event(_variable_updated(["node-1", "scratch"])) is None

    terminal = converter.terminal_response(
        GraphRunSucceededEvent(outputs={"answer": "done"}), RuntimeState()
    )

    chat: dict[str, Any] = terminal.chat or {}
    assert chat["variable_updates"] == [
        {"name": "topic", "value_type": "string", "data": '"cats"'}
    ]


def test_only_the_last_write_of_a_conversation_variable_survives() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())
    first = _variable_updated(["conversation", "topic"])
    second = first.model_copy(
        update={"variable": first.variable.model_copy(update={"value": "dogs"})}
    )

    converter.consume_event(first)
    converter.consume_event(second)

    terminal = converter.terminal_response(
        GraphRunSucceededEvent(outputs={"answer": "done"}), RuntimeState()
    )
    chat: dict[str, Any] = terminal.chat or {}
    assert chat["variable_updates"] == [
        {"name": "topic", "value_type": "string", "data": '"dogs"'}
    ]


def test_chat_streams_reasoning_on_a_channel_of_its_own() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())

    event = converter.consume_event(_reasoning("think"))

    assert isinstance(event, ChatReasoningChunk)
    assert converter.encode(event) == {
        "event": "reasoning_chunk",
        "task_id": "task-1",
        "data": {
            "message_id": MESSAGE_ID,
            "reasoning": "think",
            "node_id": "llm",
            "is_final": False,
        },
        "conversation_id": CONVERSATION_ID,
        "message_id": MESSAGE_ID,
        "created_at": int(NOW.timestamp()),
    }


# The order these leave the runner in is what a client following Dify's
# semantics sees, since it stops reading at workflow_finished.
def test_chat_terminal_frame_order_per_path() -> None:
    for event, want in (
        (
            GraphRunSucceededEvent(outputs={"answer": "done"}),
            ["message_end", "workflow_finished"],
        ),
        (GraphRunFailedEvent(error="node blew up"), ["workflow_finished"]),
        (
            GraphRunAbortedEvent(reason="cancelled by client"),
            ["message_end", "workflow_finished"],
        ),
    ):
        converter = new_converter()
        converter.consume_event(GraphRunStartedEvent())

        terminal = converter.terminal_response(event, RuntimeState())

        frames = [*terminal.stream_events, terminal.public_payload]
        assert [converter.encode(frame)["event"] for frame in frames] == want


def test_a_failed_chat_turn_ends_on_workflow_finished() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())

    terminal = converter.terminal_response(
        GraphRunFailedEvent(error="node blew up"), RuntimeState()
    )

    assert terminal.stream_events == ()
    finished = converter.encode(terminal.public_payload)
    assert finished["event"] == "workflow_finished"
    assert finished["data"]["status"] == "failed"
    assert finished["data"]["error"] == "node blew up"
    assert finished["conversation_id"] == CONVERSATION_ID
    assert finished["message_id"] == MESSAGE_ID


def test_a_failed_chat_turn_still_reaches_the_ledger() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())

    terminal = converter.terminal_response(
        GraphRunFailedEvent(error="node blew up"), RuntimeState()
    )

    assert terminal.outcome.status == "failed"
    assert terminal.outcome.error == "node blew up"
    assert terminal.chat is not None
    assert terminal.chat["metadata"]["usage"]["total_tokens"] == 0


def test_a_stopped_chat_turn_still_sends_message_end() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())

    terminal = converter.terminal_response(
        GraphRunAbortedEvent(reason="cancelled by client"), RuntimeState()
    )

    assert isinstance(terminal.stream_events[0], MessageEnd)
    finished = converter.encode(terminal.public_payload)
    assert finished["event"] == "workflow_finished"
    assert finished["data"]["status"] == "stopped"


def test_a_webapp_message_end_carries_no_usage() -> None:
    converter = new_converter(invoke_from="web-app")
    converter.consume_event(GraphRunStartedEvent())

    terminal = converter.terminal_response(
        GraphRunSucceededEvent(outputs={"answer": "done"}), RuntimeState()
    )

    message_end = converter.encode(terminal.stream_events[0])
    assert message_end["event"] == "message_end"
    assert message_end["metadata"] == {}
    # The ledger still gets the usage the frame no longer carries.
    assert terminal.chat is not None
    assert terminal.chat["metadata"]["usage"]["total_tokens"] == 0


def test_a_file_an_llm_node_produced_reaches_the_answer() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())
    converter.consume_event(_succeeded(BuiltinNodeTypes.LLM, {"files": [_file("f1")]}))

    terminal = converter.terminal_response(
        GraphRunSucceededEvent(outputs={"answer": "done"}), RuntimeState()
    )

    message_end = converter.encode(terminal.stream_events[0])
    assert [file["related_id"] for file in message_end["files"]] == ["f1"]
    assert terminal.chat is not None
    assert terminal.chat["files"] == [
        {
            "id": "f1",
            "kind": "tool",
            "name": "f1.png",
            "extension": ".png",
            "mime_type": "image/png",
            "size": 11,
        }
    ]


def test_a_file_an_answer_node_produced_reaches_the_answer() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())
    converter.consume_event(
        _succeeded(BuiltinNodeTypes.ANSWER, {"answer": "here", "files": [_file("f1")]})
    )

    terminal = converter.terminal_response(
        GraphRunSucceededEvent(outputs={"answer": "here"}), RuntimeState()
    )

    message_end = converter.encode(terminal.stream_events[0])
    assert [file["related_id"] for file in message_end["files"]] == ["f1"]


def test_a_file_the_end_node_produced_reaches_the_answer_once() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())
    converter.consume_event(_succeeded(BuiltinNodeTypes.END, {"report": _file("f1")}))
    outputs = {"report": _file("f1")}

    terminal = converter.terminal_response(
        GraphRunSucceededEvent(outputs=outputs), RuntimeState(outputs)
    )

    message_end = converter.encode(terminal.stream_events[0])
    assert [file["related_id"] for file in message_end["files"]] == ["f1"]
    finished = converter.encode(terminal.public_payload)
    assert [file["related_id"] for file in finished["data"]["files"]] == ["f1"]


# The run's own files are what it ends holding; the answer's are what its nodes
# produced along the way. A run that carries neither to the other keeps them
# apart.
def test_workflow_finished_keeps_only_the_runs_own_output_files() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())
    converter.consume_event(_succeeded(BuiltinNodeTypes.LLM, {"files": [_file("f1")]}))
    outputs = {"report": _file("f2")}

    terminal = converter.terminal_response(
        GraphRunSucceededEvent(outputs=outputs), RuntimeState(outputs)
    )

    finished = converter.encode(terminal.public_payload)
    assert [file["related_id"] for file in finished["data"]["files"]] == ["f2"]
    message_end = converter.encode(terminal.stream_events[0])
    assert [file["related_id"] for file in message_end["files"]] == ["f1"]


def test_files_produced_inside_a_container_reach_the_answer() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())
    for file_id in ("f1", "f2"):
        converter.consume_event(
            _succeeded(
                BuiltinNodeTypes.LLM,
                {"files": [_file(file_id)]},
                in_iteration_id="iteration",
            )
        )

    terminal = converter.terminal_response(
        GraphRunSucceededEvent(outputs={"answer": "done"}), RuntimeState()
    )

    message_end = converter.encode(terminal.stream_events[0])
    assert [file["related_id"] for file in message_end["files"]] == ["f1", "f2"]


def test_only_files_a_succeeded_answering_node_produced_are_recorded() -> None:
    converter = new_converter()
    converter.consume_event(GraphRunStartedEvent())
    converter.consume_event(_succeeded(BuiltinNodeTypes.TOOL, {"files": [_file("f1")]}))
    converter.consume_event(
        NodeRunExceptionEvent(
            id="node-run-llm",
            node_id="llm",
            node_type=BuiltinNodeTypes.LLM,
            error="model refused",
            start_at=NOW,
            finished_at=NOW,
            node_run_result=NodeRunResult(
                status=WorkflowNodeExecutionStatus.EXCEPTION,
                outputs={"files": [_file("f2")]},
            ),
        )
    )

    terminal = converter.terminal_response(
        GraphRunSucceededEvent(outputs={"answer": "done"}), RuntimeState()
    )

    assert converter.encode(terminal.stream_events[0])["files"] == []


def test_the_workflow_profile_records_no_answer_files() -> None:
    converter = new_converter(chat=False)
    converter.consume_event(GraphRunStartedEvent())
    converter.consume_event(_succeeded(BuiltinNodeTypes.LLM, {"files": [_file("f1")]}))
    outputs = {"report": _file("f2")}

    terminal = converter.terminal_response(
        GraphRunSucceededEvent(outputs=outputs), RuntimeState(outputs)
    )

    assert terminal.stream_events == ()
    assert terminal.chat is None
    finished = converter.encode(terminal.public_payload)
    assert [file["related_id"] for file in finished["data"]["files"]] == ["f2"]
