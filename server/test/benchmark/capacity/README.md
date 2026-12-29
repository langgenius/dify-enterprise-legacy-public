# Dify Capacity Benchmark

Finds the maximum load the Dify API can sustain across workloads, verifies that result with a soak run, and writes a benchmark report. Run the container image with a mounted config file and `outputs` directory; no extra flags are needed.

| Workload | Load model | Capacity unit |
|---|---|---|
| `sse_stream` | Closed loop (`ramping-vus`): each VU holds one streaming workflow at a time | `concurrent streams` |
| `empty_workflow` | Open loop (`ramping-arrival-rate`): starts streaming requests at a target rate | `requests/s` |

The test app DSLs live under `dsl/`. Import them into Dify, publish each app, and create an API key for each.

`llm_workflow.yaml` uses `gpt-5.6` from the official OpenAI plugin with the `question` input as its system prompt. Point the LLM at the mock server: set `API Base` in the OpenAI plugin credentials to the mock URL and set `API Protocol` to `Chat Completions`. Use `benchmark/mock_openai_server.go` from `ee-release` (`make deploy-mock-openai` deploys it to the cluster): regardless of the prompt, every request waits 500ms before the first token and then streams 300 tokens at 100 tokens/s, configurable via `MOCK_TTFT_MS`, `MOCK_ITL_MS`, and `MOCK_TOKENS`.

## How It Works

```
Preflight ─▶ Coarse staircase search (single k6 process, 1 → 2 → 3 → 5 → 8 → … ×1.5 per step, 5s ramp + 30s hold)
               │  Python polls per-step metrics every 2s via the k6 REST API
               ├─ Step fails gate ─▶ stop load, first fail = this step
               ├─ Burst of connection errors / 502–504 ─▶ stop immediately ─▶ wait for recovery ─▶ classify cause
               └─ Load generator CPU / fd ≥ 90% ─▶ stop load, record capacity as a lower bound
          ─▶ Fine search: step between last pass and first fail at ×1.1 (single k6 process), ~10% resolution
          ─▶ Soak: capacity × 0.85 for 5 minutes; on failure, back off to 0.85× and retry once (external or unknown disruptions retry at the same load)
```

- **Requests are counted toward the step in which they start**; requests started during a ramp are excluded from step evaluation. A step is evaluated once its hold ends and all of its requests have finished or the 30s request timeout has elapsed, or earlier if failures already reach at least 5 requests and 2× the error-rate gate.
- **Step failure conditions** (any one fails the step): ≥ 3 failed requests **and** error rate ≥ 5% within the step (isolated errors in small samples are ignored); TTFE p95 > 5s; `empty_workflow` achieved request rate (`attainment`) below 95% of the target rate. The soak passes when error rate < 1% (TTFE is not gated).
- **What SSE capacity means**: the maximum concurrent streams with an error rate below the gate and TTFE p95 ≤ 5s. Beyond that point, the server only queues additional streams without increasing throughput. The report also notes the throughput knee: the first coarse-search step where throughput grows less than half as fast as load. Low-load SSE steps automatically extend their hold window (up to 150s) to collect at least ~20 requests.
- **Preflight concurrency check**: after preflight passes, 3 probes run concurrently. If the slowest takes more than `2 × baseline + 1s` (for example, when workers are draining a backlog from an earlier run), a warning is added to the report's `Notes` section that the measured capacity may be understated.
- **Readiness barrier**: requires 3 consecutive successful workflow probes spanning at least 15s, each within `2 × baseline + 1s`; when `platform` is configured, all current Pods must also be Ready and at least as many as the initial replica count. Waits up to 600s and still writes the report on timeout.

## Disruption Classification

When a burst of connection errors or 502/503/504 responses stops a run, the controller stops k6, waits for the target to recover, and compares instance state before and after the run:

| Platform state change | Classification | Action |
|---|---|---|
| Restart count increased on an existing instance | `crash` | Treated as load-induced; marks this step as `firstFailLoad` and `firstCrashLoad` |
| New Pod UIDs appeared, or Pod count changed | `external` | Rolling update, HPA, or eviction; resumes search from this step, up to 2 times |
| No change | `saturated` | Gateway returned errors under overload; treated as saturation |
| `platform` not configured (e.g., Docker Compose) | `unknown` | Retries after recovery; a second disruption at the same load marks it as `firstFailLoad` (cannot distinguish crash from overload) |

Pin the API replica count (disable HPA) during the benchmark.

## Configuration

Copy `config.example.json` to `config.json` and edit it. The file uses the same schema as `benchmark-config.json` in `ee-release`; unused keys such as `run`, `sseTimeout`, and `scalingMatrix` are ignored. All test parameters are fixed in code.

- `target.apiUrl`: Dify Service API URL, e.g., `https://host/v1`.
- `target.insecureSkipTLSVerify`: set to `true` for self-signed certificates; skips TLS verification for both k6 and probe requests.
- `auth.streamingWorkflowToken` / `auth.emptyWorkflowToken`: API keys for the two apps. Each workload runs if its token is set. When left empty, read from `BENCHMARK_TOKEN_SSE_STREAM` / `BENCHMARK_TOKEN_EMPTY_WORKFLOW`.
- `inputs.workflowQuestion`: optional `question` input for the LLM workflow.
- `platform`: optional, Kubernetes only, used to distinguish crashes from rollouts: `{"namespace": "dify", "selector": "app=dify-api"}`. Queries pod state via `kubectl get pods` and requires `get`/`list` permissions on `pods`.

## Running

Local runs require k6 v1.8.x built with xk6-sse (see `server/hack/dockerfiles/benchmark/Dockerfile`), Python 3.10+, and `jinja2` (`pip3 install jinja2`; unit tests use only the Python standard library).

```bash
cd server/test/benchmark/capacity
python3 benchmark.py run --config config.json [--workloads sse_stream]
python3 benchmark.py report          # Regenerate reports from outputs/result.json
python3 -m unittest discover -s tests
```

Docker Compose (on the same network as Dify, accessed via nginx):

```bash
docker run --rm --network docker_default \
  -v $PWD/config.json:/app/benchmark/config.json:ro \
  -v $PWD/outputs:/app/benchmark/outputs \
  langgenius/dify-benchmark:<tag>
```

Kubernetes: see `server/hack/deploys/benchmark/k8s-job.yaml`. The reports are printed at the end of the Job logs.

Exit codes: `0` when every workload passes its soak; `1` when any workload is unstable or unreachable (reports are still written); `2` on configuration or runtime errors.

## Outputs

- `outputs/report.md`: report rendered from `templates/report.md.j2`, matching the metrics on the release page.
- `outputs/capacity.md`: detailed capacity search report, including per-step results, soak summary, and disruptions.
- `outputs/result.json`: full raw results; `python3 benchmark.py report` regenerates the reports above from this file.
- `outputs/manifest.json`: data backing `report.md`, also consumed by `generate_benchmark_report.py` in `ee-release` to merge multiple profiles into the release page report. `version` and `image` come from the `VERSION` and `BENCHMARK_IMAGE` environment variables. Metric definitions:
  - `ttfe`: TTFE distribution from the passed `load=1` search step (uncontended baseline), excluding `ping` events.
  - `events_per_s`, `connections`: from the `sse_stream` soak hold window. `avg` rate is averaged over the whole window, `max`/`min` come from ~10s buckets, and `connections` tracks open streams sampled every 2s (time-weighted average).
  - `empty_workflow`: from the `empty_workflow` soak hold window; QPS counts successful requests, while `duration_avg` includes failed requests.
  - If a workload has no soak data (e.g., unreachable) or any value in a metric group is missing, the entire group is omitted from `manifest.json` and hidden in `report.md`.
- `outputs/<workload>/timeline.jsonl`: one snapshot every 2s recording load, VUs, successful and failed requests (by failure kind), non-ping SSE events, dropped iterations, and open streams.
- `outputs/<workload>/<run>-k6.log`, `<run>-summary.json`
