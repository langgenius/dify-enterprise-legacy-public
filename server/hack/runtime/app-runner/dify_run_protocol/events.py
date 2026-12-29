from __future__ import annotations

from collections.abc import Callable, Mapping
from dataclasses import dataclass
from datetime import datetime
from enum import Enum
from typing import Any, Protocol

from graphon.enums import BuiltinNodeTypes
from graphon.graph_events import (
    GraphRunStartedEvent,
    NodeRunExceptionEvent,
    NodeRunFailedEvent,
    NodeRunIterationFailedEvent,
    NodeRunIterationNextEvent,
    NodeRunIterationStartedEvent,
    NodeRunIterationSucceededEvent,
    NodeRunLoopFailedEvent,
    NodeRunLoopNextEvent,
    NodeRunLoopStartedEvent,
    NodeRunLoopSucceededEvent,
    NodeRunReasoningChunkEvent,
    NodeRunRetryEvent,
    NodeRunStartedEvent,
    NodeRunStreamChunkEvent,
    NodeRunSucceededEvent,
)

from dify_run_protocol import values
from dify_run_protocol.models import (
    ChatReasoningChunk,
    ContainerCompletedData,
    ContainerStartedData,
    IterationCompleted,
    IterationNext,
    IterationNextData,
    IterationStarted,
    LoopCompleted,
    LoopNext,
    LoopNextData,
    LoopStarted,
    Message,
    MessageEnd,
    NodeFinished,
    NodeFinishedData,
    NodeRetry,
    NodeRetryData,
    NodeStarted,
    NodeStartedData,
    ReasoningChunk,
    ReasoningChunkData,
    TextChunk,
    TextChunkData,
    WorkflowStarted,
    WorkflowStartedData,
)

_CONTAINER_NODE_TYPES = frozenset({BuiltinNodeTypes.ITERATION, BuiltinNodeTypes.LOOP})


@dataclass(frozen=True, slots=True)
class DifyRunResponseContext:
    task_id: str
    workflow_run_id: str
    workflow_id: str
    environment_id: str
    response_mode: str
    inputs: Mapping[str, Any]
    system_inputs: Mapping[str, Any]
    user_id: str
    request_started_at_unix_nano: int
    # Only a chat turn has these; their presence is what selects the chat
    # profile, since the DSL import plan does not carry the app mode.
    conversation_id: str = ""
    message_id: str = ""
    invoke_from: str = ""


@dataclass(frozen=True, slots=True)
class NodeSnapshot:
    title: str
    index: int
    started_at: datetime
    iteration_id: str | None
    loop_id: str | None


class _TimedNodeEvent(Protocol):
    node_id: str
    start_at: datetime
    in_iteration_id: str | None
    in_loop_id: str | None


def snapshot_from_event(event: _TimedNodeEvent) -> NodeSnapshot:
    # Also stands in for a start event never seen: graphon's
    # ResponseStreamFilter can drop a node's start while its finish arrives.
    return NodeSnapshot(
        title=getattr(event, "node_title", None) or event.node_id,
        index=1,
        started_at=event.start_at,
        iteration_id=event.in_iteration_id,
        loop_id=event.in_loop_id,
    )


def workflow_started(
    context: DifyRunResponseContext,
    event: GraphRunStartedEvent,
    started_at: datetime,
) -> WorkflowStarted:
    reason = event.reason.value if isinstance(event.reason, Enum) else str(event.reason)
    return WorkflowStarted(
        task_id=context.task_id,
        workflow_run_id=context.workflow_run_id,
        data=WorkflowStartedData(
            id=context.workflow_run_id,
            workflow_id=context.workflow_id,
            inputs=_workflow_inputs(context),
            created_at=int(started_at.timestamp()),
            reason=reason,
        ),
    )


def text_chunk(
    context: DifyRunResponseContext,
    event: NodeRunStreamChunkEvent,
) -> TextChunk:
    return TextChunk(
        task_id=context.task_id,
        workflow_run_id=context.workflow_run_id,
        data=TextChunkData(
            text=event.chunk,
            from_variable_selector=list(event.selector),
        ),
    )


def reasoning_chunk(
    context: DifyRunResponseContext,
    event: NodeRunReasoningChunkEvent,
) -> ReasoningChunk:
    return ReasoningChunk(
        task_id=context.task_id,
        workflow_run_id=context.workflow_run_id,
        data=ReasoningChunkData(
            message_id=None,
            reasoning=event.chunk,
            node_id=event.node_id,
            is_final=event.is_final,
        ),
    )


def message(
    context: DifyRunResponseContext,
    event: NodeRunStreamChunkEvent,
) -> Message:
    return Message(
        task_id=context.task_id,
        id=context.message_id,
        answer=event.chunk,
        from_variable_selector=list(event.selector),
    )


