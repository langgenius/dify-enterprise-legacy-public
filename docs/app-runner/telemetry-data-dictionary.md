# AppRunner telemetry data dictionary

This document defines the business telemetry emitted by AppRunner. Event names and business fields follow the current Dify Enterprise data-push contract for workflow, node, and advanced-chat message telemetry. AppRunner intentionally keeps the verified ingress channel in `dify.invoke_from` as `web-app` or `service-api` instead of normalizing it to Dify's current producer values.

## Execution model

```text
                         OTLP traces
                      +---------------> Tempo or customer backend
                      |
AppRunner run --------+-- business metrics --> Prometheus / metric exporters
  |                   |
  |                   +-- workflow OTLP log --> difyeeapprunnerlog --> Enterprise DB
  |                   |
  |                   `-- optional structured stdout --> cluster log pipeline
  |
  +-- workflow event       operation_type=workflow
  +-- node events          operation_type=node_execution
  `-- chat message event   operation_type=message
```

Advanced Chat emits all three layers. They are different views of one execution, not three independent token costs.

For total usage, query `operation_type="workflow"`. Use `message` for chat-turn analysis and `node_execution` for node drilldown. Never sum all three.

The debugger path emits none of these business events.

## Resource attributes

| Key | Value |
| --- | --- |
| `service.name` | `langgenius/apprunner` |
| `service.version` | AppRunner image build version injected into `main.Version` |
| `service.instance.id` | registered AppRunner UUID from `APP_RUNNER_ID` |

Release tags become the service version when the image is built from an exact tag; development images use the build commit identifier. Managed startup rejects a missing or invalid `APP_RUNNER_ID`.

## Events

| Event | Span | Structured log | Metrics |
| --- | --- | --- | --- |
| `dify.workflow.run` | yes | OTLP log always; stdout mirror configurable | yes |
| `dify.node.execution` | yes | stdout, configurable | yes |
| `dify.message.run` | no | stdout, configurable | yes |

`dify.workflow.run` and `dify.node.execution` use `dify.event.signal=span_detail`. `dify.message.run` uses `dify.event.signal=metric_only`.

## Workflow run

Production workflow and Chatflow runs emit the same workflow event.

| Key | Source or value |
| --- | --- |
| `dify.event.name` | `dify.workflow.run` |
| `dify.trace_id` | request trace ID; workflow run ID when the request has none |
| `dify.tenant_id` | deployment tenant ID |
| `dify.app_id` | deployed app ID |
| `dify.workflow.id` | workflow ID |
| `dify.workflow.run_id` | workflow run ID |
| `dify.workflow.version` | deployed published workflow version |
| `dify.workflow.status` | engine status; an unreported terminal is emitted as `abandoned` |
| `dify.workflow.error` | error text; empty string on success |
| `dify.workflow.elapsed_time` | terminal elapsed time in seconds |
| `dify.workflow.total_steps` | terminal node-run step count |
| `gen_ai.usage.input_tokens` | terminal `llm_usage.prompt_tokens` when present |
| `gen_ai.usage.output_tokens` | terminal `llm_usage.completion_tokens` when present |
| `gen_ai.usage.total_tokens` | terminal total token count |
| `gen_ai.user.id` | verified runtime user ID |
| `dify.invoked_by` | `account:<id>` or `end_user:<id>` |
| `dify.invoke_from` | verified ingress channel: `web-app` or `service-api` |
| `dify.conversation.id` | Chatflow only |
| `dify.message.id` | Chatflow only |
| `dify.workflow.inputs` | content or `ref:workflow_run_id=<uuid>` |
| `dify.workflow.outputs` | content or the same reference |
| `dify.workflow.query` | Chatflow query or the same reference |

Workflow token totals come from the Python runtime's authoritative terminal `llm_usage`. They are not reconstructed by summing node events, because node telemetry can be dropped independently.

The workflow OTLP log also carries these AppRunner persistence dimensions:

| Key | Purpose |
| --- | --- |
| `dify.runner=apprunner` | collector exporter selection gate |
| `dify.workflow.created_by_role` | Enterprise interaction ownership, `account` or `end_user` |
| `apprunner.revision_id` | deployed revision |
| `apprunner.environment_id` | AppDeploy environment |
| `apprunner.deployment_id` | AppDeploy deployment |

These dimensions are not metric labels.

## Node execution

One event is emitted for each completed production node telemetry frame. Debugger frames are discarded.

