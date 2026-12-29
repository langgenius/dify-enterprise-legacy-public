from __future__ import annotations

import json
import socket
import threading
from collections.abc import Mapping, Sequence
from datetime import UTC, datetime
from pathlib import Path
from typing import Any, ClassVar, cast

import graphon.dsl.node_factory as graphon_node_factory
import pytest
from graphon.file import File, FileTransferMethod, FileType
from graphon.graph_engine.frames import FrameRegistry
from graphon.model_runtime.entities.llm_entities import LLMResult
from graphon.model_runtime.entities.message_entities import (
    PromptMessage,
    PromptMessageTool,
)
from graphon.nodes.container_effects import ContainerAwaitRequest
from graphon.runtime.container_state import LoopRunState, create_container_run_state
from graphon.variables.segments import ArrayFileSegment, FileSegment
from test_container_nodes import (
    FAKE_MODEL_TOKENS,
    OPENAI_DEPENDENCIES,
    OPENAI_LOAD_PLAN,
    OPENAI_RUN_SECRETS,
    FakeSlimLLM,
    event_path,
    frame_data,
    only,
    workflow_dsl,
)

from graphon_runner_server import GraphonRunnerServer
from protocol import recv_frame
from ssrf_proxy import DenyOutboundHTTPClient
from telemetry_context import WorkflowTelemetryContext
from workflow_tool import (
    WorkflowFrameRequest,
    WorkflowToolHandler,
    WorkflowTools,
    _tool_outputs,
)

EMPTY_LOAD_PLAN = {
    "credential_slots": [],
    "env_vars": [],
    "secret_env_names": [],
    "template_secret_env_names": [],
}
EMPTY_RUN_SECRETS = {"secret_env": {}, "template_secret_env": [], "credentials": []}

START_NODE = """\
      - id: start
        data:
          type: start
          variables: []
"""


def tool_node(node_id: str, template_parameter: str, *, title: str = "Query") -> str:
    return f"""\
      - id: {node_id}
        data:
          type: tool
          title: {title}
          provider_id: 8f4d0e2c-0000-4000-8000-000000000001
          provider_type: workflow
          provider_name: {title}
          tool_name: query
          tool_label: Query
          tool_configurations: {{}}
          tool_parameters:
            topic:
              type: mixed
              value: "{template_parameter}"
"""


def variable_tool_node(
    node_id: str,
    parameter_name: str,
    selector: Sequence[str],
    *,
    title: str = "Query",
) -> str:
    return f"""\
      - id: {node_id}
        data:
          type: tool
          title: {title}
          provider_id: 8f4d0e2c-0000-4000-8000-000000000001
          provider_type: workflow
          provider_name: {title}
          tool_name: query
          tool_label: Query
          tool_configurations: {{}}
          tool_parameters:
            {parameter_name}:
              type: variable
              value: {json.dumps(list(selector))}
"""


ROOT_NODES = (
    START_NODE
    + tool_node("call", "{{#sys.user_id#}}")
    + """\
      - id: end
        data:
          type: end
          outputs:
            - variable: reply
              value_selector: ["call", "text"]
            - variable: answer
              value_selector: ["call", "answer"]
"""
)

ROOT_EDGES = """\
      - source: start
        target: call
      - source: call
        target: end
"""

SUB_NODES = """\
      - id: sub_start
        data:
          type: start
          variables: []
      - id: sub_render
        data:
          type: template-transform
          title: Render
          variables:
            - variable: topic
              value_selector: ["sub_start", "topic"]
          template: "order for {{ topic }}"
      - id: sub_end
        data:
          type: end
          outputs:
            - variable: answer
              value_selector: ["sub_render", "output"]
"""

SUB_EDGES = """\
      - source: sub_start
        target: sub_render
      - source: sub_render
        target: sub_end
"""

FAILING_SUB_NODES = SUB_NODES.replace(
    'template: "order for {{ topic }}"', 'template: "{{ topic / 0 }}"'
)

LLM_SUB_NODES = """\
      - id: sub_start
        data:
          type: start
          variables: []
      - id: sub_first
        data:
          type: llm
          title: First
          model:
            provider: langgenius/openai/openai
            name: gpt-test
            mode: chat
            completion_params: {}
          prompt_template:
            - role: user
              text: "Say {{#sub_start.topic#}}"
          context:
            enabled: false
      - id: sub_second
        data:
          type: llm
          title: Second
          model:
            provider: langgenius/openai/openai
            name: gpt-test
            mode: chat
            completion_params: {}
          prompt_template:
            - role: user
              text: "Echo {{#sub_first.text#}}"
          context:
            enabled: false
      - id: sub_end
        data:
          type: end
          outputs:
            - variable: answer
              value_selector: ["sub_second", "text"]
"""

LLM_SUB_EDGES = """\
      - source: sub_start
        target: sub_first
      - source: sub_first
        target: sub_second
      - source: sub_second
        target: sub_end
"""

HTTP_SUB_NODES = """\
      - id: sub_start
        data:
          type: start
          variables: []
      - id: sub_fetch
        data:
          type: http-request
          title: Fetch
          method: get
          url: https://internal.example/orders
          authorization:
            type: no-auth
          headers: ""
          params: ""
      - id: sub_end
        data:
          type: end
          outputs: []
"""

