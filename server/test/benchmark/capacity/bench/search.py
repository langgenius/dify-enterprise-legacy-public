"""Capacity search: load staircases in single k6 processes, then a verifying soak."""

from __future__ import annotations

import json
import math
import time
from dataclasses import asdict, dataclass, field
from pathlib import Path

from .config import TIMEOUT_SECONDS, Config, Workload
from .k6run import K6Run, ProcStats, Snapshot, available_cpus
from .metrics import connection_stats, rate_stats
from .target import Fingerprint, classify_disruption, concurrency_check, fingerprint, wait_ready

# Fixed schedule: 1, 2, 3, 5, 8, 12, 18, 27, ... until a step fails, then
# FINE_FACTOR steps between the last pass and the first fail.
LOAD_FACTOR = 1.5
FINE_FACTOR = 1.1
RAMP_SECONDS = 5
HOLD_SECONDS = 30
# A closed-model step is held longer (up to 5x) until it can collect this many requests.
MIN_SAMPLES = 20
SOAK_SECONDS = 300
SOAK_SAFETY = 0.85
ATTAINMENT = 0.95
POLL_SECONDS = 2
# A poll interval in which conn errors / 502-504 make up this share of finished
# requests means the target went away rather than slowed down.
CRASH_MIN_FAILURES = 3
CRASH_FAILURE_SHARE = 0.2
GENERATOR_CPU_SHARE = 0.9
GENERATOR_FD_SHARE = 0.9
MAX_DISRUPTIONS = 2
SOAK_RETRY_BACKOFF = 0.85
TREND_STATS = ("avg", "min", "med", "max", "p(90)", "p(95)", "p(99)")
FAIL_KINDS = ("conn", "timeout", "gateway", "rate_limited", "http_4xx", "http_5xx", "workflow_failed", "incomplete", "other")


@dataclass(frozen=True)
class Gate:
    error_rate: float  # fail at or above this share of failed requests ...
    min_failures: int  # ... once at least this many requests failed
    ttfe_p95_ms: float | None = None  # fail when the first event takes longer than this


# One failure in a small step is noise, not a capacity limit. Past the TTFE
# limit the target only queues extra streams, so they do not count as capacity.
STEP_GATE = Gate(error_rate=0.05, min_failures=3, ttfe_p95_ms=5000)
SOAK_GATE = Gate(error_rate=0.01, min_failures=1)


@dataclass(frozen=True)
class Step:
    load: int
    ramp: int
    hold: int


@dataclass
class StepResult:
    run: str
    index: int
    load: int
    hold_seconds: int
    started: int
    ok: int
    failed: int
    error_rate: float | None
    attainment: float | None
    throughput: float  # successful requests issued per second of hold
    events_per_s: float | None
    ttfe_p95_ms: float | None
    ttfe_ms: dict[str, float] | None  # k6 trend stats; the load-1 step is the release-report baseline
    latency_p95_ms: float | None
    passed: bool
    reasons: list[str]


@dataclass(frozen=True)
class Sample:
    at: float  # monotonic seconds
    events: float  # cumulative non-ping SSE events
    ok: float  # cumulative successful requests
    active: float  # open SSE streams


@dataclass
class RunOutcome:
    run: str
    steps: list[StepResult]
    stop: str  # completed | saturated | disruption | generator_limited
    stop_load: int | None
    fingerprint_before: Fingerprint | None
    summary: dict[str, dict[str, float]]
    fail_kinds: dict[str, int] = field(default_factory=dict)
    interrupted: int = 0
    hold_samples: dict[int, list[Sample]] = field(default_factory=dict)


def geometric_loads(start: int, factor: float, limit: int) -> list[int]:
    """Strictly increasing loads start, start*factor, ... capped at limit (included)."""
    loads = [start]
    while loads[-1] < limit:
        # round() first: 20 * 1.1 is 22.000000000000004, which would ceil to 23.
        loads.append(min(limit, max(loads[-1] + 1, math.ceil(round(loads[-1] * factor, 6)))))
    return loads


