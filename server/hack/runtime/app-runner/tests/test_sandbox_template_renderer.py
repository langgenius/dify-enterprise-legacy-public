from __future__ import annotations

import base64
import os
import sys
from collections.abc import Mapping
from typing import Any

import pytest
from graphon.dsl import SandboxCodeExecutionError
from graphon.dsl.entities import DslCodeSettings
from graphon.nodes.code.entities import CodeLanguage
from graphon.template_rendering import TemplateRenderError

from sandbox_template_renderer import (
    _TEMPLATE_INPUT_KEY,
    SandboxJinja2TemplateRenderer,
    _render_program,
    _SandboxExecutor,
)

SSTI_PAYLOAD = "{{ cycler.__init__.__globals__.os.popen('id').read() }}"


def sandbox_settings() -> DslCodeSettings:
    # conftest points these at the stand-in sandbox service.
    return DslCodeSettings(
        execution_endpoint=os.environ["APPRUNNER_CODE_EXECUTION_ENDPOINT"],
        execution_api_key=os.environ["APPRUNNER_CODE_EXECUTION_API_KEY"],
    )


def make_renderer(
    *,
    timeout_seconds: int = 5,
    executor: _SandboxExecutor | None = None,
) -> SandboxJinja2TemplateRenderer:
    return SandboxJinja2TemplateRenderer(
        sandbox_settings(),
        timeout_seconds=timeout_seconds,
        executor=executor,
    )


class _RecordingExecutor:
    def __init__(self, result: Mapping[str, Any]) -> None:
        self.result = result
        self.calls: list[dict[str, Any]] = []

    def execute(
        self,
        *,
        language: CodeLanguage,
        code: str,
        inputs: Mapping[str, Any],
    ) -> Mapping[str, Any]:
        self.calls.append({"language": language, "code": code, "inputs": dict(inputs)})
        return self.result


class _FailingExecutor:
    def __init__(self, error: Exception) -> None:
        self._error = error

    def execute(
        self,
        *,
        language: CodeLanguage,
        code: str,
        inputs: Mapping[str, Any],
    ) -> Mapping[str, Any]:
        _ = language, code, inputs
        raise self._error


def test_renders_template_in_the_sandbox() -> None:
    renderer = make_renderer()

    assert renderer.render_template("Hello {{ name }}!", {"name": "world"}) == (
        "Hello world!"
    )


def test_template_text_and_quotes_round_trip() -> None:
    renderer = make_renderer()
    template = '{{ greeting }}, "{{ name }}"\n中文 · {braces} · \\backslash'

    rendered = renderer.render_template(template, {"greeting": "hi", "name": "张三"})

    assert rendered == 'hi, "张三"\n中文 · {braces} · \\backslash'


def test_tenant_template_cannot_reach_process_capabilities() -> None:
    renderer = make_renderer()

    with pytest.raises(TemplateRenderError) as caught:
        renderer.render_template(SSTI_PAYLOAD, {})

    message = str(caught.value)
    assert "uid=" not in message
    assert "unsafe" in message or "SecurityError" in message


def test_undefined_variable_keeps_strict_semantics() -> None:
    renderer = make_renderer()

    with pytest.raises(TemplateRenderError, match="undefined"):
        renderer.render_template("{{ missing }}", {})


def test_runaway_template_is_stopped_by_the_render_deadline() -> None:
    renderer = make_renderer(timeout_seconds=1)
    template = (
        "{% for i in range(100000) %}"
        "{% for j in range(100000) %}{% endfor %}"
        "{% endfor %}"
    )

    with pytest.raises(TemplateRenderError, match="deadline"):
        renderer.render_template(template, {})


def test_precomputed_iterable_cannot_outlive_the_render_deadline() -> None:
    renderer = make_renderer(timeout_seconds=1)
    template = (
        "{% set xs = range(100000) %}"
        "{% for i in xs %}"
        "{% for j in xs %}{% endfor %}"
        "{% endfor %}"
    )

    with pytest.raises(TemplateRenderError, match="deadline"):
        renderer.render_template(template, {})


