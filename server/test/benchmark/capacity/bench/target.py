"""Target probing, readiness barrier, and Kubernetes pod fingerprints."""

from __future__ import annotations

import json
import ssl
import statistics
import subprocess
import time
from concurrent.futures import ThreadPoolExecutor
import urllib.error
import urllib.request
from dataclasses import dataclass, field

from .config import TIMEOUT_SECONDS, Config, Platform, Workload

# Readiness barrier: this many consecutive good probes spanning SETTLE seconds.
BARRIER_SUCCESSES = 3
BARRIER_SETTLE_SECONDS = 15
BARRIER_TIMEOUT_SECONDS = 600


@dataclass(frozen=True)
class Probe:
    ok: bool
    latency_s: float
    error: str = ""
    status: int = 0  # HTTP status of a rejected request


def probe(config: Config, workload: Workload) -> Probe:
    """One real workflow request, read to completion like a k6 iteration."""
    body = {"inputs": workload.inputs, "response_mode": "streaming", "user": "bench-probe"}
    req = urllib.request.Request(
        f"{config.api_url}/workflows/run",
        data=json.dumps(body).encode(),
        method="POST",
        headers={
            "Content-Type": "application/json",
            "Accept": "text/event-stream",
            "Authorization": f"Bearer {workload.token}",
            # Cloudflare rejects urllib's default User-Agent with 403.
            "User-Agent": "dify-benchmark-probe",
        },
    )
    ctx = None
    if config.insecure_skip_tls_verify:
        ctx = ssl.create_default_context()
        ctx.check_hostname = False
        ctx.verify_mode = ssl.CERT_NONE
    started = time.monotonic()
    status = 0
    try:
        with urllib.request.urlopen(req, timeout=TIMEOUT_SECONDS, context=ctx) as resp:
            error = _read_stream(resp, started + TIMEOUT_SECONDS)
    except urllib.error.HTTPError as err:
        error, status = f"HTTP {err.code}", err.code
    except (OSError, ValueError) as err:
        error = str(getattr(err, "reason", err))
    return Probe(not error, time.monotonic() - started, error, status)


def concurrency_check(config: Config, workload: Workload, baseline_latency_s: float | None, n: int = 3) -> str:
    """Warn when n concurrent probes take much longer than one: something is already loading the target."""
    with ThreadPoolExecutor(n) as pool:
        probes = list(pool.map(lambda _: probe(config, workload), range(n)))
    slowest = max(p.latency_s for p in probes)
    failed = [p.error for p in probes if not p.ok]
    if failed:
        return f"{len(failed)} of {n} concurrent probe requests failed ({failed[0]}); the target or the network path may be unstable"
    if baseline_latency_s is not None and slowest > 2 * baseline_latency_s + 1:
        return (f"{n} concurrent probe requests took up to {slowest:.1f}s against {baseline_latency_s:.1f}s alone; "
                "the target may be busy with another load or a task backlog")
    return ""


def _read_stream(resp, deadline: float) -> str:
    for raw in resp:
        if time.monotonic() > deadline:
            return "timeout"
        line = raw.decode("utf-8", "ignore").strip()
        if not line.startswith("data:"):
            continue
        try:
            event = json.loads(line[5:])
        except ValueError:
            continue
        if event.get("event") == "error":
            return f"workflow error: {event.get('message') or event.get('code')}"
        if event.get("event") == "workflow_finished":
            status = (event.get("data") or {}).get("status")
            return "" if status == "succeeded" else f"workflow {status}"
    return "stream ended before workflow_finished"


# ---------------------------------------------------------------------------
# Platform fingerprints
# ---------------------------------------------------------------------------


@dataclass(frozen=True)
class Instance:
    restarts: int
    ready: bool
    last_termination: str = ""


@dataclass(frozen=True)
class Fingerprint:
    instances: dict[str, Instance] = field(default_factory=dict)

    @property
    def restarts(self) -> int:
        return sum(i.restarts for i in self.instances.values())

    @property
    def ready(self) -> int:
        return sum(1 for i in self.instances.values() if i.ready)

    def describe(self) -> str:
        reasons = sorted({i.last_termination for i in self.instances.values() if i.last_termination})
        text = f"{self.ready}/{len(self.instances)} ready, {self.restarts} restarts"
        return text + (f", last termination: {', '.join(reasons)}" if reasons else "")


