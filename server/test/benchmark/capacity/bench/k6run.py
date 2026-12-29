"""Runs one k6 process and reads it through the k6 REST API."""

from __future__ import annotations

import json
import os
import socket
import subprocess
import time
import urllib.error
import urllib.request
from dataclasses import dataclass
from pathlib import Path

K6_SCRIPT = Path(__file__).resolve().parent.parent / "k6" / "main.js"
# Execution status values from k6's lib/execution.go; 7 means the scenarios are running.
_STATUS_RUNNING = 7


@dataclass(frozen=True)
class Snapshot:
    at: float  # monotonic seconds
    metrics: dict[str, dict[str, float]]

    def value(self, name: str, stat: str = "count") -> float:
        return float(self.metrics.get(name, {}).get(stat) or 0.0)


@dataclass(frozen=True)
class ProcStats:
    at: float
    cpu_seconds: float
    open_fds: int
    nofile_limit: int


def _free_port() -> int:
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def available_cpus() -> float:
    """CPU budget of this container: the cgroup quota when set, else the visible cores."""
    try:
        quota, period = Path("/sys/fs/cgroup/cpu.max").read_text().split()
        if quota != "max":
            return int(quota) / int(period)
    except (OSError, ValueError):
        try:  # cgroup v1
            quota = int(Path("/sys/fs/cgroup/cpu/cpu.cfs_quota_us").read_text())
            if quota > 0:
                return quota / int(Path("/sys/fs/cgroup/cpu/cpu.cfs_period_us").read_text())
        except (OSError, ValueError):
            pass
    return float(len(os.sched_getaffinity(0)))


class K6Run:
    def __init__(self, *, k6_bin: str, plan: dict, token: str, out_dir: Path, name: str) -> None:
        out_dir.mkdir(parents=True, exist_ok=True)
        self.name = name
        self.summary_path = out_dir / f"{name}-summary.json"
        self.log_path = out_dir / f"{name}-k6.log"
        self._base = f"http://127.0.0.1:{_free_port()}"
        env = {
            **os.environ,
            "BENCH_PLAN": json.dumps(plan),
            # Passed through the environment so the token never shows up in `ps`.
            "BENCH_TOKEN": token,
            "BENCH_SUMMARY": str(self.summary_path),
        }
        self._log = self.log_path.open("wb")
        self.proc = subprocess.Popen(
            [k6_bin, "run", "--quiet", "--no-usage-report", "--address", self._base.removeprefix("http://"), str(K6_SCRIPT)],
            stdout=self._log,
            stderr=subprocess.STDOUT,
            env=env,
        )
        self.started_at = self._wait_running()

    def _request(self, path: str, *, method: str = "GET", body: dict | None = None) -> dict:
        data = None if body is None else json.dumps(body).encode()
        req = urllib.request.Request(f"{self._base}{path}", data=data, method=method, headers={"Content-Type": "application/json"})
        with urllib.request.urlopen(req, timeout=5) as resp:
            return json.loads(resp.read())

    def _wait_running(self) -> float:
        """Return the monotonic time the scenario started; plan offsets are relative to it."""
        while self.proc.poll() is None:
            try:
                status = self._request("/v1/status")["data"]["attributes"]["status"]
                if status >= _STATUS_RUNNING:
                    return time.monotonic()
            except (OSError, urllib.error.URLError, KeyError, ValueError):
                pass
            time.sleep(0.2)
        raise RuntimeError(f"k6 exited during startup (exit={self.proc.returncode}); see {self.log_path}")

    def running(self) -> bool:
        return self.proc.poll() is None

    def elapsed(self) -> float:
        return time.monotonic() - self.started_at

    def snapshot(self) -> Snapshot | None:
        """Current metric values, or None once the REST API is gone."""
        try:
            data = self._request("/v1/metrics")["data"]
        except (OSError, urllib.error.URLError, ValueError):
            return None
        return Snapshot(time.monotonic(), {m["id"]: m["attributes"]["sample"] for m in data})

    def proc_stats(self) -> ProcStats | None:
        try:
            fields = Path(f"/proc/{self.proc.pid}/stat").read_text().rsplit(")", 1)[1].split()
            ticks = os.sysconf("SC_CLK_TCK")
            cpu = (int(fields[11]) + int(fields[12])) / ticks  # utime + stime
            fds = len(os.listdir(f"/proc/{self.proc.pid}/fd"))
            limit = 0
            for line in Path(f"/proc/{self.proc.pid}/limits").read_text().splitlines():
                if line.startswith("Max open files"):
                    limit = int(line.split()[3])
            return ProcStats(time.monotonic(), cpu, fds, limit)
        except (OSError, ValueError, IndexError):
            return None  # not Linux, or the process just exited

    def stop(self) -> None:
        if self.running():
            try:
                self._request("/v1/status", method="PATCH", body={
                    "data": {"type": "status", "id": "default", "attributes": {"stopped": True}},
                })
            except (OSError, urllib.error.URLError, ValueError):
                self.proc.terminate()
        self.wait()

    def kill(self) -> None:
        """Stop k6 now, without waiting for in-flight requests to drain."""
        if self.running():
            self.proc.terminate()
            try:
                self.proc.wait(timeout=10)
            except subprocess.TimeoutExpired:
                self.proc.kill()
                self.proc.wait()
        self._log.close()

    def wait(self) -> int:
        try:
            code = self.proc.wait(timeout=120)
        except subprocess.TimeoutExpired:
            self.proc.kill()
            code = self.proc.wait()
        self._log.close()
        return code

    def summary(self) -> dict[str, dict[str, float]]:
        """End-of-test metric values from handleSummary, keyed like the REST snapshot."""
        try:
            return json.loads(self.summary_path.read_text())["metrics"]
        except (OSError, ValueError, KeyError):
            return {}
