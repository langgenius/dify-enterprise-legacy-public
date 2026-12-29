"""Metrics for the release report: manifest.json, rendered by templates/report.md.j2
here and by ee-release's generate_benchmark_report.py for the release page.

TTFE comes from the uncontended load-1 search step; throughput and connection
counts come from the soak's hold window, sampled every poll.
"""

from __future__ import annotations

import os

BUCKET_SECONDS = 10


def rate_stats(samples: list[tuple[float, float]], bucket_seconds: float = BUCKET_SECONDS) -> dict:
    """Average, max and min rate of a cumulative counter sampled as (time, total).

    Max and min come from consecutive buckets of at least `bucket_seconds`.
    """
    if len(samples) < 2 or samples[-1][0] <= samples[0][0]:
        return {"avg": None, "max": None, "min": None}
    rates = []
    start_t, start_v = samples[0]
    for t, v in samples[1:]:
        if t - start_t >= bucket_seconds:
            rates.append((v - start_v) / (t - start_t))
            start_t, start_v = t, v
    (t0, v0), (t1, v1) = samples[0], samples[-1]
    return {"avg": (v1 - v0) / (t1 - t0), "max": max(rates, default=None), "min": min(rates, default=None)}


def connection_stats(samples: list[tuple[float, float]]) -> dict:
    """Max and time-weighted average of active streams sampled as (time, active)."""
    if not samples:
        return {"max": None, "avg": None}
    span = samples[-1][0] - samples[0][0]
    if span <= 0:
        return {"max": samples[0][1], "avg": samples[0][1]}
    weighted = sum(a * (t_next - t) for (t, a), (t_next, _) in zip(samples, samples[1:]))
    return {"max": max(a for _, a in samples), "avg": weighted / span}


def _put(metrics: dict, key: str, values: dict) -> None:
    # The template rounds every value, so a group with a gap is left out entirely.
    if all(v is not None for v in values.values()):
        metrics[key] = {k: round(v, 2) for k, v in values.items()}


def manifest(result: dict) -> dict:
    """The metrics ee-release's generate_benchmark_report.py reads, in its field names."""
    workloads = {w["workload"]: w for w in result["workloads"]}
    metrics: dict[str, dict] = {}
    sse = workloads.get("sse_stream")
    if sse:
        baseline = next((s for s in sse["steps"] if s["load"] == 1 and s["passed"] and s["ttfe_ms"]), None)
        if baseline:
            t = baseline["ttfe_ms"]
            _put(metrics, "ttfe", {"avg": t.get("avg"), "min": t.get("min"), "max": t.get("max"),
                                   "p50": t.get("med"), "p90": t.get("p(90)"), "p95": t.get("p(95)")})
        if sse["soak"]:
            _put(metrics, "events_per_s", sse["soak"]["eventsPerSecond"])
            conns = sse["soak"]["connections"]
            # A count of streams; the template prints it as is.
            _put(metrics, "connections", {**conns, "max": None if conns["max"] is None else int(conns["max"])})
    empty = workloads.get("empty_workflow")
    if empty and empty["soak"]:
        qps = empty["soak"]["okPerSecond"]
        _put(metrics, "empty_workflow", {
            "qps_max": qps["max"], "qps_avg": qps["avg"], "duration_avg": empty["soak"]["latencyMs"].get("avg"),
        })
    return {
        # Header fields of the report template; the release pipeline passes VERSION and BENCHMARK_IMAGE.
        "version": os.environ.get("VERSION", ""),
        "image": os.environ.get("BENCHMARK_IMAGE", ""),
        "timestamp": result["environment"]["startedAt"],
        "workloads": {name: w["status"] for name, w in workloads.items()},
        "metrics": metrics,
    }