| Key | Source or value |
| --- | --- |
| `dify.event.name` | `dify.node.execution` |
| `dify.trace_id` | request trace ID; workflow run ID when absent |
| `dify.tenant_id`, `dify.app_id` | deployment identity |
| `dify.workflow.id`, `dify.workflow.run_id` | workflow identity |
| `dify.node.execution_id` | Graphon node execution ID |
| `dify.node.index` | one-based node-start order within the run |
| `dify.node.id`, `dify.node.type`, `dify.node.title` | Graphon node metadata |
| `dify.node.status`, `dify.node.error` | terminal node result; error-strategy exceptions remain `exception` with their error text |
| `dify.node.elapsed_time` | end minus start, in seconds |
| `dify.node.invoked_by` | `account:<id>` or `end_user:<id>` |
| `dify.invoke_from` | verified ingress channel: `web-app` or `service-api` |
| `dify.conversation.id`, `dify.message.id` | Chatflow only |
| `gen_ai.request.model`, `gen_ai.provider.name` | model metadata when the node reports it |
| `gen_ai.usage.input_tokens`, `output_tokens`, `total_tokens` | node usage when reported |
| `dify.node.iteration_id`, `iteration_index` | iteration context when present |
| `dify.node.loop_id`, `loop_index` | loop context when present |
| `dify.node.parallel_id` | parallel context when present |
| `dify.node.inputs`, `outputs`, `process_data` | content or `ref:node_execution_id=<uuid>` |
| `gen_ai.prompt`, `gen_ai.completion` | content or the same reference |

The node index uses the same semantics as Dify persistence: a one-based counter assigned when Graphon starts each node. Plugin, credential, dataset, app-name, and workspace-name fields remain omitted when AppRunner has no authoritative source.

## Advanced-chat message

A Chatflow turn emits one message event in addition to its workflow and node events.

| Key | Source or value |
| --- | --- |
| `dify.event.name` | `dify.message.run` |
| `dify.event.signal` | `metric_only` |
| `dify.message.id`, `dify.conversation.id` | chat ledger identity |
| `dify.workflow.run_id`, `dify.workflow.id` | underlying workflow |
| `dify.tenant_id`, `dify.app_id` | deployment identity |
| `dify.conversation.mode` | `advanced-chat` |
| `dify.message.status` | `normal` or `error` |
| `dify.message.error` | failure text; empty on normal completion or stop |
| `dify.message.duration` | terminal elapsed time in seconds |
| `dify.message.time_to_first_token` | terminal `llm_usage.time_to_first_token`, when present |
| `dify.message.from_source` | `api` |
| `dify.message.from_end_user_id` | verified production end-user ID |
| `dify.message.from_account_id` | empty; debugger/account runs do not emit business telemetry |
| `dify.invoke_from` | verified ingress channel: `web-app` or `service-api` |
| `gen_ai.usage.input_tokens`, `output_tokens`, `total_tokens` | terminal message usage |
| `dify.message.inputs`, `dify.message.outputs` | content or `ref:message_id=<uuid>` |

No message-level model or provider is guessed from the last LLM node.

## Metrics

Business metrics remain enabled independently of runtime signals.

| Metric | Operation |
| --- | --- |
| `dify.requests.total` | workflow, node, and message request counts |
| `dify.errors.total` | workflow/node/message events carrying an error |
| `dify.workflow.duration` | workflow duration |
| `dify.node.duration` | node duration |
| `dify.message.duration` | message duration |
| `dify.message.time_to_first_token` | message TTFT |
| `dify.tokens.total` | total tokens |
| `dify.tokens.input` | prompt/input tokens |
| `dify.tokens.output` | completion/output tokens |

Every token metric has exactly these labels, including empty strings for unavailable values:

| Label | Workflow | Node | Message |
| --- | --- | --- | --- |
| `tenant_id` | tenant | tenant | tenant |
| `app_id` | app | app | app |
| `operation_type` | `workflow` | `node_execution` | `message` |
| `model_provider` | empty | reported provider | empty |
| `model_name` | empty | reported model | empty |
| `node_type` | empty | reported node type | empty |

Runner, environment, deployment, revision, conversation, message, workflow-run, and user IDs are not metric labels.

## Configuration

Proto: `Server.Observability` in `server/pkg/apis/app-runner-conf/v1/app_runner_conf.proto`.

| Field | Default | Meaning |
| --- | --- | --- |
| `enabled` | deployment setting | initializes OTLP providers |
| `otlp_endpoint` | required when enabled | shared OTLP endpoint; gRPC commonly uses `grpc://<service>:4317` |
| `otlp_protocol` | `grpc` | `grpc` or `http/protobuf` |
| `traces_sampler_ratio` | `1` | business and runtime trace sampling ratio |
| `include_content` | `false` | payload content gate |
| `runtime_signals_enabled` | `false` | AppRunner runtime spans and metrics |
| `telemetry_logs_stdout_enabled` | `true` | structured business stdout logs |

The stdout switch does not disable the workflow OTLP persistence log, business spans, or business metrics. The runtime switch does not disable any Dify business signal.
