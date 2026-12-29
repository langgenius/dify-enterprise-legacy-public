#!/usr/bin/env bash
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/env.sh"

containers=()
cleanup() {
  for name in "${containers[@]}"; do docker rm -f "$name" >/dev/null; done
}
trap cleanup EXIT
if [[ -z ${MIGRATION_DEV_PG_URL:-} ]]; then
  name="enterprise-migration-pg-$$"
  docker run -d --name "$name" -e POSTGRES_PASSWORD=test -p 127.0.0.1::5432 postgres:15.15-alpine >/dev/null
  containers+=("$name")
  port=$(docker port "$name" 5432/tcp | cut -d: -f2)
  export MIGRATION_DEV_PG_URL="postgres://postgres:test@127.0.0.1:$port/postgres?sslmode=disable"
  export ENTERPRISE_TEST_DB_ENGINE=postgres ENTERPRISE_TEST_DB_ADMIN_DSN="$MIGRATION_DEV_PG_URL"
  (cd "$ENTERPRISE_ROOT" && go run ./test/testdb/ready)
fi
if [[ -z ${MIGRATION_DEV_TIDB_URL:-} ]]; then
  name="enterprise-migration-tidb-$$"
  docker run -d --name "$name" -p 127.0.0.1::4000 pingcap/tidb:v7.5.6 --store=unistore --path=/tmp/tidb >/dev/null
  containers+=("$name")
  port=$(docker port "$name" 4000/tcp | cut -d: -f2)
  export MIGRATION_DEV_TIDB_URL="mysql://root@127.0.0.1:$port/mysql"
  export ENTERPRISE_TEST_DB_ENGINE=tidb ENTERPRISE_TEST_DB_ADMIN_DSN="root:@tcp(127.0.0.1:$port)/mysql?parseTime=true"
  (cd "$ENTERPRISE_ROOT" && go run ./test/testdb/ready)
fi
cd "$ENTERPRISE_ROOT"
go run ./hack/migration "$@"