HTTP_SUB_EDGES = """\
      - source: sub_start
        target: sub_fetch
      - source: sub_fetch
        target: sub_end
"""

# A template whose own tool node calls the template again: the only shape that
# reaches the runtime depth check, since the control plane refuses a cycle.
RECURSIVE_SUB_NODES = (
    """\
      - id: sub_start
        data:
          type: start
          variables: []
"""
    + tool_node("sub_call", "deeper", title="Deeper")
    + """\
      - id: sub_end
        data:
          type: end
          outputs:
            - variable: answer
              value_selector: ["sub_call", "text"]
"""
)

RECURSIVE_SUB_EDGES = """\
      - source: sub_start
        target: sub_call
      - source: sub_call
        target: sub_end
"""

ITERATION_ROOT_NODES = (
    START_NODE
    + """\
      - id: iteration
        data:
          type: iteration
          title: For each item
          start_node_id: iteration-start
          iterator_selector: ["start", "items"]
          output_selector: ["call", "answer"]
          error_handle_mode: terminated
      - id: iteration-start
        data:
          type: iteration-start
          iteration_id: iteration
"""
    + tool_node("call", "{{#iteration.item#}}").replace(
        "          title: Query\n",
        "          title: Query\n          iteration_id: iteration\n",
    )
    + """\
      - id: end
        data:
          type: end
          outputs:
            - variable: replies
              value_selector: ["iteration", "output"]
"""
)

ITERATION_ROOT_EDGES = """\
      - source: start
        target: iteration
      - source: iteration-start
        target: call
      - source: iteration
        target: end
"""

CALLED_ITERATION_NODES = """\
      - id: sub_start
        data:
          type: start
          variables: []
      - id: sub_iteration
        data:
          type: iteration
          title: For each item
          start_node_id: sub_iteration_start
          iterator_selector: ["sub_start", "items"]
          output_selector: ["sub_render", "output"]
          error_handle_mode: terminated
      - id: sub_iteration_start
        data:
          type: iteration-start
          iteration_id: sub_iteration
      - id: sub_render
        data:
          type: template-transform
          title: Render
          iteration_id: sub_iteration
          variables:
            - variable: item
              value_selector: ["sub_iteration", "item"]
          template: "{{ item }}!"
      - id: sub_end
        data:
          type: end
          outputs:
            - variable: answer
              value_selector: ["sub_iteration", "output"]
"""

CALLED_ITERATION_EDGES = """\
      - source: sub_start
        target: sub_iteration
      - source: sub_iteration_start
        target: sub_render
      - source: sub_iteration
        target: sub_end
"""

CALLED_LOOP_NODES = """\
      - id: sub_start
        data:
          type: start
          variables: []
      - id: sub_loop
        data:
          type: loop
          title: Repeat
          start_node_id: sub_loop_start
          loop_count: 2
          break_conditions: []
          logical_operator: and
      - id: sub_loop_start
        data:
          type: loop-start
          loop_id: sub_loop
      - id: sub_render
        data:
          type: template-transform
          title: Render
          loop_id: sub_loop
          variables: []
          template: "tick"
      - id: sub_end
        data:
          type: end
          outputs:
            - variable: answer
              value_selector: ["sub_render", "output"]
"""

CALLED_LOOP_EDGES = """\
      - source: sub_start
        target: sub_loop
      - source: sub_loop_start
        target: sub_render
      - source: sub_loop
        target: sub_end
"""


class GatedSlimLLM(FakeSlimLLM):
    """Holds the first model call open so a stop can land mid-sub-workflow."""

    entered: ClassVar[threading.Event] = threading.Event()
    release: ClassVar[threading.Event] = threading.Event()

    def invoke_llm(
        self,
        *,
        prompt_messages: Sequence[PromptMessage],
        model_parameters: Mapping[str, Any],
        tools: Sequence[PromptMessageTool] | None,
        stop: Sequence[str] | None,
        stream: bool,
    ) -> LLMResult:
        if not GatedSlimLLM.entered.is_set():
            GatedSlimLLM.entered.set()
            GatedSlimLLM.release.wait(10.0)
        return super().invoke_llm(
            prompt_messages=prompt_messages,
            model_parameters=model_parameters,
            tools=tools,
            stop=stop,
            stream=stream,
        )


class RecordingOutboundClient(DenyOutboundHTTPClient):
    def __init__(self) -> None:
        self.urls: list[str] = []

    def get(self, url: str, max_retries: int | None = None, **kwargs: Any) -> Any:
        self.urls.append(url)
        return super().get(url, max_retries, **kwargs)


def write_templates(
    tmp_path: Path, templates: Mapping[str, str]
) -> list[dict[str, str]]:
    entries = []
    for template_id, dsl in templates.items():
        path = tmp_path / f"{template_id}.yaml"
        path.write_text(dsl, encoding="utf-8")
        entries.append(
            {
                "id": template_id,
                "source_app_id": f"app-{template_id}",
                "source_app_name": f"App {template_id}",
                "source_workflow_id": f"workflow-{template_id}",
                "source_version": "1.0.0",
                "dsl_path": str(path),
            }
        )
    return entries


