from __future__ import annotations

import json
import socket
import time
from collections.abc import Mapping, Sequence
from pathlib import Path
from typing import Any, ClassVar

import graphon.dsl.node_factory as graphon_node_factory
import pytest
from graphon.model_runtime.entities.common_entities import I18nObject
from graphon.model_runtime.entities.llm_entities import LLMResult, LLMUsage
from graphon.model_runtime.entities.message_entities import (
    AssistantPromptMessage,
    PromptMessage,
    PromptMessageTool,
)
from graphon.model_runtime.entities.model_entities import (
    AIModelEntity,
    FetchFrom,
    ModelType,
)

from engine_factory import build_execution_limits_layer
from graphon_runner_server import GraphonRunnerServer
from protocol import recv_frame

OPENAI_PLUGIN_ID = "langgenius/openai:0.3.8@test"
OPENAI_PROVIDER_ID = "langgenius/openai/openai"
FAKE_MODEL_TOKENS = 7

START_NODE = """\
      - id: start
        data:
          type: start
          variables: []
"""

ITERATION_NODES = """\
      - id: iteration
        data:
          type: iteration
          title: For each item
          start_node_id: iteration-start
          iterator_selector: ["start", "items"]
          output_selector: ["render", "{output_field}"]
          error_handle_mode: terminated
      - id: iteration-start
        data:
          type: iteration-start
          iteration_id: iteration
      - id: end
        data:
          type: end
          outputs:
            - variable: rendered
              value_selector: ["iteration", "output"]
"""

ITERATION_EDGES = """\
      - source: start
        target: iteration
      - source: iteration-start
        target: render
      - source: iteration
        target: end
"""

LOOP_NODES = """\
      - id: loop
        data:
          type: loop
          title: Repeat
          start_node_id: loop-start
          loop_count: 3
          break_conditions: []
          logical_operator: and
      - id: loop-start
        data:
          type: loop-start
          loop_id: loop
      - id: render
        data:
          type: template-transform
          title: Render
          loop_id: loop
          variables: []
          template: "tick"
      - id: end
        data:
          type: end
          outputs: []
"""

LOOP_END_NODE = """\
      - id: stop
        data:
          type: loop-end
          title: Stop
          loop_id: loop
"""

LOOP_EDGES = """\
      - source: start
        target: loop
      - source: loop-start
        target: render
      - source: loop
        target: end
"""

LOOP_END_EDGE = """\
      - source: render
        target: stop
"""

RENDER_ITEM_NODE = """\
      - id: render
        data:
          type: template-transform
          title: Render
          iteration_id: iteration
          variables:
            - variable: item
              value_selector: ["iteration", "item"]
          template: "{{ item }}!"
"""

DIVIDE_ITEM_NODE = RENDER_ITEM_NODE.replace(
    'template: "{{ item }}!"', 'template: "{{ item / 0 }}"'
)

LLM_ITEM_NODE = """\
      - id: render
        data:
          type: llm
          title: Answer
          iteration_id: iteration
          model:
            provider: langgenius/openai/openai
            name: gpt-test
            mode: chat
            completion_params: {}
          prompt_template:
            - role: user
              text: "Say {{#iteration.item#}}"
          context:
            enabled: false
"""

# A turn whose file is rendered by an Answer node inside the iteration, and
# whose last Answer node then leaves the run holding no file of its own.
ANSWER_FILE_NODES = """\
      - id: iteration
        data:
          type: iteration
          title: For each file
          start_node_id: iteration-start
          iterator_selector: ["sys", "files"]
          output_selector: ["show", "answer"]
          error_handle_mode: terminated
      - id: iteration-start
        data:
          type: iteration-start
          iteration_id: iteration
      - id: show
        data:
          type: answer
          title: Show
          iteration_id: iteration
          answer: "{{#iteration.item#}}"
      - id: reply
        data:
          type: answer
          title: Reply
          answer: "all done"
      - id: end
        data:
          type: end
          outputs: []
"""

ANSWER_FILE_EDGES = """\
      - source: start
        target: iteration
      - source: iteration-start
        target: show
      - source: iteration
        target: reply
      - source: reply
        target: end
"""

REMOTE_IMAGE = {
    "type": "image",
    "transfer_method": "remote_url",
    "url": "https://user.example/cat.png",
}

CHAT_TURN = {
    "conversation_id": "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
    "message_id": "dddddddd-dddd-4ddd-8ddd-dddddddddddd",
    "query": "show it",
}


