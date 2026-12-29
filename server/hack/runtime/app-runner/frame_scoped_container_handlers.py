from __future__ import annotations

from datetime import UTC, datetime
from typing import cast

from graphon.graph.graph import Graph
from graphon.graph_engine.error_handler import ErrorHandler
from graphon.graph_engine.frames import (
    ExecutionFrame,
    FrameRegistry,
    RebindableNodeFactory,
)
from graphon.graph_engine.graph_state_manager import GraphStateManager
from graphon.graph_engine.graph_traversal import EdgeProcessor, SkipPropagator
from graphon.graph_engine.iteration_container_handler import IterationContainerHandler
from graphon.graph_engine.loop_container_handler import LoopContainerHandler
from graphon.nodes.container_effects import LoopFrameRequest
from graphon.runtime.container_state import (
    IterationFrameState,
    IterationRunState,
    LoopFrameState,
    LoopRunState,
)
from graphon.runtime.graph_runtime_state import GraphRuntimeState


def _materialize_child_frame(
    frame_registry: FrameRegistry,
    *,
    parent_frame: ExecutionFrame,
    frame_id: str,
    root_node_id: str,
    graph_runtime_state: GraphRuntimeState,
) -> ExecutionFrame:
    graph_config = parent_frame.graph.graph_config
    if graph_config is None:
        msg = f"parent frame {parent_frame.frame_id!r} has no graph config"
        raise RuntimeError(msg)
    node_factory = parent_frame.graph.node_factory
    if node_factory is None:
        msg = f"parent frame {parent_frame.frame_id!r} has no node factory"
        raise RuntimeError(msg)

    rebound_factory = cast(RebindableNodeFactory, node_factory).with_runtime_state(
        graph_runtime_state
    )
    graph = Graph.init(
        graph_config=graph_config,
        node_factory=rebound_factory,
        root_node_id=root_node_id,
    )
    graph_runtime_state.attach_graph(graph)
    state_manager = GraphStateManager(graph, graph_runtime_state, frame_id)
    edge_processor = EdgeProcessor(
        graph=graph,
        state_manager=state_manager,
        skip_propagator=SkipPropagator(
            graph=graph,
            state_manager=state_manager,
        ),
    )
    frame = ExecutionFrame(
        frame_id=frame_id,
        graph=graph,
        graph_runtime_state=graph_runtime_state,
        state_manager=state_manager,
        edge_processor=edge_processor,
        error_handler=ErrorHandler(graph, graph_runtime_state.graph_execution),
    )
    frame_registry.register(frame)
    return frame


class FrameScopedIterationContainerHandler(
    IterationContainerHandler  # ty: ignore[subclass-of-final-class]
):
    def _start_iteration_frame(
        self,
        *,
        parent_frame: ExecutionFrame,
        run_state: IterationRunState,
        index: int,
    ) -> None:
        variable_pool = parent_frame.graph_runtime_state.variable_pool.model_copy(
            deep=True
        )
        variable_pool.add([run_state.node_id, "index"], index)
        variable_pool.add([run_state.node_id, "item"], run_state.items[index])
        parent_state = parent_frame.graph_runtime_state
        child_runtime_state = GraphRuntimeState(
            variable_pool=variable_pool,
            start_at=parent_state.start_at,
            ready_queue=parent_state.ready_queue,
            deferred_ready_queue=parent_state.deferred_ready_queue,
            graph_execution=parent_state.graph_execution,
        )
        child_frame_id = f"{run_state.invocation_id}:iteration:{index}"
        child_frame = _materialize_child_frame(
            self._frame_registry,
            parent_frame=parent_frame,
            frame_id=child_frame_id,
            root_node_id=run_state.root_node_id,
            graph_runtime_state=child_runtime_state,
        )
        self._root_runtime_state().put_container_frame(
            IterationFrameState(
                frame_id=child_frame_id,
                parent_invocation_id=run_state.invocation_id,
                root_node_id=run_state.root_node_id,
                index=index,
                started_at=datetime.now(UTC).replace(tzinfo=None),
                runtime_data=child_frame.graph_runtime_state.snapshot_frame(
                    copy_variable_pool=False
                ),
            )
        )
        child_frame.state_manager.enqueue_node(run_state.root_node_id)


class FrameScopedLoopContainerHandler(
    LoopContainerHandler  # ty: ignore[subclass-of-final-class]
):
    def _start_loop_frame(
        self,
        *,
        parent_frame: ExecutionFrame,
        run_state: LoopRunState,
        request: LoopFrameRequest,
    ) -> None:
        for node_id in request.loop_node_ids:
            parent_frame.graph_runtime_state.variable_pool.remove([node_id])
        parent_state = parent_frame.graph_runtime_state
        child_runtime_state = GraphRuntimeState(
            variable_pool=parent_state.variable_pool,
            start_at=parent_state.start_at,
            ready_queue=parent_state.ready_queue,
            deferred_ready_queue=parent_state.deferred_ready_queue,
            graph_execution=parent_state.graph_execution,
        )
        child_frame_id = f"{run_state.invocation_id}:loop:{request.index}"
        child_frame = _materialize_child_frame(
            self._frame_registry,
            parent_frame=parent_frame,
            frame_id=child_frame_id,
            root_node_id=request.root_node_id,
            graph_runtime_state=child_runtime_state,
        )
        self._root_runtime_state().put_container_frame(
            LoopFrameState(
                frame_id=child_frame_id,
                parent_invocation_id=run_state.invocation_id,
                root_node_id=request.root_node_id,
                index=request.index,
                started_at=datetime.now(UTC).replace(tzinfo=None),
                runtime_data=child_frame.graph_runtime_state.snapshot_frame(
                    variable_pool_scope="parent"
                ),
            )
        )
        child_frame.state_manager.enqueue_node(request.root_node_id)
