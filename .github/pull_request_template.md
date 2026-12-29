<!--
PR Title: Use Conventional Commits format: <type>(<scope>): <subject>

Types: feat, fix, refactor, perf, test, docs, chore, ci, style
Scopes: enterprise, api, workspace, member, scim, auth, data, config, gateway
Subject: imperative mood, concise (≤72 chars), describe outcome

Examples:
- feat(workspace): add default workspace auto-join for new members
- fix(api): avoid route conflict between static and id workspace paths
-->

<!--
Issue Linking: Use "resolves" to auto-close, "refs" to link only
Examples:
- resolves EE-1577
- refs EE-1602

For multiple issues, place one per line.
-->

resolves <ISSUE_ID>

<!--
Instructions for filling this PR:
- Replace <placeholders> with concrete details when available
- Explain "Why" before diving into "How"
- Make risks and rollback strategy explicit
- Avoid vague wording like "some changes" or "various updates"
-->

## What
- What changed (1-3 bullets)

## Why
- Business context / root cause / motivation

## How
- Implementation grouped by module/layer

## Impact
- DB schema or migration: <none | details>
- Config/env/template updates: <none | details>
- Compatibility (breaking/backward-compatible): <none | details>
- Gateway configuration changes needed: <none | details>

## References
- Linear: <EE-xxxx>
- Design Doc: <url>
- Related PRs: <url or #number>

## Checklist
- (Required) Need to sync to LTS version: <yes | no>
- [ ] Breaking change is assessed
- [ ] Docs/spec updated if needed