def chat_reasoning_chunk(
    context: DifyRunResponseContext,
    event: NodeRunReasoningChunkEvent,
) -> ChatReasoningChunk:
    return ChatReasoningChunk(
        task_id=context.task_id,
        data=ReasoningChunkData(
            message_id=context.message_id,
            reasoning=event.chunk,
            node_id=event.node_id,
            is_final=event.is_final,
        ),
    )


def message_end(
    context: DifyRunResponseContext,
    *,
    metadata: dict[str, Any],
    files: list[dict[str, Any]] | None,
) -> MessageEnd:
    return MessageEnd(
        task_id=context.task_id,
        id=context.message_id,
        metadata=metadata,
        files=files,
    )


def node_started(
    context: DifyRunResponseContext,
    event: NodeRunStartedEvent,
    nodes: dict[str, NodeSnapshot],
) -> NodeStarted | None:
    if event.node_type in _CONTAINER_NODE_TYPES:
        return None

    snapshot = snapshot_from_event(event)
    nodes[event.id] = snapshot
    return NodeStarted(
        task_id=context.task_id,
        workflow_run_id=context.workflow_run_id,
        data=NodeStartedData(
            id=event.id,
            node_id=event.node_id,
            node_type=event.node_type,
            title=snapshot.title,
            index=snapshot.index,
            predecessor_node_id=None,
            inputs=None,
            inputs_truncated=False,
            created_at=int(snapshot.started_at.timestamp()),
            extras={},
            iteration_id=snapshot.iteration_id,
            loop_id=snapshot.loop_id,
            agent_strategy=None,
        ),
    )


def node_finished(
    context: DifyRunResponseContext,
    event: NodeRunSucceededEvent | NodeRunFailedEvent | NodeRunExceptionEvent,
    nodes: dict[str, NodeSnapshot],
    *,
    now: Callable[[], datetime],
) -> NodeFinished | None:
    if event.node_type in _CONTAINER_NODE_TYPES:
        return None

    snapshot = nodes.pop(event.id, None) or snapshot_from_event(event)
    finished_at = event.finished_at or now()
    if isinstance(event, NodeRunSucceededEvent):
        status = "succeeded"
    elif isinstance(event, NodeRunFailedEvent):
        status = "failed"
    else:
        status = "exception"
    result = event.node_run_result
    error = result.error or getattr(event, "error", None) or None
    inputs = result.inputs
    outputs = result.outputs
    if event.node_type == BuiltinNodeTypes.START:
        inputs = context.inputs
        outputs = context.inputs
    return NodeFinished(
        task_id=context.task_id,
        workflow_run_id=context.workflow_run_id,
        data=NodeFinishedData(
            id=event.id,
            node_id=event.node_id,
            node_type=event.node_type,
            title=snapshot.title,
            index=snapshot.index,
            predecessor_node_id=None,
            inputs=values.encode_mapping(inputs),
            inputs_truncated=False,
            process_data=values.encode_process_data(result.process_data),
            process_data_truncated=False,
            outputs=values.encode_mapping(outputs),
            outputs_truncated=False,
            status=status,
            error=error,
            elapsed_time=(finished_at - snapshot.started_at).total_seconds(),
            execution_metadata=execution_metadata(result.metadata, snapshot),
            created_at=int(snapshot.started_at.timestamp()),
            finished_at=int(finished_at.timestamp()),
            files=values.output_files(result.outputs),
            iteration_id=snapshot.iteration_id,
            loop_id=snapshot.loop_id,
        ),
    )


def node_retry(
    context: DifyRunResponseContext,
    event: NodeRunRetryEvent,
    nodes: dict[str, NodeSnapshot],
    *,
    now: Callable[[], datetime],
) -> NodeRetry | None:
    if event.node_type in _CONTAINER_NODE_TYPES:
        return None

    snapshot = nodes.get(event.id) or snapshot_from_event(event)
    finished_at = now()
    result = event.node_run_result
    return NodeRetry(
        task_id=context.task_id,
        workflow_run_id=context.workflow_run_id,
        data=NodeRetryData(
            id=event.id,
            node_id=event.node_id,
            node_type=event.node_type,
            title=snapshot.title,
            index=snapshot.index,
            predecessor_node_id=None,
            inputs=values.encode_mapping(result.inputs),
            inputs_truncated=False,
            process_data=values.encode_process_data(result.process_data),
            process_data_truncated=False,
            outputs=values.encode_mapping(result.outputs),
            outputs_truncated=False,
            status="retry",
            error=event.error,
            elapsed_time=(finished_at - event.start_at).total_seconds(),
            execution_metadata=execution_metadata(result.metadata, snapshot),
            created_at=int(snapshot.started_at.timestamp()),
            finished_at=int(finished_at.timestamp()),
            files=values.output_files(result.outputs),
            iteration_id=snapshot.iteration_id,
            loop_id=snapshot.loop_id,
            retry_index=event.retry_index,
        ),
    )


