from __future__ import annotations

import base64
from collections.abc import Mapping
from typing import Any, Protocol

from graphon.dsl import SandboxCodeExecutor
from graphon.dsl.entities import DslCodeSettings
from graphon.nodes.code.entities import CodeLanguage
from graphon.template_rendering import Jinja2TemplateRenderer, TemplateRenderError

# A tenant workflow template is untrusted input. Rendering it in this process
# would let a template reach the runner's own memory, its environment and the
# credentials the supervisor hands it for the run. The template is therefore
# rendered by the sandbox service, which is the same boundary the community
# edition uses for workflow-owned node composition.
_TEMPLATE_INPUT_KEY = "__app_runner_template_b64__"

DEFAULT_RENDER_TIMEOUT_SECONDS = 5

_RENDER_PROGRAM = '''\
import sys
import time
from base64 import b64decode, b64encode

from jinja2 import StrictUndefined
from jinja2.sandbox import ImmutableSandboxedEnvironment


def _deadline_trace(deadline):
    """Trace Python execution to enforce the render deadline."""
    expired = False

    def trace(frame, event, arg):
        nonlocal expired
        if expired:
            return None
        if time.monotonic() >= deadline:
            expired = True
            raise TimeoutError("template rendering exceeded its deadline")
        return trace

    return trace


def main(**inputs):
    template = b64decode(inputs["__TEMPLATE_INPUT_KEY__"]).decode("utf-8")
    deadline = time.monotonic() + __RENDER_TIMEOUT_SECONDS__
    environment = ImmutableSandboxedEnvironment(
        autoescape=False,
        undefined=StrictUndefined,
    )
    previous_trace = sys.gettrace()
    sys.settrace(_deadline_trace(deadline))
    try:
        rendered = environment.from_string(template).render(
            **inputs["variables"]
        )
        # Returned base64 so the sandbox result cannot be mistaken for a numeric
        # string by graphon's scientific-notation post-processing.
        return {"output_b64": b64encode(rendered.encode("utf-8")).decode("ascii")}
    except Exception as error:
        # Returned as data so the caller sees the template error alone, not a
        # sandbox traceback with interpreter paths and internals.
        return {"error": str(error)}
    finally:
        sys.settrace(previous_trace)
'''


def _render_program(timeout_seconds: int) -> str:
    return _RENDER_PROGRAM.replace(
        "__TEMPLATE_INPUT_KEY__", _TEMPLATE_INPUT_KEY
    ).replace("__RENDER_TIMEOUT_SECONDS__", str(timeout_seconds))


class _SandboxExecutor(Protocol):
    def execute(
        self,
        *,
        language: CodeLanguage,
        code: str,
        inputs: Mapping[str, Any],
    ) -> Mapping[str, Any]: ...


class SandboxJinja2TemplateRenderer(Jinja2TemplateRenderer):
    """Render tenant Jinja2 templates inside the code execution sandbox.

    The template itself and its variables are data handed to a fixed program
    running in the sandbox; nothing from the template is evaluated here. The
    sandbox supplies the process isolation, the resource limits and the hard
    worker timeout, while the inner ``ImmutableSandboxedEnvironment`` keeps the
    template's own expression surface to what a workflow template may use.
    """

    def __init__(
        self,
        settings: DslCodeSettings | None = None,
        *,
        timeout_seconds: int = DEFAULT_RENDER_TIMEOUT_SECONDS,
        executor: _SandboxExecutor | None = None,
    ) -> None:
        if timeout_seconds <= 0:
            msg = "template render timeout must be positive"
            raise ValueError(msg)
        self._executor = executor or SandboxCodeExecutor(settings)
        self._program = _render_program(timeout_seconds)

    def render_template(self, template: str, variables: Mapping[str, Any]) -> str:
        inputs: dict[str, Any] = {
            _TEMPLATE_INPUT_KEY: base64.b64encode(
                template.encode("utf-8"),
            ).decode("ascii"),
            "variables": dict(variables),
        }
        try:
            result = self._executor.execute(
                language=CodeLanguage.PYTHON3,
                code=self._program,
                inputs=inputs,
            )
        except Exception as error:
            # Sandbox outages, transport failures and variables that cannot be
            # serialised all surface as a template render failure: the node
            # contract only knows TemplateRenderError.
            raise TemplateRenderError(str(error)) from error

        error = result.get("error")
        if isinstance(error, str) and error:
            raise TemplateRenderError(error)
        encoded = result.get("output_b64")
        if not isinstance(encoded, str):
            raise TemplateRenderError(
                "sandbox template render returned no output payload",
            )
        try:
            return base64.b64decode(encoded).decode("utf-8")
        except (ValueError, UnicodeDecodeError) as error:
            raise TemplateRenderError(
                "sandbox template render returned an undecodable payload",
            ) from error
