# EE HITL admin delivery

Coordination plan: `openspec --store dify-specs`, change `implement-ee-human-input-admin-api`.
Upstream: change `implement-dify-ee-human-input-inner-api`, source checkout
`/Users/qg/.codex/worktrees/hitl-v2-ee-inner-api-design/dify`.

## Members binding summaries (2026-11-30)

The Dashboard lists members at `GET /v1/dashboard/api/members`. EE uses the
existing member page to make one Dify request with the Account IDs on that page.
Contact detail, identity search, binding, and unbinding still use the dedicated
IM routes.

The EE adapter expects the following Dify Inner API addition:

- `POST /inner/api/enterprise/human-input/v2/contacts:batch-get-by-account-ids`
  accepts `{"account_ids":["<account-id>"]}` with `X-Inner-Api-Key`, up to 100 IDs.
- HTTP 200 returns an `im_contacts_by_account_id` object keyed by the requested
  IDs. Each value has `contact_id` and `im_bindings`. Each binding has `id` and
  `provider`. The list holds at most one binding from the current Channel's
  Organization scope. It is empty when there is no default binding or Channel.
- All requested Accounts need a stable Contact ID, including accounts outside
  the active status. Deployments also need Contact IDs for accounts created
  through the EE member path, which writes the Account directly.

The Dify build at `370787f4bfa` lacks this route. Deploy the Dify addition before
the updated EE server. A failed request or incomplete upstream response makes
the member list fail. EE verifies response coverage and returns an empty page
without calling Dify.

## Scope and decisions (2026-11-19)

This repository owns the delivery of the existing 17 Dashboard RPCs. Dify owns all
Channel, provider, Contact, identity, binding and sync behavior and persistence.
The authoritative public routes are `/v1/dashboard/api/integrations/im/*`; the
internal routes are `/inner/api/enterprise/human-input/v2/*`.

The current user instruction supersedes the coordination plan's persistent audit
and additional orchestration requirements: use a middleware audit interface with
a default no-op recorder. Do not add audit persistence, a new business use case,
workers, automatic recovery, retries, or a deployment feature gate for this work.

Audit captures authenticated sys_user ID, RPC, target IDs, generated operation
and correlation IDs, start/end times, and success/rejected/unknown outcome.
The interface never receives request/response bodies, credentials, or Contact PII.
The middleware audits Channel management (create, edit, replace, delete), Contact
binding management (create, update, remove), and IM contact sync initiation.
These use seven existing RPCs; binding create and update both use SetContactIMBinding.
Queries and both Channel connectivity tests return correlation headers without
emitting audit events.

Saved-only Channel tests take the provider from the caller's credentials oneof
and send every leaf as unchanged with the caller's CAS token. Dify validates the
provider, credential formats, and version.
Sync names resolve the returned persisted sys_user ID, including active-run reuse.
Account-originated run names come from Dify. Missing EE users have an empty name.

## Delivery checklist

- [x] Read public Protobuf and real Dify controllers, credentials, sync and binding DTOs.
- [x] Add typed HTTP client and safe response/error decoding with bounded timeout.
- [x] Implement all 17 RPCs and explicit credential/enum/timestamp/result mappings.
- [x] Register HTTP services and Wire providers; enforce Dashboard administrator boundary.
- [x] Add the no-op audit interface and middleware with operation and correlation IDs.
- [x] Verify real HTTP requests against a deterministic upstream fixture.
- [x] Verify authentication, errors, malformed responses, timeout and no mutation retries.
- [x] Run focused Go checks and Wire generation; record remaining environment limitations.
- [x] Record actual cross-service validation separately from HTTP test doubles.

## Validation record

Implementation and verification completed on 2026-11-19. EE base commit:
`adef5231063029e8b7830a1f777a706f5209051a`. Dify source commit used:
`d969a5c1d2229bcf79602dc3792a77c3759b16d1`.

- RED: Contact HTTP and credential-mask HTTP tests returned 501 before service implementation.
- GREEN: `go test ./pkg/difyclient/... ./pkg/enterprise/service ./pkg/enterprise/humaninput ./pkg/enterprise/server ./pkg/enterprise/middleware ./cmd/enterprise -count=1 -timeout 120s` (from `server/`). This includes all 17 registered routes, six credential providers, five sync result variants, strict input validation, Dashboard principals, original sync initiators, 12 business errors, secret redaction, safe malformed responses, cancellation, timeout/no replay and AuditRecorder outcomes.
- `go vet` over the same packages passed.
- `go generate ./cmd/enterprise` regenerated Wire successfully. Protobuf contracts were unchanged, so broad Proto/Ent/client regeneration was unnecessary.
- `make lint` could not start: `golangci-lint` is not installed. Full repository `make test` was not run; validation covered changed packages and the enterprise executable.

### Cross-language HTTP verification

The opt-in integration test runs EE Kratos HTTP and the typed client against the
real Dify Flask controllers, Python services, encryption and SQLite repositories.
The fixture verifies the dedicated IM routes, stale CAS, replacement/deletion,
saved tests, Contact timestamps, binding idempotency, original sync initiator
reuse, and Dify inner authentication. The Members batch lookup uses a separate
EE HTTP test with a Dify test server. The external IM provider, asynchronous dispatch and EE
sys_user directory are isolated test doubles. It does not validate PostgreSQL,
MySQL, Redis/Celery execution, real IM connectivity or a deployed EE installation.
The previously reported Dify box tests are separate upstream evidence.

From this repository root, using a Dify development Python environment:

```sh
PYTHONDONTWRITEBYTECODE=1 PYTHONPATH=/path/to/dify/api /path/to/dify/api/.venv/bin/python -m pytest -p tests.conftest -p tests.unit_tests.conftest -p tests.unit_tests.controllers.inner_api.test_human_input_v2 server/hack/test_human_input_contract.py -o addopts= -p no:cacheprovider -s -q
```

Result: `TestHumanInputDifyIntegration` passed; Python fixture `1 passed`. The
fixture creates isolated SQLite state and a loopback HTTP server and cleans them
up. It never targets a deployed database. Dify test-fixture imports are confined
to this opt-in test harness.

### Audit and transport details

| Operations | Audit target/result |
| --- | --- |
| Channel create/update/delete/replace | Requested Channel ID when present; returned Channel ID on create/update/replace |
| Sync create/reuse | Authenticated sys_user ID; returned run ID |
| Contact binding create/update/remove | Contact ID and selected identity ID when present |

Events are `started`, then `succeeded`, `rejected` or `unknown`. HTTP 5xx,
ambiguous timeouts and panics produce `unknown`; safe current-state reads remain
available, with no automatic replay or recovery mutation. Replacing the no-op
recorder is a Wire composition change. Recorder failures are logged without raw
errors and do not replay or invalidate Dify commands. Decoding/authentication
rejections before the interceptor do not emit command audit events.

Requests use the configured Dify endpoint and `X-Inner-Api-Key`, with a 30-second
upper bound in addition to any shorter configured HTTP timeout. No automatic
retry is added. Redirects are rejected. Operation/correlation IDs are returned in
Dashboard HTTP response headers. Logs and server traces retain
operation/status/latency metadata; this client's URL-recording HTTP spans are
omitted because search query strings can contain Contact PII.

Deployment must include the Dify v2 internal API with matching shared-key
configuration. This change adds no feature gate, audit storage or EE HITL data
schema. The old coordination plan's rollout experiments and full middleware/
provider integration are outside this implementation delivery.
