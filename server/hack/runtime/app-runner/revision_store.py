from __future__ import annotations

import threading
from collections.abc import Mapping, Sequence
from pathlib import Path
from typing import Any

from graphon.dsl import DslImportPlan
from graphon.dsl import inspect as inspect_dsl

from engine_factory import merge_tool_configurations, plan_not_loadable
from frames import LoadedRevision, LoadFailureKind, WorkflowTemplateIdentity


class RevisionStore:
    def __init__(self) -> None:
        self._lock = threading.Lock()
        self._loaded: dict[str, LoadedRevision] = {}

    def load(self, revision_id: str, revision: LoadedRevision) -> None:
        with self._lock:
            self._loaded[revision_id] = revision

    def unload(self, revision_id: str) -> None:
        with self._lock:
            self._loaded.pop(revision_id, None)

    def get(self, revision_id: str) -> LoadedRevision | None:
        with self._lock:
            return self._loaded.get(revision_id)


class DslPlanError(Exception):
    def __init__(self, kind: LoadFailureKind, message: str) -> None:
        super().__init__(message)
        self.kind = kind


def plan_dsl(dsl_path: str) -> DslImportPlan:
    dsl_file = Path(dsl_path)
    if not dsl_path or not dsl_file.exists():
        raise DslPlanError(
            LoadFailureKind.RUNTIME_UNAVAILABLE,
            "dsl_path does not exist",
        )
    if not dsl_file.is_file():
        raise DslPlanError(
            LoadFailureKind.RUNTIME_UNAVAILABLE,
            "dsl_path must be a regular file",
        )
    try:
        dsl = dsl_file.read_text(encoding="utf-8")
    except OSError as error:
        raise DslPlanError(
            LoadFailureKind.RUNTIME_UNAVAILABLE,
            f"read DSL: {error}",
        ) from error
    try:
        plan = inspect_dsl(dsl)
    except Exception as error:
        raise DslPlanError(
            LoadFailureKind.REVISION_INVALID,
            f"invalid DSL: {error}",
        ) from error
    if plan_not_loadable(plan):
        raise DslPlanError(LoadFailureKind.REVISION_INVALID, "DSL cannot be loaded")
    merge_tool_configurations(plan.document.graph_config)
    return plan


def plan_workflow_templates(
    entries: Sequence[Mapping[str, Any]],
) -> dict[str, DslImportPlan]:
    templates: dict[str, DslImportPlan] = {}
    for entry in entries:
        template_id = str(entry.get("id", ""))
        if not template_id:
            raise DslPlanError(
                LoadFailureKind.INTERNAL,
                "workflow template is missing an id",
            )
        try:
            templates[template_id] = plan_dsl(str(entry.get("dsl_path", "")))
        except DslPlanError as error:
            raise DslPlanError(
                error.kind,
                f"workflow template {template_id}: {error}",
            ) from error
    return templates


def workflow_template_identities(
    entries: Sequence[Mapping[str, Any]],
) -> dict[str, WorkflowTemplateIdentity]:
    identities: dict[str, WorkflowTemplateIdentity] = {}
    for entry in entries:
        template_id = str(entry.get("id", ""))
        app_id = str(entry.get("source_app_id", ""))
        app_name = str(entry.get("source_app_name", ""))
        workflow_id = str(entry.get("source_workflow_id", ""))
        version = str(entry.get("source_version", ""))
        if not template_id or not app_id or not workflow_id or not version:
            raise DslPlanError(
                LoadFailureKind.REVISION_INVALID,
                f"workflow template {template_id or '<unknown>'} "
                "is missing telemetry identity",
            )
        identities[template_id] = WorkflowTemplateIdentity(
            app_id=app_id,
            app_name=app_name,
            workflow_id=workflow_id,
            version=version,
        )
    return identities


def bind_workflow_tool_bindings(
    entries: Sequence[Mapping[str, Any]],
    templates: Mapping[str, DslImportPlan],
) -> dict[tuple[str, str], str]:
    bindings: dict[tuple[str, str], str] = {}
    for entry in entries:
        caller = str(entry.get("caller_template_id", ""))
        tool_node_id = str(entry.get("tool_node_id", ""))
        callee = str(entry.get("callee_template_id", ""))
        if not tool_node_id:
            raise DslPlanError(
                LoadFailureKind.INTERNAL,
                "workflow tool binding is missing a tool node id",
            )
        named = [
            template_id
            for template_id in (caller, callee)
            if template_id and template_id not in templates
        ]
        if not callee or named:
            raise DslPlanError(
                LoadFailureKind.REVISION_INVALID,
                f"workflow tool binding {caller or 'root'}/{tool_node_id} "
                "names a template the bundle did not carry",
            )
        bindings[caller, tool_node_id] = callee
    return bindings
