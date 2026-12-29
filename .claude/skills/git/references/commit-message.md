Generate well-formatted commit messages following the Conventional Commits specification.

## Quick Start

When the user asks for a commit message:

1. Run `git status` to see what's staged
2. Run `git diff --staged` to see the actual changes
3. Analyze the changes to determine the type and scope
4. Generate a commit message following the format below

## Conventional Commits Format

```
<type>(<scope>): <subject>

<body>

<footer>
```

### Structure

- **Type** (required): The kind of change
- **Scope** (optional): The area of codebase affected
- **Subject** (required): Short description (50 chars max)
- **Body** (optional): Detailed explanation
- **Footer** (optional): Breaking changes, issue references

## Common Types

| Type | When to Use | Example |
|------|-------------|---------|
| `feat` | New feature or capability | `feat(auth): add JWT authentication` |
| `fix` | Bug fix | `fix(login): correct password validation` |
| `docs` | Documentation only | `docs(readme): update installation steps` |
| `style` | Code style/formatting (no logic change) | `style: format code with prettier` |
| `refactor` | Code restructuring (no feature/fix) | `refactor(api): simplify error handling` |
| `perf` | Performance improvement | `perf(table): optimize rendering` |
| `test` | Adding or updating tests | `test(auth): add login flow tests` |
| `build` | Build system or dependencies | `build: upgrade react to v19` |
| `ci` | CI/CD configuration | `ci: add GitHub Actions workflow` |
| `chore` | Maintenance tasks | `chore: update dependencies` |

## Subject Line Rules

- Use imperative mood ("add" not "added" or "adds")
- No capital letter at the start (lowercase)
- No period at the end
- Keep under 50 characters
- Be specific and descriptive

**Good:**
```
feat(auth): implement OAuth2 login flow
fix(table): prevent crash on empty data
```

**Bad:**
```
Added new feature  // Not imperative, vague
Fix bug.  // Ends with period, not specific
Updated stuff  // Vague, not descriptive
```

## Body Guidelines

Add a body when:
- The change is complex and needs explanation
- You need to explain the "why" not just "what"
- There are important details or trade-offs

Format:
- Separate from subject with blank line
- Wrap at 72 characters
- Explain motivation, contrast with previous behavior

**Example:**
```
fix(parser): handle edge case in date parsing

Previous implementation failed when parsing dates
in non-standard formats. This adds validation and
fallback logic to handle edge cases gracefully.
```

## Breaking Changes

If the change breaks backward compatibility:

1. Add `!` after the type/scope: `feat(api)!: redesign auth endpoint`
2. Add `BREAKING CHANGE:` in the footer

**Example:**
```
feat(api)!: redesign authentication API

Simplify the auth flow by combining login and token
refresh into a single endpoint.

BREAKING CHANGE: The /auth/login endpoint now returns
both access and refresh tokens. The /auth/refresh
endpoint has been removed.
```

## Multiple Changes

If you have multiple unrelated changes:
- **Best**: Separate into multiple commits
- **Alternative**: Use multiple paragraphs in body

## Scope Guidelines

The scope should indicate which part of the codebase is affected:

- **Features/Modules**: `auth`, `billing`, `notifications`
- **Components**: `header`, `sidebar`, `table`
- **Tools/Config**: `eslint`, `docker`, `webpack`

**Examples:**
```
feat(auth): add two-factor authentication
fix(table): correct sorting behavior
docs(api): update endpoint documentation
build(docker): optimize image size
```

Omit scope if the change is global or doesn't fit a specific area:
```
docs: update contributing guidelines
chore: update all dependencies
```

## Workflow

1. **Check status**:
   ```bash
   git status
   git diff --staged
   ```

2. **Analyze changes**:
   - What is being changed? (determines scope)
   - Why is it being changed? (helps with body)
   - What type of change is it? (determines type)

3. **Generate message**:
   - Start with type and scope
   - Write clear, imperative subject
   - Add body if needed
   - Note breaking changes if any

4. **Commit**:
   ```bash
   git commit -m "type(scope): subject" -m "body"
   ```

## Quality Checklist

Before finalizing a commit message:

- [ ] Type accurately reflects the change
- [ ] Scope is specific and relevant (if applicable)
- [ ] Subject is imperative, lowercase, under 50 chars
- [ ] Subject clearly describes what changed
- [ ] Body explains why if change is non-obvious
- [ ] Breaking changes are clearly marked

## Common Scenarios

### Bug Fix
```
fix(login): prevent memory leak in auth handler

The previous implementation didn't clean up event
listeners, causing memory leaks on repeated logins.
```

### New Feature
```
feat(export): add PDF export functionality

Users can now export reports as PDF files with
custom formatting options.
```

### Refactoring
```
refactor(api): simplify error handling logic

Consolidate error handling into a single middleware
to reduce code duplication.
```

### Documentation
```
docs(api): add examples for authentication endpoints
```

### Dependency Update
```
build(deps): upgrade react from 18.2 to 19.0

BREAKING CHANGE: React 19 requires Node 18+
```

## Additional Resources

For detailed examples across different scenarios, see [examples.md](../assets/examples.md)