def workflow_dsl(nodes: str, edges: str, *, dependencies: str = "") -> str:
    return (
        "kind: app\n"
        "app:\n"
        "  name: container-test\n"
        "  mode: workflow\n"
        f"{dependencies}"
        "workflow:\n"
        "  graph:\n"
        "    nodes:\n"
        f"{nodes}"
        "    edges:\n"
        f"{edges}"
    )


def iteration_dsl(
    body: str, *, output_field: str = "output", dependencies: str = ""
) -> str:
    return workflow_dsl(
        START_NODE + ITERATION_NODES.format(output_field=output_field) + body,
        ITERATION_EDGES,
        dependencies=dependencies,
    )


OPENAI_DEPENDENCIES = f"""\
dependencies:
  - type: marketplace
    value:
      marketplace_plugin_unique_identifier: {OPENAI_PLUGIN_ID}
"""

EMPTY_LOAD_PLAN = {
    "credential_slots": [],
    "env_vars": [],
    "secret_env_names": [],
    "template_secret_env_names": [],
}
EMPTY_RUN_SECRETS = {"secret_env": {}, "template_secret_env": [], "credentials": []}

OPENAI_LOAD_PLAN = {
    "credential_slots": [{"provider_id": OPENAI_PROVIDER_ID, "category": "model"}],
    "env_vars": [],
    "secret_env_names": [],
    "template_secret_env_names": [],
}

OPENAI_RUN_SECRETS = {
    "secret_env": {},
    "template_secret_env": [],
    "credentials": [
        {
            "provider_id": OPENAI_PROVIDER_ID,
            "category": "model",
            "payload": {"api_key": "model-secret"},
        }
    ],
}


class FakeSlimLLM:
    """Stands in for the model runtime graphon's slim factory would build, so a
    container body can hold the LLM node our own factory builds."""

    instances: ClassVar[list[FakeSlimLLM]] = []
    prompts: ClassVar[list[str]] = []

    def __init__(
        self,
        *,
        config: object,
        plugin_id: str,
        provider: str,
        model_name: str,
        credentials: Mapping[str, Any],
        parameters: Mapping[str, Any] | None = None,
        stop: Sequence[str] | None = None,
    ) -> None:
        self.config = config
        self.plugin_id = plugin_id
        self._provider = provider
        self._model_name = model_name
        self.credentials = dict(credentials)
        self._parameters = dict(parameters or {})
        self._stop = list(stop or [])
        FakeSlimLLM.instances.append(self)

    @property
    def provider(self) -> str:
        return self._provider

    @property
    def model_name(self) -> str:
        return self._model_name

    @property
    def parameters(self) -> Mapping[str, Any]:
        return dict(self._parameters)

    @parameters.setter
    def parameters(self, value: Mapping[str, Any]) -> None:
        self._parameters = dict(value)

    @property
    def stop(self) -> Sequence[str]:
        return list(self._stop)

    def get_model_schema(self) -> AIModelEntity:
        return AIModelEntity(
            model=self._model_name,
            label=I18nObject(en_US=self._model_name),
            model_type=ModelType.LLM,
            features=[],
            fetch_from=FetchFrom.CUSTOMIZABLE_MODEL,
            model_properties={},
            parameter_rules=[],
        )

    def get_llm_num_tokens(self, prompt_messages: Sequence[PromptMessage]) -> int:
        _ = prompt_messages
        return 0

    def invoke_llm(
        self,
        *,
        prompt_messages: Sequence[PromptMessage],
        model_parameters: Mapping[str, Any],
        tools: Sequence[PromptMessageTool] | None,
        stop: Sequence[str] | None,
        stream: bool,
    ) -> LLMResult:
        _ = (model_parameters, tools, stop, stream)
        prompt = "".join(str(message.content) for message in prompt_messages)
        FakeSlimLLM.prompts.append(prompt)
        return LLMResult(
            model=self._model_name,
            prompt_messages=list(prompt_messages),
            message=AssistantPromptMessage(content=f"echo {prompt}"),
            usage=LLMUsage.empty_usage().model_copy(
                update={"total_tokens": FAKE_MODEL_TOKENS}
            ),
        )


def frame_data(payload: dict[str, Any]) -> dict[str, Any]:
    # message_end is the one frame Dify sends without a data envelope.
    return payload.get("data", payload)


