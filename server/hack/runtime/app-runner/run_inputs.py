from __future__ import annotations

import time
from typing import Any

from chat_runtime import ChatTurn
from frames import LoadedRevision, RunTaskRequest
from telemetry_context import TELEMETRY_CONTEXT_KEY, WorkflowTelemetryContext


def workflow_request_inputs(request: RunTaskRequest) -> dict[str, Any]:
    raw_inputs = request.payload.get("inputs")
    return dict(raw_inputs) if isinstance(raw_inputs, dict) else {}


def workflow_request_files(request: RunTaskRequest) -> list[Any]:
    raw_files = request.payload.get("files")
    return list(raw_files) if isinstance(raw_files, list) else []


def run_context_from_request(
    request: RunTaskRequest,
    revision: LoadedRevision,
) -> dict[str, Any]:
    telemetry_context = WorkflowTelemetryContext(
        trace_run_id=request.workflow_run_id,
        workflow_run_id=request.workflow_run_id,
        app_id=revision.app_id,
        app_name=revision.app_name,
        workspace_name=revision.workspace_name,
        workflow_id=request.workflow_id,
        workflow_version=revision.source_version,
        parent_node_execution_id="",
        parent_workflow_run_id="",
        parent_app_id="",
    )
    return {
        "app_id": revision.app_id,
        "environment_id": revision.environment_id,
        "deployment_id": revision.deployment_id,
        "workflow_id": revision.source_version_id,
        "workflow_run_id": request.workflow_run_id,
        "timestamp": int(time.time()),
        "trace_id": request.trace_id,
        "trace_session_id": request.trace_session_id,
        "user_id": request.user_id,
        TELEMETRY_CONTEXT_KEY: telemetry_context.as_run_context_value(),
        "_dify": {
            "tenant_id": revision.tenant_id,
            "app_id": revision.app_id,
            "user_id": request.user_id,
            "user_from": request.user_from,
            "invoke_from": request.invoke_from,
            "trace_session_id": request.trace_session_id,
        },
    }


def system_variables(
    run_context: dict[str, Any],
    *,
    files: list[Any],
    chat: ChatTurn | None = None,
) -> dict[str, Any]:
    # Mirrors the sys.* keys Dify defines, empty ones included: a DSL that reads
    # sys.user_id fails on a missing variable, not on an empty one.
    variables = {
        "app_id": run_context["app_id"],
        "workflow_id": run_context["workflow_id"],
        "workflow_run_id": run_context["workflow_run_id"],
        "user_id": run_context["user_id"],
        "files": files,
    }
    if chat is None:
        # Dify defines sys.timestamp for workflow apps only; a chat app gets the
        # conversation keys in its place.
        variables["timestamp"] = run_context["timestamp"]
        return variables
    variables["query"] = chat.query
    variables["conversation_id"] = chat.conversation_id
    variables["dialogue_count"] = chat.dialogue_count
    return variables


def effective_root_inputs(
    request: RunTaskRequest,
    revision: LoadedRevision,
    chat: ChatTurn | None,
) -> dict[str, Any]:
    inputs = workflow_request_inputs(request)
    run_context = run_context_from_request(request, revision)
    for name, value in system_variables(
        run_context,
        files=workflow_request_files(request),
        chat=chat,
    ).items():
        inputs[f"sys.{name}"] = value
    return inputs
