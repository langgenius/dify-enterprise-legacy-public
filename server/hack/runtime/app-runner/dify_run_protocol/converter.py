from __future__ import annotations

from collections.abc import Callable, Mapping
from dataclasses import dataclass
from datetime import UTC, datetime
from typing import Any, Protocol
from uuid import NAMESPACE_URL, uuid5

from graphon.enums import BuiltinNodeTypes, WorkflowExecutionStatus
from graphon.graph_events import (
    GraphEdgeSkippedEvent,
    GraphEdgeTakenEvent,
    GraphEngineEvent,
    GraphRunAbortedEvent,
    GraphRunFailedEvent,
    GraphRunPartialSucceededEvent,
    GraphRunPausedEvent,
    GraphRunStartedEvent,
    GraphRunSucceededEvent,
    NodeRunAgentLogEvent,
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
    NodeRunModelPollingProgressEvent,
    NodeRunReasoningChunkEvent,
    NodeRunRetrieverResourceEvent,
    NodeRunRetryEvent,
    NodeRunStartedEvent,
    NodeRunStreamChunkEvent,
    NodeRunSucceededEvent,
    NodeRunVariableUpdatedEvent,
)

from chat_runtime import CONVERSATION_VARIABLE_NODE_ID, encode_conversation_value
from dify_run_protocol import events, values
from dify_run_protocol.events import DifyRunResponseContext, NodeSnapshot
from dify_run_protocol.models import (
    CreatedBy,
    DifyModel,
    MessageEnd,
    NodeFinished,
    NodeStarted,
    RunOutcome,
    WorkflowBlockingData,
    WorkflowBlockingResponse,
    WorkflowFinished,
    WorkflowFinishedData,
)


class UnsupportedDifyRunEventError(RuntimeError):
    pass


@dataclass(frozen=True, slots=True)
class DifyRunTerminal:
    public_payload: DifyModel
    outcome: RunOutcome
    # Events the terminal must be preceded by: what Dify sends ahead of the frame
    # its own consumer stops reading on.
    stream_events: tuple[DifyModel, ...] = ()
    chat: dict[str, Any] | None = None


class _RunTotals(Protocol):
    @property
    def outputs(self) -> Mapping[str, Any]: ...

    @property
    def total_tokens(self) -> int: ...

    @property
    def node_run_steps(self) -> int: ...

    @property
    def llm_usage(self) -> Any: ...


def _utc_now() -> datetime:
    return datetime.now(UTC).replace(tzinfo=None)


_TERMINAL_EVENTS = (
    GraphRunSucceededEvent,
    GraphRunFailedEvent,
    GraphRunPartialSucceededEvent,
    GraphRunAbortedEvent,
    GraphRunPausedEvent,
)

_IGNORED_EVENTS = (
    GraphEdgeSkippedEvent,
    GraphEdgeTakenEvent,
    NodeRunAgentLogEvent,
    NodeRunModelPollingProgressEvent,
    NodeRunRetrieverResourceEvent,
)

_PASSTHROUGH_EVENTS = _TERMINAL_EVENTS + _IGNORED_EVENTS

# The nodes whose output files belong to the answer: a file an LLM node
# returned is part of it even when nothing carries that file through to the End
# node, so they are collected as the run produces them rather than read off its
# final outputs. Files repeated across nodes stay repeated, as they do in Dify
# (advanced_chat/generate_task_pipeline.py:478).
_ANSWER_FILE_NODE_TYPES = frozenset(
    {BuiltinNodeTypes.ANSWER, BuiltinNodeTypes.END, BuiltinNodeTypes.LLM}
)

# Dify hands a run's full detail to the debugger and to the service api, and
# trims it for every other caller, the webapp included
# (base_app_generate_response_converter.py:27).
_FULL_DETAIL_CALLERS = frozenset({"debugger", "service-api"})

