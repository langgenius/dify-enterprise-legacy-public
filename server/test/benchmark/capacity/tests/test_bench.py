import json
import os
import sys
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from bench.config import Platform, load_config  # noqa: E402
from bench.metrics import connection_stats, manifest, rate_stats  # noqa: E402
from bench.report import knee_load  # noqa: E402
from bench.search import (  # noqa: E402
    FINE_FACTOR, SOAK_GATE, STEP_GATE, Step, _failure_stop, evaluate_step, geometric_loads,
)
from bench.target import (  # noqa: E402
    Fingerprint, Instance, Probe, classify_disruption, concurrency_check, fingerprint, wait_ready,
)



def metrics(index, started, ok, failed, **extra):
    m = {
        f"req_started{{step:{index}}}": {"count": started},
        f"req_ok{{step:{index}}}": {"count": ok},
        f"req_fail{{step:{index}}}": {"count": failed},
    }
    m.update({f"{k}{{step:{index}}}": v for k, v in extra.items()})
    return m


class LoadConfigTest(unittest.TestCase):
    def load(self, raw, env=None):
        with tempfile.NamedTemporaryFile("w", suffix=".json") as f:
            json.dump(raw, f)
            f.flush()
            with mock.patch.dict(os.environ, env or {}, clear=True):
                return load_config(Path(f.name))

    def test_reads_the_ee_release_config_as_is(self):
        config = self.load({
            "target": {"apiUrl": "https://dify.example.com/v1/", "insecureSkipTLSVerify": True},
            "auth": {"streamingWorkflowToken": "app-sse", "emptyWorkflowToken": "app-empty"},
            "sseTimeout": "15s",
            "inputs": {"workflowQuestion": "1 2 3"},
            "run": {"preset": "quick", "workloads": ["sse_stream"], "start": {"sse_stream": 6}},
            "scalingMatrix": {"profiles": [{"label": "1x1", "apiReplicas": 1, "workerReplicas": 1}]},
        })
        self.assertEqual(config.api_url, "https://dify.example.com/v1")
        self.assertTrue(config.insecure_skip_tls_verify)
        self.assertEqual(config.workloads["sse_stream"].token, "app-sse")
        self.assertEqual(config.workloads["sse_stream"].inputs, {"question": "1 2 3"})
        self.assertEqual(config.workloads["empty_workflow"].inputs, {})
        self.assertIsNone(config.platform)

    def test_only_workloads_with_a_token_run(self):
        config = self.load({"target": {"apiUrl": "http://api/v1"}, "auth": {"streamingWorkflowToken": ""}},
                           env={"BENCHMARK_TOKEN_EMPTY_WORKFLOW": "app-env\n"})
        self.assertEqual(list(config.workloads), ["empty_workflow"])
        self.assertEqual(config.workloads["empty_workflow"].token, "app-env")
        with self.assertRaises(ValueError):
            self.load({"target": {"apiUrl": "http://api/v1"}})


class GeometricLoadsTest(unittest.TestCase):
    def test_small_loads_still_increase_and_limit_is_included(self):
        self.assertEqual(geometric_loads(1, 1.25, 7), [1, 2, 3, 4, 5, 7])

    def test_fine_steps_between_last_pass_and_first_fail(self):
        self.assertEqual(geometric_loads(18, FINE_FACTOR, 27), [18, 20, 22, 25, 27])
        self.assertEqual(geometric_loads(12, FINE_FACTOR, 18), [12, 14, 16, 18])

    def test_limit_below_next_step_is_capped(self):
        self.assertEqual(geometric_loads(10, 1.5, 20), [10, 15, 20])


