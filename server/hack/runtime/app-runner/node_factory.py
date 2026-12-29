from __future__ import annotations

from collections.abc import Callable, Generator, Mapping, Sequence
from dataclasses import dataclass, field, replace
from typing import Any, ClassVar

from graphon.dsl import DslError
from graphon.dsl.entities import DslCredentials, DslDependency
from graphon.dsl.node_factory import SlimDslNodeFactory
from graphon.entities.base_node_data import BaseNodeData
from graphon.entities.graph_config import NodeConfigDict
from graphon.enums import BuiltinNodeTypes
from graphon.file.enums import FileType
from graphon.file.models import File
from graphon.model_runtime.entities.llm_entities import LLMMode, LLMUsage
from graphon.model_runtime.entities.message_entities import PromptMessage
from graphon.model_runtime.memory import PromptMessageMemory
from graphon.nodes.base.node import Node
from graphon.nodes.document_extractor.entities import (
    DocumentExtractorNodeData,
    UnstructuredApiConfig,
)
from graphon.nodes.document_extractor.node import DocumentExtractorNode
from graphon.nodes.http_request.config import build_http_request_config
from graphon.nodes.http_request.entities import (
    HttpRequestNodeConfig,
    HttpRequestNodeData,
)
from graphon.nodes.http_request.exc import FileFetchError, HttpRequestNodeError
from graphon.nodes.http_request.node import (
    HttpRequestNode,
    HttpRequestNodeDependencies,
)
from graphon.nodes.llm import LLMNode, LLMNodeData
from graphon.nodes.llm.entities import ModelConfig
from graphon.nodes.llm.exc import LLMNodeError
from graphon.nodes.llm.file_saver import LLMFileSaver
from graphon.nodes.parameter_extractor.entities import ParameterExtractorNodeData
from graphon.nodes.parameter_extractor.parameter_extractor_node import (
    ParameterExtractorNode,
)
from graphon.nodes.protocols import (
    FileManagerProtocol,
    FileReferenceFactoryProtocol,
    ToolFileManagerProtocol,
)
from graphon.nodes.question_classifier import (
    QuestionClassifierNode,
    QuestionClassifierNodeData,
    QuestionClassifierNodeDependencies,
)
from graphon.nodes.runtime import ToolNodeRuntimeProtocol
from graphon.nodes.template_transform.template_transform_node import (
    TemplateTransformNode,
    TemplateTransformNodeData,
)
from graphon.nodes.tool.entities import ToolNodeData, ToolProviderType
from graphon.nodes.tool.exc import ToolNodeError
from graphon.nodes.tool.tool_node import ToolNode
from graphon.nodes.tool_runtime_entities import (
    ToolRuntimeHandle,
    ToolRuntimeMessage,
    ToolRuntimeParameter,
)
from graphon.runtime.graph_runtime_state import GraphRuntimeState
from graphon.runtime.variable_pool import VariablePool
from graphon.template_rendering import Jinja2TemplateRenderer
from graphon.variables.segments import ObjectSegment
from pydantic import BaseModel, ConfigDict, Field, ValidationError

from sandbox_template_renderer import SandboxJinja2TemplateRenderer
from ssrf_proxy import outbound_http_client
from workflow_tool import WorkflowToolNode, WorkflowToolTarget


class _LLMEnvironmentSelection(BaseModel):
    model_config = ConfigDict(extra="forbid", frozen=True, str_strip_whitespace=True)

    provider: str = Field(min_length=1)
    name: str = Field(min_length=1)
    mode: LLMMode
    completion_params: dict[str, Any] | None = None


def parse_llm_environment_value(value: str) -> dict[str, Any]:
    try:
        selection = _LLMEnvironmentSelection.model_validate_json(value)
    except ValidationError as error:
        raise ValueError(f"invalid LLM environment variable: {error}") from None
    return selection.model_dump(mode="python")


def _parse_llm_model_selector(selector: object) -> tuple[str, str] | None:
    if selector is None:
        return None
    if isinstance(selector, Sequence) and not isinstance(selector, str | bytes):
        if not selector or selector[0] != "env":
            return None
        if len(selector) == 2 and isinstance(selector[1], str) and selector[1]:
            return "env", selector[1]
    raise ValueError("LLM model selector must have the form ['env', '<variable-name>']")


