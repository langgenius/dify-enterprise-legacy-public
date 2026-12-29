from __future__ import annotations

from collections.abc import Mapping
from dataclasses import dataclass, field
from enum import StrEnum
from typing import Any

from graphon.dsl import DslImportPlan

from run_secrets import LoadPlan

_MISSING = object()
# dify's WORKFLOW_MAX_EXECUTION_STEPS default, for frames that omit the step
# limit: those from runners that predate it, and tests.
DEFAULT_MAX_EXECUTION_STEPS = 500


class ProtocolContractError(Exception):
    pass


def require_string(obj: dict[str, Any], key: str, *, frame_type: Any = None) -> str:
    value = obj.get(key, _MISSING)
    if value is _MISSING:
        raise ProtocolContractError(
            f"frame type={frame_type!r}: missing required field {key!r} "
            "(expected non-empty string)"
        )
    if not isinstance(value, str) or not value:
        raise ProtocolContractError(
            f"frame type={frame_type!r}: field {key!r} expected non-empty "
            f"string, got {value!r}"
        )
    return value


def require_object(
    obj: dict[str, Any], key: str, *, frame_type: Any = None
) -> dict[str, Any]:
    value = obj.get(key, _MISSING)
    if value is _MISSING:
        raise ProtocolContractError(
            f"frame type={frame_type!r}: missing required field {key!r} "
            "(expected object)"
        )
    if not isinstance(value, dict):
        raise ProtocolContractError(
            f"frame type={frame_type!r}: field {key!r} expected object, got {value!r}"
        )
    return value


def require_bool(
    obj: dict[str, Any],
    key: str,
    *,
    default: bool | None = None,
    frame_type: Any = None,
) -> bool:
    # Go encodes bool fields with `omitempty`, so a False value never reaches the
    # wire at all: a caller that wants False must pass it as `default`.
    value = obj.get(key, _MISSING)
    if value is _MISSING:
        if default is not None:
            return default
        raise ProtocolContractError(
            f"frame type={frame_type!r}: missing required field {key!r} (expected bool)"
        )
    if not isinstance(value, bool):
        raise ProtocolContractError(
            f"frame type={frame_type!r}: field {key!r} expected bool, got {value!r}"
        )
    return value


def _optional_object(value: Any) -> dict[str, Any] | None:
    return value if isinstance(value, dict) else None


def _object_list(value: Any) -> list[dict[str, Any]]:
    if not isinstance(value, list):
        return []
    return [entry for entry in value if isinstance(entry, dict)]


@dataclass(frozen=True, slots=True)
class LoadRevisionRequest:
    request_id: str
    revision_id: str
    dsl_path: str
    app_id: str
    app_name: str
    environment_id: str
    tenant_id: str
    workspace_name: str
    source_version_id: str
    source_version: str
    deployment_id: str
    load_plan: dict[str, Any] | None
    workflow_templates: list[dict[str, Any]]
    workflow_tool_bindings: list[dict[str, Any]]

    @classmethod
    def from_frame(cls, frame: dict[str, Any]) -> LoadRevisionRequest:
        frame_type = frame.get("type")
        request_id = require_string(frame, "request_id", frame_type=frame_type)
        data = require_object(frame, "data", frame_type=frame_type)
        return cls(
            request_id=request_id,
            revision_id=str(data.get("revision_id", "")),
            dsl_path=str(data.get("dsl_path", "")),
            app_id=str(data.get("app_id", "")),
            app_name=str(data.get("app_name", "")),
            environment_id=str(data.get("environment_id", "")),
            tenant_id=str(data.get("tenant_id", "")),
            workspace_name=str(data.get("workspace_name", "")),
            source_version_id=str(data.get("source_version_id", "")),
            source_version=str(data.get("source_version", "")),
            deployment_id=str(data.get("deployment_id", "")),
            load_plan=_optional_object(data.get("load_plan")),
            workflow_templates=_object_list(data.get("workflow_templates")),
            workflow_tool_bindings=_object_list(data.get("workflow_tool_bindings")),
        )