class EvaluateStepTest(unittest.TestCase):
    def evaluate(self, m, executor="vus", step=Step(load=10, ramp=5, hold=20), gate=STEP_GATE, partial=False):
        return evaluate_step(run="r", index=2, step=step, metrics=m, executor=executor, gate=gate,
                             events_per_s=None, partial=partial)

    def test_error_rate_at_gate_fails(self):
        self.assertFalse(self.evaluate(metrics(2, 100, 95, 5)).passed)
        self.assertTrue(self.evaluate(metrics(2, 100, 96, 4)).passed)

    def test_small_steps_need_three_failures(self):
        # 2 of 10 is 20%, but two failed requests are not a capacity limit.
        self.assertTrue(self.evaluate(metrics(2, 10, 8, 2)).passed)
        self.assertFalse(self.evaluate(metrics(2, 12, 9, 3)).passed)

    def test_slow_first_event_fails_a_step_but_not_the_soak(self):
        slow = metrics(2, 100, 100, 0, ttfe_ms={"p(95)": 5100})
        self.assertFalse(self.evaluate(slow).passed)
        self.assertTrue(self.evaluate(metrics(2, 100, 100, 0, ttfe_ms={"p(95)": 4900})).passed)
        self.assertTrue(self.evaluate(slow, gate=SOAK_GATE).passed)

    def test_soak_fails_on_one_percent(self):
        self.assertFalse(self.evaluate(metrics(2, 100, 99, 1), gate=SOAK_GATE).passed)
        self.assertTrue(self.evaluate(metrics(2, 200, 199, 1), gate=SOAK_GATE).passed)

    def test_other_step_metrics_are_ignored(self):
        m = {**metrics(2, 50, 50, 0), **metrics(3, 50, 0, 50)}
        self.assertTrue(self.evaluate(m).passed)

    def test_no_completed_requests_fails(self):
        result = self.evaluate(metrics(2, 3, 0, 0))
        self.assertFalse(result.passed)
        self.assertIsNone(result.error_rate)

    def test_rate_step_fails_when_k6_could_not_issue_the_target_rate(self):
        # 10 rps for 20s should start 200 requests; dropped iterations never start.
        result = self.evaluate(metrics(2, 180, 180, 0), executor="rate")
        self.assertAlmostEqual(result.attainment, 0.9)
        self.assertFalse(result.passed)
        self.assertTrue(self.evaluate(metrics(2, 195, 195, 0), executor="rate").passed)

    def test_step_judged_early_is_not_failed_for_attainment(self):
        # Failing fast mid-hold: only 60 of the 200 planned requests exist yet.
        result = self.evaluate(metrics(2, 60, 60, 0), executor="rate", partial=True)
        self.assertTrue(result.passed)
        self.assertIsNone(result.attainment)


class ClassifyDisruptionTest(unittest.TestCase):
    def fp(self, **instances):
        return Fingerprint({k: Instance(restarts=v, ready=True) for k, v in instances.items()})

    def test_restart_in_place_is_a_crash(self):
        self.assertEqual(classify_disruption(self.fp(a=0, b=2), self.fp(a=1, b=2)), "crash")

    def test_replaced_instances_are_external(self):
        # Rolling update: new pod UIDs with fresh restart counters.
        self.assertEqual(classify_disruption(self.fp(a=3, b=0), self.fp(c=0, d=0)), "external")
        # HPA scale-out keeps the old pods and adds one.
        self.assertEqual(classify_disruption(self.fp(a=0), self.fp(a=0, b=0)), "external")

    def test_no_change_and_no_platform(self):
        self.assertEqual(classify_disruption(self.fp(a=1), self.fp(a=1)), "none")
        self.assertEqual(classify_disruption(None, self.fp(a=1)), "unknown")

    def test_kubernetes_ignores_evicted_and_completed_pods(self):
        def pod(uid, phase, restarts=0):
            return {"metadata": {"uid": uid}, "status": {
                "phase": phase, "containerStatuses": [{"ready": phase == "Running", "restartCount": restarts}]}}
        out = json.dumps({"items": [pod("a", "Running"), pod("b", "Failed", restarts=4), pod("c", "Succeeded")]})
        with mock.patch("bench.target.subprocess.run", return_value=SimpleNamespace(stdout=out)):
            fp = fingerprint(Platform(namespace="dify", selector="app=dify-api"))
        self.assertEqual(list(fp.instances), ["a"])
        self.assertEqual(fp.ready, len(fp.instances))


class WaitReadyTest(unittest.TestCase):
    def test_client_error_returns_without_waiting_for_timeout(self):
        config = SimpleNamespace(platform=None)
        with mock.patch("bench.target.probe", return_value=Probe(False, 0.1, "HTTP 401", 401)) as probe, \
                mock.patch("bench.target.time.sleep") as sleep:
            result = wait_ready(config, None, label="preflight", expected_instances=0, baseline_latency_s=None)
        self.assertFalse(result.ready)
        self.assertEqual(result.last_error, "HTTP 401")
        self.assertEqual(probe.call_count, 1)
        sleep.assert_not_called()


