# Sandbox Gateway

The sandbox gateway is the control plane for agent sandboxes. It provisions and
reaps `SandboxClaim` resources, proxies data-plane traffic, and implements Home
Snapshots and OSS Workspace Cold Storage.

Config lives at `server/hack/configs/sandbox-gateway/config.yaml`; every value
below is overridable by the environment variable shown next to it.

## Runtime Connection

All shellctl callers — Home Snapshots, Workspace Cold Storage, and the `/proxy`
data plane — share one connection block at `server.sandbox_gateway.runtime`.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `port` | `SANDBOX_RUNTIME_PORT` | `5004` | Shellctl HTTP port for Home Snapshots and the default target for `/proxy`. `X-Sandbox-Port` can override the proxy target. |
| `auth_token` | `SANDBOX_RUNTIME_AUTH_TOKEN` | empty | Sent as `Authorization: Bearer <token>` for Home Snapshots and for `/proxy` requests to `runtime.port`. On that port it overrides caller-supplied authorization. An empty token does not inject authorization on either path. |

The Helm chart renders this block from `sandboxGateway.runtimePort` and the
`SANDBOX_RUNTIME_AUTH_TOKEN` placeholder. Gateway images and charts must be
upgraded together: older charts render the removed `home_snapshot.runtime_port`
/ `home_snapshot.runtime_auth_token` keys, which this gateway ignores.

When enabling runtime auth, set `SANDBOX_RUNTIME_AUTH_TOKEN` on the gateway
and the same token as `SHELLCTL_AUTH_TOKEN` on all shellctl pods, including
those created from the warm-pool SandboxTemplate — note the current Helm
SandboxTemplate is not wired for it by default. Use a dedicated
runtime-only secret, not the gateway's inner API key. Roll out gateway
support before requiring auth on the runtime. `/proxy` still requires the
inner API key on inbound requests and never injects the runtime token when
forwarding to a different port.

## Home Snapshots

A Home Snapshot is an immutable copy of a sandbox's Home directory in object
storage. Two operations use it:

- `POST /v1/sandboxes/{sandbox_id}/home-snapshots` saves the sandbox's Home and
  returns a snapshot ref (`<tenant_id>/<agent_id>/<home_snapshot_id>`).
- `POST /v1/sandboxes` with `home_snapshot_ref` set creates a sandbox and
  restores that snapshot into it before returning. If the restore fails the
  gateway deletes the sandbox it just created and returns the error — a create
  with a ref never returns a sandbox with a half-populated Home, and never
  silently falls back to an empty one.

`DELETE /v1/home-snapshots/{snapshot_ref}` removes every artifact stored under
the ref and is idempotent.

### How the data plane works

The gateway talks to the sandbox runtime's own HTTP API. For each operation it
resolves the sandbox's pod IP from the `SandboxClaim` informer cache, then calls
`POST /v1/snapshot/save` or `POST /v1/snapshot/restore` on that pod. Snapshots
no longer run `tar` through the Kubernetes exec API; what they need instead is
direct pod-IP reachability to `runtime.port`. A `NetworkPolicy` that blocks
gateway-to-pod traffic on that port breaks snapshots with `sandbox_not_found`.

Save is streamed: the runtime answers `200` before it knows whether the walk
will succeed, and reports the verdict in HTTP trailers. The gateway verifies
both the success trailer and the SHA-256 the runtime computed over the stream
before it writes anything to object storage. A truncated or aborted stream is
never persisted.

### Configuration

All keys below live under `server.sandbox_gateway.home_snapshot`.