def resolve_llm_model_reference(
    payload: Mapping[str, Any],
    variable_pool: VariablePool,
) -> dict[str, Any]:
    selector = _parse_llm_model_selector(payload.get("model_selector"))
    if selector is None:
        return dict(payload)

    variable = variable_pool.get(selector)
    if not isinstance(variable, ObjectSegment):
        raise ValueError(
            f"LLM environment variable {selector[1]!r} was not found "
            "or is not an LLM variable"
        )

    try:
        selection = _LLMEnvironmentSelection.model_validate(variable.value)
        node_model = ModelConfig.model_validate(payload.get("model", {}))
    except ValidationError as error:
        raise ValueError(f"invalid LLM model selection: {error}") from None
    if selection.mode != node_model.mode:
        raise ValueError(
            f"LLM environment variable {selector[1]!r} uses mode "
            f"{selection.mode.value!r}, but the referencing node uses mode "
            f"{node_model.mode.value!r}"
        )

    model = dict(payload.get("model", {}))
    model["provider"] = selection.provider.rsplit("/", 1)[-1]
    model["name"] = selection.name
    if selection.completion_params is not None:
        model["completion_params"] = selection.completion_params
    return {**payload, "model": model}


class _PassthroughPromptMessageSerializer:
    def serialize(
        self,
        *,
        model_mode: LLMMode,
        prompt_messages: Sequence[PromptMessage],
    ) -> object:
        _ = model_mode
        return list(prompt_messages)


class _TextOnlyLLMFileSaver:
    def save_binary_string(
        self,
        data: bytes,
        mime_type: str,
        file_type: FileType,
        extension_override: str | None = None,
    ) -> File:
        _ = data, mime_type, file_type, extension_override
        raise LLMNodeError(
            "app-runner LLM file saver is not configured; "
            "only text responses are supported."
        )

    def save_remote_url(self, url: str, file_type: FileType) -> File:
        _ = url, file_type
        raise LLMNodeError(
            "app-runner LLM file saver is not configured; "
            "only text responses are supported."
        )


class _UnsupportedToolFileManager:
    def create_file_by_raw(
        self,
        *,
        file_binary: bytes,
        mimetype: str,
        filename: str | None = None,
    ) -> Any:
        _ = file_binary, mimetype, filename
        raise ToolNodeError("app-runner tool runtime does not support tool files yet.")

    def get_file_generator_by_tool_file_id(
        self,
        tool_file_id: str,
    ) -> tuple[None, None]:
        _ = tool_file_id
        return None, None


class _UnsupportedHttpRequestFileManager:
    def download(self, f: File, /) -> bytes:
        _ = f
        raise FileFetchError(
            "app-runner HTTP request node does not support file request bodies yet."
        )


class _TextOnlyHttpResponseFileManager:
    def create_file_by_raw(
        self,
        *,
        file_binary: bytes,
        mimetype: str,
        filename: str | None = None,
    ) -> Any:
        _ = file_binary, mimetype, filename
        raise HttpRequestNodeError(
            "app-runner HTTP request node only supports text responses."
        )

    def get_file_generator_by_tool_file_id(
        self,
        tool_file_id: str,
    ) -> tuple[None, None]:
        _ = tool_file_id
        return None, None


class _UnsupportedHttpFileReferenceFactory:
    def build_from_mapping(self, *, mapping: Mapping[str, Any]) -> File:
        _ = mapping
        raise HttpRequestNodeError(
            "app-runner HTTP request node only supports text responses."
        )


def _to_plugin_value(value: Any) -> Any:
    if isinstance(value, File):
        return value.to_plugin_parameter()
    if isinstance(value, list):
        return [_to_plugin_value(item) for item in value]
    return value