def run_streaming_workflow(
    dsl: str,
    tmp_path: Path,
    *,
    inputs: dict[str, Any] | None = None,
    files: list[dict[str, Any]] | None = None,
    chat: dict[str, Any] | None = None,
    load_plan: dict[str, Any] | None = None,
    run_secrets: dict[str, Any] | None = None,
    max_execution_steps: int | None = None,
) -> tuple[list[tuple[str, dict[str, Any]]], dict[str, Any]]:
    dsl_file = tmp_path / "workflow.yaml"
    dsl_file.write_text(dsl, encoding="utf-8")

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
                    "load_plan": load_plan or EMPTY_LOAD_PLAN,
                },
            }
        )
        load_result = recv_frame(peer)
        assert load_result["data"].get("success") is True, load_result

        server.run_task(
            {
                "request_id": "run-1",
                "data": {
                    "task_id": "task-1",
                    "workflow_run_id": "wr-1",
                    "workflow_id": "wf-1",
                    "revision_id": "rev-1",
                    "response_mode": "streaming",
                    "user_id": "user-123",
                    "user_from": "end-user",
                    "invoke_from": "web-app",
                    "request_started_at_unix_nano": time.time_ns(),
                    "payload": {"inputs": inputs or {}, "files": files or []},
                    "chat": chat,
                    "run_secrets": run_secrets or EMPTY_RUN_SECRETS,
                    "max_execution_steps": max_execution_steps,
                },
            }
        )

        while True:
            frame = recv_frame(peer)
            if frame["type"] == "node_telemetry":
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


def event_path(
    events: Sequence[tuple[str, dict[str, Any]]],
) -> list[tuple[str, str, str]]:
    """Project each streamed frame to (kind, node id, owning container id)."""
    return [
        (
            kind,
            str(data.get("node_id", "")),
            str(data.get("iteration_id") or data.get("loop_id") or ""),
        )
        for kind, data in events
    ]


def only(events: Sequence[tuple[str, dict[str, Any]]], kind: str) -> dict[str, Any]:
    matches = [data for event_kind, data in events if event_kind == kind]
    assert len(matches) == 1, matches
    return matches[0]


def test_iteration_streams_the_dify_container_events(tmp_path) -> None:
    events, outcome = run_streaming_workflow(
        iteration_dsl(RENDER_ITEM_NODE),
        tmp_path,
        inputs={"items": ["a", "b"]},
    )

    # The iteration node itself gets no node frames, the same as dify.
    assert event_path(events) == [
        ("workflow_started", "", ""),
        ("node_started", "start", ""),
        ("node_finished", "start", ""),
        ("iteration_started", "iteration", ""),
        ("iteration_next", "iteration", ""),
        ("node_started", "render", "iteration"),
        ("node_finished", "render", "iteration"),
        ("iteration_next", "iteration", ""),
        ("node_started", "render", "iteration"),
        ("node_finished", "render", "iteration"),
        ("iteration_completed", "iteration", ""),
        ("text_chunk", "", ""),
        ("node_started", "end", ""),
        ("node_finished", "end", ""),
    ]
    assert outcome["status"] == "succeeded", outcome
    assert outcome["outputs"] == {"rendered": ["a!", "b!"]}, outcome

    started = only(events, "iteration_started")
    assert started["id"] == started["node_id"] == "iteration"
    assert started["node_type"] == "iteration"
    assert started["title"] == "For each item"
    assert started["inputs"] == {"iterator_selector": ["a", "b"]}
    assert started["metadata"] == {"iteration_length": 2}

    assert [data["index"] for kind, data in events if kind == "iteration_next"] == [
        0,
        1,
    ]

    completed = only(events, "iteration_completed")
    assert completed["node_id"] == "iteration"
    assert completed["status"] == "succeeded"
    assert completed["error"] is None
    assert completed["outputs"] == {"output": ["a!", "b!"]}
    assert completed["steps"] == 2
    assert completed["execution_metadata"]["total_tokens"] == 0