The Env column names the variable in the reference config at
`server/hack/configs/sandbox-gateway/config.yaml`, which binds each key as
`${VAR:default}`. **A Helm deployment does not use that file.** The chart
renders literal values into the ConfigMap, and kratos only reads the
environment through `${VAR}` placeholders, so setting these variables on the
pod does nothing there — change them through the chart's
`sandboxGateway.homeSnapshot.*` values instead.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `enabled` | `SANDBOX_HOME_SNAPSHOT_ENABLED` | `true` | When false, all snapshot endpoints return `snapshot_storage_not_configured` (501). |
| `storage` | `STORAGE_TYPE`, `STORAGE_BUCKET_NAME`, and a per-backend prefix | unset | Required for Home Snapshots. The reference YAML lists each backend's credential variables and the local storage path. Unset or invalid storage makes Home Snapshot endpoints return `snapshot_storage_not_configured`. When enabled Workspace cold storage uses this backend as its fallback, the gateway also applies the cold storage startup checks below. |
| `key_prefix` | `SANDBOX_HOME_SNAPSHOT_KEY_PREFIX` | `home-snapshots/` | A trailing `/` is appended if missing. |
| `max_size_bytes` | `SANDBOX_HOME_SNAPSHOT_MAX_SIZE_BYTES` | `67108864` (64 MiB) | See below. |
| `max_concurrent` | `SANDBOX_HOME_SNAPSHOT_MAX_CONCURRENT` | `4` | Saves and restores running at once, gateway-wide. Saves and restores share the budget. Requests past it get `429 snapshot_busy` immediately; they are not queued. |
| `snapshot_timeout` | `SANDBOX_HOME_SNAPSHOT_TIMEOUT` | `30s` | Deadline for the sandbox runtime call. Object storage reads and writes happen outside it and are not covered. |
| `excludes` | — | empty | Extra Home entries to leave out of an archive, as gitignore patterns (`*.log`, `**/node_modules`, `/build`, `!keep`). Config file only, no env binding. Sent to the runtime on every save; the runtime's own defaults apply regardless and cannot be negated. |
Two related values live outside this block and matter here:

- `server.http.timeout` (`SERVER_TIMEOUT`, default `800s`) must stay above
  `sandbox_ready_timeout` + `snapshot_timeout`, because a create-with-ref does
  both inside one request. Raising `snapshot_timeout` without raising
  `SERVER_TIMEOUT` reintroduces a silent cap: the HTTP request dies first and
  the caller sees a timeout instead of the real outcome.
- The gateway refreshes the sandbox's inactivity key during a snapshot
  operation (and self-heals an evicted Redis lease via `SET NX` when the bound
  Claim is still published and Ready; `suspending:<claimName>`, `backoff:`, and
  `blocked:` markers block `SET NX` so in-flight or paused suspensions cannot
  be reopened). A Home Snapshot request also wakes a suspended sandbox before
  starting its snapshot timeout.

### The size limit is enforced only by the gateway

`max_size_bytes` is the **only** cap on a Home Snapshot. The sandbox runtime
streams the archive without a limit of its own, by design — it cannot know the
operator's storage budget. The gateway reads at most `max_size_bytes` and
aborts the connection the moment the stream goes past it, so the runtime stops
walking Home instead of finishing a save nobody will keep. The caller gets
`413 snapshot_size_exceeded` and nothing is written to object storage.

An archive of exactly `max_size_bytes` is accepted; only strictly more is
rejected.

The default is 64 MiB. If your sandboxes legitimately carry more than that in
Home, raise `max_size_bytes` — the failure is a hard error, not a truncated
snapshot — but read the memory note below first.

**Raising `max_size_bytes` costs gateway pod memory, not just a bigger
allowance.** The gateway holds each archive fully in memory: `Save` buffers
the whole stream before writing to object storage, and `Restore` loads the
whole object into a `[]byte` before sending it to the runtime. Streaming is not
available — the object-storage SDK takes and returns whole `[]byte` values, so
buffering is forced.

`max_concurrent` is what bounds this. It caps how many saves and restores run
at once across the whole gateway, and both operations draw on the same budget.
A slot is held for the entire operation, the object-storage round trip
included, and requests past the limit are rejected with `429 snapshot_busy`
rather than queued — a queue would keep every waiter's buffer alive for exactly
as long as the pressure lasts.

Budget pod memory at roughly `max_concurrent × max_size_bytes × 3`. The
factor of three is the buffer growing geometrically: reaching 64 MiB allocates
a 128 MiB array while the 64 MiB one is still live. At the defaults (4 × 64 MiB)
that is about 768 MiB. Set a pod memory limit to match — an underprovisioned
pod OOM-kills, taking `/proxy` down for every sandbox on it, which is far worse
than the `snapshot_size_exceeded` this section exists to help you avoid.

### Archive format

Archives are `tar` + `zstd`, always. There is no codec choice: the runtime
produces one format and the gateway stores exactly the bytes it verified. Each
snapshot is a single object at:

```
<key_prefix><tenant_id>/<agent_id>/<home_snapshot_id>/home.tar.zst
```

