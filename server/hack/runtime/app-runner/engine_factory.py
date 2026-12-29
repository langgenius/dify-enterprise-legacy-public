from __future__ import annotations

import os
import sys
import time
from collections.abc import Mapping, Sequence
from typing import Any

from graphon.dsl import (
    DslDependency,
    DslImportPlan,
    LoadStatus,
    PluginDependencyType,
)
from graphon.entities.graph_init_params import GraphInitParams
from graphon.graph.graph import Graph
from graphon.graph_engine.command_channels import CommandChannel, InMemoryChannel
from graphon.graph_engine.config import GraphEngineConfig
from graphon.graph_engine.graph_engine import GraphEngine
from graphon.graph_engine.layers import ExecutionLimitsLayer
from graphon.runtime.graph_runtime_state import GraphRuntimeState
from graphon.variables.variables import (
    FloatVariable,
    IntegerVariable,
    ObjectVariable,
    SecretVariable,
    StringVariable,
)

from chat_runtime import ChatMessageMemory, ChatTurn, seed_conversation_variables
from file_runtime import RunFileServices
from frame_scoped_container_handlers import (
    FrameScopedIterationContainerHandler,
    FrameScopedLoopContainerHandler,
)
from frames import DEFAULT_MAX_EXECUTION_STEPS
from graphon_adapter import (
    build_variable_pool,
    parse_credentials,
    select_root_node_id,
    unsupported_node_reasons,
)
from node_factory import AppRunnerNodeFactory, parse_llm_environment_value
from workflow_tool import ROOT_TEMPLATE_ID, WorkflowTools

SLIM_MODE_ENV = "APPRUNNER_SLIM_MODE"
SLIM_DAEMON_ADDR_ENV = "APPRUNNER_SLIM_DAEMON_ADDR"
SLIM_DAEMON_KEY_ENV = "APPRUNNER_SLIM_DAEMON_KEY"
CODE_EXECUTION_ENDPOINT_ENV = "APPRUNNER_CODE_EXECUTION_ENDPOINT"
CODE_EXECUTION_API_KEY_ENV = "APPRUNNER_CODE_EXECUTION_API_KEY"
SLIM_PLUGIN_FOLDER_ENV = "APPRUNNER_SLIM_PLUGIN_FOLDER"
ENV_VARIABLE_NODE_ID = "env"
SYSTEM_VARIABLE_NODE_ID = "sys"


def plan_not_loadable(plan: DslImportPlan) -> bool:
    if plan.load_status == LoadStatus.FAILED:
        return True
    graph_config = plan.document.graph_config
    if graph_config is None:
        return True
    if plan.load_status != LoadStatus.UNSUPPORTED:
        return False
    # graphon judges UNSUPPORTED against its own default factory registry;
    # re-judge against the node surface AppRunnerNodeFactory assembles.
    unsupported = _graph_node_types(graph_config) - set(
        AppRunnerNodeFactory.supported_node_types()
    )
    return bool(unsupported) or bool(unsupported_node_reasons(graph_config))


def _graph_node_types(graph_config: Mapping[str, Any]) -> set[str]:
    node_types: set[str] = set()
    for node in graph_nodes(graph_config):
        if not isinstance(node, Mapping):
            continue
        data = node.get("data")
        if isinstance(data, Mapping) and isinstance(data.get("type"), str):
            node_types.add(data["type"])
    return node_types


def parse_env_number(value: str) -> int | float:
    try:
        return int(value)
    except ValueError:
        return float(value)


def build_env_variable(entry: dict[str, Any]) -> Any:
    name = str(entry.get("key", ""))
    value = entry.get("value", "")
    if not isinstance(value, str):
        value = str(value)
    value_type = str(entry.get("value_type", ""))
    selector = [ENV_VARIABLE_NODE_ID, name]
    if value_type == "string":
        return StringVariable(name=name, value=value, selector=selector)
    if value_type == "secret":
        return SecretVariable(name=name, value=value, selector=selector)
    if value_type == "number":
        number = parse_env_number(value)
        if isinstance(number, int):
            return IntegerVariable(name=name, value=number, selector=selector)
        return FloatVariable(name=name, value=number, selector=selector)
    if value_type == "llm":
        return ObjectVariable(
            name=name,
            value=parse_llm_environment_value(value),
            selector=selector,
        )
    raise ValueError(f"unsupported environment variable type {value_type!r}")


