# Testing Architecture and Standards

## 1. Purpose

This document defines the default testing standard for this repository. Use it to decide:

- where a new test should live
- what each test layer is responsible for
- how tests should be written and isolated
- what should run in local workflows and CI

## 2. Design Principles

- Prefer fast feedback in pull requests.
- Validate different risks in different test layers.
- Keep tests repeatable, diagnosable, and easy to maintain.
- Use real environments only when behavior truly depends on them.
- Keep test boundaries aligned with `biz`, `data`, and `controller`.

## 3. Test Layers

| Layer | Purpose | Typical Location | Dependencies | Default Expectation |
| --- | --- | --- | --- | --- |
| L0 | Pure unit tests | `pkg/**/**/*_test.go` | none | required |
| L1 | Repository and data tests | `pkg/data/**`, `pkg/**/data/*_test.go` | `test/testdb`, SQLite | required |
| L2 | Controller integration tests | `pkg/plugincrd/controller/*_test.go` | `envtest` | required for controller behavior |
| L3 | End-to-end tests | `test/e2e/**` | cluster, image, CRD, `kubectl` | recommended |
| L4 | Benchmark and performance tests | `test/benchmark/**` | k6 and target environment | recommended |

### L0

Use for:

- pure functions
- business rules
- validation logic
- error mapping
- protocol conversion

Rules:

- no database access
- no network access
- avoid implicit time and randomness

### L1

Use for:

- repository reads and writes
- transactions
- uniqueness and soft-delete semantics
- persistence mapping

Rules:

- use `test/testdb` by default
- parallel tests must use `NewUniqueTestDataSource`
- each test must create the schema and data it needs

### L2

Use for:

- reconcile behavior
- CRD and controller-runtime behavior
- Kubernetes resource lifecycle

Rules:

- use `envtest`
- assert meaningful outcomes, not only “no error”
- keep failure output useful for debugging

### L3

Use for:

- deployment flow
- CRD install and uninstall flow
- cross-component verification

Rules:

- cover only critical paths
- collect logs, events, or other useful diagnostics on failure

### L4

Use for:

- benchmark smoke checks
- throughput validation
- release-time performance regression checks

Rules:

- keep benchmark configuration predictable
- allow local overrides through `CONFIG` when needed

## 4. Placement and Naming

- Put tests next to the code they validate whenever possible.
- Reserve `test/` for shared infrastructure or environment-backed test suites.
- Do not accumulate placeholder or dead testing assets.
- Use `*_test.go` for test files.
- Name tests after behavior, not implementation detail.
- Use descriptive subtest names for table-driven tests.

## 5. Authoring Rules

### Assertions

- A test should verify one clear behavior.
- Assertions should cover both result and side effects when relevant.
- Do not stop at `err == nil` if state changes also matter.

### Fixtures

- Prefer local helpers first.
- Extract shared helpers only when duplication becomes real.
- Helpers should not hide critical business preconditions.

### Concurrency

- `t.Parallel()` is allowed only when isolation is safe.
- Do not rely on package-level mutable state in parallel tests.
- Tests must not depend on execution order.

### Time and Randomness

- Use fixed inputs or injected clocks when time matters.
- Assert structure and meaning instead of incidental UUIDs or sequence values.

### Mocks and Stubs

- Prefer lightweight stubs, fakes, and `httptest.Server`.
- Use mocks when interaction contracts are the main subject under test.

## 6. Data Isolation

### `test/testdb`

- `NewTestDataSource` is acceptable for serial or explicitly shared setup.
- `NewUniqueTestDataSource` is the default choice for parallel tests.
- When in doubt, prefer isolated data sources.

### Shared State

The following are disallowed by default:

- cached package-level test repos or clients
- shared mutable test data across cases
- tests that depend on other tests warming up state

Allow shared state only when the suite is explicitly serialized and the reason is documented.

### Schema and Cleanup

- Initialize schema explicitly.
- Use isolated databases or explicit synchronization when schema creation can race.
- Prefer fresh state over brittle cleanup logic.

### Transactions

Transaction-sensitive code should cover:

- rollback behavior
- panic recovery behavior
- atomicity across multi-table writes

## 7. Execution Model

### Build Tags

The repository currently uses:

- `make test` -> `go test -tags=action ./...`
- `//go:build !action` for heavier tests

Interpretation:

- `action` is the fast PR path
- `!action` tests are excluded from fast PR runs by default
- heavy tests still need a documented and repeatable execution path

### Execution Matrix

| Scenario | Entrypoint | Coverage Goal |
| --- | --- | --- |
| local fast validation | `make test` | L0 + most L1 |
| local targeted validation | relevant `go test` or environment-specific command | selected L1-L4 |
| PR CI | `make test` | L0 + most L1 |
| dedicated or path-triggered CI | environment-specific workflow | selected L2-L4 |

## 8. CI and Review Gates

### CI Principles

- PR CI should be fast and attributable.
- Heavier suites should run in dedicated automation when needed.
- Test ownership and execution paths should be discoverable.

### Review Gates

- New business logic should add L0 or L1 coverage.
- New repository or transaction logic should add L1 coverage.
- New controller behavior should add L2 coverage.
- Deploy-flow or permission-model changes should evaluate L3 coverage.
- Performance-sensitive changes should evaluate L4 coverage.

### Failure Classification

Classify failures as one of:

- code defect
- environment defect
- test defect

### Coverage Strategy

Prefer meaningful coverage over a single global number:

- critical packages should cover core paths
- complex logic should include regression coverage
- high-risk modules should cover edges and failure paths

## 9. Benchmark Guidance

- The shared benchmark default may stay in `test/benchmark/config/default.json`.
- Use `CONFIG` overrides only when a different local target is needed.
- Avoid scattering benchmark configuration across multiple undocumented files or scripts.

## 10. Code Review Checklist

Reviewers should check:

1. Is the test in the right layer?
2. Is the isolation strategy correct?
3. Does the test depend on shared mutable state or execution order?
4. Do assertions cover the important behavior?
5. Is the execution path clear for heavier tests?
6. Does the change add unnecessary environment coupling?

## 11. Near-Term Priorities

Current improvement priorities are:

1. strengthen test clarity and assertions in existing suites
2. reduce unnecessary shared state in tests
3. keep heavy-test execution paths clear and discoverable
4. continue improving observability and isolation where needed
