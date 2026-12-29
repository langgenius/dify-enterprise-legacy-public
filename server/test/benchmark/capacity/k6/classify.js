// Maps a transport outcome to a failure kind; '' means the transport succeeded.
// The controller treats conn + gateway bursts as "target went away".
export function classifyTransport(status, error) {
  // Check the status first: xk6-sse also reports nginx's HTML 502 page as an
  // "unknown event" error.
  if (status === 429) return 'rate_limited';
  if (status === 502 || status === 503 || status === 504) return 'gateway';
  if (status >= 500) return 'http_5xx';
  if (status >= 400) return 'http_4xx';
  if (error) {
    if (/timeout|deadline/i.test(error)) return 'timeout';
    if (/refused|reset|EOF|broken pipe|no such host|dial|connect/i.test(error)) return 'conn';
    return 'other';
  }
  if (status !== 200) return 'other';
  return '';
}
