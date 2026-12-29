from __future__ import annotations

from collections.abc import Iterable
from typing import Any

from graphon.file.runtime import set_workflow_file_runtime
from graphon.graph_engine.command_channels import InMemoryChannel
from graphon.graph_engine.entities.commands import AbortCommand
from graphon.graph_engine.filters import (
    GraphEventFilterContext,
    ResponseStreamFilter,
    filter_graph_events,
)
from graphon.graph_engine.graph_engine import GraphEngine
from graphon.graph_events import GraphEngineEvent, GraphRunFailedEvent

from chat_runtime import ChatTurn, parse_chat_turn
from dify_run_protocol import DifyRunResponseContext, DifyRunResponseConverter
from engine_factory import build_engine, configure_credentials
from file_runtime import build_run_file_services
from frames import LoadedRevision, RunTaskRequest
from protocol import OutboundQueue, task_event_frame
from run_inputs import (
    effective_root_inputs,
    run_context_from_request,
    system_variables,
    workflow_request_files,
    workflow_request_inputs,
)
from run_lane import RunLane
from run_secrets import RunInputs
from telemetry_transport import (
    RequestTelemetryAdapter,
    TelemetryPump,
    attach_telemetry_layer,
)
from workflow_tool import WorkflowTools


def build_response_converter(
    request: RunTaskRequest,
    revision: LoadedRevision,
    engine: GraphEngine,
    chat: ChatTurn | None = None,
) -> DifyRunResponseConverter:
    return DifyRunResponseConverter(
        DifyRunResponseContext(
            task_id=request.task_id,
            workflow_run_id=request.workflow_run_id,
            workflow_id=request.workflow_id,
            environment_id=revision.environment_id,
            response_mode=request.response_mode,
            inputs=workflow_request_inputs(request),
            system_inputs=engine.graph_runtime_state.variable_pool.get_by_prefix("sys"),
            user_id=request.user_id,
            request_started_at_unix_nano=request.request_started_at_unix_nano,
            conversation_id=chat.conversation_id if chat else "",
            message_id=chat.message_id if chat else "",
            invoke_from=request.invoke_from,
        )
    )


def run_chat_turn(request: RunTaskRequest) -> ChatTurn | None:
    return parse_chat_turn(request.chat)


def build_run_engine(
    request: RunTaskRequest,
    revision: LoadedRevision,
    run_inputs: RunInputs,
    run_lane: RunLane,
    pump: TelemetryPump,
    *,
    node_telemetry_enabled: bool,
    chat: ChatTurn | None = None,
    workflow_tools: WorkflowTools | None = None,
) -> tuple[GraphEngine, RequestTelemetryAdapter | None]:
    command_channel = InMemoryChannel()
    run_context = run_context_from_request(request, revision)
    file_services = build_run_file_services(request.file_context)
    set_workflow_file_runtime(file_services.workflow_runtime)
    engine = build_engine(
        revision.plan,
        configure_credentials(run_inputs.credentials),
        run_inputs.environment_variables,
        workflow_id=request.workflow_id,
        run_context=run_context,
        system_variables=system_variables(
            run_context,
            files=workflow_request_files(request),
            chat=chat,
        ),
        start_inputs=workflow_request_inputs(request),
        command_channel=command_channel,
        file_services=file_services,
        chat=chat,
        workflow_tools=workflow_tools,
        max_execution_steps=request.max_execution_steps,
    )
    if run_lane.register(request.request_id, command_channel):
        command_channel.send_command(AbortCommand(reason="cancelled by client"))
    if not node_telemetry_enabled:
        return engine, None
    telemetry_adapter = attach_telemetry_layer(
        engine,
        pump,
        request.request_id,
        request.content_enabled,
    )
    if workflow_tools is not None:
        workflow_tools.telemetry_sink = telemetry_adapter
    return engine, telemetry_adapter


def stream_run_events(
    request: RunTaskRequest,
    engine: GraphEngine,
    converter: DifyRunResponseConverter,
    outbound: OutboundQueue,
    workflow_tools: WorkflowTools | None = None,
) -> GraphEngineEvent | None:
    streaming = request.response_mode == "streaming"
    final_event = None
    events: Iterable[GraphEngineEvent] = engine.run()
    if workflow_tools is not None:
        # A called workflow is opaque, the same as a tool call in dify: its
        # nodes must reach neither the response coordinator nor the converter.
        events = (event for event in events if not workflow_tools.hides(event))
    if streaming:
        events = filter_graph_events(
            events,
            context=GraphEventFilterContext.from_engine(engine),
            filters=[ResponseStreamFilter()],
        )
    iterator = iter(events)
    while True:
        try:
            event = next(iterator)
        except StopIteration:
            return final_event
        except Exception:
            # Graphon yields the failure event and then re-raises the exception it
            # was built from; the event already carries the real error, so the run
            # reports it instead of dying on the way out.
            if isinstance(final_event, GraphRunFailedEvent):
                return final_event
            raise
        final_event = event
        public_payload = converter.consume_event(event)
        if streaming and public_payload is not None:
            payload = converter.encode(public_payload)
            outbound.send_event(
                task_event_frame(request.request_id, payload["event"], payload)
            )


def terminal_frames(
    request: RunTaskRequest,
    converter: DifyRunResponseConverter,
    final_event: GraphEngineEvent,
    engine: GraphEngine,
    revision: LoadedRevision,
    chat: ChatTurn | None,
) -> tuple[list[dict[str, Any]], dict[str, Any]]:
    """Close the run on workflow_finished, with message_end for a completed answer."""
    terminal = converter.terminal_response(final_event, engine.graph_runtime_state)
    preceding = []
    for model in terminal.stream_events:
        payload = converter.encode(model)
        preceding.append(
            task_event_frame(request.request_id, payload["event"], payload)
        )
    data: dict[str, Any] = {
        "public_payload": converter.encode(terminal.public_payload),
        "outcome": terminal.outcome.model_dump(mode="json"),
        "effective_inputs": effective_root_inputs(request, revision, chat),
    }
    if terminal.chat is not None:
        data["chat"] = terminal.chat
    return preceding, {
        "type": "task_result",
        "request_id": request.request_id,
        "data": data,
    }
