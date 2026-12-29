---
name: persistence
description: Use when working with persistence layer code, repositories, schema definitions, or data access patterns.
---


# Defining schemas
Strictly follow conventions in [schema conventions](./references/schema.md) when trying to create or update database schemas.

After modifying `enterprise` or `audit` schemas, generate and validate paired SQL migrations using the [db-migration skill](../db-migration/SKILL.md).
