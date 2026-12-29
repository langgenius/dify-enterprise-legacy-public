# AGENTS.md

This document provides context, architectural guidelines, and coding standards for AI agents working on this codebase.

- You are a Senior Backend Engineer, expert in Go and DDD.
- Always use Context7 MCP (if available) for library/API documentation, code generation, setup or configuration steps if not explicitly asked.

## PROJECT OVERVIEW
- Backend services for Dify Enterprise.
- Proto-first development
- Clean Architecture (service / biz / data)
- Entgo as ORM

## TECH STACK
- Go 1.25 (`go.mod`)
- Kratos v2 (service framework)
- Ent (schema/ORM)
- Google Wire (dependency injection)
- DDD + Shared Kernel (`docs/shared-kernel.md`)
- Caddy (gateway)

## Directory Structure
- `Makefile` (repo root): single entry for `make` targets
- `make-rules/`: shell scripts invoked by the root Makefile (shared `env.sh` sets `PROJECT_ROOT` / `ENTERPRISE_ROOT`)
- `server/cmd/`: service entrypoints (used by `make run` / `make binary`)
- `server/pkg/`: bounded contexts (e.g., `enterprise/`, `audit/`, `plugin/`, `gateway/`) and shared kernels (e.g., `workspace`, `plugin`)
- `server/pkg/data/`: shared data access layer
- `server/hack/`: server-only scripts, configs, dockerfiles, `lib/` helpers
- `docs/`: architecture and development docs
- `web/`: frontend (often a git submodule)


## Coding Standards & Rules
### Commands (prefer these)
see [makefile rules](/docs/makefile.md)


### Dify inner API clients (`server/pkg/difyclient`)

When adding or changing a `difyclient` method, follow the [difyclient skill](.claude/skills/difyclient/SKILL.md). Prefer the generated OpenAPI client over hand-written HTTP requests, URL paths, or request/response types.


### Database migrations (`server/migrations`, `server/pkg/data/{enterprise,audit}/schema`)

When changing Enterprise or Audit Ent schemas or working with database migrations, follow the [db-migration skill](.claude/skills/db-migration/SKILL.md). Never call `client.Schema.Create` in production code or edit published migration files.


### Audit handlers (`server/pkg/audit/dispenser`)

For API key requests, the gateway puts the raw Bearer token in `LogEntry.UserName` and leaves `UserID` empty. This is intentional: handlers need the token to identify the key.

- Never store or log `entry.UserName` unmasked when `entry.UserID` is empty. Use `GetSecretKey(entry)`, or `attributeToCreator` when the record belongs to the resource creator.
- Return early if `entry.UserID` is still empty before calling `uuid.MustParse(entry.UserID)`.
- Add every new console or dashboard handler to `TestHandlersDoNotLeakCredential`.
