from __future__ import annotations

import inspect
import json
import subprocess
import sys
import time
from collections.abc import Generator, Mapping, Sequence
from typing import Any, cast

import pytest
from graphon.dsl import (
    DslDependency,
    DslError,
    DslImportPlan,
    LoadStatus,
    PluginDependencyType,
)
from graphon.dsl import importer as dsl_importer
from graphon.dsl import inspect as inspect_dsl
from graphon.dsl.entities import DslCredentials, DslDocument, DslKind
from graphon.dsl.node_factory import SlimDslNodeFactory
from graphon.entities.graph_config import NodeConfigDict
from graphon.entities.graph_init_params import GraphInitParams
from graphon.enums import BuiltinNodeTypes
from graphon.file import File, FileTransferMethod, FileType
from graphon.model_runtime.entities.llm_entities import LLMMode, LLMUsage
from graphon.nodes.document_extractor.node import DocumentExtractorNode
from graphon.nodes.http_request.config import build_http_request_config
from graphon.nodes.http_request.node import HttpRequestNode
from graphon.nodes.llm import LLMNode
from graphon.nodes.parameter_extractor.parameter_extractor_node import (
    ParameterExtractorNode,
)
from graphon.nodes.question_classifier import QuestionClassifierNode
from graphon.nodes.start import StartNode
from graphon.nodes.template_transform.template_transform_node import (
    TemplateTransformNode,
)
from graphon.nodes.tool.exc import ToolNodeError
from graphon.nodes.tool.tool_node import ToolNode
from graphon.nodes.tool_runtime_entities import (
    ToolRuntimeHandle,
    ToolRuntimeMessage,
    ToolRuntimeParameter,
)
from graphon.runtime.graph_runtime_state import GraphRuntimeState
from graphon.runtime.variable_pool import VariablePool
from graphon.variables.variables import (
    FloatVariable,
    IntegerVariable,
    ObjectVariable,
    SecretVariable,
    StringVariable,
)

from chat_runtime import ChatHistoryTurn, ChatMessageMemory
from engine_factory import (
    build_engine,
    build_env_variable,
    merge_llm_environment_dependencies,
    plan_not_loadable,
)
from file_runtime import build_run_file_services
from node_factory import (
    AppRunnerNodeFactory,
    FileAwareToolRuntime,
    resolve_llm_model_reference,
)
from sandbox_template_renderer import SandboxJinja2TemplateRenderer
from ssrf_proxy import DenyOutboundHTTPClient

MODEL_PAYLOAD = {
    "provider": "langgenius/openai/openai",
    "name": "gpt-4o",
    "mode": "chat",
    "completion_params": {},
}

LLM_PAYLOAD = {
    "type": "llm",
    "title": "llm",
    "model": MODEL_PAYLOAD,
    "prompt_template": [],
    "context": {"enabled": False},
}


def _llm_environment_value(
    provider: str,
    name: str,
    *,
    completion_params: dict[str, Any] | None = None,
) -> str:
    return json.dumps(
        {
            "provider": provider,
            "name": name,
            "mode": "chat",
            "completion_params": completion_params,
        }
    )


def _pool_with_llm(value: str) -> VariablePool:
    pool = VariablePool()
    variable = build_env_variable({"key": "MODEL", "value": value, "value_type": "llm"})
    pool.add(variable.selector, variable)
    return pool


def test_build_llm_environment_variable() -> None:
    variable = build_env_variable(
        {
            "key": "MODEL",
            "value": _llm_environment_value(
                "langgenius/openai/openai",
                "gpt-4o",
                completion_params={"temperature": 0.2},
            ),
            "value_type": "llm",
        }
    )

    assert isinstance(variable, ObjectVariable)
    assert variable.selector == ["env", "MODEL"]
    assert variable.value == {
        "provider": "langgenius/openai/openai",
        "name": "gpt-4o",
        "mode": LLMMode.CHAT,
        "completion_params": {"temperature": 0.2},
    }