def test_precomputed_list_cannot_outlive_the_render_deadline() -> None:
    renderer = make_renderer(timeout_seconds=1)
    template = "{% for i in xs %}{% for j in xs %}{% endfor %}{% endfor %}"

    with pytest.raises(TemplateRenderError, match="deadline"):
        renderer.render_template(template, {"xs": list(range(100000))})


def test_unencodable_variable_is_reported_without_a_sandbox_traceback() -> None:
    renderer = make_renderer()

    with pytest.raises(TemplateRenderError) as caught:
        renderer.render_template("{{ value }}", {"value": "\ud800"})

    message = str(caught.value)
    assert "surrogates" in message
    assert "Traceback" not in message


@pytest.mark.parametrize("name", [_TEMPLATE_INPUT_KEY, "variables"])
def test_transport_key_names_render_the_supplied_value(name: str) -> None:
    renderer = make_renderer()

    assert renderer.render_template("{{ " + name + " }}", {name: "supplied"}) == (
        "supplied"
    )


def test_template_is_sent_as_data_not_as_code() -> None:
    executor = _RecordingExecutor({"output_b64": "aGk="})
    renderer = make_renderer(executor=executor)

    assert renderer.render_template("{{ value }}", {"value": 1}) == "hi"
    call = executor.calls[0]
    assert call["language"] == "python3"
    assert set(call["inputs"]) == {_TEMPLATE_INPUT_KEY, "variables"}
    assert call["inputs"]["variables"] == {"value": 1}
    assert base64.b64decode(call["inputs"][_TEMPLATE_INPUT_KEY]) == b"{{ value }}"
    assert "{{ value }}" not in call["code"]


def test_sandbox_failure_becomes_a_template_render_error() -> None:
    renderer = make_renderer(
        executor=_FailingExecutor(SandboxCodeExecutionError("sandbox is down")),
    )

    with pytest.raises(TemplateRenderError, match="sandbox is down"):
        renderer.render_template("{{ value }}", {})


def test_unserialisable_variables_become_a_template_render_error() -> None:
    renderer = make_renderer()

    with pytest.raises(TemplateRenderError):
        renderer.render_template("{{ value }}", {"value": object()})


def test_missing_output_payload_is_rejected() -> None:
    renderer = make_renderer(executor=_RecordingExecutor({}))

    with pytest.raises(TemplateRenderError, match="no output payload"):
        renderer.render_template("{{ value }}", {})


def test_non_positive_timeout_is_rejected() -> None:
    with pytest.raises(ValueError, match="positive"):
        make_renderer(timeout_seconds=0)


def _b64(text: str) -> str:
    return base64.b64encode(text.encode("utf-8")).decode("ascii")


def test_render_program_restores_the_previous_trace_function() -> None:
    def prior_trace(frame: Any, event: str, arg: Any) -> Any:
        return prior_trace

    scenarios = [
        (
            5,
            {_TEMPLATE_INPUT_KEY: _b64("hi {{ name }}"), "variables": {"name": "w"}},
            None,
        ),
        (
            5,
            {_TEMPLATE_INPUT_KEY: _b64("{{ missing }}"), "variables": {}},
            "undefined",
        ),
        (
            5,
            {
                _TEMPLATE_INPUT_KEY: _b64("{{ value }}"),
                "variables": {"value": "\ud800"},
            },
            "surrogates",
        ),
        (
            0,
            {_TEMPLATE_INPUT_KEY: _b64("{{ name }}"), "variables": {"name": "w"}},
            "deadline",
        ),
    ]
    for timeout_seconds, inputs, expected_error in scenarios:
        namespace: dict[str, Any] = {}
        exec(_render_program(timeout_seconds), namespace)
        outer_trace = sys.gettrace()
        sys.settrace(prior_trace)
        try:
            outcome = namespace["main"](**inputs)
        finally:
            current = sys.gettrace()
            sys.settrace(outer_trace)
        assert current is prior_trace
        if expected_error is None:
            assert "error" not in outcome
        else:
            assert expected_error in outcome["error"]
            assert "Traceback" not in outcome["error"]