def merge_llm_environment_dependencies(
    dependencies: list[DslDependency],
    env_var_entries: list[dict[str, Any]],
) -> list[DslDependency]:
    merged: list[DslDependency] = []
    identifiers_by_plugin: dict[str, str] = {}

    def add_identifier(identifier: str, dependency: DslDependency) -> None:
        plugin = _plugin_identity(identifier)
        existing = identifiers_by_plugin.get(plugin)
        if existing == identifier:
            return
        if existing is not None:
            raise ValueError(f"conflicting plugin dependencies for {plugin}")
        identifiers_by_plugin[plugin] = identifier
        merged.append(dependency)

    for dependency in dependencies:
        identifier = dependency.plugin_unique_identifier
        if dependency.type != PluginDependencyType.MARKETPLACE or identifier is None:
            merged.append(dependency)
            continue
        add_identifier(identifier, dependency)

    for entry in env_var_entries:
        if entry.get("value_type") != "llm":
            continue
        identifier = entry.get("plugin_unique_identifier")
        if identifier is None:
            continue
        if not isinstance(identifier, str) or not identifier:
            raise ValueError("invalid plugin_unique_identifier")
        add_identifier(
            identifier,
            DslDependency(
                type=PluginDependencyType.MARKETPLACE,
                plugin_unique_identifier=identifier,
            ),
        )
    return merged


def _plugin_identity(plugin_unique_identifier: str) -> str:
    plugin, separator, _ = plugin_unique_identifier.partition(":")
    if not separator or not plugin:
        raise ValueError("invalid plugin_unique_identifier")
    return plugin


def build_engine(
    plan: DslImportPlan,
    credentials: dict[str, Any],
    env_var_entries: list[dict[str, Any]],
    *,
    workflow_id: str | None,
    run_context: dict[str, Any],
    system_variables: dict[str, Any],
    start_inputs: dict[str, Any],
    file_services: RunFileServices,
    command_channel: CommandChannel | None = None,
    chat: ChatTurn | None = None,
    workflow_tools: WorkflowTools | None = None,
    max_execution_steps: int = DEFAULT_MAX_EXECUTION_STEPS,
) -> GraphEngine:
    graph_config = plan.document.graph_config
    if graph_config is None:
        msg = "DSL does not contain an executable graph."
        raise ValueError(msg)
    root_id = select_root_node_id(graph_config)
    require_code_execution_settings(plan, credentials)
    parsed_credentials = parse_credentials(credentials)
    dependencies = merge_llm_environment_dependencies(
        list(plan.dependencies), env_var_entries
    )
    env_variables = [build_env_variable(entry) for entry in env_var_entries]

    actual_workflow_id = workflow_id or ""
    # run_context/start_inputs are deliberately left empty here and seeded
    # below: graphon's own seeding mirrors every start input into sys.*, which
    # would let a request shadow identity values like sys.user_id.
    variable_pool = build_variable_pool(
        runtime_variables=plan.document.runtime_variables,
        root_node_id=root_id,
        run_context={},
        start_inputs={},
    )
    materialize = file_services.materialize
    for key, value in materialize(start_inputs or {}).items():
        variable_pool.add((root_id, str(key)), value)
    for key, value in materialize(system_variables or {}).items():
        variable_pool.add((SYSTEM_VARIABLE_NODE_ID, str(key)), value)
    for variable in env_variables:
        variable_pool.add(variable.selector, variable)
    if chat is not None:
        seed_conversation_variables(variable_pool, chat.variables)
    graph_init_params = GraphInitParams(
        workflow_id=actual_workflow_id,
        graph_config=graph_config,
        run_context=run_context or {},
        call_depth=0,
    )
    graph_runtime_state = GraphRuntimeState(
        variable_pool=variable_pool,
        start_at=time.time(),
    )
    runtime_credentials = (
        parsed_credentials.model_copy(deep=True)
        if hasattr(parsed_credentials, "model_copy")
        else parsed_credentials
    )
    memory = (
        ChatMessageMemory(chat.history, file_services.reference_factory)
        if chat is not None
        else None
    )
    node_factory = AppRunnerNodeFactory(
        graph_config=graph_config,
        graph_init_params=graph_init_params,
        graph_runtime_state=graph_runtime_state,
        credentials=runtime_credentials,
        dependencies=dependencies,
        tool_file_manager=file_services.tool_file_manager,
        llm_file_saver=file_services.llm_file_saver,
        file_reference_factory=file_services.reference_factory,
        http_file_manager=file_services.http_file_manager,
        max_tool_blob_bytes=file_services.max_tool_blob_bytes,
        memory=memory,
        workflow_tool_targets=(
            workflow_tools.targets(ROOT_TEMPLATE_ID) if workflow_tools else None
        ),
    )
    graph = Graph.init(
        graph_config=graph_config,
        node_factory=node_factory,
        root_node_id=root_id,
    )
    engine = GraphEngine(
        workflow_id=actual_workflow_id,
        graph=graph,
        graph_runtime_state=graph_runtime_state,
        command_channel=command_channel or InMemoryChannel(),
        config=GraphEngineConfig(),
        container_handler_factories=(
            FrameScopedLoopContainerHandler,
            FrameScopedIterationContainerHandler,
            *((workflow_tools.handler_factory(),) if workflow_tools else ()),
        ),
    )
    engine.layer(build_execution_limits_layer(max_execution_steps))
    return engine