The `compression` config key has been removed. A leftover `compression:` in a
values file is silently ignored rather than rejected, so delete it — leaving it
in place suggests a choice that no longer exists.

### Error reasons

| Reason | HTTP | Meaning |
| --- | --- | --- |
| `snapshot_storage_not_configured` | 501 | Feature disabled, or storage config missing/unusable. |
| `snapshot_ref_invalid` | 400 | Malformed ref, unsafe path segment, or a ref belonging to another tenant. |
| `snapshot_not_found` | 404 | No archive under the ref. |
| `sandbox_not_found` | 404 | Lifecycle resolution found neither a live Claim nor a committed cold archive. Snapshot transfers also use this reason if their resolved runtime becomes unreachable. |
| `sandbox_unavailable` | 503 | A lifecycle operation failed, for example during lock acquisition, provisioning, or cold archive I/O. Fine-grained causes are attached in Kratos error `metadata.sub_reason` and mirrored as `sub_reason` in `/proxy` JSON responses (`reason: "SANDBOX_UNAVAILABLE"`): `cold_capacity_exhausted`, `lock_timeout`, `cold_storage_error`, or `restore_failed`. |
| `snapshot_size_exceeded` | 413 | The save stream went past `max_size_bytes`. |
| `snapshot_busy` | 429 | `max_concurrent` operations are already running. Retry; nothing was started. |
| `snapshot_save_failed` | 500 | The runtime reported a failure (including `home_unavailable` or a rejected `runtime.auth_token`), the stream failed verification, or object storage rejected the write. |
| `snapshot_restore_failed` | 500 | The archive could not be loaded, or the runtime rejected it or reported a failure (including `home_unavailable` or a rejected `runtime.auth_token`). |
| `snapshot_delete_failed` | 500 | Object storage rejected a delete. |

## Workspace cold storage & sandbox lifecycle

Enable `server.sandbox_gateway.workspace_cold.enabled` to archive an idle
sandbox's Workspace and materialized Home to cold storage before releasing its
Pod (currently backed by `workspace_cold.oss`).
Proxy requests and Home Snapshot operations wake it with the same logical ID.
`GetSandbox` reports `Suspended` (including `tenant_id` and `template`) without
waking it. `ListSandboxes` returns published hot Claims by default and accepts
optional `include_suspended=true` (merging unexpired suspended sandboxes from
the Redis summary index) and `tenant_id` filters. Explicit sandbox deletion
removes both live Claims and cold archives.

Suspended archives freeze their `expires_at = suspended_at + retention_ttl` in
`ColdManifest` at suspension time (legacy archives without `expires_at` fall
back to `suspended_at + effective retention_ttl`; archives without a suspension
timestamp never expire). Expired sandboxes are not reported or resumed, and the
reaper removes them via the Redis expiry index. After a sandbox is resumed, its
previous cold generation is retained as best-effort disaster-recovery fallback
until replaced by the next suspension, explicitly deleted, removed by
`failure_policy: DELETE`, or expired.

With cold storage enabled, the gateway refuses to start if
`runtime.auth_token` is blank, `workspace_cold.oss.key_prefix` is invalid, or
storage cannot be initialized. With cold storage disabled, the gateway opens
configured storage best-effort. A transient initialization failure logs a
warning and is retried on archive access. Cold lookups, wakes, and deletes
return a retryable `503` until the backend recovers. Unconfigured or invalid
storage settings leave the replica in hot-only mode. An available store supports
querying and deleting existing archives, and resuming them when the runtime
token is configured.

Configure matching `SANDBOX_RUNTIME_AUTH_TOKEN` and
`SHELLCTL_AUTH_TOKEN` on the gateway and WarmPool pods. The runtime image
must implement state transfer. The gateway's Kubernetes role needs `patch`
on `sandboxclaims` to publish restored Claims, fence reactivation, and extend
shutdown deadlines.
Requests to `/proxy/v1/state/*` targeting the runtime port return `403`.

### Configuration

Hot-lifecycle settings (`inactive_ttl`, `provision.*`) and cold-archiving
behavior settings (`workspace_cold.{enabled,failure_policy,max_size_bytes,timeout,max_concurrent,retention_ttl,orphan_sweep_interval}`)
are backend-agnostic. Object-storage backend-specific settings live under
`workspace_cold.oss.*` (`storage`, `key_prefix`; reserving sibling slots such
as `workspace_cold.pvc.*` for future backends).