def evaluate_step(
    *, run: str, index: int, step: Step, metrics: dict[str, dict[str, float]], executor: str, gate: Gate,
    events_per_s: float | None, partial: bool = False,
) -> StepResult:
    def stat(name: str, key: str = "count") -> float | None:
        value = (metrics.get(f"{name}{{step:{index}}}") or {}).get(key)
        return None if value is None else float(value)

    started = int(stat("req_started") or 0)
    ok = int(stat("req_ok") or 0)
    failed = int(stat("req_fail") or 0)
    done = ok + failed
    ttfe = stat("ttfe_ms", "p(95)") if done else None
    ttfe_stats = metrics.get(f"ttfe_ms{{step:{index}}}")
    reasons: list[str] = []

    error_rate = failed / done if done else None
    if error_rate is None:
        reasons.append("no completed requests")
    elif failed >= gate.min_failures and error_rate >= gate.error_rate:
        reasons.append(f"error rate {error_rate:.2%} >= {gate.error_rate:.2%}")

    attainment = None
    # A step judged before its hold ended has not issued all its requests yet.
    if executor == "rate" and not partial:
        # Requests k6 could not start (dropped_iterations) never reach req_started.
        attainment = started / (step.load * step.hold)
        if attainment < ATTAINMENT:
            reasons.append(f"attainment {attainment:.2f} < {ATTAINMENT:.2f}")

    if gate.ttfe_p95_ms is not None and ttfe is not None and ttfe > gate.ttfe_p95_ms:
        reasons.append(f"TTFE p95 {ttfe:.0f}ms > {gate.ttfe_p95_ms:.0f}ms")

    return StepResult(
        run=run, index=index, load=step.load, hold_seconds=step.hold, started=started, ok=ok, failed=failed,
        error_rate=error_rate, attainment=attainment, throughput=ok / step.hold, events_per_s=events_per_s,
        ttfe_p95_ms=ttfe, ttfe_ms={k: ttfe_stats[k] for k in TREND_STATS if k in ttfe_stats} if done and ttfe_stats else None,
        latency_p95_ms=stat("req_ms", "p(95)") if done else None,
        passed=not reasons, reasons=reasons,
    )


def _failure_stop(metrics: dict[str, dict[str, float]], index: int) -> str:
    """Why a failed step stops the run: saturated, or a disruption when most failures were
    dropped connections or 502-504 (the target or the network path went away). At low load
    such a cut is too small for _crash_burst, which looks at one poll interval."""
    def count(name: str) -> float:
        return float((metrics.get(name) or {}).get("count") or 0)
    gone = sum(count(f"req_fail{{step:{index},kind:{k}}}") for k in ("conn", "gateway"))
    return "disruption" if gone and 2 * gone > count(f"req_fail{{step:{index}}}") else "saturated"


def _crash_burst(prev: Snapshot, snap: Snapshot) -> bool:
    gone = sum(snap.value(f"req_fail{{kind:{k}}}") - prev.value(f"req_fail{{kind:{k}}}") for k in ("conn", "gateway"))
    done = (snap.value("req_ok") + snap.value("req_fail")) - (prev.value("req_ok") + prev.value("req_fail"))
    return gone >= CRASH_MIN_FAILURES and gone >= CRASH_FAILURE_SHARE * done


def _generator_saturated(prev: ProcStats, stats: ProcStats, cpus: float) -> bool:
    cpu_share = (stats.cpu_seconds - prev.cpu_seconds) / max(stats.at - prev.at, 1e-6) / cpus
    fd_share = stats.open_fds / stats.nofile_limit if stats.nofile_limit else 0.0
    return cpu_share >= GENERATOR_CPU_SHARE or fd_share >= GENERATOR_FD_SHARE