def test_llm_environment_resolution_is_scoped_to_each_workflow_pool() -> None:
    root = _pool_with_llm(
        _llm_environment_value("langgenius/openai/openai", "root-model")
    )
    child = _pool_with_llm(
        _llm_environment_value("langgenius/anthropic/anthropic", "child-model")
    )
    payload = {**LLM_PAYLOAD, "model_selector": ["env", "MODEL"]}

    root_model = resolve_llm_model_reference(payload, root)["model"]
    child_model = resolve_llm_model_reference(payload, child)["model"]

    assert root_model["provider"] == "openai"
    assert root_model["name"] == "root-model"
    assert child_model["provider"] == "anthropic"
    assert child_model["name"] == "child-model"


def test_llm_environment_null_completion_params_preserves_node_parameters() -> None:
    pool = _pool_with_llm(_llm_environment_value("langgenius/openai/openai", "gpt-4o"))
    payload = {
        **LLM_PAYLOAD,
        "model_selector": ["env", "MODEL"],
        "model": {**MODEL_PAYLOAD, "completion_params": {"temperature": 0.8}},
    }

    model = resolve_llm_model_reference(payload, pool)["model"]

    assert model["completion_params"] == {"temperature": 0.8}


def test_empty_llm_model_selector_keeps_static_model() -> None:
    payload = {**LLM_PAYLOAD, "model_selector": []}

    assert resolve_llm_model_reference(payload, VariablePool()) == payload


def test_llm_environment_missing_completion_params_preserves_node_parameters() -> None:
    pool = _pool_with_llm(
        json.dumps(
            {
                "provider": "langgenius/openai/openai",
                "name": "gpt-4o",
                "mode": "chat",
            }
        )
    )
    payload = {
        **LLM_PAYLOAD,
        "model_selector": ["env", "MODEL"],
        "model": {**MODEL_PAYLOAD, "completion_params": {"temperature": 0.8}},
    }

    model = resolve_llm_model_reference(payload, pool)["model"]

    assert model["completion_params"] == {"temperature": 0.8}


@pytest.mark.parametrize(
    "value",
    [
        "not json",
        json.dumps(
            {
                "provider": "langgenius/openai/openai",
                "mode": "chat",
            }
        ),
        json.dumps(
            {
                "provider": "langgenius/openai/openai",
                "name": "gpt-4o",
                "mode": "chat",
                "completion_params": [],
            }
        ),
    ],
)
def test_build_llm_environment_variable_rejects_malformed_value(value: str) -> None:
    with pytest.raises(ValueError, match="invalid LLM environment variable"):
        build_env_variable({"key": "MODEL", "value": value, "value_type": "llm"})


def test_build_environment_variable_rejects_unknown_type() -> None:
    with pytest.raises(ValueError, match="unsupported environment variable type"):
        build_env_variable({"key": "VALUE", "value": "x", "value_type": "object"})


def test_llm_environment_dependency_is_merged_once() -> None:
    identifier = "langgenius/openai:0.3.8@test"
    existing = DslDependency(
        type=PluginDependencyType.MARKETPLACE,
        plugin_unique_identifier=identifier,
    )

    merged = merge_llm_environment_dependencies(
        [existing],
        [
            {
                "key": "MODEL",
                "value": "{}",
                "value_type": "llm",
                "plugin_unique_identifier": identifier,
            }
        ],
    )

    assert merged == [existing]


def test_llm_environment_dependency_rejects_a_version_conflict() -> None:
    existing = DslDependency(
        type=PluginDependencyType.MARKETPLACE,
        plugin_unique_identifier="langgenius/openai:0.3.7@old",
    )

    with pytest.raises(ValueError, match="conflicting plugin dependencies"):
        merge_llm_environment_dependencies(
            [existing],
            [
                {
                    "key": "MODEL",
                    "value": "{}",
                    "value_type": "llm",
                    "plugin_unique_identifier": "langgenius/openai:0.3.8@new",
                }
            ],
        )


def test_unused_llm_environment_without_dependency_does_not_change_plan() -> None:
    merged = merge_llm_environment_dependencies(
        [],
        [{"key": "MODEL", "value": "{}", "value_type": "llm"}],
    )

    assert merged == []