def test_loop_streams_one_round_per_configured_count(tmp_path) -> None:
    events, outcome = run_streaming_workflow(
        workflow_dsl(START_NODE + LOOP_NODES, LOOP_EDGES),
        tmp_path,
    )

    assert event_path(events) == [
        ("workflow_started", "", ""),
        ("node_started", "start", ""),
        ("node_finished", "start", ""),
        ("loop_started", "loop", ""),
        ("node_started", "render", "loop"),
        ("node_finished", "render", "loop"),
        ("loop_next", "loop", ""),
        ("node_started", "render", "loop"),
        ("node_finished", "render", "loop"),
        ("loop_next", "loop", ""),
        ("node_started", "render", "loop"),
        ("node_finished", "render", "loop"),
        ("loop_completed", "loop", ""),
        ("node_started", "end", ""),
        ("node_finished", "end", ""),
    ]
    assert [data["index"] for kind, data in events if kind == "loop_next"] == [1, 2]
    started = only(events, "loop_started")
    assert started["node_type"] == "loop"
    assert started["inputs"] == {"loop_count": 3}
    assert started["metadata"] == {"loop_length": 3}
    completed = only(events, "loop_completed")
    assert completed["status"] == "succeeded"
    assert completed["outputs"] == {"loop_round": 3}
    assert outcome["status"] == "succeeded", outcome


def test_loop_end_node_ends_the_loop_after_its_round(tmp_path) -> None:
    events, outcome = run_streaming_workflow(
        workflow_dsl(
            START_NODE + LOOP_NODES + LOOP_END_NODE, LOOP_EDGES + LOOP_END_EDGE
        ),
        tmp_path,
    )

    assert event_path(events) == [
        ("workflow_started", "", ""),
        ("node_started", "start", ""),
        ("node_finished", "start", ""),
        ("loop_started", "loop", ""),
        ("node_started", "render", "loop"),
        ("node_finished", "render", "loop"),
        ("node_started", "stop", "loop"),
        ("node_finished", "stop", "loop"),
        ("loop_completed", "loop", ""),
        ("node_started", "end", ""),
        ("node_finished", "end", ""),
    ]
    assert only(events, "loop_completed")["outputs"] == {"loop_round": 1}
    assert outcome["status"] == "succeeded", outcome


def test_llm_inside_a_container_runs_per_item_and_sums_its_usage(
    tmp_path, monkeypatch: pytest.MonkeyPatch
) -> None:
    FakeSlimLLM.instances = []
    FakeSlimLLM.prompts = []
    monkeypatch.setattr(graphon_node_factory, "SlimLLM", FakeSlimLLM)

    events, outcome = run_streaming_workflow(
        iteration_dsl(
            LLM_ITEM_NODE, output_field="text", dependencies=OPENAI_DEPENDENCIES
        ),
        tmp_path,
        inputs={"items": ["a", "b"]},
        load_plan=OPENAI_LOAD_PLAN,
        run_secrets=OPENAI_RUN_SECRETS,
    )

    assert [
        (kind, data.get("iteration_id"))
        for kind, data in events
        if kind in {"node_started", "node_finished"} and data["node_id"] == "render"
    ] == [
        ("node_started", "iteration"),
        ("node_finished", "iteration"),
        ("node_started", "iteration"),
        ("node_finished", "iteration"),
    ]
    assert FakeSlimLLM.prompts == ["Say a", "Say b"]
    assert [model.credentials for model in FakeSlimLLM.instances] == [
        {"openai_api_key": "model-secret"}
    ] * len(FakeSlimLLM.instances)
    assert outcome["status"] == "succeeded", outcome
    assert outcome["outputs"] == {"rendered": ["echo Say a", "echo Say b"]}, outcome
    assert outcome["total_tokens"] == 2 * FAKE_MODEL_TOKENS, outcome
    assert (
        only(events, "iteration_completed")["total_tokens"] == 2 * FAKE_MODEL_TOKENS
    ), events


def test_root_llm_resolves_its_environment_model(
    tmp_path, monkeypatch: pytest.MonkeyPatch
) -> None:
    FakeSlimLLM.instances = []
    FakeSlimLLM.prompts = []
    monkeypatch.setattr(graphon_node_factory, "SlimLLM", FakeSlimLLM)
    node = LLM_ITEM_NODE.replace(
        "          prompt_template:",
        '          model_selector: ["env", "MODEL"]\n          prompt_template:',
    )
    load_plan = {
        **OPENAI_LOAD_PLAN,
        "env_vars": [
            {
                "key": "MODEL",
                "value": json.dumps(
                    {
                        "provider": "langgenius/openai/openai",
                        "name": "gpt-from-root-env",
                        "mode": "chat",
                        "completion_params": {"temperature": 0.4},
                    }
                ),
                "value_type": "llm",
                "plugin_unique_identifier": OPENAI_PLUGIN_ID,
            }
        ],
    }

    _, outcome = run_streaming_workflow(
        iteration_dsl(node, output_field="text"),
        tmp_path,
        inputs={"items": ["a"]},
        load_plan=load_plan,
        run_secrets=OPENAI_RUN_SECRETS,
    )

    assert outcome["status"] == "succeeded", outcome
    assert FakeSlimLLM.instances
    assert {model.model_name for model in FakeSlimLLM.instances} == {
        "gpt-from-root-env"
    }
    assert {tuple(model.parameters.items()) for model in FakeSlimLLM.instances} == {
        (("temperature", 0.4),)
    }