@dataclass
class FileAwareToolRuntime(ToolNodeRuntimeProtocol):
    inner: ToolNodeRuntimeProtocol
    file_reference_factory: FileReferenceFactoryProtocol | None = None
    max_blob_bytes: int | None = None

    def get_runtime(
        self,
        *,
        node_id: str,
        node_data: ToolNodeData,
        variable_pool: VariablePool | None,
        node_execution_id: str | None = None,
    ) -> ToolRuntimeHandle:
        return self.inner.get_runtime(
            node_id=node_id,
            node_data=node_data,
            variable_pool=variable_pool,
            node_execution_id=node_execution_id,
        )

    def get_runtime_parameters(
        self,
        *,
        tool_runtime: ToolRuntimeHandle,
    ) -> Sequence[ToolRuntimeParameter]:
        return self.inner.get_runtime_parameters(tool_runtime=tool_runtime)

    def invoke(
        self,
        *,
        tool_runtime: ToolRuntimeHandle,
        tool_parameters: Mapping[str, Any],
        workflow_call_depth: int,
        provider_name: str,
    ) -> Generator[ToolRuntimeMessage, None, None]:
        converted = {
            name: _to_plugin_value(value) for name, value in tool_parameters.items()
        }
        for message in self.inner.invoke(
            tool_runtime=tool_runtime,
            tool_parameters=converted,
            workflow_call_depth=workflow_call_depth,
            provider_name=provider_name,
        ):
            self._reject_oversized_blob(message)
            yield message

    def get_usage(self, *, tool_runtime: ToolRuntimeHandle) -> LLMUsage:
        return self.inner.get_usage(tool_runtime=tool_runtime)

    def build_file_reference(self, *, mapping: Mapping[str, Any]) -> File:
        if self.file_reference_factory is None:
            raise ToolNodeError(
                "app-runner tool runtime has no file reference factory configured."
            )
        return self.file_reference_factory.build_from_mapping(mapping=mapping)

    def _reject_oversized_blob(self, message: ToolRuntimeMessage) -> None:
        if self.max_blob_bytes is None:
            return
        payload = message.message
        if (
            isinstance(payload, ToolRuntimeMessage.BlobChunkMessage)
            and payload.total_length > self.max_blob_bytes
        ):
            # Raised before the chunk reaches ToolNode, which preallocates
            # bytearray(total_length) on receipt.
            raise ToolNodeError(
                f"tool declared a {payload.total_length}-byte blob; "
                f"the limit is {self.max_blob_bytes} bytes."
            )


def _node_data_payload(data: BaseNodeData | Mapping[str, Any]) -> dict[str, Any]:
    if isinstance(data, BaseNodeData):
        return data.model_dump(mode="python")
    return dict(data)


