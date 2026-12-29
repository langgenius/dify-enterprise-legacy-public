"""Markdown reports: report.md from the release template, capacity.md from result.json."""

from __future__ import annotations

from pathlib import Path

TEMPLATES = Path(__file__).resolve().parent.parent / "templates"


def render_release(manifest: dict) -> str:
    """report.md: the same template the benchmark image has always rendered for customers."""
    from jinja2 import Environment, FileSystemLoader  # only the container needs jinja2

    return Environment(loader=FileSystemLoader(str(TEMPLATES))).get_template("report.md.j2").render(**manifest)


def _num(value, fmt: str = "{:.0f}") -> str:
    return "-" if value is None else fmt.format(value)


def _pct(value) -> str:
    return "-" if value is None else f"{value:.2%}"


def knee_load(steps: list[dict]) -> int | None:
    """First load where throughput grew less than half as fast as the load did."""
    # Fine-search steps are too close together for their throughput difference to mean anything.
    passed = sorted((s for s in steps if s["passed"] and s["ok"] and s["run"].startswith("search")),
                    key=lambda s: s["load"])
    for prev, cur in zip(passed, passed[1:]):
        if cur["load"] == prev["load"]:
            continue  # the same load re-run after a disruption
        load_growth = cur["load"] / prev["load"] - 1
        throughput_growth = cur["throughput"] / prev["throughput"] - 1 if prev["throughput"] else 0
        if throughput_growth < 0.5 * load_growth:
            return cur["load"]
    return None


def _workload(r: dict) -> list[str]:
    cap = r["capacity"]
    unit = r["loadUnit"]
    lines = [f"## {r['workload']}", "", f"**Status:** {r['status']}", ""]
    if cap["load"] is not None:
        prefix = "≥ " if cap["atLeast"] else ""
        lines.append(f"- **Capacity:** {prefix}{cap['load']} {unit}")
    lines.append(f"- **First failing load:** {_num(cap['firstFailLoad'])}")
    if cap["firstCrashLoad"] is not None:
        lines.append(f"- **First crash load:** {cap['firstCrashLoad']}")
    knee = knee_load(r["steps"])
    if knee is not None:
        lines.append(f"- **Throughput knee:** {knee} {unit} (throughput stops scaling with load)")
    baseline = next((s for s in r["steps"] if s["load"] == 1 and s["passed"]), None)
    if baseline and baseline["ttfe_p95_ms"] is not None:
        lines.append(f"- **Baseline TTFE p95 (load 1):** {baseline['ttfe_p95_ms']:.0f} ms")
    lines.append("")

    soak = r.get("soak")
    if soak:
        step = soak["step"] or {}
        lines += [
            f"### Soak at {soak['load']} {unit} for {soak['durationSeconds']}s: {'passed' if soak['passed'] else 'FAILED'}",
            "",
            "| Metric | Value |",
            "|---|---|",
            f"| Requests ok / failed | {step.get('ok', 0)} / {step.get('failed', 0)} |",
            f"| Error rate | {_pct(step.get('error_rate'))} |",
            f"| Throughput (ok/s) | {_num(step.get('throughput'), '{:.2f}')} |",
        ]
        events, conns = soak["eventsPerSecond"], soak["connections"]
        if events["avg"]:
            lines.append(f"| SSE events/s avg / min / max | {_num(events['avg'], '{:.1f}')} / "
                         f"{_num(events['min'], '{:.1f}')} / {_num(events['max'], '{:.1f}')} |")
        if conns["max"]:
            lines.append(f"| Open streams avg / max | {conns['avg']:.1f} / {conns['max']:.0f} |")
        if step.get("attainment") is not None:
            lines.append(f"| Target attainment | {step['attainment']:.2f} |")
        for label, values in (("TTFE", soak.get("ttfeMs")), ("Latency", soak.get("latencyMs"))):
            if values:
                lines.append(f"| {label} p50 / p95 / p99 (ms) | {_num(values['med'])} / {_num(values['p(95)'])} / {_num(values['p(99)'])} |")
        if soak["failKinds"]:
            lines.append("| Failures by kind | " + ", ".join(f"{k}={v}" for k, v in soak["failKinds"].items()) + " |")
        if soak["interrupted"]:
            lines.append(f"| Interrupted at shutdown | {soak['interrupted']} |")
        lines.append("")

    if r["steps"]:
        lines += [
            "### Steps",
            "",
            "| Run | Load | Hold (s) | Ok | Failed | Error rate | Attainment | Ok/s | TTFE p95 (ms) | Latency p95 (ms) | Result |",
            "|---|---|---|---|---|---|---|---|---|---|---|",
        ]
        for s in r["steps"]:
            result = "pass" if s["passed"] else "fail: " + "; ".join(s["reasons"])
            lines.append(
                f"| {s['run']} | {s['load']} | {s['hold_seconds']} | {s['ok']} | {s['failed']} | {_pct(s['error_rate'])} | "
                f"{_num(s['attainment'], '{:.2f}')} | {s['throughput']:.2f} | {_num(s['ttfe_p95_ms'])} | "
                f"{_num(s['latency_p95_ms'])} | {result} |"
            )
        lines.append("")

    if r["disruptions"]:
        lines += ["### Disruptions", ""]
        for d in r["disruptions"]:
            kinds = ", ".join(f"{k}={v}" for k, v in d["failKinds"].items()) or "-"
            lines.append(f"- {d['run']} at load {d['load']}: **{d['kind']}** (failures: {kinds})")
        lines.append("")

    slow = [b for b in r["barriers"] if b["waitedSeconds"] > 60 or not b["ready"]]
    if slow:
        lines += ["### Recovery waits", ""]
        for b in slow:
            state = "ready" if b["ready"] else f"NOT ready ({b['lastError']})"
            lines.append(f"- {b['label']}: {state} after {b['waitedSeconds']:.0f}s")
        lines.append("")

    if r["notes"]:
        lines += ["### Notes", "", *(f"- {n}" for n in r["notes"]), ""]
    return lines


def render_capacity(result: dict) -> str:
    env = result["environment"]
    lines = [
        "# Dify Capacity Benchmark Report",
        "",
        f"- **Target:** {env['apiUrl']}",
        "- **Gates:** a step fails at ≥ 3 failed requests and ≥ 5% errors, or TTFE p95 > 5 s; the soak passes below 1%"
        f", request timeout {env['timeoutSeconds']}s",
        f"- **Platform:** {env['platform']}",
        f"- **Load generator:** {env['generatorCpus']:g} CPUs",
        f"- **Started:** {env['startedAt']}",
        "",
        "Capacity is the highest load step that met every gate. The soak re-runs a",
        "fraction of it for longer to confirm the result is sustainable.",
        "",
    ]
    for workload in result["workloads"]:
        lines += _workload(workload)
    return "\n".join(lines)