class LoadFailureKind(StrEnum):
    REVISION_INVALID = "revision_invalid"
    INPUT_INVALID = "input_invalid"
    CREDENTIAL_UNAVAILABLE = "credential_unavailable"
    RUNTIME_UNAVAILABLE = "runtime_unavailable"
    INTERNAL = "internal"


class TaskFailureCode(StrEnum):
    # The supervisor maps each value to a severity, so renaming one silently
    # downgrades that failure; the shared golden frames are what catch it.
    WORKER_BUSY = "worker_busy"
    REVISION_NOT_LOADED = "revision_not_loaded"
    WORKFLOW_EXECUTE_FAILED = "workflow_execute_failed"
    RESULT_TOO_LARGE = "result_too_large"


@dataclass(frozen=True, slots=True)
class RunTaskRequest:
    request_id: str
    task_id: str
    workflow_run_id: str
    workflow_id: str
    revision_id: str
    response_mode: str
    payload: dict[str, Any]
    run_secrets: dict[str, Any] | None
    file_context: dict[str, Any] | None
    chat: dict[str, Any] | None
    content_enabled: bool
    user_id: str
    user_from: str
    invoke_from: str
    trace_id: str
    trace_session_id: str
    request_started_at_unix_nano: int
    max_execution_steps: int = DEFAULT_MAX_EXECUTION_STEPS

    @classmethod
    def from_frame(cls, frame: dict[str, Any]) -> RunTaskRequest:
        frame_type = frame.get("type")
        request_id = require_string(frame, "request_id", frame_type=frame_type)
        data = require_object(frame, "data", frame_type=frame_type)
        payload = data.get("payload") or {}
        return cls(
            request_id=request_id,
            task_id=str(data.get("task_id", "")),
            workflow_run_id=str(data.get("workflow_run_id", "")),
            workflow_id=str(data.get("workflow_id", "")),
            revision_id=str(data.get("revision_id", "")),
            response_mode=str(data.get("response_mode", "")),
            payload=payload if isinstance(payload, dict) else {},
            run_secrets=_optional_object(data.get("run_secrets")),
            file_context=_optional_object(data.get("file_context")),
            chat=_optional_object(data.get("chat")),
            content_enabled=require_bool(
                data, "content_enabled", default=False, frame_type=frame_type
            ),
            user_id=str(data.get("user_id", "") or ""),
            user_from=str(data.get("user_from", "") or ""),
            invoke_from=str(data.get("invoke_from", "") or ""),
            trace_id=str(data.get("trace_id", "") or ""),
            trace_session_id=str(data.get("trace_session_id", "") or ""),
            request_started_at_unix_nano=int(
                data.get("request_started_at_unix_nano", 0) or 0
            ),
            max_execution_steps=int(
                data.get("max_execution_steps", 0) or DEFAULT_MAX_EXECUTION_STEPS
            ),
        )


@dataclass(frozen=True, slots=True)
class LoadedRevision:
    app_id: str
    app_name: str
    environment_id: str
    tenant_id: str
    workspace_name: str
    source_version_id: str
    source_version: str
    deployment_id: str
    plan: DslImportPlan
    load_plan: LoadPlan
    # The workflows a tool node of this revision may call, planned once at load
    # time, and the (caller template, tool node id) pairs bound to each of them. The
    # root workflow is the empty template id and keeps its plan above.
    templates: Mapping[str, DslImportPlan] = field(default_factory=dict)
    template_identities: Mapping[str, WorkflowTemplateIdentity] = field(
        default_factory=dict
    )
    tool_bindings: Mapping[tuple[str, str], str] = field(default_factory=dict)


@dataclass(frozen=True, slots=True)
class WorkflowTemplateIdentity:
    app_id: str
    app_name: str
    workflow_id: str
    version: str
