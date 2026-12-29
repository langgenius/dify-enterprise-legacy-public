# Git Commit Message Examples

Comprehensive examples of well-formatted commit messages for various scenarios.

## Feature Development

### Simple Feature
```
feat(search): add autocomplete to search bar
```

### Complex Feature with Body
```
feat(notifications): implement real-time notification system

Add WebSocket-based notification system that pushes
updates to clients in real-time. Includes:
- Connection management with automatic reconnection
- Message queuing for offline users
- Notification preferences per user
```

### Feature with Breaking Change
```
feat(api)!: redesign user authentication flow

Migrate from session-based to JWT authentication for
better scalability and mobile app support.

BREAKING CHANGE: Session cookies are no longer supported.
Clients must use the new /auth/login endpoint to obtain
JWT tokens and include them in the Authorization header.
```

## Bug Fixes

### Simple Bug Fix
```
fix(form): correct email validation regex
```

### Bug Fix with Context
```
fix(table): prevent crash when sorting empty columns

The sorting function didn't handle null or undefined
values, causing the app to crash when users clicked
column headers with no data. Added null checks and
treat empty values as lowest in sort order.
```

### Critical Bug Fix
```
fix(auth): patch security vulnerability in token validation

CVE-2024-1234: Token validation didn't check expiration
properly, allowing expired tokens to be accepted.

Fixes #789
```

## Refactoring

### Component Refactoring
```
refactor(dashboard): extract chart components

Split the monolithic Dashboard component into smaller,
reusable Chart components to improve maintainability
and testing.
```

### Code Simplification
```
refactor(api): replace promise chains with async/await

Modernize API service layer to use async/await instead
of promise chains for better readability and error
handling.
```

### Performance Refactoring
```
refactor(list): optimize rendering with virtualization

Replace full list rendering with react-window for
virtual scrolling, improving performance with large
datasets (10k+ items).
```

## Performance Improvements

### Optimization
```
perf(table): implement pagination for large datasets

Switch from rendering all rows to paginated view,
reducing initial render time from 3s to <100ms for
10k+ row tables.
```

### Bundle Optimization
```
perf(build): enable code splitting for routes

Implement route-based code splitting to reduce
initial bundle size from 2MB to 400KB.
```

## Documentation

### API Documentation
```
docs(api): add examples for all endpoints

Include request/response examples and error cases
for each API endpoint.
```

### Setup Guide
```
docs(readme): update development setup instructions

Add Docker setup option and troubleshooting section
for common installation issues.
```

### Code Documentation
```
docs(utils): add JSDoc comments to helper functions
```

## Testing

### New Tests
```
test(auth): add unit tests for login flow

Cover successful login, invalid credentials, and
account lockout scenarios.
```

### Test Fixes
```
test(e2e): fix flaky checkout flow test

Replace fixed timeouts with proper wait conditions
to eliminate random failures.
```

### Test Coverage
```
test(billing): increase coverage to 90%

Add tests for edge cases in payment processing
and subscription management.
```

## Build and Dependencies

### Dependency Update
```
build(deps): upgrade next.js from 14.0 to 15.0

BREAKING CHANGE: Next.js 15 requires Node.js 18+
```

### Build Configuration
```
build(webpack): add source map generation for production

Enable source maps in production builds for better
error tracking in monitoring tools.
```

### Tooling Update
```
build(eslint): upgrade to v9 and add new rules

Add rules for detecting common React performance
issues and accessibility problems.
```

## CI/CD

### GitHub Actions
```
ci: add automated deployment to staging

Deploy to staging environment on push to develop
branch, with automatic rollback on failure.
```

### Test Automation
```
ci(tests): run e2e tests on pull requests

Add Playwright tests to PR workflow to catch
integration issues before merge.
```

## Maintenance

### Dependency Cleanup
```
chore(deps): remove unused dependencies

Remove 15 unused packages, reducing node_modules
size by 120MB.
```

### Code Cleanup
```
chore: remove deprecated feature flags

Clean up old feature flags that have been fully
rolled out for 6+ months.
```

### Configuration Update
```
chore(config): update TypeScript strict mode settings
```

## Style Changes

### Formatting
```
style: apply prettier formatting to all files
```

### Linting
```
style(components): fix eslint warnings

Fix unused imports and variable naming issues
flagged by linter.
```

## Multi-Change Commits

When you must include multiple related changes in one commit:

```
feat(auth): implement OAuth2 with Google and GitHub

Add OAuth2 authentication supporting multiple providers:

- Google OAuth2 integration with profile sync
- GitHub OAuth2 integration with repo access
- Provider selection UI with provider icons
- Account linking for existing users

Users can now sign in with their Google or GitHub
accounts and link them to existing accounts.
```

## Issue References

### Closing Issues
```
fix(api): handle timeout errors gracefully

Add retry logic with exponential backoff for API
calls that timeout, improving reliability for users
on slow connections.

Closes #456
```

### Multiple Issues
```
fix(form): address validation issues

- Fix email validation regex (fixes #123)
- Add phone number format validation (fixes #124)
- Improve error message clarity (fixes #125)
```

### Related Issues
```
feat(export): add CSV export option

Related to #789, #790
```

## Revert Commits

### Simple Revert
```
revert: remove experimental feature

Revert "feat(ui): add experimental dark mode"

The feature caused performance issues and needs
more work before re-introduction.
```

### Revert with Explanation
```
revert: rollback database migration

Revert "feat(db): add user preferences table"

Migration caused production issues with existing
data. Will reintroduce after fixing data migration
script.

This reverts commit a1b2c3d4.
```

## Merge Commits

When manually writing merge commit messages:

```
Merge branch 'feature/payment-integration'

Integrate Stripe payment processing with the following:
- Payment form components
- Webhook handlers for payment events
- Subscription management
- Receipt generation

All tests passing. Ready for deployment.
```

## Best Practices Summary

1. **Be Specific**: "fix password validation" > "fix bug"
2. **Use Imperative Mood**: "add feature" not "added feature"
3. **Explain Why**: The code shows what, the commit shows why
4. **Reference Issues**: Link to issue tracker when relevant
5. **Keep Subject Short**: Under 50 characters
6. **Separate Concerns**: One logical change per commit
7. **Test Before Committing**: Ensure changes work