**Environment override & duration format rules:**

- `SANDBOX_MAX_HOT_LIFETIME`, `SANDBOX_WORKSPACE_COLD_*`, and
  `SANDBOX_WORKSPACE_COLD_OSS_KEY_PREFIX` are read directly at startup via
  `os.LookupEnv` in `config.go` and override YAML/ConfigMap values even in Helm
  deployments (unlike `${VAR}` placeholder substitutions in `config.yaml`).
  Unset variables keep the YAML value or default; explicit empty, zero, or
  invalid values fail startup immediately.
- In YAML config files, `google.protobuf.Duration` fields must use `protojson`
  seconds format (for example `1800s`, `30s`, `0s`). Environment variables read
  via `os.LookupEnv` (`SANDBOX_MAX_HOT_LIFETIME`,
  `SANDBOX_WORKSPACE_COLD_TIMEOUT`,
  `SANDBOX_WORKSPACE_COLD_RETENTION_TTL`,
  `SANDBOX_WORKSPACE_COLD_ORPHAN_SWEEP_INTERVAL`) accept standard Go duration
  syntax (for example `30m`, `6h`, `168h`, `1800s`).

| Key | Env (`os.LookupEnv` / config.yaml) | `nil` / Default | Notes |
| --- | --- | --- | --- |
| `inactive_ttl` | `SANDBOX_INACTIVE_TTL` | `15m` enabled, `6m` disabled | Legacy `0s` sentinel selects the default; explicit negative values fail startup. Set above the Agent's one-minute lease heartbeat interval. |
| `provision.sandbox_ttl` | `SANDBOX_TTL` | `2h` enabled, `30m` disabled | Legacy `0s` sentinel selects the default; explicit negative values fail startup. Controls the sliding Kubernetes `ShutdownTime` on active Claims (and acts as the fallback for `workspace_cold.retention_ttl`). A startup `WARN` is logged if cold storage is enabled and `sandbox_ttl <= inactive_ttl`. |
| `provision.max_hot_lifetime` | `SANDBOX_MAX_HOT_LIFETIME` | unset (unlimited) | Optional continuous hot Claim lifetime cap (`> 0s` when set). When exceeded, the reaper stops extending `ShutdownTime` (without truncating it early) and triggers forced cold suspension when cold storage is enabled. When cold storage is disabled, only non-cold-managed Claims are deleted directly (without touching OSS archives); cold-managed Claims simply stop extending `ShutdownTime` so enabled replicas can suspend them or let them expire naturally. |
| `workspace_cold.enabled` | `SANDBOX_WORKSPACE_COLD_ENABLED` | `false` | Enables new cold suspensions and cold-managed Claim creation. |
| `workspace_cold.failure_policy` | `SANDBOX_WORKSPACE_COLD_FAILURE_POLICY` | `RETAIN` | Backend-agnostic policy for non-retryable suspension failures (case-sensitive): `RETAIN` (default, marks `blocked:<claimName>` and retains running Pod until revisit or `ShutdownTime`) or `DELETE` (deletes the Claim under lifecycle lock with UID+RV preconditions, clears the activity key, and removes any previous cold archive & index entry). Only `RETAIN` or `DELETE` is accepted; explicit empty strings or unrecognized values in either YAML or environment variable fail startup immediately. |
| `workspace_cold.max_size_bytes` | `SANDBOX_WORKSPACE_COLD_MAX_SIZE_BYTES` | `1073741824` (1 GiB) | Max compressed bytes per new archive (`> 0` when set). |
| `workspace_cold.timeout` | `SANDBOX_WORKSPACE_COLD_TIMEOUT` | `180s` | Archive lookup, transfer, and deletion budget per operation (`> 0s` when set). Claim readiness has its own timeout. |
| `workspace_cold.max_concurrent` | `SANDBOX_WORKSPACE_COLD_MAX_CONCURRENT` | `4` | Per-replica budget shared by suspension and resume (`> 0` when set). Each transfer handles one 16 MiB part at a time. |
| `workspace_cold.retention_ttl` | `SANDBOX_WORKSPACE_COLD_RETENTION_TTL` | effective `provision.sandbox_ttl` | Cold archive retention duration starting at `SuspendedAt` (`> 0s` when set), frozen into `ColdManifest.ExpiresAt`. |
| `workspace_cold.orphan_sweep_interval` | `SANDBOX_WORKSPACE_COLD_ORPHAN_SWEEP_INTERVAL` | `30m` (`1800s` in YAML) | Minimum cluster-wide interval between low-frequency bucket-wide orphan sweeps and Redis index reconciliations (`> 0s` when set). |
| `workspace_cold.oss.storage` | Config file | `home_snapshot.storage` | Supply a distinct backend in the config file. All replicas must use the same backend. |
| `workspace_cold.oss.key_prefix` | `SANDBOX_WORKSPACE_COLD_OSS_KEY_PREFIX` | `workspace-cold/` | Relative namespace dedicated to the deployment's cold archives. Explicit empty or non-relative values fail startup. |

