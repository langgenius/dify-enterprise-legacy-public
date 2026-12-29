from __future__ import annotations

from collections.abc import Mapping
from dataclasses import dataclass
from typing import Any

TELEMETRY_CONTEXT_KEY = "_workflow_telemetry"


@dataclass(frozen=True, slots=True)
class WorkflowTelemetryContext:
    trace_run_id: str
    workflow_run_id: str
    app_id: str
    app_name: str
    workspace_name: str
    workflow_id: str
    workflow_version: str
    parent_node_execution_id: str
    parent_workflow_run_id: str
    parent_app_id: str

    @classmethod
    def from_run_context(
        cls, run_context: Mapping[str, Any]
    ) -> WorkflowTelemetryContext:
        raw = run_context.get(TELEMETRY_CONTEXT_KEY)
        if not isinstance(raw, dict):
            raise ValueError("workflow telemetry context is required")
        context = cls(
            trace_run_id=str(raw.get("trace_run_id", "")),
            workflow_run_id=str(raw.get("workflow_run_id", "")),
            app_id=str(raw.get("app_id", "")),
            app_name=str(raw.get("app_name", "")),
            workspace_name=str(raw.get("workspace_name", "")),
            workflow_id=str(raw.get("workflow_id", "")),
            workflow_version=str(raw.get("workflow_version", "")),
            parent_node_execution_id=str(raw.get("parent_node_execution_id", "")),
            parent_workflow_run_id=str(raw.get("parent_workflow_run_id", "")),
            parent_app_id=str(raw.get("parent_app_id", "")),
        )
        if not all(
            (
                context.trace_run_id,
                context.workflow_run_id,
                context.app_id,
                context.workflow_id,
                context.workflow_version,
            )
        ):
            raise ValueError("workflow telemetry context is incomplete")
        return context

    def as_run_context_value(self) -> dict[str, str]:
        return {
            "trace_run_id": self.trace_run_id,
            "workflow_run_id": self.workflow_run_id,
            "app_id": self.app_id,
            "app_name": self.app_name,
            "workspace_name": self.workspace_name,
            "workflow_id": self.workflow_id,
            "workflow_version": self.workflow_version,
            "parent_node_execution_id": self.parent_node_execution_id,
            "parent_workflow_run_id": self.parent_workflow_run_id,
            "parent_app_id": self.parent_app_id,
        }

    def as_frame_fields(self) -> dict[str, str]:
        return self.as_run_context_value()