class FailureStopTest(unittest.TestCase):
    def test_dropped_connections_are_a_disruption_not_a_capacity_limit(self):
        def m(conn, timeout):
            return {"req_fail{step:3}": {"count": conn + timeout}, "req_fail{step:3,kind:conn}": {"count": conn},
                    "req_fail{step:2,kind:conn}": {"count": 9}}
        self.assertEqual(_failure_stop(m(conn=5, timeout=0), 3), "disruption")
        self.assertEqual(_failure_stop(m(conn=2, timeout=4), 3), "saturated")
        # Another step's dropped connections do not count.
        self.assertEqual(_failure_stop(m(conn=0, timeout=4), 3), "saturated")


class ConcurrencyCheckTest(unittest.TestCase):
    def check(self, latency_s):
        with mock.patch("bench.target.probe", return_value=Probe(True, latency_s)):
            return concurrency_check(SimpleNamespace(), None, baseline_latency_s=7.0)

    def test_serialized_target_is_reported(self):
        # Three requests that queue behind each other take about three times as long.
        self.assertIn("busy", self.check(20.0))
        self.assertEqual(self.check(7.5), "")


class KneeLoadTest(unittest.TestCase):
    def test_rerun_of_the_same_load_is_not_a_knee(self):
        def step(load, throughput, run="search-01"):
            return {"passed": True, "ok": 100, "load": load, "throughput": throughput, "run": run}
        # Load 20 ran twice (resumed after a disruption) with slightly different throughput,
        # and the fine search added load 22 with flat throughput.
        steps = [step(10, 10.0), step(20, 20.0), step(20, 19.5), step(22, 20.1, "fine-01"), step(40, 39.0), step(80, 45.0)]
        self.assertEqual(knee_load(steps), 80)


class ReleaseMetricsTest(unittest.TestCase):
    def test_rate_stats_use_full_buckets_and_the_whole_window_average(self):
        # 1/s until t=10, 5/s until t=20, then 20/s for a 4s tail too short for a bucket.
        def total(t):
            return t if t <= 10 else 10 + 5 * (t - 10) if t <= 20 else 60 + 20 * (t - 20)
        stats = rate_stats([(t, total(t)) for t in range(0, 25, 2)])
        self.assertEqual((stats["min"], stats["max"]), (1, 5))
        self.assertAlmostEqual(stats["avg"], 140 / 24)

    def test_connections_are_time_weighted(self):
        # 10 streams for 10 of 12 seconds; a plain mean of the samples would say 5.
        stats = connection_stats([(0, 0), (2, 10), (10, 10), (12, 0)])
        self.assertEqual(stats["max"], 10)
        self.assertAlmostEqual(stats["avg"], 100 / 12)

    def test_manifest_takes_ttfe_from_the_baseline_and_the_rest_from_the_soak(self):
        def step(load, passed, ttfe):
            return {"load": load, "passed": passed, "ttfe_ms": ttfe}
        baseline = {"avg": 200, "min": 150, "max": 300, "med": 190, "p(90)": 250, "p(95)": 280}
        rerun = {**baseline, "avg": 999}
        sse = {
            "workload": "sse_stream", "status": "stable",
            "steps": [step(1, False, None), step(1, True, baseline), step(2, True, {"avg": 500}), step(1, True, rerun)],
            "soak": {"eventsPerSecond": {"avg": 70.123, "max": 80, "min": 60},
                     "connections": {"max": 10, "avg": 9.5}, "ttfeMs": {"avg": 5000}},
        }
        empty = {
            "workload": "empty_workflow", "status": "stable", "steps": [],
            "soak": {"okPerSecond": {"avg": 12, "max": 13, "min": 11}, "latencyMs": {"avg": 360.5}},
        }
        result = {"environment": {"startedAt": "2026-11-01T00:00:00+00:00"}, "workloads": [sse, empty]}
        m = manifest(result)["metrics"]
        self.assertEqual(m["ttfe"], {"avg": 200, "min": 150, "max": 300, "p50": 190, "p90": 250, "p95": 280})
        self.assertEqual(m["events_per_s"], {"avg": 70.12, "max": 80, "min": 60})
        self.assertEqual(m["connections"], {"max": 10, "avg": 9.5})
        self.assertEqual(m["empty_workflow"], {"qps_max": 13, "qps_avg": 12, "duration_avg": 360.5})

        # A workload without a soak, or a group with a gap, contributes nothing
        # rather than zeros (the report template cannot round a missing value).
        short = {**sse["soak"], "eventsPerSecond": {"avg": 70, "max": None, "min": None}}
        result["workloads"] = [{**sse, "soak": short}, {**empty, "status": "unreachable", "soak": None}]
        self.assertEqual(set(manifest(result)["metrics"]), {"ttfe", "connections"})


if __name__ == "__main__":
    unittest.main()
