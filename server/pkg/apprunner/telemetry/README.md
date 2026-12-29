# AppRunner telemetry

This package emits AppRunner business telemetry using the same event names, status vocabulary, metric names, and query dimensions as Dify Enterprise telemetry.

The detailed field contract is documented in [telemetry-data-dictionary.md](../../../../docs/app-runner/telemetry-data-dictionary.md).

## Signal model

```text
production workflow
        |
        +-- dify.workflow.run ---- span + OTLP log + metrics
        |
        +-- dify.node.execution -- span + optional stdout log + metrics
        |
        `-- advanced chat only
            `-- dify.message.run -- optional stdout log + metrics

debugger workflow
        `-- no business telemetry
```

Workflow, node, and message are three views of the same execution. Token queries must select one `operation_type`:

- `workflow`: total business consumption
- `message`: chat-turn analysis
- `node_execution`: per-node drilldown

Never sum all three operation types.

## Business and runtime signals

Business telemetry is always emitted for production runs when AppRunner observability is enabled. Runtime telemetry is independent and disabled by default.

| Configuration | Default | Effect |
| --- | --- | --- |
| `runtime_signals_enabled` | `false` | Enables AppRunner HTTP, worker, IPC, reconcile, revision-load, control-plane, and process runtime metrics/spans. |
| `telemetry_logs_stdout_enabled` | `true` | Enables structured stdout mirrors for workflow, node, and message business events. It does not disable business spans, metrics, or the workflow OTLP log. |
| `include_content` | `false` | Emits inputs, outputs, query, prompt, and completion content. When disabled, the fields contain `ref:*` values. |

The environment variables used by AppDeploy are:

- `APP_RUNNER_OTEL_RUNTIME_SIGNALS_ENABLED`
- `APP_RUNNER_TELEMETRY_LOGS_STDOUT_ENABLED`
- `APP_RUNNER_OTEL_INCLUDE_CONTENT`

Invalid boolean or sampling values fail Enterprise startup. They are not replaced with defaults.

## Destinations

| Signal | Destination |
| --- | --- |
| `dify.workflow.run` OTLP log | `difyeeapprunnerlog` exporter, then `app_runner_logs` |
| Workflow and node spans | Configured OTLP traces backend, such as Tempo |
| Business metrics | Configured OTLP metrics backend and the existing metric readers/exporters |
| Structured stdout logs | Container stdout and the cluster log pipeline, if one is installed |

The collector persistence exporter accepts only `dify.workflow.run` records carrying `dify.runner=apprunner`. Node and message events never enter the workflow interaction table.

## Resource identity

Managed AppRunner telemetry uses:

- `service.name=langgenius/apprunner`
- `service.version=<AppRunner image build version>`
- `service.instance.id=<registered AppRunner UUID>`

`APP_RUNNER_ID` is mandatory for a managed AppRunner and must be a UUID. Kubernetes and Docker Compose provisioning both inject the registered runner ID; there is no hostname fallback.

## Content and correlation

Business trace and span IDs are deterministically derived from the workflow run and node execution UUIDs through `pkg/otel/difyid`. Structured stdout records also carry `trace_id`, `span_id` where applicable, `tenant_id`, and `user_id` so a log query can join them to the corresponding trace.

With content disabled, values remain queryable without exposing payloads:

- workflow: `ref:workflow_run_id=<uuid>`
- node: `ref:node_execution_id=<uuid>`
- message: `ref:message_id=<uuid>`

## AppRunner-only fields

The business contract follows Dify. A small set of AppRunner extensions remains because the Enterprise persistence and deployment model requires them:

- `dify.runner=apprunner`
- `dify.workflow.created_by_role`
- `apprunner.revision_id`
- `apprunner.environment_id`
- `apprunner.deployment_id`

These fields are log/span attributes only. They are not added as metric labels.
