// One k6 process runs one load staircase. The Python controller passes the
// plan in BENCH_PLAN, polls the REST API for per-step submetrics, and stops
// the run early when a step fails.
import exec from 'k6/execution';
import { Counter, Trend } from 'k6/metrics';
import { sleep } from 'k6';
import { streamWorkflow } from './sse.js';

const PLAN = JSON.parse(__ENV.BENCH_PLAN);
const TOKEN = __ENV.BENCH_TOKEN;

const FAIL_KINDS = ['conn', 'timeout', 'gateway', 'rate_limited', 'http_4xx', 'http_5xx', 'workflow_failed', 'incomplete', 'other'];
// Connection-level failures return instantly; without a pause every VU would
// spin against a restarting target and knock it over again.
const BACKOFF_KINDS = new Set(['conn', 'gateway']);

const started = new Counter('req_started');
const ok = new Counter('req_ok');
const fail = new Counter('req_fail');
const duration = new Trend('req_ms', true);
const ttfe = new Trend('ttfe_ms', true);

// Hold windows in seconds since scenario start. Requests issued during a ramp
// are tagged "ramp" and excluded from step evaluation.
const WINDOWS = [];
let cursor = 0;
PLAN.steps.forEach((s, i) => {
  cursor += s.ramp;
  WINDOWS.push([cursor, cursor + s.hold, String(i)]);
  cursor += s.hold;
});

function currentStep() {
  const elapsed = (Date.now() - exec.scenario.startTime) / 1000;
  const w = WINDOWS.find(([from, to]) => elapsed >= from && elapsed < to);
  return w ? w[2] : 'ramp';
}

function stages() {
  return PLAN.steps.flatMap((s) => [
    { duration: `${s.ramp}s`, target: s.load },
    { duration: `${s.hold}s`, target: s.load },
  ]);
}

const gracefulStop = `${PLAN.timeoutSeconds + 5}s`;
const scenario = PLAN.executor === 'vus'
  ? { executor: 'ramping-vus', startVUs: 0, stages: stages(), gracefulStop }
  : {
    executor: 'ramping-arrival-rate', startRate: 0, timeUnit: '1s', stages: stages(), gracefulStop,
    preAllocatedVUs: PLAN.preAllocatedVUs, maxVUs: PLAN.maxVUs,
  };

// A threshold that always passes is the only way to make k6 track a
// submetric, which is what exposes per-step values on GET /v1/metrics.
const thresholds = {};
PLAN.steps.forEach((_, i) => {
  thresholds[`req_started{step:${i}}`] = ['count>=0'];
  thresholds[`req_ok{step:${i}}`] = ['count>=0'];
  thresholds[`req_fail{step:${i}}`] = ['count>=0'];
  thresholds[`req_fail{step:${i},kind:conn}`] = ['count>=0'];
  thresholds[`req_fail{step:${i},kind:gateway}`] = ['count>=0'];
  thresholds[`req_ms{step:${i}}`] = ['p(95)>=0'];
  thresholds[`ttfe_ms{step:${i}}`] = ['p(95)>=0'];
});
FAIL_KINDS.forEach((kind) => { thresholds[`req_fail{kind:${kind}}`] = ['count>=0']; });

export const options = {
  scenarios: { [PLAN.workload]: scenario },
  thresholds,
  insecureSkipTLSVerify: Boolean(PLAN.insecureSkipTLSVerify),
  summaryTrendStats: ['avg', 'min', 'med', 'p(90)', 'p(95)', 'p(99)', 'max'],
};

export default function () {
  const step = currentStep();
  const tags = { step };
  started.add(1, tags);
  const t0 = Date.now();
  const request = { url: `${PLAN.apiUrl}/workflows/run`, token: TOKEN, inputs: PLAN.inputs, timeoutSeconds: PLAN.timeoutSeconds, user: `bench-${exec.vu.idInTest}` };
  const result = streamWorkflow(request);
  duration.add(Date.now() - t0, tags);
  if (result.ttfeMs !== undefined) ttfe.add(result.ttfeMs, tags);
  if (!result.failKind) {
    ok.add(1, tags);
    return;
  }
  fail.add(1, { step, kind: result.failKind });
  if (BACKOFF_KINDS.has(result.failKind)) sleep(1);
}

export function handleSummary(data) {
  const keep = Object.fromEntries(Object.entries(data.metrics)
    .filter(([name]) => /^(req_|ttfe_ms|sse_event|sse_conn_|dropped_iterations)/.test(name))
    .map(([name, m]) => [name, m.values]));
  return { [__ENV.BENCH_SUMMARY]: JSON.stringify({ metrics: keep }) };
}