### Lifecycle semantics, failure handling, and background maintenance

- **Redis activity key states & suspension failure handling**:
  `enterprise:sandbox:inactive:<sandbox_id>` tracks four Claim-bound states
  without adding extra Redis keys or Claim annotations:
  - `<claimName>` (TTL `inactive_ttl`): active user lease;
  - `suspending:<claimName>` (TTL `max(1ms, workspace_cold.timeout + 10s)`):
    written atomically under the per-sandbox lifecycle lock before runtime
    state archival begins, fencing both the lock-free `EnsureAwake` fast path
    and `KeepAlive` `SET NX` self-heals until Claim deletion clears the key,
    a failure transitions it into backoff/blocked, or the bounded TTL expires;
  - `backoff:<claimName>` (TTL `min(inactive_ttl, 5m)`) for retryable failures
    (transient network, storage, timeout, runtime busy, or Claim deletion errors
    while the lifecycle lock is still held), regardless of `failure_policy`;
  - `blocked:<claimName>` (TTL `max(1m, remaining ShutdownTime)`) for
    non-retryable failures (`ErrSizeExceeded`, missing template +
    `ErrWarmPoolNotFound`, generation overflow) when `workspace_cold.failure_policy`
    is `RETAIN` (default).
  Under `RETAIN` (default), a failed suspension never deletes a running Pod.
  During idle, `suspending:`, `backoff:`, and `blocked:` states, the reaper
  does **not** extend `ShutdownTime`, preventing infinite zombie Pods while
  retaining the running Pod for user revisits (which serialize on the lifecycle
  lock and transparently overwrite the key back to `<claimName>` via
  `EnsureAwake`) or natural expiration at `ShutdownTime`.
  When `workspace_cold.failure_policy` is explicitly set to `DELETE` and cold
  suspension is enabled, a non-retryable suspension failure revokes the
  uncommitted attempt, renews the lifecycle lock, deletes the Claim with
  UID+RV preconditions, clears the activity key, and removes any previous cold
  generation and Redis cold index entry so subsequent requests return
  `sandbox_not_found` instead of silently rolling back to stale state. If the
  lock was lost, the Claim is left untouched; if `deleteClaim` fails (for
  example on `409 Conflict` from a concurrent wake or transient K8s error), it
  falls back to the shared delete-failure backoff handler without overwriting
  a reactivated lease.
- **Rolling enablement & rollback**: Keep the backend and prefix configured on
  every replica. Replicas with suspension disabled never delete idle or
  `max_hot_lifetime`-exceeded cold-managed Claims (even if `failure_policy` is
  `DELETE`) and never delete their OSS archives, and stop extending their
  `ShutdownTime`, so enabled replicas take over suspension during rollouts and
  full rollbacks let those Claims expire naturally at `ShutdownTime` (while
  active Claims within `max_hot_lifetime` continue to extend normally). For
  non-cold-managed Claims exceeding `max_hot_lifetime`, disabled replicas
  delete only the hot Claim non-blockingly without touching OSS. Disabled
  replicas can still report and delete existing archives, and wake them when
  `runtime.auth_token` is configured.
- **Indexed expiry & low-frequency orphan reconciliation**:
  - High-frequency maintenance (every `reap_interval`, gated cluster-wide by
    non-blocking lock `enterprise:sandbox:workspace-cold-oss:lock:expiry:<ns>:<prefix>`)
    drains the retry queue and expires only due IDs from the Redis expiry ZSET
    (`enterprise:sandbox:workspace-cold-oss:expiry:<ns>:<prefix>`), avoiding
    bucket-wide `List` calls on every tick. Only a still-staging (`initializing`)
    Claim shields an expired archive; expired backup generations behind a
    published hot Claim are cleaned up.
  - Low-frequency maintenance (gated cluster-wide by single-key cooldown
    `enterprise:sandbox:workspace-cold-oss:cooldown:orphan:<ns>:<prefix>` with
    TTL `orphan_sweep_interval` and timeout `min(orphan_sweep_interval/2, 5m)`)
    sweeps unreserved/uncommitted orphan objects, expires past-due archives,
    and backfills missing Redis expiry and summary index entries under the
    per-sandbox lock after Redis restarts.