# What the trimmed node event keeps: the truncation flags and the agent strategy
# go entirely, the detail fields answer null and the collections answer empty
# (task_entities.py:402,459). A node_retry keeps its detail, as it does in dify.
_NODE_DETAIL_DROPPED = (
    "inputs_truncated",
    "process_data_truncated",
    "outputs_truncated",
    "agent_strategy",
)
_NODE_DETAIL_NULLED = (
    "inputs",
    "process_data",
    "outputs",
    "error",
    "execution_metadata",
)
_NODE_DETAIL_EMPTIED = {"extras": dict, "files": list}


class DifyRunResponseConverter:
    def __init__(
        self,
        context: DifyRunResponseContext,
        *,
        now: Callable[[], datetime] = _utc_now,
    ) -> None:
        self._context = context
        self._now = now
        self._started_at: datetime | None = None
        self._request_started_at_unix_nano = context.request_started_at_unix_nano
        self._first_output_at: datetime | None = None
        self._last_output_at: datetime | None = None
        self._nodes: dict[str, NodeSnapshot] = {}
        self._chat = bool(context.message_id)
        self._full_detail = context.invoke_from in _FULL_DETAIL_CALLERS
        self._conversation_updates: dict[str, dict[str, str]] = {}
        self._answer_files: list[dict[str, Any]] = []

    # encode is where the chat envelope is stamped on and where a caller that
    # may not see a run's detail loses it: Dify repeats the conversation's
    # identity on every frame of a chat turn, and the models themselves stay the
    # shape Dify serializes.
    def encode(self, payload: DifyModel) -> dict[str, Any]:
        frame = payload.model_dump(mode="json") | self._stream_envelope()
        if self._full_detail:
            return frame
        if isinstance(payload, NodeStarted | NodeFinished):
            return frame | {"data": _without_node_detail(frame["data"])}
        if isinstance(payload, MessageEnd):
            # The other keys Dify drops here, annotation_reply and the retriever
            # resources, are ones this channel never produces.
            return frame | {
                "metadata": {
                    key: value
                    for key, value in frame["metadata"].items()
                    if key != "usage"
                }
            }
        return frame

    def _stream_envelope(self) -> dict[str, Any]:
        if not self._chat or self._context.response_mode != "streaming":
            return {}
        return {
            "conversation_id": self._context.conversation_id,
            "message_id": self._context.message_id,
            "created_at": self._turn_created_at(),
        }

    def _turn_created_at(self) -> int:
        started_at = self._started_at or self._now()
        return int(started_at.timestamp())

    def consume_event(self, event: GraphEngineEvent) -> DifyModel | None:
        context = self._context
        match event:
            case GraphRunStartedEvent():
                started_at = self._now()
                self._started_at = started_at
                return events.workflow_started(context, event, started_at)
            case NodeRunStreamChunkEvent():
                if self._chat:
                    if event.chunk.strip():
                        output_at = self._now()
                        if self._first_output_at is None:
                            self._first_output_at = output_at
                        self._last_output_at = output_at
                    return events.message(context, event)
                return events.text_chunk(context, event)
            case NodeRunReasoningChunkEvent():
                # Dify drops an empty chunk unless it is the marker that says
                # the thinking finished.
                if not event.chunk and not event.is_final:
                    return None
                if self._chat:
                    return events.chat_reasoning_chunk(context, event)
                return events.reasoning_chunk(context, event)
            case NodeRunVariableUpdatedEvent():
                self._collect_conversation_update(event)
                return None
            # NodeRunRetryEvent subclasses NodeRunStartedEvent; these two arms
            # cannot be swapped.
            case NodeRunRetryEvent():
                return events.node_retry(context, event, self._nodes, now=self._now)
            case NodeRunStartedEvent():
                return events.node_started(context, event, self._nodes)
            case NodeRunSucceededEvent():
                self._record_answer_files(event)
                return events.node_finished(context, event, self._nodes, now=self._now)
            case NodeRunFailedEvent() | NodeRunExceptionEvent():
                return events.node_finished(context, event, self._nodes, now=self._now)
            case NodeRunIterationStartedEvent():
                return events.iteration_started(context, event, now=self._now)
            case NodeRunIterationNextEvent():
                return events.iteration_next(context, event, now=self._now)
            case NodeRunIterationSucceededEvent() | NodeRunIterationFailedEvent():
                return events.iteration_completed(context, event, now=self._now)
            case NodeRunLoopStartedEvent():
                return events.loop_started(context, event, now=self._now)
            case NodeRunLoopNextEvent():
                return events.loop_next(context, event, now=self._now)
            case NodeRunLoopSucceededEvent() | NodeRunLoopFailedEvent():
                return events.loop_completed(context, event, now=self._now)
            case _ if isinstance(event, _PASSTHROUGH_EVENTS):
                return None
            case _:
                msg = f"unsupported Graphon event: {type(event).__name__}"
                raise UnsupportedDifyRunEventError(msg)

    # A conversation variable written mid-run has to reach the ledger, and the
    # last write of a run is the one that survives it. Every other namespace is
    # engine-local and stays inside the run.
    def _collect_conversation_update(self, event: NodeRunVariableUpdatedEvent) -> None:
        variable = event.variable
        selector = list(variable.selector)
        if not selector or selector[0] != CONVERSATION_VARIABLE_NODE_ID:
            return
        self._conversation_updates[variable.name] = {
            "name": variable.name,
            "value_type": str(variable.value_type),
            "data": encode_conversation_value(
                variable.model_dump(mode="json").get("value")
            ),
        }

    def _record_answer_files(self, event: NodeRunSucceededEvent) -> None:
        if event.node_type in _ANSWER_FILE_NODE_TYPES:
            self._answer_files.extend(
                values.output_files(event.node_run_result.outputs)
            )

    def terminal_response(
        self,
        event: GraphEngineEvent,
        runtime_state: _RunTotals,
    ) -> DifyRunTerminal:
        started_at = self._started_at
        if started_at is None:
            raise RuntimeError("workflow terminal received before workflow start")

        status, error, exceptions_count = _terminal_status(event)
        finished_at = self._now()
        outputs = values.encode_mapping(runtime_state.outputs)
        elapsed_time = (finished_at - started_at).total_seconds()
        outcome = RunOutcome(
            id=self._context.workflow_run_id,
            workflow_id=self._context.workflow_id,
            status=status,
            outputs=outputs,
            error=error,
            exceptions_count=exceptions_count,
            elapsed_time=elapsed_time,
            total_tokens=runtime_state.total_tokens,
            usage=_llm_usage(runtime_state),
            total_steps=runtime_state.node_run_steps,
            created_at=int(started_at.timestamp()),
            finished_at=int(finished_at.timestamp()),
        )
        chat = self._chat_outcome(runtime_state, finished_at) if self._chat else None
        if self._context.response_mode == "streaming":
            finished: DifyModel = WorkflowFinished(
                task_id=self._context.task_id,
                workflow_run_id=self._context.workflow_run_id,
                data=WorkflowFinishedData(
                    id=outcome.id,
                    workflow_id=outcome.workflow_id,
                    status=outcome.status,
                    outputs=outcome.outputs,
                    error=outcome.error,
                    elapsed_time=outcome.elapsed_time,
                    total_tokens=outcome.total_tokens,
                    total_steps=outcome.total_steps,
                    created_by=_created_by(self._context),
                    created_at=outcome.created_at,
                    finished_at=outcome.finished_at,
                    exceptions_count=outcome.exceptions_count,
                    files=values.output_files(runtime_state.outputs),
                ),
            )
            stream_events = ()
            if (
                chat is not None
                and outcome.status != WorkflowExecutionStatus.FAILED.value
            ):
                stream_events = (
                    events.message_end(
                        self._context,
                        metadata=chat["metadata"],
                        files=self._answer_files,
                    ),
                )
            return DifyRunTerminal(
                public_payload=finished,
                outcome=outcome,
                stream_events=stream_events,
                chat=chat,
            )
        if self._context.response_mode == "blocking":
            blocking = WorkflowBlockingResponse(
                task_id=self._context.task_id,
                workflow_run_id=self._context.workflow_run_id,
                data=WorkflowBlockingData(
                    id=outcome.id,
                    workflow_id=outcome.workflow_id,
                    status=outcome.status,
                    outputs=outcome.outputs,
                    error=outcome.error,
                    elapsed_time=outcome.elapsed_time,
                    total_tokens=outcome.total_tokens,
                    total_steps=outcome.total_steps,
                    created_at=outcome.created_at,
                    finished_at=outcome.finished_at,
                ),
            )
            return DifyRunTerminal(public_payload=blocking, outcome=outcome, chat=chat)
        raise ValueError(f"unsupported response mode: {self._context.response_mode}")

    def _chat_outcome(
        self,
        runtime_state: _RunTotals,
        finished_at: datetime,
    ) -> dict[str, Any]:
        started_at = self._started_at
        if started_at is None:
            raise RuntimeError("chat outcome received before workflow start")
        if self._request_started_at_unix_nano <= 0:
            raise RuntimeError("chat outcome received without request start")
        outcome = {
            "metadata": {"usage": _llm_usage(runtime_state)},
            "files": values.chat_files(self._answer_files),
            "variable_updates": list(self._conversation_updates.values()),
            "request_started_at_unix_nano": self._request_started_at_unix_nano,
            "request_finished_at_unix_nano": _unix_nano(finished_at),
        }
        if self._first_output_at is not None:
            outcome["first_output_at_unix_nano"] = _unix_nano(self._first_output_at)
        if self._last_output_at is not None:
            outcome["last_output_at_unix_nano"] = _unix_nano(self._last_output_at)
        return outcome


