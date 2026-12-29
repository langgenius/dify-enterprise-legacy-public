from __future__ import annotations

from typing import Any, Literal

from pydantic import BaseModel, ConfigDict


class DifyModel(BaseModel):
    model_config = ConfigDict(extra="forbid")


class DifyStreamEvent(DifyModel):
    task_id: str
    workflow_run_id: str


class CreatedBy(DifyModel):
    id: str
    user: str


class WorkflowStartedData(DifyModel):
    id: str
    workflow_id: str
    inputs: dict[str, Any]
    created_at: int
    reason: str


class WorkflowStarted(DifyStreamEvent):
    event: Literal["workflow_started"] = "workflow_started"
    data: WorkflowStartedData


class WorkflowFinishedData(DifyModel):
    id: str
    workflow_id: str
    status: str
    outputs: dict[str, Any] | None
    error: str | None
    elapsed_time: float
    total_tokens: int
    total_steps: int
    created_by: CreatedBy
    created_at: int
    finished_at: int | None
    exceptions_count: int
    files: list[dict[str, Any]] | None


class WorkflowFinished(DifyStreamEvent):
    event: Literal["workflow_finished"] = "workflow_finished"
    data: WorkflowFinishedData


class WorkflowBlockingData(DifyModel):
    id: str
    workflow_id: str
    status: str
    outputs: dict[str, Any] | None
    error: str | None
    elapsed_time: float
    total_tokens: int
    total_steps: int
    created_at: int
    finished_at: int | None


class WorkflowBlockingResponse(DifyModel):
    task_id: str
    workflow_run_id: str
    data: WorkflowBlockingData


class NodeStartedData(DifyModel):
    id: str
    node_id: str
    node_type: str
    title: str
    index: int
    predecessor_node_id: str | None
    inputs: dict[str, Any] | None
    inputs_truncated: bool
    created_at: int
    extras: dict[str, Any]
    iteration_id: str | None
    loop_id: str | None
    agent_strategy: dict[str, Any] | None


class NodeStarted(DifyStreamEvent):
    event: Literal["node_started"] = "node_started"
    data: NodeStartedData


class NodeFinishedData(DifyModel):
    id: str
    node_id: str
    node_type: str
    title: str
    index: int
    predecessor_node_id: str | None
    inputs: dict[str, Any] | None
    inputs_truncated: bool
    process_data: dict[str, Any] | None
    process_data_truncated: bool
    outputs: dict[str, Any] | None
    outputs_truncated: bool
    status: str
    error: str | None
    elapsed_time: float
    execution_metadata: dict[str, Any] | None
    created_at: int
    finished_at: int
    files: list[dict[str, Any]] | None
    iteration_id: str | None
    loop_id: str | None


class NodeFinished(DifyStreamEvent):
    event: Literal["node_finished"] = "node_finished"
    data: NodeFinishedData


class NodeRetryData(NodeFinishedData):
    retry_index: int


class NodeRetry(DifyStreamEvent):
    event: Literal["node_retry"] = "node_retry"
    data: NodeRetryData


class ContainerStartedData(DifyModel):
    id: str
    node_id: str
    node_type: str
    title: str
    created_at: int
    extras: dict[str, Any]
    metadata: dict[str, Any]
    inputs: dict[str, Any]
    inputs_truncated: bool


class IterationStarted(DifyStreamEvent):
    event: Literal["iteration_started"] = "iteration_started"
    data: ContainerStartedData


class LoopStarted(DifyStreamEvent):
    event: Literal["loop_started"] = "loop_started"
    data: ContainerStartedData


class IterationNextData(DifyModel):
    id: str
    node_id: str
    node_type: str
    title: str
    index: int
    created_at: int
    extras: dict[str, Any]


class IterationNext(DifyStreamEvent):
    event: Literal["iteration_next"] = "iteration_next"
    data: IterationNextData


class LoopNextData(IterationNextData):
    pre_loop_output: Any


class LoopNext(DifyStreamEvent):
    event: Literal["loop_next"] = "loop_next"
    data: LoopNextData


class ContainerCompletedData(DifyModel):
    id: str
    node_id: str
    node_type: str
    title: str
    outputs: dict[str, Any] | None
    outputs_truncated: bool
    created_at: int
    extras: dict[str, Any] | None
    inputs: dict[str, Any] | None
    inputs_truncated: bool
    status: str
    error: str | None
    elapsed_time: float
    total_tokens: int
    execution_metadata: dict[str, Any]
    finished_at: int
    steps: int


class IterationCompleted(DifyStreamEvent):
    event: Literal["iteration_completed"] = "iteration_completed"
    data: ContainerCompletedData


class LoopCompleted(DifyStreamEvent):
    event: Literal["loop_completed"] = "loop_completed"
    data: ContainerCompletedData


class TextChunkData(DifyModel):
    text: str
    from_variable_selector: list[str] | None


class TextChunk(DifyStreamEvent):
    event: Literal["text_chunk"] = "text_chunk"
    data: TextChunkData


class ReasoningChunkData(DifyModel):
    message_id: str | None
    reasoning: str
    node_id: str | None
    is_final: bool


class ReasoningChunk(DifyStreamEvent):
    event: Literal["reasoning_chunk"] = "reasoning_chunk"
    data: ReasoningChunkData


# The chat events are flat, unlike the workflow ones: Dify nests a workflow
# event's payload under `data` and leaves a chat event's fields at the top.
class Message(DifyModel):
    event: Literal["message"] = "message"
    task_id: str
    id: str
    answer: str
    from_variable_selector: list[str] | None


class MessageEnd(DifyModel):
    event: Literal["message_end"] = "message_end"
    task_id: str
    id: str
    metadata: dict[str, Any]
    files: list[dict[str, Any]] | None


class ChatReasoningChunk(DifyModel):
    event: Literal["reasoning_chunk"] = "reasoning_chunk"
    task_id: str
    data: ReasoningChunkData


class RunOutcome(DifyModel):
    id: str
    workflow_id: str
    status: str
    outputs: dict[str, Any]
    error: str | None
    exceptions_count: int
    elapsed_time: float
    total_tokens: int
    usage: dict[str, Any]
    total_steps: int
    created_at: int
    finished_at: int
