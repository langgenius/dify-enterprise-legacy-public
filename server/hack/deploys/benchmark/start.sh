#!/usr/bin/env bash
set -uo pipefail

CONFIG=${CONFIG:-/app/benchmark/config.json}
OUTPUTS_DIR=${OUTPUTS_DIR:-/app/benchmark/outputs}

if [ ! -f "${CONFIG}" ]; then
  echo "CONFIG not found: ${CONFIG} (mount a config file, see config.example.json)"
  exit 2
fi

# Exit codes: 0 every workload passed its soak, 1 a workload is unstable or
# unreachable (report still written), 2 invalid configuration.
# Run in the background and forward SIGTERM/SIGINT: as PID 1, bash would
# otherwise ignore them and `docker stop` / Job deletion would end in SIGKILL.
python3 /app/benchmark/benchmark.py run \
  --config "${CONFIG}" \
  --outputs "${OUTPUTS_DIR}" \
  --k6-bin /usr/local/bin/k6 \
  "$@" &
child=$!
trap 'kill -TERM "$child" 2>/dev/null' TERM INT
wait "$child"
status=$?
# A trapped signal interrupts `wait`; keep waiting for the real exit status.
while kill -0 "$child" 2>/dev/null; do
  wait "$child"
  status=$?
done

# Also print the reports so they survive in container / Job logs.
for report in capacity.md report.md; do
  if [ -f "${OUTPUTS_DIR}/${report}" ]; then
    echo
    cat "${OUTPUTS_DIR}/${report}"
  fi
done
exit $status
