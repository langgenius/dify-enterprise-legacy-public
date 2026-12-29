# pkg/observability

In-process OpenTelemetry SDK initialization and observability utilities.

## Structure

```
observability/
├── observability.go     # Observability type: Setup / Shutdown lifecycle
├── trace/
│   ├── provider.go      # TracerProvider (OTLP/gRPC exporter + sampler)
│   ├── middleware.go     # Kratos middleware: OTel span creation & propagation
│   ├── traceparent.go    # W3C traceparent parsing / formatting
│   └── context.go        # trace_id / span_id context keys
├── metrics/
│   ├── provider.go      # MeterProvider (OTLP/gRPC exporter)
│   └── red.go           # RED metrics Kratos middleware
└── db/
    └── driver.go        # Ent instrumented DB driver (trace + connection pool metrics)
```

## Design

- The `Observability` object encapsulates `Setup` / `Shutdown`. It is initialized in `main` before Wire construction and registered for graceful shutdown via `kratos.AfterStop`.
- Sub-packages are organized by signal type: `trace/`, `metrics/`, `db/`. Each is self-contained; the parent package `observability.go` orchestrates them.
- `trace/context.go` owns the trace_id/span_id context keys. `pkg/util/log` reads them unidirectionally for log output — no reverse dependency.

## DB Instrumentation

Ent offers two extension points for observability:

| Approach | Level | Captures |
|----------|-------|----------|
| **`dialect.Driver` wrapper** | SQL | Every query, exec, transaction — including migrations and raw SQL |
| Ent Hooks (`ent.Hook`) | Entity/Mutation | Only entity-level operations (Create, Update, Delete) via Ent builders |

We use the **Driver wrapper** (`db/driver.go`). It implements `dialect.Driver` and decorates the inner driver returned by `entsql.OpenDB`:

```
sql.Open -> entsql.OpenDB -> instrumentedDriver (our wrapper) -> ent.NewClient
```

This is the recommended approach for OTel DB instrumentation because:

- **Full coverage**: captures all SQL including schema migrations, raw queries, and transactions — not just Ent builder operations.
- **OTel semantic conventions**: naturally maps to `db.system`, `db.name`, `db.statement`, `db.operation` attributes at the SQL level.
- **Transaction spans**: creates a parent span for `BEGIN`...`COMMIT`/`ROLLBACK` with child spans for each statement within.
- **Connection pool metrics**: has access to `sql.DB.Stats()` for pool gauge/counter reporting.
- **Slow query detection**: logs a warning and adds an OTel span event when a query exceeds the configured threshold.

Ent Hooks are better suited for **business-level auditing** (e.g. "who changed which entity") rather than database-level observability.

## Transaction vs Non-transaction Semantics

- **Non-transaction SQL (`Exec`/`Query`)**: each statement has its own span and is ended immediately after execution. This path is independent from `Commit`/`Rollback`.
- **Transaction SQL (`Tx`)**: a parent tx span is created and statement spans are emitted as children under it.
- **Commit success**: tx span ends normally.
- **Commit failure**: tx span records error but does not end immediately; it is expected to be closed by a follow-up `Rollback` so all tx outcomes are correlated in one span.
- **Rollback path**: always marks `db.tx.rollback=true`; if rollback fails, the tx span is marked as `Error` and records the rollback error, then closes.

Operational note:

- If application code does not call `Rollback` after a `Commit` failure, the tx span may remain unclosed. Recommended transaction template is to `defer Rollback()` and then call `Commit()` explicitly on success paths.
