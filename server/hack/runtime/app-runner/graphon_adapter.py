from __future__ import annotations

from collections.abc import Mapping
from typing import Any

from graphon.dsl.entities import DslRuntimeVariables
from graphon.dsl.importer import (
    _build_variable_pool,
    _parse_credentials,
    _select_root_node_id,
    _unsupported_node_reasons,
)
from graphon.runtime.variable_pool import VariablePool


def select_root_node_id(graph_config: Mapping[str, Any]) -> str:
    return _select_root_node_id(graph_config)


def parse_credentials(credentials: dict[str, Any]) -> Any:
    return _parse_credentials(credentials)


def unsupported_node_reasons(graph_config: Mapping[str, Any]) -> list[str]:
    return _unsupported_node_reasons(graph_config)


def build_variable_pool(
    *,
    runtime_variables: DslRuntimeVariables,
    root_node_id: str,
    run_context: dict[str, Any],
    start_inputs: dict[str, Any],
) -> VariablePool:
    return _build_variable_pool(
        runtime_variables=runtime_variables,
        root_node_id=root_node_id,
        run_context=run_context,
        start_inputs=start_inputs,
    )