class WorkloadRunner:
    def __init__(self, *, config: Config, workload: Workload, k6_bin: str, out_dir: Path) -> None:
        self.config = config
        self.workload = workload
        self.k6_bin = k6_bin
        self.out_dir = out_dir
        self.timeline = out_dir / "timeline.jsonl"
        self.cpus = available_cpus()
        self.barriers: list[dict] = []
        self.disruptions: list[dict] = []
        self.notes: list[str] = []
        self.expected_instances = 0
        self.baseline_latency_s: float | None = None

    def log(self, message: str) -> None:
        print(f"[{self.workload.name}] {message}", flush=True)

    # -- staircase -----------------------------------------------------------

    def plan(self, steps: list[Step]) -> dict:
        wl = self.workload
        plan = {
            "workload": wl.name,
            "executor": wl.kind.executor,
            "apiUrl": self.config.api_url,
            "insecureSkipTLSVerify": self.config.insecure_skip_tls_verify,
            "inputs": wl.inputs,
            "timeoutSeconds": TIMEOUT_SECONDS,
            "steps": [asdict(s) for s in steps],
        }
        if wl.kind.executor == "rate":
            peak = max(s.load for s in steps)
            # Enough VUs for every request to take 4x the probe latency (at least 2s);
            # slower than that and the step fails on attainment, which is a server signal.
            latency = max(2.0, 4 * (self.baseline_latency_s or 0.5))
            plan["maxVUs"] = math.ceil(peak * latency) + 10
            plan["preAllocatedVUs"] = min(plan["maxVUs"], math.ceil(steps[0].load * latency) + 10)
        return plan

    def run_staircase(self, name: str, steps: list[Step], gate: Gate = STEP_GATE) -> RunOutcome:
        wl = self.workload
        fp_before = fingerprint(self.config.platform)
        k6 = K6Run(k6_bin=self.k6_bin, plan=self.plan(steps), token=wl.token, out_dir=self.out_dir, name=name)
        windows, cursor = [], 0
        for s in steps:
            windows.append((cursor, cursor + s.ramp, cursor + s.ramp + s.hold))
            cursor += s.ramp + s.hold
        timeout = TIMEOUT_SECONDS
        results: list[StepResult] = []
        hold_samples: dict[int, list[Sample]] = {}
        stop, stop_load = "completed", None
        prev: Snapshot | None = None
        prev_stats: ProcStats | None = None
        hot_polls = 0
        last: Snapshot | None = None

        def active_load(elapsed: float) -> int:
            return next((s.load for s, (_, _, end) in zip(steps, windows) if elapsed < end), steps[-1].load)

        try:
            with self.timeline.open("a") as timeline:
                while k6.running():
                    time.sleep(POLL_SECONDS)
                    snap = k6.snapshot()
                    if snap is None:
                        continue
                    last = snap
                    elapsed = snap.at - k6.started_at
                    timeline.write(json.dumps({
                        "run": name, "t": round(elapsed, 1), "load": active_load(elapsed),
                        "vus": snap.value("vus", "value"), "ok": snap.value("req_ok"), "failed": snap.value("req_fail"),
                        **{k: snap.value(f"req_fail{{kind:{k}}}") for k in FAIL_KINDS if snap.value(f"req_fail{{kind:{k}}}")},
                        "events": snap.value("sse_events"), "dropped": snap.value("dropped_iterations"),
                        "streams": snap.value("sse_conn_open") - snap.value("sse_conn_close"),
                    }) + "\n")
                    for i, (_, hold_start, hold_end) in enumerate(windows):
                        if hold_start <= elapsed <= hold_end:
                            hold_samples.setdefault(i, []).append(Sample(
                                snap.at, snap.value("sse_events"), snap.value("req_ok"),
                                snap.value("sse_conn_open") - snap.value("sse_conn_close"),
                            ))

                    if prev is not None and _crash_burst(prev, snap):
                        # Blame the first step not yet judged: during the next step's
                        # ramp its requests may still be in flight.
                        stop, stop_load = "disruption", steps[min(len(results), len(steps) - 1)].load
                        break
                    stats = k6.proc_stats()
                    if prev_stats is not None and stats is not None and _generator_saturated(prev_stats, stats, self.cpus):
                        hot_polls += 1
                        if hot_polls >= 2:
                            stop, stop_load = "generator_limited", active_load(elapsed)
                            break
                    else:
                        hot_polls = 0
                    prev, prev_stats = snap, stats

                    # Each request belongs to the step it was issued in, so a step is
                    # settled once all its requests finished or could have timed out.
                    while len(results) < len(steps):
                        i = len(results)
                        hold_end = windows[i][2]
                        metrics = snap.metrics
                        started = snap.value(f"req_started{{step:{i}}}")
                        finished = snap.value(f"req_ok{{step:{i}}}") + snap.value(f"req_fail{{step:{i}}}")
                        failed = snap.value(f"req_fail{{step:{i}}}")
                        settled = elapsed >= hold_end + 1 and (finished >= started or elapsed >= hold_end + timeout + 2)
                        clearly_failing = failed >= max(5, gate.min_failures) and failed >= 2 * gate.error_rate * max(started, 1)
                        if not settled and not clearly_failing:
                            break
                        result = self._evaluate(name, i, steps[i], metrics, hold_samples, gate, partial=elapsed < hold_end)
                        results.append(result)
                        self._report_step(result)
                        if not result.passed:
                            stop, stop_load = _failure_stop(metrics, i), result.load
                            break
                        fp = fingerprint(self.config.platform)
                        if classify_disruption(fp_before, fp) not in ("none", "unknown"):
                            stop, stop_load = "disruption", result.load
                            break
                    if stop != "completed":
                        break

            if stop == "completed":
                # Thresholds never fail, so any non-zero exit is a script or runtime error.
                if (code := k6.wait()) != 0:
                    raise RuntimeError(f"k6 exited with code {code}; see {k6.log_path}")
            else:
                k6.stop()
        except BaseException:
            # Ctrl-C, SIGTERM or a controller bug: never leave k6 loading the target.
            k6.kill()
            raise
        summary = k6.summary()
        if stop == "completed":
            # The last steps settle while k6 drains in-flight requests; the
            # summary holds their final values.
            metrics = summary or (last.metrics if last else {})
            for i in range(len(results), len(steps)):
                result = self._evaluate(name, i, steps[i], metrics, hold_samples, gate)
                results.append(result)
                self._report_step(result)
                if not result.passed:
                    stop, stop_load = _failure_stop(metrics, i), result.load
                    break

        def total(metric: str) -> int:
            return int((summary.get(metric) or {}).get("count") or 0)

        return RunOutcome(
            run=name, steps=results, stop=stop, stop_load=stop_load, fingerprint_before=fp_before, summary=summary,
            fail_kinds={k: total(f"req_fail{{kind:{k}}}") for k in FAIL_KINDS if total(f"req_fail{{kind:{k}}}")},
            interrupted=max(0, total("req_started") - total("req_ok") - total("req_fail")),
            hold_samples=hold_samples,
        )

    def _evaluate(self, run: str, index: int, step: Step, metrics: dict, hold_samples: dict, gate: Gate,
                  partial: bool = False) -> StepResult:
        events = rate_stats([(x.at, x.events) for x in hold_samples.get(index, [])])["avg"]
        return evaluate_step(
            run=run, index=index, step=step, metrics=metrics, executor=self.workload.kind.executor,
            gate=gate, events_per_s=events, partial=partial,
        )

    def _report_step(self, r: StepResult) -> None:
        verdict = "pass" if r.passed else "FAIL (" + "; ".join(r.reasons) + ")"
        err = "-" if r.error_rate is None else f"{r.error_rate:.2%}"
        self.log(f"{r.run} step {r.index} load={r.load}: {verdict} n={r.ok + r.failed} err={err}")

    # -- barrier -------------------------------------------------------------

    def barrier(self, label: str) -> bool:
        self.log(f"waiting for target readiness ({label})")
        result = wait_ready(
            self.config, self.workload, label=label,
            expected_instances=self.expected_instances, baseline_latency_s=self.baseline_latency_s,
        )
        self.barriers.append(result.as_dict())
        self.log(f"target {'ready' if result.ready else 'NOT ready'} after {result.waited_seconds:.0f}s ({label})")
        if result.ready and self.baseline_latency_s is None:
            self.baseline_latency_s = result.latency_s
        return result.ready

    def classify(self, outcome: RunOutcome) -> str:
        """After the barrier, decide why a run was disrupted: crash, external or unknown."""
        kind = classify_disruption(outcome.fingerprint_before, fingerprint(self.config.platform))
        # Gateway errors with no restart and no replaced instance: the API was
        # overloaded (e.g. worker timeouts behind nginx), which is saturation.
        kind = "saturated" if kind == "none" else kind
        self.disruptions.append({"run": outcome.run, "load": outcome.stop_load, "kind": kind, "failKinds": outcome.fail_kinds})
        self.log(f"{outcome.run}: disruption at load={outcome.stop_load} classified as {kind}")
        return kind

    # -- workload ------------------------------------------------------------

    def hold_for(self, load: int) -> int:
        if self.workload.kind.executor == "rate":
            return HOLD_SECONDS
        # Closed model: one request per VU per stream duration, so low loads
        # need longer holds to collect a usable sample.
        duration = self.baseline_latency_s or 1.0
        wanted = math.ceil(MIN_SAMPLES * duration / load)
        return max(HOLD_SECONDS, min(5 * HOLD_SECONDS, wanted))

    def run(self) -> dict:
        wl = self.workload
        fp = fingerprint(self.config.platform)
        self.expected_instances = len(fp.instances) if fp else 0
        if fp:
            self.log(f"platform: {fp.describe()}")
        if not self.barrier("preflight"):
            return self.result(status="unreachable")
        if warning := concurrency_check(self.config, wl, self.baseline_latency_s):
            # A task backlog or another load can serialize requests and pass off as a tiny capacity.
            self.log(f"WARNING: {warning}")
            self.notes.append(warning)

        # Load 1 doubles as the uncontended baseline.
        loads = geometric_loads(1, LOAD_FACTOR, wl.kind.max_load)
        first_fail: int | None = None
        first_crash: int | None = None
        generator_limited = False
        steps: list[StepResult] = []
        unknown_loads: list[int] = []

        pending, run_no = loads, 0
        while pending:
            run_no += 1
            ramp_first = RAMP_SECONDS if run_no == 1 else 2 * RAMP_SECONDS
            stair = [Step(l, ramp_first if i == 0 else RAMP_SECONDS, self.hold_for(l)) for i, l in enumerate(pending)]
            out = self.run_staircase(f"search-{run_no:02d}", stair)
            steps += out.steps
            pending = []
            if out.stop == "saturated":
                first_fail = out.stop_load
            elif out.stop == "generator_limited":
                generator_limited = True
                self.notes.append(f"load generator saturated at load {out.stop_load}; capacity is a lower bound")
            elif out.stop == "disruption":
                if not self.barrier(f"after {out.run}"):
                    return self.result(status="aborted", steps=steps, first_fail=out.stop_load)
                kind = self.classify(out)
                if kind == "unknown" and out.stop_load in unknown_loads:
                    # Twice at the same load means the load causes it, but without
                    # platform state a crash and an overloaded gateway look the same.
                    first_fail = out.stop_load
                    self.notes.append(f"disrupted twice at load {out.stop_load}; configure platform to tell a crash from overload")
                elif kind in ("crash", "saturated"):
                    first_fail = out.stop_load
                    if kind == "crash":
                        first_crash = out.stop_load
                elif len(self.disruptions) > MAX_DISRUPTIONS:
                    self.notes.append("environment unstable: too many disruptions not caused by load")
                    return self.result(status="aborted", steps=steps)
                else:
                    if kind == "unknown":
                        unknown_loads.append(out.stop_load)
                    pending = [l for l in loads if l >= out.stop_load]

        capacity = max((s.load for s in steps if s.passed and (first_fail is None or s.load < first_fail)), default=None)
        if capacity is None:
            return self.result(status="no_capacity", steps=steps, first_fail=first_fail, first_crash=first_crash)

        if first_fail and not generator_limited:
            fine = [l for l in geometric_loads(capacity, FINE_FACTOR, first_fail) if capacity < l < first_fail]
            if fine and self.barrier("before fine search"):
                stair = [Step(l, 2 * RAMP_SECONDS if i == 0 else RAMP_SECONDS, self.hold_for(l)) for i, l in enumerate(fine)]
                out = self.run_staircase("fine-01", stair)
                steps += out.steps
                kind = out.stop
                if kind == "disruption":
                    self.barrier("after fine-01")
                    kind = self.classify(out)
                # External or unexplained disruptions say nothing about capacity; keep the coarse result.
                if kind in ("saturated", "crash"):
                    first_fail = min(first_fail, out.stop_load)
                if kind == "crash":
                    first_crash = min(first_crash or out.stop_load, out.stop_load)
                capacity = max([capacity, *(s.load for s in out.steps if s.passed and s.load < first_fail)])

        at_least = generator_limited or (first_fail is None and capacity == wl.kind.max_load)
        if first_fail is None and not generator_limited:
            self.notes.append(f"no failure up to the maximum load {wl.kind.max_load}")

        soak_load = max(1, math.floor(capacity * SOAK_SAFETY))
        soak: dict | None = None
        for attempt in (1, 2):
            if not self.barrier(f"before soak-{attempt:02d}"):
                break
            out = self.run_staircase(f"soak-{attempt:02d}", [Step(soak_load, 2 * RAMP_SECONDS, SOAK_SECONDS)], SOAK_GATE)
            soak = self.soak_result(out, soak_load)
            if soak["passed"]:
                break
            if out.stop == "disruption" and self.barrier(f"after soak-{attempt:02d}") \
                    and self.classify(out) in ("external", "unknown"):
                continue  # not shown to be caused by load: retry at the same load
            soak_load = max(1, math.floor(soak_load * SOAK_RETRY_BACKOFF))

        return self.result(
            status="stable" if soak and soak["passed"] else "unstable",
            steps=steps, capacity=capacity, at_least=at_least, first_fail=first_fail, first_crash=first_crash,
            soak=soak,
        )

    def soak_result(self, out: RunOutcome, load: int) -> dict:
        step = out.steps[0] if out.steps else None
        summary = out.summary

        def trend(metric: str) -> dict:
            values = summary.get(f"{metric}{{step:0}}") or {}
            return {k: values.get(k) for k in TREND_STATS}

        samples = out.hold_samples.get(0, [])

        return {
            "run": out.run,
            "load": load,
            "durationSeconds": SOAK_SECONDS,
            "passed": bool(step and step.passed and out.stop == "completed"),
            "stop": out.stop,
            "step": None if step is None else asdict(step),
            "ttfeMs": trend("ttfe_ms"),
            "latencyMs": trend("req_ms"),
            "eventsPerSecond": rate_stats([(x.at, x.events) for x in samples]),
            "okPerSecond": rate_stats([(x.at, x.ok) for x in samples]),
            "connections": connection_stats([(x.at, x.active) for x in samples]),
            "failKinds": out.fail_kinds,
            "interrupted": out.interrupted,
        }

    def result(self, *, status: str, steps: list[StepResult] | None = None, capacity: int | None = None,
               at_least: bool = False, first_fail: int | None = None, first_crash: int | None = None,
               soak: dict | None = None) -> dict:
        return {
            "workload": self.workload.name,
            "loadUnit": self.workload.kind.load_unit,
            "status": status,
            "capacity": {
                "load": capacity,
                "atLeast": at_least,
                "firstFailLoad": first_fail,
                "firstCrashLoad": first_crash,
            },
            "probeLatencySeconds": self.baseline_latency_s,
            "soak": soak,
            "steps": [asdict(s) for s in steps or []],
            "barriers": self.barriers,
            "disruptions": self.disruptions,
            "notes": self.notes,
        }
