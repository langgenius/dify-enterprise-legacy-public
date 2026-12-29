#!/usr/bin/env bash
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/env.sh"

# CI supplies its own services. Local runs create disposable, pinned containers.
if [[ -n ${ENTERPRISE_TEST_DB_ADMIN_DSN:-} ]]; then
  cd "$ENTERPRISE_ROOT"
  DB_TEST_REQUIRED=1 go test -tags=integration -count=1 -v ${PACKAGES:-./pkg/data/migration ./pkg/enterprise/data ./pkg/audit/data} "$@"
  exit
fi

containers=()
cleanup() {
  local status=$?
  for container in "${containers[@]}"; do
    if ((status)); then docker logs "$container" >&2; fi
    docker rm -f "$container" >/dev/null
  done
}
trap cleanup EXIT
for engine in ${ENGINES:-postgres mysql tidb}; do
  name="enterprise-test-${engine}-$$"
  case "$engine" in
    postgres)
      docker run -d --name "$name" -e POSTGRES_PASSWORD=test -p 127.0.0.1::5432 postgres:15.15-alpine >/dev/null
      port=5432
      ;;
    mysql)
      docker run -d --name "$name" -e MYSQL_ROOT_PASSWORD=test -p 127.0.0.1::3306 mysql:8.0.44 >/dev/null
      port=3306
      ;;
    tidb)
      docker run -d --name "$name" -p 127.0.0.1::4000 pingcap/tidb:v7.5.6 --store=unistore --path=/tmp/tidb >/dev/null
      port=4000
      ;;
    *) echo "Unsupported engine: $engine" >&2; exit 1 ;;
  esac
  containers+=("$name")
  hostport=$(docker port "$name" "$port/tcp" | cut -d: -f2)
  export ENTERPRISE_TEST_DB_ENGINE=$engine
  if [[ $engine == postgres ]]; then
    export ENTERPRISE_TEST_DB_ADMIN_DSN="postgres://postgres:test@127.0.0.1:$hostport/postgres?sslmode=disable"
  else
    password=test
    [[ $engine != tidb ]] || password=''
    export ENTERPRISE_TEST_DB_ADMIN_DSN="root:$password@tcp(127.0.0.1:$hostport)/mysql?parseTime=true"
  fi
  (cd "$ENTERPRISE_ROOT" && go run ./test/testdb/ready)
  (cd "$ENTERPRISE_ROOT" && DB_TEST_REQUIRED=1 go test -tags=integration -count=1 -v ${PACKAGES:-./pkg/data/migration ./pkg/enterprise/data ./pkg/audit/data} "$@")
  docker rm -f "$name" >/dev/null
  containers=()
done
