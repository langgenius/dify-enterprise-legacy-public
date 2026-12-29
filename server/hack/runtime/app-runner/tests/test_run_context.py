from __future__ import annotations

from typing import Any, cast

import pytest
from graphon.dsl import DslImportPlan
from graphon.dsl import inspect as inspect_dsl
from graphon.graph_events import GraphRunStartedEvent

from chat_runtime import parse_chat_turn
from engine_factory import build_engine
from file_runtime import build_run_file_services
from frames import LoadedRevision, LoadRevisionRequest, RunTaskRequest
from run_inputs import (
    effective_root_inputs,
    run_context_from_request,
    system_variables,
    workflow_request_files,
)
from run_runtime import build_response_converter
from run_secrets import LoadPlan

MINIMAL_WORKFLOW_DSL = """
kind: app
app:
  name: minimal
  mode: workflow
version: "0.3.1"
workflow:
  graph:
    nodes:
      - id: start
        data:
          type: start
          variables: []
      - id: end
        data:
          type: end
          outputs: []
    edges:
      - source: start
        target: end
"""

DIFY_WORKFLOW_SYS_KEYS = {
    "app_id",
    "workflow_id",
    "workflow_run_id",
    "timestamp",
    "user_id",
    "files",
}


def test_request_parsers_preserve_wire_fields() -> None:
    load_request = LoadRevisionRequest.from_frame(
        {
            "request_id": "load-1",
            "data": {
                "revision_id": "revision-1",
                "dsl_path": "/tmp/workflow.yaml",
                "app_id": "app-1",
                "environment_id": "env-1",
                "tenant_id": "tenant-1",
                "source_version_id": "workflow-1",
                "deployment_id": "deployment-1",
                "load_plan": {"credential_slots": []},
            },
        }
    )
    run_request_frame = RunTaskRequest.from_frame(
        {
            "request_id": "run-1",
            "data": {
                "task_id": "task-1",
                "workflow_run_id": "workflow-run-1",
                "workflow_id": "workflow-1",
                "revision_id": "revision-1",
                "response_mode": "blocking",
                "payload": {"inputs": {"query": "hello"}},
                "run_secrets": {"credentials": []},
                "content_enabled": True,
                "user_id": "user-1",
                "user_from": "end-user",
                "invoke_from": "web-app",
                "trace_id": "trace-1",
                "trace_session_id": "session-1",
            },
        }
    )

    assert load_request.revision_id == run_request_frame.revision_id == "revision-1"
    assert load_request.source_version_id == "workflow-1"
    assert load_request.load_plan == {"credential_slots": []}
    assert run_request_frame.payload == {"inputs": {"query": "hello"}}
    assert run_request_frame.run_secrets == {"credentials": []}
    assert run_request_frame.content_enabled is True


def test_identity_comes_from_loaded_entry_not_run_frame() -> None:
    revision = loaded_revision()
    request = run_request(
        workflow_run_id="run-1",
        trace_id="trace-1",
        user_id="end-user-1",
        user_from="end-user",
        invoke_from="web-app",
    )

    ctx = run_context_from_request(request, revision)

    assert ctx["app_id"] == "app-1"
    assert ctx["environment_id"] == "env-1"
    assert ctx["deployment_id"] == "dep-1"
    assert ctx["workflow_id"] == "wf-1"
    assert ctx["workflow_run_id"] == "run-1"
    assert ctx["trace_id"] == "trace-1"
    assert ctx["user_id"] == "end-user-1"
    assert ctx["_dify"] == {
        "tenant_id": "tenant-1",
        "app_id": "app-1",
        "user_id": "end-user-1",
        "user_from": "end-user",
        "invoke_from": "web-app",
        "trace_session_id": "",
    }
    assert isinstance(ctx["timestamp"], int)
    assert ctx["timestamp"] > 0


def test_missing_fields_default_to_empty() -> None:
    revision = LoadedRevision(
        app_id="",
        app_name="",
        environment_id="",
        tenant_id="",
        workspace_name="",
        source_version_id="",
        source_version="",
        deployment_id="",
        plan=cast(DslImportPlan, None),
        load_plan=cast(LoadPlan, None),
    )
    ctx = run_context_from_request(run_request(), revision)

    for key in (
        "app_id",
        "environment_id",
        "deployment_id",
        "workflow_id",
        "workflow_run_id",
        "trace_id",
        "user_id",
    ):
        assert ctx[key] == ""


def test_system_variables_cover_dify_workflow_whitelist() -> None:
    request = run_request(user_id="end-user-1", payload={"files": [{"id": "f-1"}]})
    ctx = run_context_from_request(request, loaded_revision())

    sys_vars = system_variables(ctx, files=workflow_request_files(request))

    assert set(sys_vars) == DIFY_WORKFLOW_SYS_KEYS
    assert sys_vars["user_id"] == "end-user-1"
    assert sys_vars["files"] == [{"id": "f-1"}]


