from __future__ import annotations

import json
from collections.abc import Generator, Mapping
from dataclasses import dataclass, field, is_dataclass, replace
from datetime import UTC, datetime
from typing import Any, Protocol, final, override
from uuid import uuid4

from graphon.dsl import DslImportPlan
from graphon.entities.graph_init_params import GraphInitParams
from graphon.enums import (
    BuiltinNodeTypes,
    NodeExecutionType,
    WorkflowNodeExecutionMetadataKey,
    WorkflowNodeExecutionStatus,
)
from graphon.file.models import File
from graphon.graph.graph import Graph, NodeFactory
from graphon.graph_engine.container_handlers import ContainerHandlerFactory
from graphon.graph_engine.error_handler import ErrorHandler
from graphon.graph_engine.frames import ExecutionFrame, FrameRegistry
from graphon.graph_engine.graph_state_manager import GraphStateManager
from graphon.graph_engine.graph_traversal import EdgeProcessor, SkipPropagator
from graphon.graph_engine.ready_queue import ROOT_FRAME_ID, ResumeTask
from graphon.graph_events.base import GraphNodeEventBase
from graphon.graph_events.node import NodeRunFailedEvent, NodeRunStartedEvent
from graphon.node_events.base import NodeEventBase
from graphon.node_events.node import StreamCompletedEvent
from graphon.nodes.base.node import Node
from graphon.nodes.container_effects import (
    ContainerAwaitRequest,
    ContainerExecutionResult,
    ContainerNodeRunResult,
    ContainerRunResult,
    ContainerValue,
    LoopFrameRequest,
    build_container_value,
)
from graphon.nodes.tool.entities import ToolInputType, ToolNodeData
from graphon.nodes.tool.exc import ToolNodeError, ToolParameterError
from graphon.nodes.tool.tool_node import ToolNode
from graphon.runtime.container_state import (
    ContainerFrameState,
    LoopFrameState,
    LoopRunState,
)
from graphon.runtime.graph_runtime_state import GraphRuntimeState
from graphon.runtime.variable_pool import VariablePool
from graphon.variables.segments import ArrayFileSegment
from graphon.variables.template_resolution import convert_template

from dify_run_protocol.values import encode_mapping, output_file_values
from frames import WorkflowTemplateIdentity
from graphon_adapter import build_variable_pool, select_root_node_id
from telemetry_context import TELEMETRY_CONTEXT_KEY, WorkflowTelemetryContext

# Mirrors dify's WORKFLOW_CALL_MAX_DEPTH default and the same bound the control
# plane applies when it freezes the dependency tree into an artifact.
MAX_WORKFLOW_CALL_DEPTH = 5

# The scope a call site carries when it belongs to the deployed workflow itself,
# as the control plane writes it into the artifact.
ROOT_TEMPLATE_ID = ""

SYSTEM_VARIABLE_NODE_ID = "sys"
RESERVED_TOOL_OUTPUTS = frozenset({"text", "json", "files"})
_TEMPLATE_TOOL_INPUT_TYPES = frozenset((ToolInputType.MIXED, ToolInputType.CONSTANT))


class WorkflowFrameRequest(LoopFrameRequest):
    """A workflow tool call, disguised as a loop round.

    Graphon's `ContainerAwaitRequest` is a closed union we cannot extend without
    forking it, so this subclasses one of its members instead. Three facts make
    the disguise hold, and each of them is checked by the tests in
    `tests/test_workflow_tool.py`:

    1. `ContainerAwaitTask.request` is a plain frozen dataclass field, so the
       object travels from the worker thread to the handler by reference --
       nothing revalidates it and nothing copies it into the declared type.
    2. The engine never dispatches on the exact type or on `kind`: it narrows
       with `isinstance` and `match`, both of which admit a subclass, and it
       picks the handler by the container node's `node_type`, which is ours.
    3. Resuming a container only ever carries a `ContainerExecutionResult`, so
       finishing a call needs no new union member either.

    The cost is the five inherited loop fields below, which carry safe filler,
    and the engine recording the call as a `LoopRunState`. That state is only
    read back by this handler and by snapshots the runner does not take, and the
    loop events belong to the loop handler, which never sees this request -- so
    the mislabelling stays inside the engine. Should upstream open the union,
    drop the filler, stop inheriting, and this class is the only thing to
    delete.
    """

    template_id: str
    call_depth: int
    telemetry_context: WorkflowTelemetryContext