def test_build_scalar_environment_variables() -> None:
    string = build_env_variable(
        {"key": "TEXT", "value": "hello", "value_type": "string"}
    )
    secret = build_env_variable(
        {"key": "TOKEN", "value": "secret", "value_type": "secret"}
    )
    integer = build_env_variable({"key": "COUNT", "value": "3", "value_type": "number"})
    floating = build_env_variable(
        {"key": "RATIO", "value": "0.5", "value_type": "number"}
    )

    assert isinstance(string, StringVariable)
    assert isinstance(secret, SecretVariable)
    assert isinstance(integer, IntegerVariable)
    assert isinstance(floating, FloatVariable)


QUESTION_CLASSIFIER_PAYLOAD = {
    "type": "question-classifier",
    "title": "classify",
    "query_variable_selector": ["start", "query"],
    "model": MODEL_PAYLOAD,
    "classes": [{"id": "1", "name": "a", "label": "a"}],
}


def test_node_factory_imports_without_jinja2() -> None:
    # Tenant templates are rendered by the sandbox, so the worker process must
    # not need jinja2 at all. A regression here means templates are being
    # evaluated in the process that holds the run's credentials.
    script = """
import builtins

real_import = builtins.__import__

def import_without_jinja2(name, *args, **kwargs):
    if name == "jinja2" or name.startswith("jinja2."):
        raise ModuleNotFoundError("jinja2 is unavailable")
    return real_import(name, *args, **kwargs)

builtins.__import__ = import_without_jinja2
import node_factory
"""
    completed = subprocess.run(
        [sys.executable, "-c", script],
        capture_output=True,
        text=True,
        check=False,
    )

    assert completed.returncode == 0, completed.stderr
    assert "jinja2 is unavailable" not in completed.stderr


PARAMETER_EXTRACTOR_PAYLOAD = {
    "type": "parameter-extractor",
    "title": "extract",
    "model": MODEL_PAYLOAD,
    "query": ["start", "query"],
    "parameters": [
        {"name": "p", "type": "string", "description": "d", "required": False},
    ],
    "reasoning_mode": "prompt",
}

TOOL_PAYLOAD = {
    "type": "tool",
    "title": "tool",
    "provider_id": "langgenius/search/search",
    "provider_type": "builtin",
    "provider_name": "search",
    "tool_name": "run",
    "tool_label": "Run",
    "tool_configurations": {},
    "tool_parameters": {},
}

HTTP_REQUEST_PAYLOAD = {
    "type": "http-request",
    "title": "call",
    "method": "get",
    "url": "https://example.com",
    "authorization": {"type": "no-auth"},
    "headers": "",
    "params": "",
}

DOCUMENT_EXTRACTOR_PAYLOAD = {
    "type": "document-extractor",
    "title": "extract",
    "variable_selector": ["start", "file"],
}


def make_factory(**overrides: Any) -> AppRunnerNodeFactory:
    graph_config = {"nodes": [], "edges": []}
    kwargs: dict[str, Any] = {
        "graph_config": graph_config,
        "graph_init_params": GraphInitParams(
            workflow_id="wf",
            graph_config=graph_config,
            run_context={},
            call_depth=0,
        ),
        "graph_runtime_state": GraphRuntimeState(
            variable_pool=VariablePool(),
            start_at=time.time(),
        ),
        "credentials": DslCredentials(),
        "dependencies": [],
    }
    kwargs.update(overrides)
    return AppRunnerNodeFactory(**kwargs)


def _node_config(node_id: str, payload: dict[str, Any]) -> NodeConfigDict:
    return cast("NodeConfigDict", {"id": node_id, "data": payload})


def _fake_slim_llm_runtime(calls: dict[str, Any]):
    def fake(
        self: SlimDslNodeFactory,
        *,
        node_id: str,
        data: Mapping[str, Any],
        node_type_label: str,
    ) -> tuple[dict[str, Any], object]:
        calls["node_id"] = node_id
        calls["node_type_label"] = node_type_label
        return dict(data), object()

    return fake


def test_llm_dispatches_to_custom_builder(monkeypatch: pytest.MonkeyPatch) -> None:
    calls: dict[str, Any] = {}
    monkeypatch.setattr(
        SlimDslNodeFactory,
        "_create_slim_llm_runtime",
        _fake_slim_llm_runtime(calls),
    )
    node = make_factory().create_node(_node_config("llm-1", LLM_PAYLOAD))
    assert isinstance(node, LLMNode)
    assert calls == {"node_id": "llm-1", "node_type_label": "LLM"}