def run_workflow(
    root_dsl: str,
    tmp_path: Path,
    *,
    templates: Mapping[str, str],
    tool_bindings: Sequence[Mapping[str, str]],
    inputs: dict[str, Any] | None = None,
    load_plan: dict[str, Any] | None = None,
    run_secrets: dict[str, Any] | None = None,
    before_result: Any = None,
    telemetry_frames: list[dict[str, Any]] | None = None,
    workflow_telemetry_frames: list[dict[str, Any]] | None = None,
    max_execution_steps: int | None = None,
) -> tuple[list[tuple[str, dict[str, Any]]], dict[str, Any]]:
    dsl_file = tmp_path / "workflow.yaml"
    dsl_file.write_text(root_dsl, encoding="utf-8")

    server_sock, peer = socket.socketpair()
    server = None
    events: list[tuple[str, dict[str, Any]]] = []
    try:
        peer.settimeout(30.0)
        server = GraphonRunnerServer(server_sock)
        server.outbound.start()
        server.pump.start()

        server.load_revision(
            {
                "request_id": "load-1",
                "data": {
                    "revision_id": "rev-1",
                    "dsl_path": str(dsl_file),
                    "app_id": "app-root",
                    "source_version_id": "wf-1",
                    "source_version": "1.0.0",
                    "load_plan": load_plan or EMPTY_LOAD_PLAN,
                    "workflow_templates": write_templates(tmp_path, templates),
                    "workflow_tool_bindings": list(tool_bindings),
                },
            }
        )
        load_result = recv_frame(peer)
        assert load_result["data"].get("success") is True, load_result

        task = {
            "request_id": "run-1",
            "data": {
                "task_id": "task-1",
                "workflow_run_id": "11111111-1111-4111-8111-111111111111",
                "workflow_id": "wf-1",
                "revision_id": "rev-1",
                "response_mode": "streaming",
                "user_id": "widgets",
                "user_from": "end-user",
                "invoke_from": "service-api",
                "payload": {"inputs": inputs or {}, "files": []},
                "run_secrets": run_secrets or EMPTY_RUN_SECRETS,
                "max_execution_steps": max_execution_steps,
            },
        }
        if before_result is None:
            server.run_task(task)
        else:
            runner = threading.Thread(target=server.run_task, args=(task,))
            runner.start()
            try:
                before_result(server)
            finally:
                runner.join(30.0)

        while True:
            frame = recv_frame(peer)
            if frame["type"] == "node_telemetry":
                if telemetry_frames is not None:
                    telemetry_frames.append(frame["data"])
                continue
            if frame["type"] == "workflow_telemetry":
                if workflow_telemetry_frames is not None:
                    workflow_telemetry_frames.append(frame["data"])
                continue
            if frame["type"] != "task_event":
                assert frame["type"] == "task_result", frame
                return events, frame["data"]["outcome"]
            payload = frame["data"]["public_payload"]
            events.append((frame["data"]["kind"], frame_data(payload)))
    finally:
        if server is not None:
            server.outbound.close()
            server.pump.close()
        peer.close()
        server_sock.close()


def test_a_called_workflow_streams_as_one_tool_invocation(tmp_path) -> None:
    events, outcome = run_workflow(
        workflow_dsl(ROOT_NODES, ROOT_EDGES),
        tmp_path,
        templates={"order": workflow_dsl(SUB_NODES, SUB_EDGES)},
        tool_bindings=[{"tool_node_id": "call", "callee_template_id": "order"}],
    )

    # Not one frame from inside the called workflow: the same surface dify gives
    # a tool node. The text chunks are the root End node's own streaming.
    assert event_path(events) == [
        ("workflow_started", "", ""),
        ("node_started", "start", ""),
        ("node_finished", "start", ""),
        ("node_started", "call", ""),
        ("text_chunk", "", ""),
        ("text_chunk", "", ""),
        ("text_chunk", "", ""),
        ("node_finished", "call", ""),
        ("node_started", "end", ""),
        ("node_finished", "end", ""),
    ]
    assert [
        data["from_variable_selector"] for kind, data in events if kind == "text_chunk"
    ] == [["call", "text"], ["end", "answer"], ["call", "answer"]]
    assert outcome["status"] == "succeeded", outcome

    call = next(
        data
        for kind, data in events
        if kind == "node_started" and data["node_id"] == "call"
    )
    assert call["node_type"] == "tool"

    call = next(
        data
        for kind, data in events
        if kind == "node_finished" and data["node_id"] == "call"
    )
    assert call["status"] == "succeeded"
    assert call["outputs"] == {
        "text": '{"answer": "order for widgets"}',
        "files": [],
        "json": [{"answer": "order for widgets"}],
        "answer": "order for widgets",
    }
    assert call["execution_metadata"]["tool_info"] == {
        "provider_type": "workflow",
        "provider_id": "8f4d0e2c-0000-4000-8000-000000000001",
        "plugin_unique_identifier": None,
    }
    assert outcome["outputs"] == {
        "reply": '{"answer": "order for widgets"}',
        "answer": "order for widgets",
    }