@dataclass(frozen=True, slots=True)
class WorkflowToolTarget:
    template_id: str
    root_node_id: str
    required_inputs: frozenset[str]
    identity: WorkflowTemplateIdentity


class WorkflowTelemetrySink(Protocol):
    def emit(self, frame: dict[str, Any]) -> None: ...


@dataclass(frozen=True, slots=True)
class ActiveWorkflowTelemetry:
    context: WorkflowTelemetryContext
    started_at: datetime
    inputs: dict[str, Any]


@dataclass(slots=True)
class WorkflowTools:
    templates: Mapping[str, DslImportPlan]
    bindings: Mapping[tuple[str, str], str]
    template_identities: Mapping[str, WorkflowTemplateIdentity]
    # What each template's own published version configured for its environment
    # variables, frozen when the revision was built.
    environment_variables: Mapping[str, list[dict[str, Any]]] = field(
        default_factory=dict
    )
    # Node execution ids seen inside a called workflow. The outer stream drops
    # them so a call looks like the single tool invocation dify reports.
    inner_executions: set[str] = field(default_factory=set)
    telemetry_sink: WorkflowTelemetrySink | None = None
    active_telemetry: dict[str, ActiveWorkflowTelemetry] = field(default_factory=dict)

    def targets(self, template_id: str) -> dict[str, WorkflowToolTarget]:
        """The workflows one template's tool nodes may call, by node id."""
        targets: dict[str, WorkflowToolTarget] = {}
        for (caller, tool_node_id), callee in self.bindings.items():
            if caller != template_id:
                continue
            graph_config = self.graph_config(callee)
            targets[tool_node_id] = WorkflowToolTarget(
                template_id=callee,
                root_node_id=select_root_node_id(graph_config),
                required_inputs=_required_start_inputs(graph_config),
                identity=self.template_identities[callee],
            )
        return targets

    def graph_config(self, template_id: str) -> Mapping[str, Any]:
        graph_config = self.templates[template_id].document.graph_config
        if graph_config is None:
            msg = f"workflow template {template_id} has no executable graph"
            raise ValueError(msg)
        return graph_config

    def handler_factory(self) -> ContainerHandlerFactory:
        return lambda frame_registry: WorkflowToolHandler(self, frame_registry)

    def hides(self, event: object) -> bool:
        return (
            isinstance(event, GraphNodeEventBase) and event.id in self.inner_executions
        )


