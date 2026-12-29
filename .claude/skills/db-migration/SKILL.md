---
name: db-migration
description: Use when changing Enterprise or Audit Ent schemas, generating or editing Atlas SQL migrations under server/migrations, recalculating atlas.sum, or running/troubleshooting enterprise/audit database migrations.
---

# Database Migration Workflow (Enterprise & Audit)

Enterprise (`server/migrations/enterprise`) and Audit (`server/migrations/audit`) use versioned Atlas SQL migrations embedded into the `enterprise` and `audit` binaries, replacing runtime Ent `Schema.Create`.

## Scope & Runtime Model

- **Managed databases**: `enterprise` (`server/pkg/data/enterprise/schema`) and `audit` (`server/pkg/data/audit/schema`).
- **Supported engines**: PostgreSQL, MySQL 8, and TiDB. `postgres/` serves PostgreSQL; `mysql/` serves both MySQL and TiDB.
- **Startup behavior**: Both services run `migration.Startup(...)` before creating the Ent client. `DB_AUTO_MIGRATE` defaults to `true` (auto-applies pending migrations under a DB lease lock `<owner>_schema_lock` with `60s` TTL). Set `DB_AUTO_MIGRATE=false` to make startup check-only when migrations run in a separate initContainer or Job.
- **No `Schema.Create` in production**: Never call `client.Schema.Create(...)` from production code. `data.NewEnterpriseClientWithMigrateForTest` is for unit tests only.

## Authoring a Schema Change

1. **Edit the Ent schema** under `server/pkg/data/<owner>/schema/` (`owner` is `enterprise` or `audit`), keeping schemas compatible with PostgreSQL and MySQL/TiDB (see `.claude/skills/persistence/references/schema.md`).
2. **Regenerate Ent code**:

   ```bash
   make generate
   # or scoped to one owner:
   cd server && go generate ./pkg/data/enterprise   # or ./pkg/data/audit
   ```

3. **Generate paired SQL migrations and `atlas.sum`** (spins up ephemeral PostgreSQL and TiDB Docker containers automatically unless `MIGRATION_DEV_PG_URL` and `MIGRATION_DEV_TIDB_URL` are already exported):

   ```bash
   make migration NAME=<snake_case_name> DB=enterprise   # or DB=audit
   ```

   - For a hand-written / data-only migration with no Ent diff, pass `ARGS=-empty`:

     ```bash
     make migration NAME=backfill_example DB=enterprise ARGS=-empty
     ```

   - `mysql/` migrations **must** be generated against TiDB (not MySQL) so the generated DDL works on both MySQL 8 and TiDB.
   - `NAME` must match `^[a-z][a-z0-9]*(_[a-z0-9]+)*$` and cannot be a placeholder (`tmp`, `wip`, `test`, `changes`, `migration`).

4. **Review and (if needed) refine the generated SQL** in both `server/migrations/<owner>/postgres/<id>_<name>.sql` and `server/migrations/<owner>/mysql/<id>_<name>.sql`. After any manual edit to `.sql` files, recalculate `atlas.sum`:

   ```bash
   cd server && go run ./hack/migration hash -db enterprise   # or -db audit
   ```

5. **Validate before committing**:

   ```bash
   # Full check: checksums, lint, immutable history vs base, and PG + TiDB replay (requires Docker or dev URLs)
   make migration-check BASE=origin/main

   # Fast offline check without Docker (checksums, dialect ID parity, lint, immutable history)
   cd server && go run ./hack/migration check -base origin/main
   ```

   When changing migration mechanics or adding migrations that transform historical data, also run the real-DB integration and historical upgrade suites:

   ```bash
   make test-integration
   make test-upgrade
   ```

## Running Migrations (CLI & Operations)

Use the Makefile targets locally (reads `server/hack/configs/<db>/config.yaml` and `DB_*` env vars):

```bash
make migrate-status DB=enterprise   # read-only JSON status (no lock, no writes)
make migrate-check  DB=enterprise   # exits 0 only when state=managed with no pending/partial/unknown/mismatch
make migrate-up     DB=enterprise   # applies pending migrations (or adopts a legacy DB to baseline, then applies)
```

In containers or Kubernetes Jobs / initContainers, invoke the built binary directly (defaults: `-conf /app/config.yaml`, `-timeout 15m`):

```bash
/app/enterprise migrate status [-conf /app/config.yaml] [-timeout 15m]
/app/enterprise migrate check  [-conf /app/config.yaml] [-timeout 15m]
/app/enterprise migrate up     [-conf /app/config.yaml] [-timeout 15m]
# Same subcommands exist on /app/audit
```

## Rules & CI Guardrails

- **Published history is immutable**: Never edit or delete any `.sql` file or `baseline/tables.go` already on the base branch. Always add a new forward migration.
- **Dialect ID parity**: `postgres/` and `mysql/` must contain the exact same ordered list of 14-digit UTC version IDs. If a change applies to only one dialect, keep the paired file (e.g., `-- No schema changes for this dialect.`).
- **Strictly increasing IDs across rebases**: Every new migration ID must be greater than the base branch's maximum ID. If you rebase onto newer migrations on `main`, re-timestamp or regenerate your new migration and rerun `go run ./hack/migration hash -db <owner>`.
- **Destructive DDL requires an explicit contract comment**: Any `DROP TABLE`, `DROP COLUMN`, `DROP INDEX`, or `DROP CONSTRAINT` fails lint unless the file includes a `-- contract: <reason>` line explaining why the drop is safe.
- **No `CREATE INDEX CONCURRENTLY` on PostgreSQL**: PostgreSQL migration files execute inside a transaction, so `CONCURRENTLY` is rejected by lint.
- **No schema migrations on LTS branches**: `hack/migration check -base <ref> -lts` rejects any added migration.
- **Historical upgrade fixtures**: If a migration depends on or transforms legacy rows from pre-migration releases, update `server/test/upgrade/` so `enterprise-db-upgrade` verifies the upgrade path on PostgreSQL, MySQL, and TiDB.
