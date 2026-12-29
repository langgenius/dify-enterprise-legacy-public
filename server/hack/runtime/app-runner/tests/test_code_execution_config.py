from __future__ import annotations

from types import SimpleNamespace
from typing import Any, cast

import pytest
from graphon.dsl import DslImportPlan

from engine_factory import (
    CODE_EXECUTION_API_KEY_ENV,
    CODE_EXECUTION_ENDPOINT_ENV,
    configure_credentials,
    merge_tool_configurations,
    plan_requires_code_execution,
    require_code_execution_settings,
)


def _plan_with_nodes(nodes: list[dict[str, Any]]) -> DslImportPlan:
    plan = SimpleNamespace(document=SimpleNamespace(graph_config={"nodes": nodes}))
    return cast(DslImportPlan, plan)


def test_configure_credentials_uses_apprunner_code_execution_env(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setenv(CODE_EXECUTION_ENDPOINT_ENV, "http://dify-sandbox-svc:8194")
    monkeypatch.setenv(CODE_EXECUTION_API_KEY_ENV, "sandbox-key")

    credentials = configure_credentials({})

    assert credentials["code"] == {
        "execution_endpoint": "http://dify-sandbox-svc:8194",
        "execution_api_key": "sandbox-key",
    }


def test_configure_credentials_ignores_legacy_code_execution_env(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.delenv(CODE_EXECUTION_ENDPOINT_ENV, raising=False)
    monkeypatch.delenv(CODE_EXECUTION_API_KEY_ENV, raising=False)
    monkeypatch.setenv("CODE_EXECUTION_ENDPOINT", "http://legacy-sandbox:8194")
    monkeypatch.setenv("CODE_EXECUTION_API_KEY", "legacy-key")

    credentials = configure_credentials({})

    assert credentials["code"] == {}


def test_plan_requires_code_execution_detects_code_node() -> None:
    plan = _plan_with_nodes(
        [
            {"id": "start", "data": {"type": "start"}},
            {"id": "code", "data": {"type": "code"}},
        ],
    )

    assert plan_requires_code_execution(plan)


def test_plan_requires_code_execution_detects_template_transform() -> None:
    plan = _plan_with_nodes(
        [
            {"id": "start", "data": {"type": "start"}},
            {"id": "render", "data": {"type": "template-transform"}},
        ],
    )

    assert plan_requires_code_execution(plan)


def test_plan_requires_code_execution_detects_jinja2_prompt() -> None:
    chat_plan = _plan_with_nodes(
        [
            {
                "id": "llm",
                "data": {
                    "type": "llm",
                    "prompt_template": [
                        {"role": "system", "text": "x", "edition_type": "basic"},
                        {"role": "user", "text": "", "edition_type": "jinja2"},
                    ],
                },
            },
        ],
    )
    completion_plan = _plan_with_nodes(
        [
            {
                "id": "llm",
                "data": {
                    "type": "llm",
                    "prompt_template": {
                        "text": "",
                        "edition_type": "jinja2",
                    },
                },
            },
        ],
    )

    assert plan_requires_code_execution(chat_plan)
    assert plan_requires_code_execution(completion_plan)


def test_plan_requires_code_execution_ignores_basic_prompts() -> None:
    plan = _plan_with_nodes(
        [
            {
                "id": "llm",
                "data": {
                    "type": "llm",
                    "prompt_template": [
                        {"role": "system", "text": "x", "edition_type": "basic"},
                    ],
                },
            },
        ],
    )

    assert not plan_requires_code_execution(plan)


def test_require_code_execution_settings_rejects_template_without_endpoint() -> None:
    plan = _plan_with_nodes(
        [{"id": "render", "data": {"type": "template-transform"}}],
    )

    with pytest.raises(ValueError, match="endpoint"):
        require_code_execution_settings(
            plan, {"code": {"execution_api_key": "sandbox-key"}}
        )


def test_require_code_execution_settings_rejects_code_node_without_endpoint() -> None:
    plan = _plan_with_nodes([{"id": "code", "data": {"type": "code"}}])

    with pytest.raises(ValueError, match="endpoint"):
        require_code_execution_settings(
            plan, {"code": {"execution_api_key": "sandbox-key"}}
        )


def test_require_code_execution_settings_allows_non_code_without_config() -> None:
    plan = _plan_with_nodes([{"id": "answer", "data": {"type": "answer"}}])

    require_code_execution_settings(plan, {"code": {}})


def test_merge_tool_configurations_into_runtime_inputs() -> None:
    graph_config = {
        "nodes": [
            {
                "id": "tool",
                "data": {
                    "type": "tool",
                    "tool_configurations": {
                        "ensure_ascii": {"type": "constant", "value": True},
                        "indent": 2,
                    },
                    "tool_parameters": {
                        "indent": {"type": "constant", "value": 4},
                        "content": {"type": "mixed", "value": "{}"},
                    },
                },
            }
        ]
    }

    merge_tool_configurations(graph_config)

    assert graph_config["nodes"][0]["data"]["tool_parameters"] == {
        "ensure_ascii": {"type": "constant", "value": True},
        "indent": {"type": "constant", "value": 4},
        "content": {"type": "mixed", "value": "{}"},
    }