def test_a_failed_container_child_is_reported_against_that_child(tmp_path) -> None:
    events, outcome = run_streaming_workflow(
        iteration_dsl(DIVIDE_ITEM_NODE),
        tmp_path,
        inputs={"items": ["a", "b"]},
    )

    failed = [
        data
        for kind, data in events
        if kind == "node_finished" and data["status"] == "failed"
    ]
    assert [(data["node_id"], data["iteration_id"]) for data in failed] == [
        ("render", "iteration")
    ]
    assert only(events, "iteration_completed")["status"] == "failed"
    assert outcome["status"] == "failed", outcome
    assert outcome["error"] == "unsupported operand type(s) for /: 'str' and 'int'"


def test_the_step_limit_aborts_a_runaway_container_instead_of_timing_out(
    tmp_path,
) -> None:
    events, outcome = run_streaming_workflow(
        iteration_dsl(RENDER_ITEM_NODE),
        tmp_path,
        inputs={"items": list("abcdefghij")},
        max_execution_steps=3,
    )

    assert outcome["status"] == "stopped", outcome
    assert outcome["error"] == "Aborted: Maximum execution steps exceeded: 4 > 3"
    assert [data["index"] for kind, data in events if kind == "iteration_next"] == [
        0,
        1,
    ], events


def test_the_engine_takes_the_step_limit_and_leaves_the_deadline_to_go() -> None:
    layer = build_execution_limits_layer(12)
    assert layer.max_steps == 12
    # Go's RuntimePolicy allows runs of up to 24 hours; the engine must never
    # abort one sooner on time.
    assert layer.max_time > 24 * 60 * 60


SSTI_RENDER_NODE = """\
      - id: render
        data:
          type: template-transform
          title: Render
          variables: []
          template: "{{ cycler.__init__.__globals__.os.popen('id').read() }}"
"""

SSTI_RENDER_END = """\
      - id: end
        data:
          type: end
          outputs:
            - variable: rendered
              value_selector: ["render", "output"]
"""

SSTI_RENDER_EDGES = """\
      - source: start
        target: render
      - source: render
        target: end
"""


def test_a_tenant_template_cannot_reach_the_runner_process(tmp_path) -> None:
    events, outcome = run_streaming_workflow(
        workflow_dsl(
            START_NODE + SSTI_RENDER_NODE + SSTI_RENDER_END, SSTI_RENDER_EDGES
        ),
        tmp_path,
        load_plan={
            "credential_slots": [],
            "env_vars": [],
            "secret_env_names": ["SYNTHETIC_SECRET"],
            "template_secret_env_names": [],
        },
        run_secrets={
            "secret_env": {"SYNTHETIC_SECRET": "sk-synthetic-secret"},
            "template_secret_env": [],
            "credentials": [],
        },
    )

    assert outcome["status"] == "failed", outcome
    assert outcome["error"] == (
        "access to attribute '__init__' of 'type' object is unsafe."
    )
    assert "sk-synthetic-secret" not in json.dumps(events)
    assert "uid=" not in json.dumps(outcome)


def test_a_file_rendered_inside_a_container_reaches_the_chat_turn(tmp_path) -> None:
    events, outcome = run_streaming_workflow(
        workflow_dsl(START_NODE + ANSWER_FILE_NODES, ANSWER_FILE_EDGES),
        tmp_path,
        files=[REMOTE_IMAGE],
        chat=CHAT_TURN,
    )

    assert outcome["status"] == "succeeded", outcome
    # The run ends holding no file, so only what the nodes produced can carry
    # the answer's file to the client.
    assert outcome["outputs"]["files"] == []
    message_end = only(events, "message_end")
    assert [file["url"] for file in message_end["files"]] == [REMOTE_IMAGE["url"]]


if __name__ == "__main__":
    raise SystemExit(pytest.main([__file__, "-q"]))