- **Context cancellation & object-store behavior**: `coldStore` wraps context-less
  `dify-cloud-kit/oss` I/O calls with a bounded private semaphore
  (`max(32, 4 * max_concurrent)`) so caller deadlines and `workspace_cold.timeout`
  unblock immediately without stalling lifecycle locks. Underlying SDK calls may
  still finish in the background and land late writes, which the retry queue and
  orphan sweep clean up. On versioned buckets, use an unversioned bucket or
  bucket lifecycle rules to expire noncurrent versions and delete markers.

```text
<key_prefix><sandbox_id>/attempts/gen-<N>-<token>.reserved
<key_prefix><sandbox_id>/attempts/gen-<N>-<token>.json
<key_prefix><sandbox_id>/gen-<N>-<token>/part-0000.zst
```

### Observability (OpenTelemetry metrics)

Emitted under meter `sandbox-gateway` via the process OTel provider:

- `sandbox_lifecycle_transitions_total{action, result, reason}` (Counter):
  `create`, `suspend` (`ok` / `backoff` / `blocked` / `deleted` / `error`),
  `resume`, `delete`, `expire`.
- `sandbox_cold_operation_duration_seconds{op}` (Histogram): `suspend`,
  `resume`, `expire`.
- `sandbox_cold_archive_bytes{op}` (Histogram): `suspend`, `resume`.
- `sandbox_keepalive_self_heals_total` (Counter): `SetNX` lease self-heals.
- `sandbox_cold_gc_objects_deleted_total{kind}` (Counter): `expired`,
  `replaced`, `orphan`, `retry_queue` (counts deleted cold archive attempts;
  each attempt deletion removes its reservation, manifest, and all part objects).

For Home Snapshot requests that wake a sandbox, keep `SERVER_TIMEOUT`
above the lock wait (up to 25s) plus `sandbox_ready_timeout`,
`workspace_cold.timeout`, and `home_snapshot.snapshot_timeout`. The sum
is 415s at the defaults, before allowing extra time for Home Snapshot storage
or response handling.

A wake already in progress can finish after a proxy caller times out. Later
requests can use the restored Claim. Keep the configured cold backend and
prefix available for the lifetime of the archived sandboxes.

## Retired configuration keys

The following legacy keys are unused and have been removed from the protobuf
schema and reference `config.yaml` (leftover entries in external config files
are ignored by protojson):

- `server.grpc`
- `server.sandbox_gateway.exec_timeout` (`SANDBOX_EXEC_TIMEOUT`)
- `server.sandbox_gateway.warm_pool_suffix` (`SANDBOX_WARM_POOL_SUFFIX`) — replaced by `warm_pool_name` (`SANDBOX_WARM_POOL_NAME`)
- `server.sandbox_gateway.provision.dns_policy`
- `server.sandbox_gateway.provision.{warm_pool_replicas,requests_cpu,requests_memory,limits_cpu,limits_memory,image_pull_secrets}` — managed declaratively by Helm
- `server.sandbox_gateway.workspace_cold.{storage,key_prefix}` — moved under `server.sandbox_gateway.workspace_cold.oss.{storage,key_prefix}` (`SANDBOX_WORKSPACE_COLD_OSS_KEY_PREFIX`)
- `server.sandbox_gateway.workspace_cold.oss.{enabled,max_size_bytes,timeout,max_concurrent,retention_ttl,orphan_sweep_interval}` (`SANDBOX_WORKSPACE_COLD_OSS_{ENABLED,MAX_SIZE_BYTES,TIMEOUT,MAX_CONCURRENT,RETENTION_TTL,ORPHAN_SWEEP_INTERVAL}`) — moved to `server.sandbox_gateway.workspace_cold.{enabled,max_size_bytes,timeout,max_concurrent,retention_ttl,orphan_sweep_interval}` (`SANDBOX_WORKSPACE_COLD_*`)