def build_execution_limits_layer(max_steps: int) -> ExecutionLimitsLayer:
    """Mirrors dify's own limits layer. Container nodes make a run's step count
    a function of runtime data, so without it a runaway iteration only ends when
    the outer run timeout kills the worker.

    The Go runner owns the run deadline and cancels the worker when it passes,
    so the layer's time check is set out of reach rather than duplicating it."""
    return ExecutionLimitsLayer(max_steps=max_steps, max_time=sys.maxsize)


def configure_credentials(run_credentials: dict[str, Any]) -> dict[str, Any]:
    credentials = dict(run_credentials)
    slim = dict(credentials.get("slim") or {})
    set_default_from_env(slim, "mode", SLIM_MODE_ENV, "SLIM_MODE")
    set_default_from_env(slim, "daemon_addr", SLIM_DAEMON_ADDR_ENV, "SLIM_DAEMON_ADDR")
    set_default_from_env(slim, "daemon_key", SLIM_DAEMON_KEY_ENV, "SLIM_DAEMON_KEY")
    set_default_from_env(
        slim, "plugin_folder", SLIM_PLUGIN_FOLDER_ENV, "SLIM_PLUGIN_FOLDER"
    )
    credentials["slim"] = slim
    credentials["model_credentials"] = list(credentials.get("model_credentials") or [])
    code = dict(credentials.get("code") or {})
    set_default_from_env(code, "execution_endpoint", CODE_EXECUTION_ENDPOINT_ENV)
    set_default_from_env(code, "execution_api_key", CODE_EXECUTION_API_KEY_ENV)
    credentials["code"] = code
    return credentials


def set_default_from_env(values: dict[str, Any], key: str, *env_names: str) -> None:
    if key in values:
        return
    for env_name in env_names:
        value = os.environ.get(env_name, "").strip()
        if value:
            values[key] = value
            return


def require_code_execution_settings(
    plan: DslImportPlan, credentials: dict[str, Any]
) -> None:
    if not plan_requires_code_execution(plan):
        return
    code = credentials.get("code")
    if not isinstance(code, Mapping):
        code = {}
    if not str(code.get("execution_endpoint", "")).strip():
        raise ValueError(
            "code execution endpoint is required for code and template nodes"
        )
    if not str(code.get("execution_api_key", "")).strip():
        raise ValueError(
            "code execution api key is required for code and template nodes"
        )


_SANDBOX_NODE_TYPES = frozenset({"code", "template-transform"})


def plan_requires_code_execution(plan: DslImportPlan) -> bool:
    graph_config = getattr(getattr(plan, "document", None), "graph_config", None)
    if not isinstance(graph_config, Mapping):
        return False
    return any(_node_needs_sandbox(node) for node in graph_nodes(graph_config))


def _node_needs_sandbox(node: object) -> bool:
    # Code nodes and template rendering both run untrusted tenant content, and
    # both are executed by the sandbox rather than this process.
    if not isinstance(node, Mapping):
        return False
    data = node.get("data")
    if not isinstance(data, Mapping):
        return False
    return data.get("type") in _SANDBOX_NODE_TYPES or _has_jinja2_prompt(data)


def _has_jinja2_prompt(data: Mapping[str, Any]) -> bool:
    prompt_template = data.get("prompt_template")
    if isinstance(prompt_template, Mapping):
        return prompt_template.get("edition_type") == "jinja2"
    if isinstance(prompt_template, Sequence) and not isinstance(
        prompt_template, str | bytes
    ):
        return any(
            isinstance(message, Mapping) and message.get("edition_type") == "jinja2"
            for message in prompt_template
        )
    return False


def merge_tool_configurations(graph_config: Mapping[str, Any] | None) -> None:
    for node in graph_nodes(graph_config):
        if not isinstance(node, Mapping):
            continue
        data = node.get("data")
        if not isinstance(data, dict) or data.get("type") != "tool":
            continue
        configurations = data.get("tool_configurations") or {}
        parameters = data.get("tool_parameters") or {}
        for name, configuration in configurations.items():
            if name in parameters:
                continue
            parameters[name] = (
                dict(configuration)
                if isinstance(configuration, Mapping) and "type" in configuration
                else {"type": "constant", "value": configuration}
            )
        data["tool_parameters"] = parameters


def graph_nodes(graph_config: Mapping[str, Any] | None) -> list[Any]:
    if graph_config is None:
        return []
    nodes = graph_config.get("nodes")
    if isinstance(nodes, list):
        return nodes
    graph = graph_config.get("graph")
    if isinstance(graph, Mapping):
        nested_nodes = graph.get("nodes")
        if isinstance(nested_nodes, list):
            return nested_nodes
    return []
