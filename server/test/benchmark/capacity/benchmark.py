#!/usr/bin/env python3
"""Dify capacity benchmark.

  python3 benchmark.py run --config config.json [--workloads sse_stream ...]
  python3 benchmark.py report --outputs outputs
"""

from __future__ import annotations

import argparse
import json
import resource
import signal
import sys
from datetime import datetime, timezone
from pathlib import Path

from bench.config import TIMEOUT_SECONDS, load_config
from bench.k6run import available_cpus
from bench.metrics import manifest
from bench.report import render_capacity, render_release
from bench.search import WorkloadRunner
from bench.target import fingerprint


def _raise_nofile_limit() -> None:
    # Every SSE stream holds a socket; k6 inherits this limit.
    soft, hard = resource.getrlimit(resource.RLIMIT_NOFILE)
    if hard == resource.RLIM_INFINITY or hard > soft:
        resource.setrlimit(resource.RLIMIT_NOFILE, (hard if hard != resource.RLIM_INFINITY else 1 << 20, hard))


def run(args: argparse.Namespace) -> int:
    config = load_config(args.config)
    selected = args.workloads or list(config.workloads)
    unknown = [w for w in selected if w not in config.workloads]
    if unknown:
        print(f"ERROR: workloads not configured: {', '.join(unknown)}")
        return 2
    _raise_nofile_limit()
    args.outputs.mkdir(parents=True, exist_ok=True)

    fp = fingerprint(config.platform)
    result = {
        "schemaVersion": 4,
        "environment": {
            "apiUrl": config.api_url,
            "timeoutSeconds": TIMEOUT_SECONDS,
            "platform": "kubernetes" + (f" ({fp.describe()})" if fp else "") if config.platform else "none",
            "generatorCpus": available_cpus(),
            "startedAt": datetime.now(timezone.utc).isoformat(timespec="seconds"),
        },
        "workloads": [],
    }
    result_path = args.outputs / "result.json"
    for name in selected:
        runner = WorkloadRunner(config=config, workload=config.workloads[name], k6_bin=args.k6_bin, out_dir=args.outputs / name)
        result["workloads"].append(runner.run())
        # Written after every workload so an interrupted suite still leaves a report.
        result_path.write_text(json.dumps(result, indent=2))
        write_reports(args.outputs, result)

    print(f"Report written: {args.outputs / 'report.md'}")
    return 0 if all(w["status"] == "stable" for w in result["workloads"]) else 1


def write_reports(outputs: Path, result: dict) -> None:
    data = manifest(result)
    (outputs / "manifest.json").write_text(json.dumps(data, indent=2))
    (outputs / "report.md").write_text(render_release(data))
    (outputs / "capacity.md").write_text(render_capacity(result))


def report(args: argparse.Namespace) -> int:
    result = json.loads((args.outputs / "result.json").read_text())
    write_reports(args.outputs, result)
    print(f"Report written: {args.outputs / 'report.md'}")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description="Dify capacity benchmark")
    sub = parser.add_subparsers(dest="command", required=True)
    run_p = sub.add_parser("run", help="search capacity, soak, and write the report")
    run_p.add_argument("--config", type=Path, default=Path("config.json"))
    run_p.add_argument("--outputs", type=Path, default=Path("outputs"))
    run_p.add_argument("--k6-bin", default="k6")
    run_p.add_argument("--workloads", nargs="*", help="subset of configured workloads (default: all)")
    report_p = sub.add_parser("report", help="re-render the reports and manifest.json from result.json")
    report_p.add_argument("--outputs", type=Path, default=Path("outputs"))
    args = parser.parse_args()
    # Turn SIGTERM (docker stop, Job deletion) into SystemExit so k6 is stopped on the way out.
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(143))
    try:
        return run(args) if args.command == "run" else report(args)
    except (OSError, ValueError, RuntimeError) as err:
        print(f"ERROR: {err}")
        return 2


if __name__ == "__main__":
    sys.exit(main())
