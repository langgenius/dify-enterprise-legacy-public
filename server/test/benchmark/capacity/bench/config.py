"""Benchmark configuration.

The JSON file only describes the target; every test parameter is fixed so that
results from different environments are comparable. The file format is the
one ee-release already uses (benchmark-config.json); keys this benchmark does
not need, such as `run` or `scalingMatrix`, are ignored.
"""

from __future__ import annotations

import json
import os
from dataclasses import dataclass
from pathlib import Path
from typing import Any

# Request / stream timeout, part of what "SSE capacity" means.
TIMEOUT_SECONDS = 30
DEFAULT_QUESTION = " ".join(str(i) for i in range(1, 21))


@dataclass(frozen=True)
class WorkloadKind:
    executor: str  # "vus" (closed model) or "rate" (open model, requests/s)
    load_unit: str
    token_key: str  # key under "auth"
    max_load: int


WORKLOAD_KINDS = {
    "sse_stream": WorkloadKind("vus", "concurrent streams", "streamingWorkflowToken", 500),
    "empty_workflow": WorkloadKind("rate", "requests/s", "emptyWorkflowToken", 5000),
}


@dataclass(frozen=True)
class Workload:
    name: str
    kind: WorkloadKind
    token: str
    inputs: dict[str, Any]


@dataclass(frozen=True)
class Platform:
    namespace: str
    selector: str


@dataclass(frozen=True)
class Config:
    api_url: str
    insecure_skip_tls_verify: bool
    workloads: dict[str, Workload]
    platform: Platform | None


def _platform(raw: dict[str, Any]) -> Platform | None:
    if not raw:
        return None
    if not raw.get("selector"):
        raise ValueError("platform.selector is required, e.g. \"app=dify-api\"")
    return Platform(namespace=raw.get("namespace", "default"), selector=raw["selector"])


def load_config(path: Path) -> Config:
    raw = json.loads(path.read_text())
    target = raw.get("target") or {}
    if not target.get("apiUrl"):
        raise ValueError("target.apiUrl is required")

    auth = raw.get("auth") or {}
    question = (raw.get("inputs") or {}).get("workflowQuestion") or DEFAULT_QUESTION
    workloads: dict[str, Workload] = {}
    for name, kind in WORKLOAD_KINDS.items():
        # A workload runs when it has a token; BENCHMARK_TOKEN_<NAME> keeps it out of the file.
        # strip(): a Secret made with `echo` or `jq -r` ends in a newline, which no HTTP header accepts.
        token = (auth.get(kind.token_key) or os.environ.get(f"BENCHMARK_TOKEN_{name.upper()}", "")).strip()
        if token:
            inputs = {"question": question} if name == "sse_stream" else {}
            workloads[name] = Workload(name, kind, token, inputs)
    if not workloads:
        keys = ", ".join(f"auth.{k.token_key}" for k in WORKLOAD_KINDS.values())
        raise ValueError(f"no workload configured: set at least one of {keys}")

    return Config(
        api_url=target["apiUrl"].rstrip("/"),
        insecure_skip_tls_verify=bool(target.get("insecureSkipTLSVerify", False)),
        workloads=workloads,
        platform=_platform(raw.get("platform") or {}),
    )