class WorkflowToolNode(Node[ToolNodeData]):
    node_type = BuiltinNodeTypes.TOOL
    execution_type = NodeExecutionType.CONTAINER

    def __init__(
        self,
        node_id: str,
        data: ToolNodeData,
        *,
        graph_init_params: GraphInitParams,
        graph_runtime_state: GraphRuntimeState,
        target: WorkflowToolTarget,
    ) -> None:
        super().__init__(
            node_id,
            data,
            graph_init_params=graph_init_params,
            graph_runtime_state=graph_runtime_state,
        )
        self._target = target

    @classmethod
    @override
    def version(cls) -> str:
        return ToolNode.version()

    @override
    def populate_start_event(self, event: NodeRunStartedEvent) -> None:
        event.provider_id = self.node_data.provider_id
        event.provider_type = self.node_data.provider_type

    @override
    def _run(self) -> Generator[NodeEventBase | ContainerAwaitRequest, None, None]:
        call_depth = self.workflow_call_depth + 1
        if call_depth > MAX_WORKFLOW_CALL_DEPTH:
            msg = f"Max workflow call depth {MAX_WORKFLOW_CALL_DEPTH} reached."
            raise ToolNodeError(msg)
        yield WorkflowFrameRequest(
            template_id=self._target.template_id,
            call_depth=call_depth,
            telemetry_context=self._child_telemetry_context(),
            inputs={
                key: build_container_value(value)
                for key, value in self._start_inputs().items()
            },
            root_node_id=self._target.root_node_id,
            outputs={},
            loop_count=1,
            loop_variable_selectors={},
            loop_node_ids=frozenset(),
            index=0,
        )

    def _child_telemetry_context(self) -> WorkflowTelemetryContext:
        parent = WorkflowTelemetryContext.from_run_context(
            self.graph_init_params.run_context
        )
        identity = self._target.identity
        return WorkflowTelemetryContext(
            trace_run_id=parent.trace_run_id,
            workflow_run_id=str(uuid4()),
            app_id=identity.app_id,
            app_name=identity.app_name,
            workspace_name=parent.workspace_name,
            workflow_id=identity.workflow_id,
            workflow_version=identity.version,
            parent_node_execution_id=self.execution_id,
            parent_workflow_run_id=parent.workflow_run_id,
            parent_app_id=parent.app_id,
        )

    @override
    def _resume_container_events(
        self,
        *,
        result: ContainerRunResult,
    ) -> Generator[NodeEventBase, None, None]:
        if not isinstance(result, ContainerExecutionResult):
            msg = f"Unsupported workflow tool result {type(result).__name__}"
            raise TypeError(msg)
        node_run_result = result.node_run_result.to_node_run_result()
        node_run_result.metadata = {
            WorkflowNodeExecutionMetadataKey.TOOL_INFO: {
                "provider_type": self.node_data.provider_type.value,
                "provider_id": self.node_data.provider_id,
                "plugin_unique_identifier": self.node_data.plugin_unique_identifier,
            },
            **node_run_result.metadata,
        }
        yield StreamCompletedEvent(node_run_result=node_run_result)

    def _start_inputs(self) -> dict[str, Any]:
        """Bind the node's tool parameters to the called workflow's start inputs,
        the way dify's WorkflowTool._transform_args does."""
        variable_pool = self.graph_runtime_state.variable_pool
        inputs: dict[str, Any] = {}
        for name, tool_input in self.node_data.tool_parameters.items():
            if tool_input.type == ToolInputType.VARIABLE:
                if not isinstance(tool_input.value, list):
                    msg = "Variable tool input value must be a list of strings."
                    raise ToolParameterError(msg)
                variable = variable_pool.get(tool_input.value)
                if variable is None:
                    if name in self._target.required_inputs:
                        msg = (
                            f"Required parameter {name!r} references missing "
                            f"variable {tool_input.value!r}."
                        )
                        raise ToolParameterError(msg)
                    continue
                value = variable.value
            elif tool_input.type in _TEMPLATE_TOOL_INPUT_TYPES:
                value = convert_template(variable_pool, str(tool_input.value)).text
            else:
                msg = f"Unknown tool input type '{tool_input.type}'"
                raise ToolParameterError(msg)
            if _holds_file(value):
                msg = (
                    f"Parameter {name!r} passes a file into a called workflow, "
                    "which app-runner does not support."
                )
                raise ToolNodeError(msg)
            inputs[name] = value
        return inputs


def _holds_file(value: object) -> bool:
    if isinstance(value, File):
        return True
    return isinstance(value, list) and any(isinstance(item, File) for item in value)


def _required_start_inputs(graph_config: Mapping[str, Any]) -> frozenset[str]:
    root_node_id = select_root_node_id(graph_config)
    for node in graph_config.get("nodes", []):
        if not isinstance(node, Mapping) or node.get("id") != root_node_id:
            continue
        data = node.get("data")
        if not isinstance(data, Mapping) or data.get("type") != BuiltinNodeTypes.START:
            msg = f"workflow root node {root_node_id!r} is not a start node"
            raise ValueError(msg)
        variables = data.get("variables", [])
        if not isinstance(variables, list):
            msg = f"workflow start node {root_node_id!r} has invalid variables"
            raise ValueError(msg)
        return frozenset(
            str(variable["variable"])
            for variable in variables
            if isinstance(variable, Mapping) and variable.get("required") is True
        )
    msg = f"workflow root node {root_node_id!r} does not exist"
    raise ValueError(msg)