def fingerprint(platform: Platform | None) -> Fingerprint | None:
    """Snapshot of the API pods, or None when no platform is configured or it cannot be read."""
    if platform is None:
        return None
    try:
        return _kubernetes(platform)
    except (OSError, subprocess.SubprocessError, ValueError, KeyError) as err:
        print(f"WARNING: cannot read pod state: {err}")
    return None


def _kubernetes(platform: Platform) -> Fingerprint:
    out = subprocess.run(
        ["kubectl", "get", "pods", "-n", platform.namespace, "-l", platform.selector, "-o", "json"],
        check=True, capture_output=True, text=True, timeout=30,
    ).stdout
    instances = {}
    for pod in json.loads(out)["items"]:
        # Terminating, evicted and completed pods linger in the list but never serve again.
        if pod["metadata"].get("deletionTimestamp") or pod.get("status", {}).get("phase") in ("Succeeded", "Failed"):
            continue
        statuses = pod.get("status", {}).get("containerStatuses") or []
        reasons = [s.get("lastState", {}).get("terminated", {}).get("reason", "") for s in statuses]
        instances[pod["metadata"]["uid"]] = Instance(
            restarts=sum(s.get("restartCount", 0) for s in statuses),
            ready=bool(statuses) and all(s.get("ready") for s in statuses),
            last_termination=next((r for r in reasons if r), ""),
        )
    return Fingerprint(instances)


def classify_disruption(before: Fingerprint | None, after: Fingerprint | None) -> str:
    """Why the target went away: crash (load-induced), external (rollout, scaling), none, or unknown."""
    if before is None or after is None:
        return "unknown"
    if set(before.instances) != set(after.instances):
        # New pod UIDs mean something replaced the pods (rolling update, HPA,
        # eviction); a crash restarts the container in place.
        return "external"
    if any(after.instances[k].restarts > v.restarts for k, v in before.instances.items()):
        return "crash"
    return "none"


# ---------------------------------------------------------------------------
# Readiness barrier
# ---------------------------------------------------------------------------


@dataclass
class BarrierResult:
    label: str
    ready: bool
    waited_seconds: float
    probes: int
    last_error: str
    latency_s: float | None  # median latency of the final successful probes

    def as_dict(self) -> dict:
        return {
            "label": self.label,
            "ready": self.ready,
            "waitedSeconds": round(self.waited_seconds, 1),
            "probes": self.probes,
            "lastError": self.last_error,
            "latencySeconds": None if self.latency_s is None else round(self.latency_s, 3),
        }


def wait_ready(
    config: Config,
    workload: Workload,
    *,
    label: str,
    expected_instances: int,
    baseline_latency_s: float | None,
) -> BarrierResult:
    """Block until the target serves real requests normally again.

    Ready means: BARRIER_SUCCESSES consecutive successful probes spanning at
    least BARRIER_SETTLE_SECONDS, each no slower than twice the baseline (so a backlog of
    abandoned workflows has drained), and every known instance ready.
    """
    started = time.monotonic()
    deadline = started + BARRIER_TIMEOUT_SECONDS
    streak: list[Probe] = []
    streak_started = 0.0
    probes = 0
    last_error = ""
    while time.monotonic() < deadline:
        probes += 1
        result = probe(config, workload)
        if 400 <= result.status < 500 and result.status != 429:
            # A wrong token or URL never recovers; do not wait out the timeout.
            return BarrierResult(label, False, time.monotonic() - started, probes, result.error, None)
        slow = baseline_latency_s is not None and result.latency_s > 2 * baseline_latency_s + 1
        if result.ok and not slow:
            if not streak:
                streak_started = time.monotonic()
            streak.append(result)
        else:
            streak = []
            last_error = result.error or f"latency {result.latency_s:.1f}s exceeds 2x baseline {baseline_latency_s:.1f}s"
        if len(streak) >= BARRIER_SUCCESSES and time.monotonic() - streak_started >= BARRIER_SETTLE_SECONDS:
            fp = fingerprint(config.platform)
            if fp is None or (fp.ready >= expected_instances and fp.ready == len(fp.instances)):
                return BarrierResult(label, True, time.monotonic() - started, probes, "",
                                     statistics.median(p.latency_s for p in streak))
            streak = []
            last_error = f"platform not ready: {fp.describe()}"
        time.sleep(2)
    return BarrierResult(label, False, time.monotonic() - started, probes, last_error, None)