def _without_node_detail(data: dict[str, Any]) -> dict[str, Any]:
    trimmed = {
        key: value for key, value in data.items() if key not in _NODE_DETAIL_DROPPED
    }
    for key in _NODE_DETAIL_NULLED:
        if key in trimmed:
            trimmed[key] = None
    for key, empty in _NODE_DETAIL_EMPTIED.items():
        if key in trimmed:
            trimmed[key] = empty()
    return trimmed


def _llm_usage(runtime_state: _RunTotals) -> dict[str, Any]:
    return dict(runtime_state.llm_usage.model_dump(mode="json"))


def _unix_nano(value: datetime) -> int:
    if value.tzinfo is not None:
        value = value.astimezone(UTC).replace(tzinfo=None)
    epoch = datetime(1970, 1, 1)
    elapsed = value - epoch
    return (
        elapsed.days * 86_400 + elapsed.seconds
    ) * 1_000_000_000 + elapsed.microseconds * 1_000


def _created_by(context: DifyRunResponseContext) -> CreatedBy:
    user_id = uuid5(
        NAMESPACE_URL,
        f"dify-enterprise:{context.environment_id}:{context.user_id}",
    )
    return CreatedBy(id=str(user_id), user=context.user_id)


def _terminal_status(event: GraphEngineEvent) -> tuple[str, str | None, int]:
    if isinstance(event, GraphRunSucceededEvent):
        return WorkflowExecutionStatus.SUCCEEDED.value, None, 0
    if isinstance(event, GraphRunFailedEvent):
        return (
            WorkflowExecutionStatus.FAILED.value,
            event.error,
            event.exceptions_count,
        )
    if isinstance(event, GraphRunPartialSucceededEvent):
        return (
            WorkflowExecutionStatus.PARTIAL_SUCCEEDED.value,
            None,
            event.exceptions_count,
        )
    if isinstance(event, GraphRunAbortedEvent):
        return WorkflowExecutionStatus.STOPPED.value, event.reason, 0
    if isinstance(event, GraphRunPausedEvent):
        raise UnsupportedDifyRunEventError(
            "workflow paused but AppRunner does not support human input"
        )
    raise UnsupportedDifyRunEventError(
        f"unsupported terminal Graphon event: {type(event).__name__}"
    )