def test_a_called_workflow_emits_nested_node_telemetry(tmp_path) -> None:
    telemetry_frames: list[dict[str, Any]] = []
    workflow_frames: list[dict[str, Any]] = []

    _, outcome = run_workflow(
        workflow_dsl(ROOT_NODES, ROOT_EDGES),
        tmp_path,
        templates={"order": workflow_dsl(SUB_NODES, SUB_EDGES)},
        tool_bindings=[{"tool_node_id": "call", "callee_template_id": "order"}],
        telemetry_frames=telemetry_frames,
        workflow_telemetry_frames=workflow_frames,
    )

    assert outcome["status"] == "succeeded", outcome
    assert [(frame["node_id"], frame["node_type"]) for frame in telemetry_frames] == [
        ("start", "start"),
        ("sub_start", "start"),
        ("sub_render", "template-transform"),
        ("sub_end", "end"),
        ("call", "tool"),
        ("end", "end"),
    ]
    root_call = next(frame for frame in telemetry_frames if frame["node_id"] == "call")
    child_nodes = [
        frame for frame in telemetry_frames if frame["node_id"].startswith("sub_")
    ]
    assert len(workflow_frames) == 1
    child = workflow_frames[0]
    assert child["trace_run_id"] == "11111111-1111-4111-8111-111111111111"
    assert child["workflow_run_id"] != child["trace_run_id"]
    assert child["app_id"] == "app-order"
    assert child["workflow_id"] == "workflow-order"
    assert child["workflow_version"] == "1.0.0"
    assert child["parent_node_execution_id"] == root_call["node_exec_id"]
    assert child["parent_workflow_run_id"] == child["trace_run_id"]
    assert child["parent_app_id"] == "app-root"
    assert child["status"] == "succeeded"
    assert child["inputs"]["sys.app_id"] == "app-order"
    assert child["inputs"]["sys.workflow_id"] == "workflow-order"
    assert child["inputs"]["sys.workflow_run_id"] == child["workflow_run_id"]
    assert all(
        frame["trace_run_id"] == "11111111-1111-4111-8111-111111111111"
        and frame["workflow_run_id"] == child["workflow_run_id"]
        and frame["app_id"] == "app-order"
        and frame["workflow_id"] == "workflow-order"
        for frame in child_nodes
    )


def test_a_called_workflow_uses_its_own_system_identity(tmp_path) -> None:
    child_nodes = SUB_NODES.replace(
        'value_selector: ["sub_render", "output"]',
        'value_selector: ["sys", "app_id"]',
    )

    _, outcome = run_workflow(
        workflow_dsl(ROOT_NODES, ROOT_EDGES),
        tmp_path,
        templates={"order": workflow_dsl(child_nodes, SUB_EDGES)},
        tool_bindings=[{"tool_node_id": "call", "callee_template_id": "order"}],
    )

    assert outcome["outputs"]["answer"] == "app-order"


@pytest.mark.parametrize("required", [True, False])
def test_a_called_workflow_distinguishes_missing_required_and_optional_inputs(
    tmp_path: Path,
    required: bool,
) -> None:
    root_nodes = (
        START_NODE
        + variable_tool_node("call", "topic", ["start", "missing"])
        + """\
      - id: end
        data:
          type: end
          outputs:
            - variable: answer
              value_selector: ["call", "answer"]
"""
    )
    sub_nodes = SUB_NODES.replace(
        "          variables: []\n",
        f"""          variables:
            - variable: topic
              label: Topic
              type: text-input
              required: {str(required).lower()}
""",
        1,
    )

    _, outcome = run_workflow(
        workflow_dsl(root_nodes, ROOT_EDGES),
        tmp_path,
        templates={"order": workflow_dsl(sub_nodes, SUB_EDGES)},
        tool_bindings=[{"tool_node_id": "call", "callee_template_id": "order"}],
    )

    if required:
        assert outcome["status"] == "failed", outcome
        assert (
            "Required parameter 'topic' references missing variable" in outcome["error"]
        )
    else:
        assert outcome["status"] == "succeeded", outcome
        assert outcome["outputs"]["answer"] == "order for None"


def test_a_called_workflow_preserves_an_empty_variable_input(tmp_path: Path) -> None:
    root_nodes = (
        START_NODE
        + variable_tool_node("call", "topic", ["start", "topic"])
        + """\
      - id: end
        data:
          type: end
          outputs:
            - variable: answer
              value_selector: ["call", "answer"]
"""
    )
    sub_nodes = SUB_NODES.replace(
        "          variables: []\n",
        """          variables:
            - variable: topic
              label: Topic
              type: text-input
              required: true
""",
        1,
    )

    _, outcome = run_workflow(
        workflow_dsl(root_nodes, ROOT_EDGES),
        tmp_path,
        templates={"order": workflow_dsl(sub_nodes, SUB_EDGES)},
        tool_bindings=[{"tool_node_id": "call", "callee_template_id": "order"}],
        inputs={"topic": ""},
    )

    assert outcome["status"] == "succeeded", outcome
    assert outcome["outputs"]["answer"] == "order for "