def test_sys_user_id_and_files_present_even_when_absent_from_request() -> None:
    request = run_request()
    ctx = run_context_from_request(request, loaded_revision())

    sys_vars = system_variables(ctx, files=workflow_request_files(request))

    assert sys_vars["user_id"] == ""
    assert sys_vars["files"] == []


def test_effective_workflow_inputs_include_the_engine_system_values() -> None:
    request = run_request(
        workflow_run_id="run-1",
        user_id="end-user-1",
        payload={"inputs": {"name": "Ada"}, "files": [{"id": "f-1"}]},
    )

    inputs = effective_root_inputs(request, loaded_revision(), None)

    assert inputs["name"] == "Ada"
    assert inputs["sys.app_id"] == "app-1"
    assert inputs["sys.workflow_run_id"] == "run-1"
    assert inputs["sys.user_id"] == "end-user-1"
    assert inputs["sys.files"] == [{"id": "f-1"}]
    assert "sys.timestamp" in inputs


def test_request_files_ignore_non_list_payloads() -> None:
    assert workflow_request_files(run_request(payload={"files": "not-a-list"})) == []


def test_inputs_cannot_shadow_sys_namespace() -> None:
    plan = inspect_dsl(MINIMAL_WORKFLOW_DSL)
    ctx = run_context_from_request(
        run_request(workflow_run_id="run-1", user_id="end-user-1"),
        loaded_revision(),
    )

    engine = build_engine(
        plan,
        {},
        [],
        workflow_id="wf-1",
        run_context=ctx,
        system_variables=system_variables(ctx, files=[]),
        start_inputs={"user_id": "spoofed", "app_id": "spoofed", "name": "bob"},
        file_services=build_run_file_services(None),
    )
    pool = engine.graph_runtime_state.variable_pool

    assert pool_value(pool, "sys", "user_id") == "end-user-1"
    assert pool_value(pool, "sys", "app_id") == "app-1"
    assert pool_value(pool, "sys", "workflow_run_id") == "run-1"
    assert pool_value(pool, "sys", "files") == []
    assert pool.get(("sys", "name")) is None
    assert pool_value(pool, "start", "name") == "bob"
    assert pool_value(pool, "start", "user_id") == "spoofed"


def pool_value(pool: Any, node_id: str, name: str) -> Any:
    segment = pool.get((node_id, name))
    assert segment is not None, (node_id, name)
    return segment.value


def loaded_revision() -> LoadedRevision:
    return LoadedRevision(
        app_id="app-1",
        app_name="App One",
        environment_id="env-1",
        tenant_id="tenant-1",
        workspace_name="Workspace One",
        source_version_id="wf-1",
        source_version="1.0.0",
        deployment_id="dep-1",
        plan=cast(DslImportPlan, None),
        load_plan=cast(LoadPlan, None),
    )


def run_request(**overrides: Any) -> RunTaskRequest:
    return RunTaskRequest.from_frame(
        {
            "request_id": "request-1",
            "data": {
                "task_id": "task-1",
                "workflow_run_id": "",
                "workflow_id": "",
                "revision_id": "revision-1",
                "response_mode": "blocking",
                **overrides,
            },
        }
    )


@pytest.mark.parametrize("is_chat", [False, True])
def test_started_inputs_match_the_engine_system_variables(is_chat: bool) -> None:
    request = run_request(
        workflow_run_id="run-1",
        workflow_id="wf-1",
        user_id="end-user-1",
        response_mode="streaming",
        payload={"inputs": {"name": "Ada", "sys.user_id": "spoofed"}},
    )
    chat = (
        parse_chat_turn(
            {
                "conversation_id": "conversation-1",
                "message_id": "message-1",
                "query": "hello",
                "dialogue_count": 3,
            }
        )
        if is_chat
        else None
    )
    revision = loaded_revision()
    context = run_context_from_request(request, revision)
    context["timestamp"] = 1700000000
    variables = system_variables(context, files=[], chat=chat)
    engine = build_engine(
        inspect_dsl(MINIMAL_WORKFLOW_DSL),
        {},
        [],
        workflow_id=request.workflow_id,
        run_context=context,
        system_variables=variables,
        start_inputs={"name": "Ada"},
        file_services=build_run_file_services(None),
    )
    converter = build_response_converter(request, revision, engine, chat)
    event = converter.consume_event(GraphRunStartedEvent())
    assert event is not None
    inputs = converter.encode(event)["data"]["inputs"]
    assert inputs == {
        "name": "Ada",
        **{
            f"sys.{key}": value
            for key, value in variables.items()
            if key != "conversation_id"
        },
    }
    assert (
        pool_value(engine.graph_runtime_state.variable_pool, "sys", "user_id")
        == "end-user-1"
    )