def execution_metadata(
    metadata: Mapping[Any, Any],
    snapshot: NodeSnapshot,
) -> dict[str, Any] | None:
    encoded = values.encode_mapping(metadata)
    if (total_price := encoded.get("total_price")) is not None:
        encoded["total_price"] = str(total_price)
    if snapshot.iteration_id:
        encoded["iteration_id"] = snapshot.iteration_id
    if snapshot.loop_id:
        encoded["loop_id"] = snapshot.loop_id
    return encoded or None


def iteration_started(
    context: DifyRunResponseContext,
    event: NodeRunIterationStartedEvent,
    *,
    now: Callable[[], datetime],
) -> IterationStarted:
    return IterationStarted(
        task_id=context.task_id,
        workflow_run_id=context.workflow_run_id,
        data=_container_started_data(event, now=now),
    )


def loop_started(
    context: DifyRunResponseContext,
    event: NodeRunLoopStartedEvent,
    *,
    now: Callable[[], datetime],
) -> LoopStarted:
    return LoopStarted(
        task_id=context.task_id,
        workflow_run_id=context.workflow_run_id,
        data=_container_started_data(event, now=now),
    )


def iteration_next(
    context: DifyRunResponseContext,
    event: NodeRunIterationNextEvent,
    *,
    now: Callable[[], datetime],
) -> IterationNext:
    return IterationNext(
        task_id=context.task_id,
        workflow_run_id=context.workflow_run_id,
        data=IterationNextData(
            id=event.node_id,
            node_id=event.node_id,
            node_type=event.node_type,
            title=event.node_title,
            index=event.index,
            created_at=int(now().timestamp()),
            extras={},
        ),
    )


def loop_next(
    context: DifyRunResponseContext,
    event: NodeRunLoopNextEvent,
    *,
    now: Callable[[], datetime],
) -> LoopNext:
    return LoopNext(
        task_id=context.task_id,
        workflow_run_id=context.workflow_run_id,
        data=LoopNextData(
            id=event.node_id,
            node_id=event.node_id,
            node_type=event.node_type,
            title=event.node_title,
            index=event.index,
            created_at=int(now().timestamp()),
            pre_loop_output={},
            extras={},
        ),
    )


def iteration_completed(
    context: DifyRunResponseContext,
    event: NodeRunIterationSucceededEvent | NodeRunIterationFailedEvent,
    *,
    now: Callable[[], datetime],
) -> IterationCompleted:
    return IterationCompleted(
        task_id=context.task_id,
        workflow_run_id=context.workflow_run_id,
        data=_container_completed_data(event, now=now),
    )


def loop_completed(
    context: DifyRunResponseContext,
    event: NodeRunLoopSucceededEvent | NodeRunLoopFailedEvent,
    *,
    now: Callable[[], datetime],
) -> LoopCompleted:
    return LoopCompleted(
        task_id=context.task_id,
        workflow_run_id=context.workflow_run_id,
        data=_container_completed_data(event, now=now),
    )


def _container_started_data(
    event: NodeRunIterationStartedEvent | NodeRunLoopStartedEvent,
    *,
    now: Callable[[], datetime],
) -> ContainerStartedData:
    return ContainerStartedData(
        id=event.node_id,
        node_id=event.node_id,
        node_type=event.node_type,
        title=event.node_title,
        created_at=int(now().timestamp()),
        extras={},
        metadata=values.encode_mapping(event.metadata),
        inputs=values.encode_mapping(event.inputs),
        inputs_truncated=False,
    )


def _container_completed_data(
    event: (
        NodeRunIterationSucceededEvent
        | NodeRunIterationFailedEvent
        | NodeRunLoopSucceededEvent
        | NodeRunLoopFailedEvent
    ),
    *,
    now: Callable[[], datetime],
) -> ContainerCompletedData:
    finished_at = now()
    failed = isinstance(
        event,
        (NodeRunIterationFailedEvent, NodeRunLoopFailedEvent),
    )
    metadata = values.encode_mapping(event.metadata)
    total_tokens = metadata.get("total_tokens", 0)
    if not isinstance(total_tokens, int):
        total_tokens = 0
    return ContainerCompletedData(
        id=event.node_id,
        node_id=event.node_id,
        node_type=event.node_type,
        title=event.node_title,
        outputs=values.encode_mapping(event.outputs),
        outputs_truncated=False,
        created_at=int(finished_at.timestamp()),
        extras={},
        inputs=values.encode_mapping(event.inputs),
        inputs_truncated=False,
        status="failed" if failed else "succeeded",
        error=None,
        elapsed_time=(finished_at - event.start_at).total_seconds(),
        total_tokens=total_tokens,
        execution_metadata=metadata,
        finished_at=int(finished_at.timestamp()),
        steps=event.steps,
    )


def _workflow_inputs(context: DifyRunResponseContext) -> dict[str, Any]:
    inputs = values.encode_mapping(context.inputs)
    for name, value in context.system_inputs.items():
        if name != "conversation_id":
            inputs[f"sys.{name}"] = values.encode_value(value)
    return inputs