@final
class WorkflowToolHandler:
    node_type = BuiltinNodeTypes.TOOL

    def __init__(self, tools: WorkflowTools, frame_registry: FrameRegistry) -> None:
        self._tools = tools
        self._frame_registry = frame_registry

    def restore_frame(self, frame_state: ContainerFrameState) -> None:
        _ = frame_state
        msg = "app-runner does not resume a workflow tool call"
        raise NotImplementedError(msg)

    def start_await(
        self,
        *,
        invocation_id: str,
        request: ContainerAwaitRequest,
    ) -> None:
        if not isinstance(request, WorkflowFrameRequest):
            msg = f"workflow tool handler cannot handle {type(request).__name__}"
            raise TypeError(msg)
        run_state = self._run_state(invocation_id)
        parent_frame = self._frame_registry.get(run_state.frame_id)
        plan = self._tools.templates[request.template_id]
        graph_config = self._tools.graph_config(request.template_id)

        parent_state = parent_frame.graph_runtime_state
        child_state = GraphRuntimeState(
            variable_pool=self._child_variable_pool(plan, request, parent_state),
            start_at=parent_state.start_at,
            ready_queue=parent_state.ready_queue,
            deferred_ready_queue=parent_state.deferred_ready_queue,
            graph_execution=parent_state.graph_execution,
        )
        frame_id = f"{invocation_id}:workflow"
        graph = Graph.init(
            graph_config=graph_config,
            node_factory=self._child_node_factory(
                parent_frame=parent_frame,
                caller_node_id=run_state.node_id,
                plan=plan,
                request=request,
                child_state=child_state,
            ),
            root_node_id=request.root_node_id,
        )
        child_state.attach_graph(graph)
        state_manager = GraphStateManager(graph, child_state, frame_id)
        edge_processor = EdgeProcessor(
            graph=graph,
            state_manager=state_manager,
            skip_propagator=SkipPropagator(graph=graph, state_manager=state_manager),
        )
        self._frame_registry.register(
            ExecutionFrame(
                frame_id=frame_id,
                graph=graph,
                graph_runtime_state=child_state,
                state_manager=state_manager,
                edge_processor=edge_processor,
                error_handler=ErrorHandler(graph, child_state.graph_execution),
            ),
        )
        self._tools.active_telemetry[frame_id] = ActiveWorkflowTelemetry(
            context=request.telemetry_context,
            started_at=run_state.started_at.replace(tzinfo=UTC),
            inputs=_effective_child_inputs(child_state.variable_pool, request),
        )
        self._root_runtime_state().put_container_frame(
            LoopFrameState(
                frame_id=frame_id,
                parent_invocation_id=invocation_id,
                root_node_id=request.root_node_id,
                index=0,
                started_at=datetime.now(UTC).replace(tzinfo=None),
                runtime_data=child_state.snapshot_frame(copy_variable_pool=False),
            ),
        )
        state_manager.enqueue_node(request.root_node_id)

    def prepare_frame_event(
        self,
        *,
        frame: ExecutionFrame,
        event: GraphNodeEventBase,
    ) -> None:
        _ = frame
        self._tools.inner_executions.add(event.id)

    def should_collect(self, *, event: GraphNodeEventBase) -> bool:
        # Collected, because collection is also what charges a node against the
        # run's step and time budget. The outer stream is where a called
        # workflow's events stop; see `WorkflowTools.hides`.
        _ = event
        return True

    def record_frame_failure(
        self,
        *,
        frame: ExecutionFrame,
        event: NodeRunFailedEvent,
    ) -> None:
        frame_state = self._frame_state(frame.frame_id)
        error = f"{event.node_id}: {event.error}" if event.error else event.node_id
        self._root_runtime_state().put_container_frame(
            frame_state.model_copy(update={"errors": (*frame_state.errors, error)}),
        )

    def complete_frame(self, frame: ExecutionFrame) -> None:
        if not frame.state_manager.is_execution_complete():
            return
        root_runtime_state = self._root_runtime_state()
        frame_state = self._frame_state(frame.frame_id)
        run_state = self._run_state(frame_state.parent_invocation_id)
        parent_frame = self._frame_registry.get(run_state.frame_id)
        try:
            result = self._call_result(frame=frame, errors=frame_state.errors)
            self._emit_workflow_telemetry(
                frame=frame,
                errors=frame_state.errors,
                result=result,
            )
        finally:
            self._tools.active_telemetry.pop(frame.frame_id, None)
            root_runtime_state.pop_container_frame(frame.frame_id)
            self._frame_registry.remove(frame.frame_id)
        parent_frame.graph_runtime_state.enqueue_ready_task(
            ResumeTask(invocation_id=run_state.invocation_id, result=result),
        )

    def _emit_workflow_telemetry(
        self,
        *,
        frame: ExecutionFrame,
        errors: tuple[str, ...],
        result: ContainerExecutionResult,
    ) -> None:
        sink = self._tools.telemetry_sink
        if sink is None:
            return
        active = self._tools.active_telemetry[frame.frame_id]
        finished_at = datetime.now(UTC)
        usage = result.node_run_result.llm_usage
        sink.emit(
            {
                "type": "workflow_telemetry",
                **active.context.as_frame_fields(),
                "status": "failed" if errors else "succeeded",
                "failed": bool(errors),
                "error": errors[0] if errors else None,
                "start_ns": int(active.started_at.timestamp() * 1_000_000_000),
                "end_ns": int(finished_at.timestamp() * 1_000_000_000),
                "total_steps": frame.graph_runtime_state.node_run_steps,
                "prompt_tokens": usage.prompt_tokens,
                "completion_tokens": usage.completion_tokens,
                "total_tokens": usage.total_tokens,
                "inputs": active.inputs,
                "outputs": dict(frame.graph_runtime_state.outputs),
            }
        )

    def _call_result(
        self,
        *,
        frame: ExecutionFrame,
        errors: tuple[str, ...],
    ) -> ContainerExecutionResult:
        child_state = frame.graph_runtime_state
        usage = child_state.llm_usage
        metadata: dict[WorkflowNodeExecutionMetadataKey, Any] = {}
        if usage.total_tokens > 0:
            metadata[WorkflowNodeExecutionMetadataKey.TOTAL_TOKENS] = usage.total_tokens
            metadata[WorkflowNodeExecutionMetadataKey.TOTAL_PRICE] = usage.total_price
            metadata[WorkflowNodeExecutionMetadataKey.CURRENCY] = usage.currency
        return ContainerExecutionResult(
            metadata={},
            steps=child_state.node_run_steps,
            node_run_result=ContainerNodeRunResult(
                status=WorkflowNodeExecutionStatus.FAILED
                if errors
                else WorkflowNodeExecutionStatus.SUCCEEDED,
                error=errors[0] if errors else "",
                metadata=metadata,
                outputs={} if errors else _tool_outputs(child_state.outputs),
                llm_usage=usage,
            ),
        )

    def _child_variable_pool(
        self,
        plan: DslImportPlan,
        request: WorkflowFrameRequest,
        parent_state: GraphRuntimeState,
    ) -> VariablePool:
        from engine_factory import build_env_variable

        pool = build_variable_pool(
            runtime_variables=plan.document.runtime_variables,
            root_node_id=request.root_node_id,
            run_context={},
            start_inputs={},
        )
        namespaces = parent_state.variable_pool.variable_dictionary
        for name, variable in namespaces.get(SYSTEM_VARIABLE_NODE_ID, {}).items():
            if name in {"app_id", "workflow_id", "workflow_run_id"}:
                continue
            pool.add(variable.selector, variable)
        pool.add((SYSTEM_VARIABLE_NODE_ID, "app_id"), request.telemetry_context.app_id)
        pool.add(
            (SYSTEM_VARIABLE_NODE_ID, "workflow_id"),
            request.telemetry_context.workflow_id,
        )
        pool.add(
            (SYSTEM_VARIABLE_NODE_ID, "workflow_run_id"),
            request.telemetry_context.workflow_run_id,
        )
        pool.add((SYSTEM_VARIABLE_NODE_ID, "files"), [])
        # A called workflow reads the values its own published version was
        # configured with, exactly as dify runs it: the caller's environment is
        # a different workflow's, even where the two share a name.
        for entry in self._tools.environment_variables.get(request.template_id, []):
            variable = build_env_variable(entry)
            pool.add(variable.selector, variable)
        for key, value in request.inputs.items():
            pool.add((request.root_node_id, key), value.to_object())
        return pool

    def _child_node_factory(
        self,
        *,
        parent_frame: ExecutionFrame,
        caller_node_id: str,
        plan: DslImportPlan,
        request: WorkflowFrameRequest,
        child_state: GraphRuntimeState,
    ) -> NodeFactory:
        from engine_factory import merge_llm_environment_dependencies

        caller_factory = parent_frame.graph.node_factory
        caller_node = parent_frame.graph.nodes[caller_node_id]
        if not is_dataclass(caller_factory) or isinstance(caller_factory, type):
            msg = "the calling frame carries no rebindable node factory"
            raise RuntimeError(msg)
        parent_run_context = caller_node.graph_init_params.run_context
        child_run_context = {
            **parent_run_context,
            "app_id": request.telemetry_context.app_id,
            "workflow_id": request.telemetry_context.workflow_id,
            "workflow_run_id": request.telemetry_context.workflow_run_id,
            TELEMETRY_CONTEXT_KEY: request.telemetry_context.as_run_context_value(),
            "_dify": {
                **parent_run_context["_dify"],
                "app_id": request.telemetry_context.app_id,
            },
        }
        return replace(
            caller_factory,
            graph_config=plan.document.graph_config,
            graph_init_params=caller_node.graph_init_params.model_copy(
                update={
                    "graph_config": plan.document.graph_config,
                    "call_depth": request.call_depth,
                    "run_context": child_run_context,
                },
            ),
            graph_runtime_state=child_state,
            dependencies=merge_llm_environment_dependencies(
                list(plan.dependencies),
                self._tools.environment_variables.get(request.template_id, []),
            ),
            # A called workflow is a workflow app: it has no conversation, so no
            # node in it can be answering with memory.
            memory=None,
            workflow_tool_targets=self._tools.targets(request.template_id),
        )

    def _frame_state(self, frame_id: str) -> LoopFrameState:
        frame_state = self._root_runtime_state().get_container_frame(frame_id)
        if not isinstance(frame_state, LoopFrameState):
            msg = f"workflow tool handler cannot own a {frame_state.kind} frame"
            raise TypeError(msg)
        return frame_state

    def _run_state(self, invocation_id: str) -> LoopRunState:
        run_state = self._root_runtime_state().get_container_run(invocation_id)
        if not isinstance(run_state, LoopRunState):
            msg = f"workflow tool handler cannot own a {run_state.kind} call"
            raise TypeError(msg)
        return run_state

    def _root_runtime_state(self) -> GraphRuntimeState:
        return self._frame_registry.get(ROOT_FRAME_ID).graph_runtime_state


def _tool_outputs(outputs: Mapping[str, Any]) -> dict[str, ContainerValue]:
    """The three reserved tool keys dify's WorkflowTool yields, plus the called
    workflow's own end outputs as variables."""
    raw = dict(outputs)
    encoded = encode_mapping(raw)
    node_outputs: dict[str, Any] = {
        "text": json.dumps(encoded, ensure_ascii=False),
        "files": ArrayFileSegment(value=output_file_values(raw)),
        "json": [encoded],
        **{
            key: value for key, value in raw.items() if key not in RESERVED_TOOL_OUTPUTS
        },
    }
    return {key: build_container_value(value) for key, value in node_outputs.items()}


def _effective_child_inputs(
    variable_pool: VariablePool,
    request: WorkflowFrameRequest,
) -> dict[str, Any]:
    inputs = {key: value.to_object() for key, value in request.inputs.items()}
    system_variables = variable_pool.variable_dictionary[SYSTEM_VARIABLE_NODE_ID]
    for name, variable in system_variables.items():
        inputs[f"sys.{name}"] = variable.value
    return inputs
