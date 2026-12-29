# Architecture: Shared Kernel Pattern

This project follows the [Shared Kernel](https://ddd-practitioners.com/home/glossary/bounded-context/bounded-context-relationship/shared-kernel/) pattern from Domain-Driven Design (DDD).


## Why Shared Kernel?
- Shared Kernel fits naturally in a mono-repo project and works for service-based architecture pretty well.
- Reduce RPCs accross bounded contexts, higher performance and clearer transaction boundries.


## Examples

### `pkg/workspace/`
This package contains shared domain types for workspace and account management:

- **Types**: `Workspace`
- **Consumers**: Services such as `enterprise`, `audit`
- **Purpose**: Provides a unified understanding of workspaces across the system

**Key Rules:**
1. ✅ **Should**: Use types from `pkg/workspace/` when you need to represent workspace or account data
2. ✅ **Should**: Keep business logic in your own bounded context (e.g., `pkg/enterprise/biz/`)
3. ❌ **Should not**: Add business logic to Shared Kernel
4. ❌ **Should not**: Modify Shared Kernel types without coordinating with all dependent teams

### `pkg/data/`
This package provides a shared data access layer:

- **Purpose**: Centralized database client management
- **Contains**: Database client types (`EnterpriseClient`, `DifyClient`, `PluginClient`, `AuditClient`)
- **Consumers**: All services that need database access

## Shared Kernel Usage Guidelines

1. **Minimize changes**: Changes to Shared Kernel require careful consideration and coordination
   - Changes should maintain backward compatibility whenever possible
   - Breaking changes require updates to all dependent contexts
   - Major changes should consider a deprecation period

2. **What should go in Shared Kernel?**
   - ✅ Domain types representing core entities (e.g., `Account`, `Workspace`)
   - ✅ Value objects used across multiple contexts.
   - ✅ Common interfaces and contracts.
   - ❌ Business logic (belongs in bounded contexts)
   - ❌ Infrastructure code (belongs in infrastructure layer)
   - ❌ Service-specific types

3. **Dependency direction**
   - Bounded contexts depend on Shared Kernel
   - Shared Kernel **should not** depend on bounded contexts
   - Example: `pkg/enterprise/` → `pkg/workspace/` ✅
   - Example: `pkg/workspace/` → `pkg/enterprise/` ❌

4. **When to create a new Shared Kernel**
   - When multiple bounded contexts need the same domain concept.
   - When you find yourself duplicating types across multiple contexts.
