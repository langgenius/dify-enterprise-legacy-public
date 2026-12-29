from __future__ import annotations

import socket

import pytest
from graphon.dsl import inspect as inspect_dsl

import run_runtime
from graphon_runner_server import GraphonRunnerServer
from protocol import recv_frame
from run_secrets import parse_load_plan, parse_run_secrets

MINIMAL_WORKFLOW_DSL = """\
kind: app
app:
  name: run-secrets-test
  mode: workflow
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

MODEL_WORKFLOW_DSL = """\
kind: app
app:
  name: model-credential-test
  mode: workflow
workflow:
  graph:
    nodes:
      - id: llm
        data:
          type: llm
          model:
            provider: langgenius/openai/openai
            name: gpt-4o-mini
    edges: []
"""


def load_plan() -> dict:
    return {
        "credential_slots": [
            {"provider_id": "langgenius/openai/openai", "category": "model"},
            {"provider_id": "langgenius/tavily/tavily", "category": "tool"},
        ],
        "env_vars": [
            {"key": "PUBLIC", "value": "visible", "value_type": "string"},
        ],
        "secret_env_names": ["SIGNING_SECRET"],
        "template_secret_env_names": [],
    }


def run_secrets() -> dict:
    return {
        "secret_env": {"SIGNING_SECRET": "env-secret"},
        "template_secret_env": [],
        "credentials": [
            {
                "provider_id": "langgenius/openai/openai",
                "category": "model",
                "payload": {"api_key": "model-secret"},
            },
            {
                "provider_id": "langgenius/tavily/tavily",
                "category": "tool",
                "payload": {"api_key": "tool-secret"},
            },
        ],
    }


def test_run_frame_injects_secrets_into_the_environment() -> None:
    first = parse_run_secrets(run_secrets(), parse_load_plan(load_plan()))
    assert first.environment_variables[-1] == {
        "key": "SIGNING_SECRET",
        "value": "env-secret",
        "value_type": "secret",
    }
    assert first.credentials["model_credentials"][0]["values"] == {
        "api_key": "model-secret"
    }
    assert first.credentials["model_credentials"][0]["provider"] == "openai"
    assert first.credentials["model_credentials"][0]["vendor"] == "openai"
    assert first.credentials["tool_credentials"][0]["values"] == {
        "api_key": "tool-secret"
    }

    rotated = run_secrets()
    rotated["secret_env"]["SIGNING_SECRET"] = "rotated-secret"
    second = parse_run_secrets(rotated, parse_load_plan(load_plan()))
    assert second.environment_variables[-1]["value"] == "rotated-secret"


def test_run_frame_keeps_each_templates_environment_apart() -> None:
    plan = load_plan()
    plan["env_vars"].append(
        {
            "template_id": "order",
            "key": "PUBLIC",
            "value": "template-visible",
            "value_type": "string",
        }
    )
    plan["template_secret_env_names"].append(
        {"template_id": "order", "key": "SIGNING_SECRET"}
    )
    secrets = run_secrets()
    secrets["template_secret_env"].append(
        {"template_id": "order", "key": "SIGNING_SECRET", "value": "template-secret"}
    )

    parsed = parse_run_secrets(secrets, parse_load_plan(plan))

    assert parsed.environment_variables == [
        {"key": "PUBLIC", "value": "visible", "value_type": "string"},
        {"key": "SIGNING_SECRET", "value": "env-secret", "value_type": "secret"},
    ]
    assert parsed.template_environment_variables == {
        "order": [
            {"key": "PUBLIC", "value": "template-visible", "value_type": "string"},
            {
                "key": "SIGNING_SECRET",
                "value": "template-secret",
                "value_type": "secret",
            },
        ]
    }


def test_run_frame_keeps_llm_plugin_dependency_in_its_workflow_scope() -> None:
    plan = load_plan()
    plan["env_vars"].append(
        {
            "template_id": "order",
            "key": "MODEL",
            "value": "{}",
            "value_type": "llm",
            "plugin_unique_identifier": "langgenius/openai:0.3.8@test",
        }
    )

    parsed = parse_run_secrets(run_secrets(), parse_load_plan(plan))

    assert parsed.template_environment_variables["order"] == [
        {
            "key": "MODEL",
            "value": "{}",
            "value_type": "llm",
            "plugin_unique_identifier": "langgenius/openai:0.3.8@test",
        }
    ]


def test_run_frame_rejects_a_template_secret_the_load_plan_never_named() -> None:
    secrets = run_secrets()
    secrets["template_secret_env"].append(
        {"template_id": "order", "key": "SIGNING_SECRET", "value": "template-secret"}
    )

    with pytest.raises(ValueError, match="template secret environment closure"):
        parse_run_secrets(secrets, parse_load_plan(load_plan()))


def test_model_credentials_match_graphon_provider_normalization() -> None:
    plan = inspect_dsl(MODEL_WORKFLOW_DSL)
    graph_config = plan.document.graph_config
    assert graph_config is not None
    graphon_provider = graph_config["nodes"][0]["data"]["model"]["provider"]
    parsed = parse_run_secrets(run_secrets(), parse_load_plan(load_plan()))
    model_credential = parsed.credentials["model_credentials"][0]

    assert graphon_provider == "openai"
    assert model_credential["provider"] == graphon_provider
    assert model_credential["vendor"] == graphon_provider


@pytest.mark.parametrize(
    ("mutate", "match"),
    [
        (lambda value: value.pop("secret_env"), "secret_env: Field required"),
        (lambda value: value.__setitem__("extra", {}), "extra: Extra inputs"),
        (
            lambda value: value["secret_env"].pop("SIGNING_SECRET"),
            "secret environment closure",
        ),
        (lambda value: value["credentials"].pop(), "credential closure"),
        (
            lambda value: value["credentials"][0].__setitem__("extra", "value"),
            r"credentials\.0\.extra: Extra inputs",
        ),
    ],
)
def test_run_frame_rejects_missing_or_extra_secrets(mutate, match: str) -> None:
    value = run_secrets()
    mutate(value)
    with pytest.raises(ValueError, match=match):
        parse_run_secrets(value, parse_load_plan(load_plan()))


@pytest.mark.parametrize(
    ("mutate", "match"),
    [
        (
            lambda value: value.pop("credential_slots"),
            "credential_slots: Field required",
        ),
        (lambda value: value.__setitem__("extra", []), "extra: Extra inputs"),
        (
            lambda value: value["env_vars"][0].__setitem__(
                "plugin_unique_identifier", "langgenius/openai:0.3.8@test"
            ),
            "plugin_unique_identifier is only valid for llm values",
        ),
    ],
)
def test_load_frame_rejects_missing_or_extra_load_plan_keys(mutate, match: str) -> None:
    value = load_plan()
    mutate(value)
    with pytest.raises(ValueError, match=match):
        parse_load_plan(value)


def test_validation_failure_never_quotes_the_secrets_it_rejected() -> None:
    invalid = run_secrets()
    invalid["extra"] = {}

    with pytest.raises(ValueError) as failure:
        parse_run_secrets(invalid, parse_load_plan(load_plan()))

    message = str(failure.value)
    for secret in ("model-secret", "tool-secret", "env-secret"):
        assert secret not in message, message


def test_server_injects_run_secrets_and_reports_failure(tmp_path, monkeypatch) -> None:
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    server.outbound.start()
    server.pump.start()
    dsl_file = tmp_path / "workflow.yaml"
    dsl_file.write_text(MINIMAL_WORKFLOW_DSL, encoding="utf-8")
    try:
        server.load_revision(
            {
                "request_id": "load-1",
                "data": {
                    "revision_id": "revision-1",
                    "dsl_path": str(dsl_file),
                    "load_plan": load_plan(),
                },
            },
        )
        assert recv_frame(peer)["data"]["success"] is True

        def build_engine(plan, credentials, environment_variables, **kwargs):
            assert plan is not None
            assert (
                credentials["model_credentials"][0]["values"]["api_key"]
                == "model-secret"
            )
            assert environment_variables[-1]["value"] == "env-secret"

            assert kwargs
            raise RuntimeError("model-secret env-secret")

        monkeypatch.setattr(run_runtime, "build_engine", build_engine)
        server.run_task(run_frame(run_secrets()))

        error = recv_frame(peer)
        assert error["type"] == "task_error"
        assert (
            error["data"]["error"]["message"]
            == "workflow execution failed: RuntimeError"
        )
        assert "model-secret" not in str(error)
        assert "env-secret" not in str(error)
    finally:
        server.outbound.close()
        server.pump.close()
        peer.close()
        server_sock.close()


def test_server_rejects_missing_run_secrets_before_engine(
    tmp_path, monkeypatch
) -> None:
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    server.outbound.start()
    server.pump.start()
    dsl_file = tmp_path / "workflow.yaml"
    dsl_file.write_text(MINIMAL_WORKFLOW_DSL, encoding="utf-8")
    called = False
    try:
        server.load_revision(
            {
                "request_id": "load-1",
                "data": {
                    "revision_id": "revision-1",
                    "dsl_path": str(dsl_file),
                    "load_plan": load_plan(),
                },
            },
        )
        assert recv_frame(peer)["data"]["success"] is True

        def build_engine(*args, **kwargs):
            nonlocal called
            called = True
            raise AssertionError((args, kwargs))

        monkeypatch.setattr(run_runtime, "build_engine", build_engine)
        missing = run_secrets()
        missing["secret_env"] = {}
        server.run_task(run_frame(missing))

        error = recv_frame(peer)
        assert error["type"] == "task_error"
        assert error["data"]["error"]["code"] == "workflow_execute_failed"
        assert called is False
    finally:
        server.outbound.close()
        server.pump.close()
        peer.close()
        server_sock.close()


def run_frame(secrets: dict) -> dict:
    return {
        "request_id": "run-1",
        "data": {
            "task_id": "task-1",
            "workflow_run_id": "workflow-run-1",
            "workflow_id": "workflow-1",
            "revision_id": "revision-1",
            "response_mode": "blocking",
            "payload": {"inputs": {}},
            "run_secrets": secrets,
        },
    }