@dataclass
class AppRunnerNodeFactory:
    graph_config: Mapping[str, Any]
    graph_init_params: Any
    graph_runtime_state: GraphRuntimeState
    credentials: DslCredentials
    dependencies: list[DslDependency]
    tool_file_manager: ToolFileManagerProtocol | None = None
    llm_file_saver: LLMFileSaver | None = None
    file_reference_factory: FileReferenceFactoryProtocol | None = None
    http_file_manager: FileManagerProtocol | None = None
    unstructured_api_config: UnstructuredApiConfig | None = None
    http_request_config: HttpRequestNodeConfig | None = None
    max_tool_blob_bytes: int | None = None
    memory: PromptMessageMemory | None = None
    workflow_tool_targets: Mapping[str, WorkflowToolTarget] | None = None
    _defaults: SlimDslNodeFactory = field(init=False, repr=False)
    _template_renderer: Jinja2TemplateRenderer = field(init=False, repr=False)

    _CUSTOM_BUILDERS: ClassVar[Mapping[str, str]] = {
        BuiltinNodeTypes.TOOL: "_create_tool_node",
        BuiltinNodeTypes.HTTP_REQUEST: "_create_http_request_node",
        BuiltinNodeTypes.LLM: "_create_llm_node",
        BuiltinNodeTypes.QUESTION_CLASSIFIER: "_create_question_classifier_node",
        BuiltinNodeTypes.PARAMETER_EXTRACTOR: "_create_parameter_extractor_node",
        BuiltinNodeTypes.DOCUMENT_EXTRACTOR: "_create_document_extractor_node",
        # graphon's slim factory hardcodes an in-process renderer for this node,
        # so the only way to keep tenant templates out of this process is to
        # build the node here.
        BuiltinNodeTypes.TEMPLATE_TRANSFORM: "_create_template_transform_node",
    }

    def __post_init__(self) -> None:
        self._defaults = SlimDslNodeFactory(
            graph_config=self.graph_config,
            graph_init_params=self.graph_init_params,
            graph_runtime_state=self.graph_runtime_state,
            credentials=self.credentials,
            dependencies=self.dependencies,
        )
        self._template_renderer = SandboxJinja2TemplateRenderer(self.credentials.code)

    @classmethod
    def supported_node_types(cls) -> frozenset[str]:
        return frozenset(SlimDslNodeFactory.NODE_BUILDERS) | frozenset(
            cls._CUSTOM_BUILDERS
        )

    def create_node(self, node_config: NodeConfigDict) -> Node:
        node_id = str(node_config["id"])
        payload = _node_data_payload(node_config["data"])
        builder_name = self._CUSTOM_BUILDERS.get(payload.get("type", ""))
        if builder_name is None:
            return self._defaults.create_node(node_config)
        builder: Callable[[str, dict[str, Any]], Node] = getattr(self, builder_name)
        return builder(node_id, payload)

    # Graphon parses a node's memory config but its own factory always builds
    # nodes with memory=None, so a chatflow silently loses its history. The
    # injection point is here, and it stays gated on the node asking for memory.
    def _memory_for(self, payload: Mapping[str, Any]) -> PromptMessageMemory | None:
        if payload.get("memory") is None:
            return None
        return self.memory

    def with_runtime_state(
        self,
        graph_runtime_state: GraphRuntimeState,
    ) -> AppRunnerNodeFactory:
        return replace(self, graph_runtime_state=graph_runtime_state)

    def _create_llm_node(self, node_id: str, payload: dict[str, Any]) -> LLMNode:
        payload = resolve_llm_model_reference(
            payload,
            self.graph_runtime_state.variable_pool,
        )
        # Borrowed private slim wiring: vendor normalization, plugin id matching,
        # and credential resolution stay upstream so fixes flow in with pin bumps.
        normalized_data, model_instance = self._defaults._create_slim_llm_runtime(
            node_id=node_id,
            data=payload,
            node_type_label="LLM",
        )
        return LLMNode(
            node_id=node_id,
            data=LLMNodeData.model_validate(normalized_data),
            graph_init_params=self.graph_init_params,
            graph_runtime_state=self.graph_runtime_state,
            model_instance=model_instance,
            memory=self._memory_for(normalized_data),
            llm_file_saver=self.llm_file_saver or _TextOnlyLLMFileSaver(),
            prompt_message_serializer=_PassthroughPromptMessageSerializer(),
            jinja2_template_renderer=self._template_renderer,
            default_query_selector=("sys", "query"),
        )

    def _create_question_classifier_node(
        self,
        node_id: str,
        payload: dict[str, Any],
    ) -> QuestionClassifierNode:
        normalized_data, model_instance = self._defaults._create_slim_llm_runtime(
            node_id=node_id,
            data=payload,
            node_type_label="Question classifier",
        )
        return QuestionClassifierNode(
            node_id=node_id,
            data=QuestionClassifierNodeData.model_validate(normalized_data),
            graph_init_params=self.graph_init_params,
            graph_runtime_state=self.graph_runtime_state,
            dependencies=QuestionClassifierNodeDependencies(
                model_instance=model_instance,
                template_renderer=self._template_renderer,
                llm_file_saver=self.llm_file_saver or _TextOnlyLLMFileSaver(),
                memory=self._memory_for(normalized_data),
                prompt_message_serializer=_PassthroughPromptMessageSerializer(),
            ),
        )

    def _create_parameter_extractor_node(
        self,
        node_id: str,
        payload: dict[str, Any],
    ) -> ParameterExtractorNode:
        normalized_data, model_instance = self._defaults._create_slim_llm_runtime(
            node_id=node_id,
            data=payload,
            node_type_label="Parameter extractor",
        )
        return ParameterExtractorNode(
            node_id=node_id,
            data=ParameterExtractorNodeData.model_validate(normalized_data),
            graph_init_params=self.graph_init_params,
            graph_runtime_state=self.graph_runtime_state,
            model_instance=model_instance,
            memory=self._memory_for(normalized_data),
            prompt_message_serializer=_PassthroughPromptMessageSerializer(),
        )

    def _create_template_transform_node(
        self,
        node_id: str,
        payload: dict[str, Any],
    ) -> TemplateTransformNode:
        return TemplateTransformNode(
            node_id=node_id,
            data=TemplateTransformNodeData.model_validate(payload),
            graph_init_params=self.graph_init_params,
            graph_runtime_state=self.graph_runtime_state,
            jinja2_template_renderer=self._template_renderer,
        )

    def _create_tool_node(self, node_id: str, payload: dict[str, Any]) -> Node:
        tool_data = ToolNodeData.model_validate(payload)
        # Ahead of the slim delegation: a workflow provider has no plugin
        # dependency to resolve, so slim would refuse it as a missing plugin.
        if tool_data.provider_type == ToolProviderType.WORKFLOW:
            return self._create_workflow_tool_node(node_id, tool_data)
        try:
            runtime = self._defaults._create_tool_runtime(tool_data)
        except DslError:
            raise
        except Exception as error:
            raise DslError(
                str(error),
                code="runtime.slim_unavailable",
                path=f"/nodes/{node_id}/data",
                details={"node_id": node_id, "node_type": BuiltinNodeTypes.TOOL},
            ) from error
        return ToolNode(
            node_id=node_id,
            data=tool_data,
            graph_init_params=self.graph_init_params,
            graph_runtime_state=self.graph_runtime_state,
            tool_file_manager=self.tool_file_manager or _UnsupportedToolFileManager(),
            runtime=FileAwareToolRuntime(
                inner=runtime,
                file_reference_factory=self.file_reference_factory,
                max_blob_bytes=self.max_tool_blob_bytes,
            ),
        )

    def _create_workflow_tool_node(
        self,
        node_id: str,
        tool_data: ToolNodeData,
    ) -> WorkflowToolNode:
        target = (self.workflow_tool_targets or {}).get(node_id)
        if target is None:
            raise DslError(
                "workflow tool node calls a workflow this revision did not declare",
                code="runtime.undeclared_workflow_tool",
                path=f"/nodes/{node_id}/data",
                details={"node_id": node_id, "node_type": BuiltinNodeTypes.TOOL},
            )
        return WorkflowToolNode(
            node_id=node_id,
            data=tool_data,
            graph_init_params=self.graph_init_params,
            graph_runtime_state=self.graph_runtime_state,
            target=target,
        )

    def _create_http_request_node(
        self,
        node_id: str,
        payload: dict[str, Any],
    ) -> HttpRequestNode:
        return HttpRequestNode(
            node_id=node_id,
            data=HttpRequestNodeData.model_validate(payload),
            graph_init_params=self.graph_init_params,
            graph_runtime_state=self.graph_runtime_state,
            http_request_config=self.http_request_config or build_http_request_config(),
            dependencies=HttpRequestNodeDependencies(
                tool_file_manager_factory=self._http_tool_file_manager_factory(),
                file_manager=self.http_file_manager
                or _UnsupportedHttpRequestFileManager(),
                file_reference_factory=self.file_reference_factory
                or _UnsupportedHttpFileReferenceFactory(),
                http_client=outbound_http_client(),
            ),
        )

    def _http_tool_file_manager_factory(self) -> Callable[[], ToolFileManagerProtocol]:
        manager = self.tool_file_manager
        if manager is None:
            return _TextOnlyHttpResponseFileManager

        def provide() -> ToolFileManagerProtocol:
            return manager

        return provide

    def _create_document_extractor_node(
        self,
        node_id: str,
        payload: dict[str, Any],
    ) -> DocumentExtractorNode:
        return DocumentExtractorNode(
            node_id=node_id,
            data=DocumentExtractorNodeData.model_validate(payload),
            graph_init_params=self.graph_init_params,
            graph_runtime_state=self.graph_runtime_state,
            unstructured_api_config=self.unstructured_api_config,
        )