def test_question_classifier_dispatches_to_custom_builder(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    calls: dict[str, Any] = {}
    monkeypatch.setattr(
        SlimDslNodeFactory,
        "_create_slim_llm_runtime",
        _fake_slim_llm_runtime(calls),
    )
    node = make_factory().create_node(_node_config("qc-1", QUESTION_CLASSIFIER_PAYLOAD))
    assert isinstance(node, QuestionClassifierNode)
    assert calls == {"node_id": "qc-1", "node_type_label": "Question classifier"}


def test_parameter_extractor_dispatches_to_custom_builder(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    calls: dict[str, Any] = {}
    monkeypatch.setattr(
        SlimDslNodeFactory,
        "_create_slim_llm_runtime",
        _fake_slim_llm_runtime(calls),
    )
    node = make_factory().create_node(_node_config("pe-1", PARAMETER_EXTRACTOR_PAYLOAD))
    assert isinstance(node, ParameterExtractorNode)
    assert calls == {"node_id": "pe-1", "node_type_label": "Parameter extractor"}


TEMPLATE_TRANSFORM_PAYLOAD = {
    "type": "template-transform",
    "title": "render",
    "variables": [],
    "template": "{{ 1 + 1 }}",
}


def test_template_transform_uses_the_sandbox_renderer() -> None:
    # graphon's slim factory would otherwise hardcode an in-process renderer
    # for this node, which is the tenant-template escape route.
    factory = make_factory()
    node = factory.create_node(_node_config("render-1", TEMPLATE_TRANSFORM_PAYLOAD))

    assert isinstance(node, TemplateTransformNode)
    assert isinstance(node._jinja2_template_renderer, SandboxJinja2TemplateRenderer)
    assert node._jinja2_template_renderer is factory._template_renderer


def test_llm_receives_the_sandbox_template_renderer(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setattr(
        SlimDslNodeFactory,
        "_create_slim_llm_runtime",
        _fake_slim_llm_runtime({}),
    )
    factory = make_factory()
    node = factory.create_node(_node_config("llm-1", LLM_PAYLOAD))

    assert isinstance(node, LLMNode)
    assert node._jinja2_template_renderer is factory._template_renderer


def test_question_classifier_receives_the_sandbox_template_renderer(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setattr(
        SlimDslNodeFactory,
        "_create_slim_llm_runtime",
        _fake_slim_llm_runtime({}),
    )
    factory = make_factory()
    node = factory.create_node(_node_config("qc-1", QUESTION_CLASSIFIER_PAYLOAD))

    assert isinstance(node, QuestionClassifierNode)
    assert node._template_renderer is factory._template_renderer


MEMORY_CONFIG = {"window": {"enabled": True, "size": 3}}


def test_memory_reaches_only_the_nodes_that_ask_for_it(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setattr(
        SlimDslNodeFactory,
        "_create_slim_llm_runtime",
        _fake_slim_llm_runtime({}),
    )
    memory = ChatMessageMemory([ChatHistoryTurn("hello", "hi")])
    factory = make_factory(memory=memory)

    for node_id, payload, attribute in (
        ("llm-1", LLM_PAYLOAD, "_memory"),
        ("qc-1", QUESTION_CLASSIFIER_PAYLOAD, "_memory"),
        ("pe-1", PARAMETER_EXTRACTOR_PAYLOAD, "_memory"),
    ):
        with_memory = factory.create_node(
            _node_config(node_id, {**payload, "memory": MEMORY_CONFIG})
        )
        assert getattr(with_memory, attribute) is memory, node_id

        without_memory = factory.create_node(_node_config(node_id, payload))
        assert getattr(without_memory, attribute) is None, node_id


def test_a_workflow_run_builds_memory_free_nodes(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setattr(
        SlimDslNodeFactory,
        "_create_slim_llm_runtime",
        _fake_slim_llm_runtime({}),
    )
    node = make_factory().create_node(
        _node_config("llm-1", {**LLM_PAYLOAD, "memory": MEMORY_CONFIG})
    )

    assert isinstance(node, LLMNode)
    assert node._memory is None


def test_tool_node_wraps_borrowed_runtime(monkeypatch: pytest.MonkeyPatch) -> None:
    inner = object()
    seen: dict[str, Any] = {}

    def fake(self: SlimDslNodeFactory, node_data: Any) -> object:
        seen["tool_name"] = node_data.tool_name
        return inner

    monkeypatch.setattr(SlimDslNodeFactory, "_create_tool_runtime", fake)
    factory = make_factory(max_tool_blob_bytes=9)
    node = factory.create_node(_node_config("tool-1", TOOL_PAYLOAD))
    assert isinstance(node, ToolNode)
    assert seen == {"tool_name": "run"}
    runtime = node._runtime
    assert isinstance(runtime, FileAwareToolRuntime)
    assert runtime.inner is inner
    assert runtime.max_blob_bytes == 9


def test_tool_runtime_failure_maps_to_dsl_error(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    def fake(self: SlimDslNodeFactory, node_data: Any) -> object:
        raise RuntimeError("slim exploded")

    monkeypatch.setattr(SlimDslNodeFactory, "_create_tool_runtime", fake)
    with pytest.raises(DslError) as exc_info:
        make_factory().create_node(_node_config("tool-1", TOOL_PAYLOAD))
    assert exc_info.value.code == "runtime.slim_unavailable"


def test_http_request_dispatches_to_custom_builder() -> None:
    config = build_http_request_config(max_binary_size=1, max_text_size=1)
    factory = make_factory(http_request_config=config)
    node = factory.create_node(_node_config("http-1", HTTP_REQUEST_PAYLOAD))
    assert isinstance(node, HttpRequestNode)
    assert node._http_request_config is config


def test_http_request_is_bound_to_the_outbound_client(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    client = DenyOutboundHTTPClient()
    monkeypatch.setattr("node_factory.outbound_http_client", lambda: client)
    node = make_factory().create_node(_node_config("http-1", HTTP_REQUEST_PAYLOAD))
    assert isinstance(node, HttpRequestNode)
    assert node._http_client is client


def test_document_extractor_dispatches_to_custom_builder() -> None:
    node = make_factory().create_node(_node_config("doc-1", DOCUMENT_EXTRACTOR_PAYLOAD))
    assert isinstance(node, DocumentExtractorNode)


def test_default_node_types_delegate_to_slim_factory() -> None:
    node = make_factory().create_node(
        _node_config("start", {"type": "start", "title": "s", "variables": []}),
    )
    assert isinstance(node, StartNode)


def test_unregistered_node_type_is_rejected_by_delegate() -> None:
    with pytest.raises(DslError) as exc_info:
        make_factory().create_node(
            _node_config("kr", {"type": "knowledge-retrieval", "title": "k"}),
        )
    assert exc_info.value.code == "node.unsupported_type"


def test_with_runtime_state_rebinds_held_factory() -> None:
    factory = make_factory(max_tool_blob_bytes=7)
    new_state = GraphRuntimeState(variable_pool=VariablePool(), start_at=time.time())
    rebound = factory.with_runtime_state(new_state)
    assert rebound is not factory
    assert rebound.graph_runtime_state is new_state
    assert rebound.max_tool_blob_bytes == 7
    assert rebound._defaults is not factory._defaults
    assert rebound._defaults.graph_runtime_state is new_state
    assert factory._defaults.graph_runtime_state is not new_state


def test_supported_node_types_union_defaults_and_custom() -> None:
    supported = AppRunnerNodeFactory.supported_node_types()
    assert BuiltinNodeTypes.DOCUMENT_EXTRACTOR in supported
    assert frozenset(SlimDslNodeFactory.NODE_BUILDERS) <= supported


def test_borrowed_private_surface_has_not_drifted() -> None:
    llm_sig = inspect.signature(SlimDslNodeFactory._create_slim_llm_runtime)
    assert list(llm_sig.parameters) == ["self", "node_id", "data", "node_type_label"]
    tool_sig = inspect.signature(SlimDslNodeFactory._create_tool_runtime)
    assert list(tool_sig.parameters) == ["self", "node_data"]
    reasons_sig = inspect.signature(dsl_importer._unsupported_node_reasons)
    assert list(reasons_sig.parameters) == ["graph_config"]


class _StubInnerRuntime:
    def __init__(self, messages: Sequence[ToolRuntimeMessage] = ()) -> None:
        self.messages = list(messages)
        self.invoked_with: Mapping[str, Any] | None = None

    def get_runtime(
        self,
        *,
        node_id: str,
        node_data: Any,
        variable_pool: Any,
        node_execution_id: str | None = None,
    ) -> ToolRuntimeHandle:
        return ToolRuntimeHandle(raw="stub")

    def get_runtime_parameters(
        self,
        *,
        tool_runtime: ToolRuntimeHandle,
    ) -> Sequence[ToolRuntimeParameter]:
        return []

    def invoke(
        self,
        *,
        tool_runtime: ToolRuntimeHandle,
        tool_parameters: Mapping[str, Any],
        workflow_call_depth: int,
        provider_name: str,
    ) -> Generator[ToolRuntimeMessage, None, None]:
        self.invoked_with = tool_parameters
        yield from self.messages

    def get_usage(self, *, tool_runtime: ToolRuntimeHandle) -> LLMUsage:
        return LLMUsage.empty_usage()

    def build_file_reference(self, *, mapping: Mapping[str, Any]) -> File:
        raise AssertionError("inner build_file_reference must not be called")


def _remote_file() -> File:
    return File(
        file_id="f1",
        file_type=FileType.DOCUMENT,
        transfer_method=FileTransferMethod.REMOTE_URL,
        remote_url="https://public.example.com/f.pdf",
        reference="https://internal.example.com/f.pdf?sig=1",
        filename="f.pdf",
        extension=".pdf",
        mime_type="application/pdf",
        size=3,
    )


def _invoke(
    runtime: FileAwareToolRuntime,
    tool_parameters: Mapping[str, Any],
) -> list[ToolRuntimeMessage]:
    return list(
        runtime.invoke(
            tool_runtime=ToolRuntimeHandle(raw="stub"),
            tool_parameters=tool_parameters,
            workflow_call_depth=0,
            provider_name="p",
        ),
    )


def _text_message(text: str) -> ToolRuntimeMessage:
    return ToolRuntimeMessage(
        type=ToolRuntimeMessage.MessageType.TEXT,
        message=ToolRuntimeMessage.TextMessage(text=text),
    )


def _blob_chunk(total_length: int) -> ToolRuntimeMessage:
    return ToolRuntimeMessage(
        type=ToolRuntimeMessage.MessageType.BLOB_CHUNK,
        message=ToolRuntimeMessage.BlobChunkMessage(
            id="b",
            sequence=0,
            total_length=total_length,
            blob=b"",
            end=False,
        ),
    )


def test_invoke_converts_files_to_plugin_parameters() -> None:
    inner = _StubInnerRuntime()
    file = _remote_file()
    _invoke(
        FileAwareToolRuntime(inner=inner),
        {"doc": file, "docs": [file, "raw"], "text": "x"},
    )
    assert inner.invoked_with is not None
    sent_doc = inner.invoked_with["doc"]
    assert sent_doc["url"] == "https://public.example.com/f.pdf"
    assert "reference" not in sent_doc
    assert sent_doc["dify_model_identity"]
    assert inner.invoked_with["docs"][0] == sent_doc
    assert inner.invoked_with["docs"][1] == "raw"
    assert inner.invoked_with["text"] == "x"


def test_invoke_rejects_oversized_blob_before_yielding_it() -> None:
    inner = _StubInnerRuntime(
        [_text_message("ok"), _blob_chunk(11), _text_message("no")]
    )
    runtime = FileAwareToolRuntime(inner=inner, max_blob_bytes=10)
    received: list[ToolRuntimeMessage] = []
    with pytest.raises(ToolNodeError):
        for message in runtime.invoke(
            tool_runtime=ToolRuntimeHandle(raw="stub"),
            tool_parameters={},
            workflow_call_depth=0,
            provider_name="p",
        ):
            received.append(message)
    assert [m.type for m in received] == [ToolRuntimeMessage.MessageType.TEXT]


def test_invoke_passes_blobs_within_the_limit() -> None:
    inner = _StubInnerRuntime([_blob_chunk(10)])
    messages = _invoke(FileAwareToolRuntime(inner=inner, max_blob_bytes=10), {})
    assert len(messages) == 1


def test_invoke_without_limit_passes_any_blob() -> None:
    inner = _StubInnerRuntime([_blob_chunk(1 << 40)])
    messages = _invoke(FileAwareToolRuntime(inner=inner), {})
    assert len(messages) == 1


def test_build_file_reference_requires_a_factory() -> None:
    runtime = FileAwareToolRuntime(inner=_StubInnerRuntime())
    with pytest.raises(ToolNodeError):
        runtime.build_file_reference(mapping={})


def test_build_file_reference_delegates_to_the_factory() -> None:
    file = _remote_file()

    class _Factory:
        def build_from_mapping(self, *, mapping: Mapping[str, Any]) -> File:
            assert mapping == {"id": "f1"}
            return file

    runtime = FileAwareToolRuntime(
        inner=_StubInnerRuntime(),
        file_reference_factory=_Factory(),
    )
    assert runtime.build_file_reference(mapping={"id": "f1"}) is file


def _workflow_dsl(extra_node: dict[str, Any] | None = None) -> str:
    nodes: list[dict[str, Any]] = [
        {"id": "start", "data": {"type": "start", "title": "s", "variables": []}},
        {"id": "end", "data": {"type": "end", "title": "e", "outputs": []}},
    ]
    edges: list[dict[str, Any]] = [{"source": "start", "target": "end"}]
    if extra_node is not None:
        nodes.insert(1, extra_node)
        edges = [
            {"source": "start", "target": extra_node["id"]},
            {"source": extra_node["id"], "target": "end"},
        ]
    return json.dumps(
        {
            "kind": "app",
            "app": {"name": "t", "mode": "workflow"},
            "workflow": {"graph": {"nodes": nodes, "edges": edges}},
        },
    )


def test_plan_with_document_extractor_is_loadable() -> None:
    plan = inspect_dsl(
        _workflow_dsl({"id": "doc", "data": DOCUMENT_EXTRACTOR_PAYLOAD}),
    )
    assert plan.load_status == LoadStatus.UNSUPPORTED
    assert plan_not_loadable(plan) is False


def test_plan_with_knowledge_retrieval_is_not_loadable() -> None:
    plan = inspect_dsl(
        _workflow_dsl(
            {"id": "kr", "data": {"type": "knowledge-retrieval", "title": "k"}},
        ),
    )
    assert plan_not_loadable(plan) is True


def test_plan_with_binary_http_body_is_not_loadable() -> None:
    plan = inspect_dsl(
        _workflow_dsl(
            {
                "id": "http",
                "data": {
                    "type": "http-request",
                    "title": "h",
                    "body": {"type": "binary", "data": []},
                },
            },
        ),
    )
    assert plan.load_status == LoadStatus.UNSUPPORTED
    assert plan_not_loadable(plan) is True


def test_loadable_plan_stays_loadable() -> None:
    plan = inspect_dsl(_workflow_dsl())
    assert plan.load_status == LoadStatus.LOADABLE
    assert plan_not_loadable(plan) is False


def test_failed_plan_stays_not_loadable() -> None:
    plan = DslImportPlan(
        document=DslDocument(kind=DslKind.APP, graph_config={"nodes": []}),
        load_status=LoadStatus.FAILED,
    )
    assert plan_not_loadable(plan) is True


def test_build_engine_assembles_document_extractor_graph() -> None:
    plan = inspect_dsl(
        _workflow_dsl({"id": "doc", "data": DOCUMENT_EXTRACTOR_PAYLOAD}),
    )
    assert plan_not_loadable(plan) is False
    engine = build_engine(
        plan,
        {},
        [],
        workflow_id="wf",
        run_context={},
        system_variables={},
        start_inputs={},
        file_services=build_run_file_services(None),
    )
    graph = engine.graph
    assert isinstance(graph.node_factory, AppRunnerNodeFactory)
    assert isinstance(graph.nodes["doc"], DocumentExtractorNode)
