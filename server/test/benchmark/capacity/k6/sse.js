import sse from 'k6/x/sse';
import { Counter } from 'k6/metrics';
import { classifyTransport } from './classify.js';

// xk6-sse's own sse_event also counts pings; these feed the release report.
const events = new Counter('sse_events');
// Active streams = opened - closed, sampled by the controller every poll.
const connOpen = new Counter('sse_conn_open');
const connClose = new Counter('sse_conn_close');

const TERMINAL_EVENT = /"event":\s*"(workflow_finished|error)"/;
const FAILED_STATUS = new Set(['failed', 'stopped']);

// Streams one workflow run until workflow_finished. Returns { failKind, ttfeMs }.
export function streamWorkflow(req) {
  const t0 = Date.now();
  let ttfeMs;
  let finished = false;
  let workflowFailed = false;
  let streamError = '';
  let opened = false;

  const res = sse.open(req.url, {
    method: 'POST',
    timeout: `${req.timeoutSeconds}s`,
    headers: {
      'Content-Type': 'application/json',
      'Cache-Control': 'no-cache',
      Authorization: `Bearer ${req.token}`,
    },
    body: JSON.stringify({ inputs: req.inputs, response_mode: 'streaming', user: req.user }),
  }, (client) => {
    client.on('open', () => {
      opened = true;
      connOpen.add(1);
    });
    client.on('event', (event) => {
      // Dify keeps idle streams alive with ping; it is not workflow output.
      if (event.name === 'ping') return;
      events.add(1);
      if (ttfeMs === undefined) ttfeMs = Date.now() - t0;
      const match = event.data && TERMINAL_EVENT.exec(event.data);
      if (!match) return;
      if (match[1] === 'error') {
        workflowFailed = true;
      } else {
        finished = true;
        const data = JSON.parse(event.data);
        workflowFailed = FAILED_STATUS.has(data.data && data.data.status);
      }
      client.close();
    });
    // xk6-sse reports a mid-stream read error (e.g. the timeout) but leaves
    // the stream open, which would park the VU until the test ends.
    client.on('error', (err) => {
      // Closing after the terminal event can race a "read on closed body" error.
      if (finished || workflowFailed) return;
      streamError = String(err && err.error ? err.error() : err);
      client.close();
    });
  });

  // sse.open returns once the stream is closed.
  if (opened) connClose.add(1);

  let failKind = classifyTransport(res.status, res.error || streamError);
  if (!failKind && workflowFailed) failKind = 'workflow_failed';
  if (!failKind && !finished) failKind = 'incomplete';
  return { failKind, ttfeMs };
}