def _remote_output_file(name: str) -> File:
    return File(
        file_type=FileType.DOCUMENT,
        transfer_method=FileTransferMethod.REMOTE_URL,
        remote_url=f"https://files.example/{name}",
        filename=name,
        extension=".txt",
        mime_type="text/plain",
        size=4,
    )


def test_workflow_tool_outputs_keep_named_files_and_encode_reserved_outputs(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setattr(
        "graphon.file.helpers.resolve_file_url",
        lambda file, for_external=True: file.remote_url,
    )
    artifact = _remote_output_file("artifact.txt")

    outputs = _tool_outputs({"artifact": artifact, "summary": "ready"})

    assert isinstance(outputs["artifact"], FileSegment)
    assert outputs["artifact"].value is artifact
    assert outputs["summary"].to_object() == "ready"
    assert isinstance(outputs["files"], ArrayFileSegment)
    assert list(outputs["files"].value) == [artifact]
    encoded = json.loads(cast(str, outputs["text"].to_object()))
    assert encoded["artifact"]["dify_model_identity"] == "__dify__file__"
    assert outputs["json"].to_object() == [encoded]


def test_workflow_tool_outputs_collect_only_top_level_file_values(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setattr(
        "graphon.file.helpers.resolve_file_url",
        lambda file, for_external=True: file.remote_url,
    )
    first = _remote_output_file("first.txt")
    second = _remote_output_file("second.txt")
    nested = _remote_output_file("nested.txt")

    outputs = _tool_outputs(
        {
            "attachments": [first, second],
            "metadata": {"nested": nested},
        }
    )

    assert isinstance(outputs["attachments"], ArrayFileSegment)
    assert list(outputs["attachments"].value) == [first, second]
    assert isinstance(outputs["files"], ArrayFileSegment)
    assert list(outputs["files"].value) == [first, second]
    encoded = json.loads(cast(str, outputs["text"].to_object()))
    assert encoded["metadata"]["nested"]["filename"] == "nested.txt"


def test_workflow_tool_outputs_accept_difys_top_level_file_shapes(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setattr(
        "graphon.file.helpers.resolve_file_url",
        lambda file, for_external=True: file.remote_url,
    )
    file = _remote_output_file("artifact.txt")

    outputs = _tool_outputs(
        {
            "file_segment": FileSegment(value=file),
            "array_file_segment": ArrayFileSegment(value=[file]),
            "file_list": [file],
            "file_mapping": dict(file.to_dict()),
        }
    )

    assert isinstance(outputs["files"], ArrayFileSegment)
    assert [item.filename for item in outputs["files"].value] == [
        "artifact.txt",
        "artifact.txt",
        "artifact.txt",
        "artifact.txt",
    ]


def test_a_called_workflow_may_run_an_iteration(tmp_path: Path) -> None:
    root_nodes = (
        START_NODE
        + variable_tool_node("call", "items", ["start", "items"])
        + """\
      - id: end
        data:
          type: end
          outputs:
            - variable: answer
              value_selector: ["call", "answer"]
"""
    )

    _, outcome = run_workflow(
        workflow_dsl(root_nodes, ROOT_EDGES),
        tmp_path,
        templates={
            "order": workflow_dsl(
                CALLED_ITERATION_NODES,
                CALLED_ITERATION_EDGES,
            )
        },
        tool_bindings=[{"tool_node_id": "call", "callee_template_id": "order"}],
        inputs={"items": ["a", "b"]},
    )

    assert outcome["status"] == "succeeded", outcome
    assert outcome["outputs"]["answer"] == ["a!", "b!"]


def test_a_called_workflow_may_run_a_loop(tmp_path: Path) -> None:
    _, outcome = run_workflow(
        workflow_dsl(ROOT_NODES, ROOT_EDGES),
        tmp_path,
        templates={"order": workflow_dsl(CALLED_LOOP_NODES, CALLED_LOOP_EDGES)},
        tool_bindings=[{"tool_node_id": "call", "callee_template_id": "order"}],
    )

    assert outcome["status"] == "succeeded", outcome
    assert outcome["outputs"]["answer"] == "tick"


def test_a_called_workflows_model_usage_reaches_the_run(
    tmp_path, monkeypatch: pytest.MonkeyPatch
) -> None:
    FakeSlimLLM.instances = []
    FakeSlimLLM.prompts = []
    monkeypatch.setattr(graphon_node_factory, "SlimLLM", FakeSlimLLM)

    events, outcome = run_workflow(
        workflow_dsl(ROOT_NODES, ROOT_EDGES),
        tmp_path,
        templates={
            "order": workflow_dsl(
                LLM_SUB_NODES, LLM_SUB_EDGES, dependencies=OPENAI_DEPENDENCIES
            )
        },
        tool_bindings=[{"tool_node_id": "call", "callee_template_id": "order"}],
        load_plan=OPENAI_LOAD_PLAN,
        run_secrets=OPENAI_RUN_SECRETS,
    )

    assert outcome["status"] == "succeeded", outcome
    assert FakeSlimLLM.prompts == ["Say widgets", "Echo echo Say widgets"]
    assert [model.credentials for model in FakeSlimLLM.instances] == [
        {"openai_api_key": "model-secret"}
    ] * len(FakeSlimLLM.instances)
    assert outcome["total_tokens"] == 2 * FAKE_MODEL_TOKENS
    call = next(
        data
        for kind, data in events
        if kind == "node_finished" and data["node_id"] == "call"
    )
    assert call["execution_metadata"]["total_tokens"] == 2 * FAKE_MODEL_TOKENS


def test_a_called_workflow_resolves_its_llm_environment(
    tmp_path, monkeypatch: pytest.MonkeyPatch
) -> None:
    FakeSlimLLM.instances = []
    FakeSlimLLM.prompts = []
    monkeypatch.setattr(graphon_node_factory, "SlimLLM", FakeSlimLLM)
    nodes = LLM_SUB_NODES.replace(
        "          prompt_template:",
        '          model_selector: ["env", "MODEL"]\n          prompt_template:',
    )
    load_plan = {
        **OPENAI_LOAD_PLAN,
        "env_vars": [
            {
                "template_id": "order",
                "key": "MODEL",
                "value": json.dumps(
                    {
                        "provider": "langgenius/openai/openai",
                        "name": "gpt-from-child-env",
                        "mode": "chat",
                        "completion_params": {"temperature": 0.3},
                    }
                ),
                "value_type": "llm",
                "plugin_unique_identifier": "langgenius/openai:0.3.8@test",
            }
        ],
    }

    _, outcome = run_workflow(
        workflow_dsl(ROOT_NODES, ROOT_EDGES),
        tmp_path,
        templates={"order": workflow_dsl(nodes, LLM_SUB_EDGES)},
        tool_bindings=[{"tool_node_id": "call", "callee_template_id": "order"}],
        load_plan=load_plan,
        run_secrets=OPENAI_RUN_SECRETS,
    )

    assert outcome["status"] == "succeeded", outcome
    assert [model.model_name for model in FakeSlimLLM.instances] == [
        "gpt-from-child-env",
        "gpt-from-child-env",
    ]
    assert [model.parameters for model in FakeSlimLLM.instances] == [
        {"temperature": 0.3},
        {"temperature": 0.3},
    ]


def test_a_stop_reaches_a_node_inside_the_called_workflow(
    tmp_path, monkeypatch: pytest.MonkeyPatch
) -> None:
    FakeSlimLLM.instances = []
    FakeSlimLLM.prompts = []
    GatedSlimLLM.entered.clear()
    GatedSlimLLM.release.clear()
    monkeypatch.setattr(graphon_node_factory, "SlimLLM", GatedSlimLLM)

    def stop_mid_call(server: GraphonRunnerServer) -> None:
        assert GatedSlimLLM.entered.wait(20.0), "the called workflow never started"
        server._handle_cancel("run-1")
        GatedSlimLLM.release.set()

    events, outcome = run_workflow(
        workflow_dsl(ROOT_NODES, ROOT_EDGES),
        tmp_path,
        templates={
            "order": workflow_dsl(
                LLM_SUB_NODES, LLM_SUB_EDGES, dependencies=OPENAI_DEPENDENCIES
            )
        },
        tool_bindings=[{"tool_node_id": "call", "callee_template_id": "order"}],
        load_plan=OPENAI_LOAD_PLAN,
        run_secrets=OPENAI_RUN_SECRETS,
        before_result=stop_mid_call,
    )

    assert outcome["status"] == "stopped", outcome
    # The second model node sits behind the one the stop interrupted, so its
    # absence is the called workflow having been abandoned mid-flight.
    assert FakeSlimLLM.prompts == ["Say widgets"]
    assert [kind for kind, _ in events if kind.startswith("node_")] == [
        "node_started",
        "node_finished",
        "node_started",
    ]


def test_the_called_workflows_steps_count_against_the_runs_budget(
    tmp_path,
) -> None:
    _, outcome = run_workflow(
        workflow_dsl(ROOT_NODES, ROOT_EDGES),
        tmp_path,
        templates={"order": workflow_dsl(SUB_NODES, SUB_EDGES)},
        tool_bindings=[{"tool_node_id": "call", "callee_template_id": "order"}],
        max_execution_steps=3,
    )

    assert outcome["status"] == "stopped", outcome
    assert outcome["error"] == "Aborted: Maximum execution steps exceeded: 4 > 3"


def test_a_called_workflow_reaches_the_network_through_the_outbound_client(
    tmp_path, monkeypatch: pytest.MonkeyPatch
) -> None:
    client = RecordingOutboundClient()
    monkeypatch.setattr("node_factory.outbound_http_client", lambda: client)

    _, outcome = run_workflow(
        workflow_dsl(ROOT_NODES, ROOT_EDGES),
        tmp_path,
        templates={"order": workflow_dsl(HTTP_SUB_NODES, HTTP_SUB_EDGES)},
        tool_bindings=[{"tool_node_id": "call", "callee_template_id": "order"}],
    )

    assert client.urls == ["https://internal.example/orders"]
    assert outcome["status"] == "failed", outcome


def test_the_call_depth_limit_fails_the_calling_node(tmp_path) -> None:
    _, outcome = run_workflow(
        workflow_dsl(ROOT_NODES, ROOT_EDGES),
        tmp_path,
        templates={"order": workflow_dsl(RECURSIVE_SUB_NODES, RECURSIVE_SUB_EDGES)},
        tool_bindings=[
            {"tool_node_id": "call", "callee_template_id": "order"},
            {
                "caller_template_id": "order",
                "tool_node_id": "sub_call",
                "callee_template_id": "order",
            },
        ],
    )

    assert outcome["status"] == "failed", outcome
    assert "Max workflow call depth 5 reached." in outcome["error"]


def test_a_called_workflow_may_call_another_one(tmp_path) -> None:
    inner = workflow_dsl(SUB_NODES, SUB_EDGES)
    outer = workflow_dsl(RECURSIVE_SUB_NODES, RECURSIVE_SUB_EDGES)
    node_frames: list[dict[str, Any]] = []
    workflow_frames: list[dict[str, Any]] = []

    events, outcome = run_workflow(
        workflow_dsl(ROOT_NODES, ROOT_EDGES),
        tmp_path,
        templates={"outer": outer, "inner": inner},
        tool_bindings=[
            {"tool_node_id": "call", "callee_template_id": "outer"},
            {
                "caller_template_id": "outer",
                "tool_node_id": "sub_call",
                "callee_template_id": "inner",
            },
        ],
        telemetry_frames=node_frames,
        workflow_telemetry_frames=workflow_frames,
    )

    assert outcome["status"] == "succeeded", outcome
    assert outcome["outputs"]["answer"] == json.dumps(
        {"answer": "order for deeper"}, ensure_ascii=False
    )
    assert {node_id for _, node_id, _ in event_path(events)} == {
        "",
        "start",
        "call",
        "end",
    }
    by_workflow = {frame["workflow_id"]: frame for frame in workflow_frames}
    outer_frame = by_workflow["workflow-outer"]
    inner_frame = by_workflow["workflow-inner"]
    outer_call = next(frame for frame in node_frames if frame["node_id"] == "call")
    inner_call = next(frame for frame in node_frames if frame["node_id"] == "sub_call")
    assert outer_frame["parent_node_execution_id"] == outer_call["node_exec_id"]
    assert inner_frame["parent_node_execution_id"] == inner_call["node_exec_id"]
    assert outer_frame["workflow_run_id"] != inner_frame["workflow_run_id"]
    assert inner_frame["trace_run_id"] == outer_frame["trace_run_id"]
    assert inner_call["workflow_run_id"] == outer_frame["workflow_run_id"]


def test_two_nodes_calling_one_template_each_get_their_own_run(tmp_path) -> None:
    nodes = (
        START_NODE
        + tool_node("call-a", "alpha", title="A")
        + tool_node("call-b", "beta", title="B")
        + """\
      - id: end
        data:
          type: end
          outputs:
            - variable: a
              value_selector: ["call-a", "answer"]
            - variable: b
              value_selector: ["call-b", "answer"]
"""
    )
    edges = """\
      - source: start
        target: call-a
      - source: start
        target: call-b
      - source: call-a
        target: end
      - source: call-b
        target: end
"""

    _, outcome = run_workflow(
        workflow_dsl(nodes, edges),
        tmp_path,
        templates={"order": workflow_dsl(SUB_NODES, SUB_EDGES)},
        tool_bindings=[
            {"tool_node_id": "call-a", "callee_template_id": "order"},
            {"tool_node_id": "call-b", "callee_template_id": "order"},
        ],
    )

    assert outcome["status"] == "succeeded", outcome
    assert outcome["outputs"] == {"a": "order for alpha", "b": "order for beta"}


def test_a_failure_inside_a_called_workflow_belongs_to_the_calling_node(
    tmp_path,
) -> None:
    events, outcome = run_workflow(
        workflow_dsl(ROOT_NODES, ROOT_EDGES),
        tmp_path,
        templates={"order": workflow_dsl(FAILING_SUB_NODES, SUB_EDGES)},
        tool_bindings=[{"tool_node_id": "call", "callee_template_id": "order"}],
    )

    failed = [
        data
        for kind, data in events
        if kind == "node_finished" and data["status"] == "failed"
    ]
    assert [data["node_id"] for data in failed] == ["call"]
    assert "sub_render" in failed[0]["error"]
    assert outcome["status"] == "failed", outcome


def test_a_call_inside_an_iteration_runs_once_per_item(
    tmp_path, monkeypatch: pytest.MonkeyPatch
) -> None:
    FakeSlimLLM.instances = []
    FakeSlimLLM.prompts = []
    monkeypatch.setattr(graphon_node_factory, "SlimLLM", FakeSlimLLM)

    events, outcome = run_workflow(
        workflow_dsl(ITERATION_ROOT_NODES, ITERATION_ROOT_EDGES),
        tmp_path,
        templates={
            "order": workflow_dsl(
                LLM_SUB_NODES, LLM_SUB_EDGES, dependencies=OPENAI_DEPENDENCIES
            )
        },
        tool_bindings=[{"tool_node_id": "call", "callee_template_id": "order"}],
        inputs={"items": ["a", "b"]},
        load_plan=OPENAI_LOAD_PLAN,
        run_secrets=OPENAI_RUN_SECRETS,
    )

    assert outcome["status"] == "succeeded", outcome
    assert [
        (kind, node_id, container)
        for kind, node_id, container in event_path(events)
        if node_id == "call"
    ] == [
        ("node_started", "call", "iteration"),
        ("node_finished", "call", "iteration"),
        ("node_started", "call", "iteration"),
        ("node_finished", "call", "iteration"),
    ]
    assert FakeSlimLLM.prompts == [
        "Say a",
        "Echo echo Say a",
        "Say b",
        "Echo echo Say b",
    ]
    assert only(events, "iteration_completed")["total_tokens"] == 4 * FAKE_MODEL_TOKENS
    assert outcome["outputs"]["replies"] == [
        "echo Echo echo Say a",
        "echo Echo echo Say b",
    ]


ENV_SUB_NODES = """\
      - id: sub_start
        data:
          type: start
          variables: []
      - id: sub_render
        data:
          type: template-transform
          title: Render
          variables:
            - variable: host
              value_selector: ["env", "API_HOST"]
            - variable: retries
              value_selector: ["env", "RETRIES"]
            - variable: key
              value_selector: ["env", "API_KEY"]
            - variable: parent
              value_selector: ["env", "PARENT_ONLY"]
          template: >-
            host={{ host }} retries={{ retries }}
            key={{ key }} parent={{ parent }}
      - id: sub_end
        data:
          type: end
          outputs:
            - variable: answer
              value_selector: ["sub_render", "output"]
"""

ENV_SUB_DSL = (
    "kind: app\napp:\n  name: env-template\n  mode: workflow\nworkflow:\n"
    "  environment_variables:\n"
    "    - name: API_HOST\n      value: dsl-default\n      value_type: string\n"
    "    - name: RETRIES\n      value: 9\n      value_type: number\n"
    "    - name: API_KEY\n      value: dsl-secret\n      value_type: secret\n"
    "  graph:\n    nodes:\n" + ENV_SUB_NODES + "    edges:\n" + SUB_EDGES
)


def test_a_called_workflow_runs_on_its_own_frozen_env_values(tmp_path) -> None:
    _, outcome = run_workflow(
        workflow_dsl(ROOT_NODES, ROOT_EDGES),
        tmp_path,
        templates={"order": ENV_SUB_DSL},
        tool_bindings=[{"tool_node_id": "call", "callee_template_id": "order"}],
        load_plan={
            "credential_slots": [],
            "env_vars": [
                {
                    "key": "API_HOST",
                    "value": "deployed.example",
                    "value_type": "string",
                },
                {"key": "PARENT_ONLY", "value": "caller", "value_type": "string"},
                {
                    "template_id": "order",
                    "key": "API_HOST",
                    "value": "order.example",
                    "value_type": "string",
                },
                {
                    "template_id": "order",
                    "key": "RETRIES",
                    "value": "2",
                    "value_type": "number",
                },
            ],
            "secret_env_names": [],
            "template_secret_env_names": [{"template_id": "order", "key": "API_KEY"}],
        },
        run_secrets={
            "secret_env": {},
            "template_secret_env": [
                {"template_id": "order", "key": "API_KEY", "value": "sk-child"}
            ],
            "credentials": [],
        },
    )

    assert outcome["status"] == "succeeded", outcome
    assert (
        outcome["outputs"]["answer"]
        == "host=order.example retries=2 key=sk-child parent=None"
    )


def test_the_adapter_survives_every_narrowing_the_engine_does() -> None:
    request = WorkflowFrameRequest(
        template_id="order",
        call_depth=1,
        telemetry_context=WorkflowTelemetryContext(
            trace_run_id="11111111-1111-4111-8111-111111111111",
            workflow_run_id="22222222-2222-4222-8222-222222222222",
            app_id="app-order",
            app_name="Order App",
            workspace_name="Workspace One",
            workflow_id="workflow-order",
            workflow_version="1.0.0",
            parent_node_execution_id="33333333-3333-4333-8333-333333333333",
            parent_workflow_run_id="11111111-1111-4111-8111-111111111111",
            parent_app_id="app-root",
        ),
        inputs={},
        outputs={},
        loop_count=1,
        root_node_id="sub_start",
        loop_variable_selectors={},
        loop_node_ids=frozenset(),
        index=0,
    )

    assert isinstance(request, ContainerAwaitRequest)
    run_state = create_container_run_state(
        invocation_id="inv-1",
        frame_id="root",
        node_id="call",
        started_at=datetime.now(UTC).replace(tzinfo=None),
        request=request,
    )
    assert isinstance(run_state, LoopRunState)
    assert run_state.root_node_id == "sub_start"


def test_a_call_cannot_be_restored() -> None:
    handler = WorkflowToolHandler(WorkflowTools({}, {}, {}), FrameRegistry())

    with pytest.raises(NotImplementedError):
        handler.restore_frame(cast(Any, None))


if __name__ == "__main__":
    raise SystemExit(pytest.main([__file__, "-q"]))
