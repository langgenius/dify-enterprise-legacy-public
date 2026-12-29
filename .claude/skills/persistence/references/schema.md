# Schemas

## Schema location
- Schemas are located in `pkg/data/{owner}/schema`, and corresponding generated codes are in `pkg/data/{owner}/ent`, where the owner indicates which database the schema belongs to. Always clarify with user which owner the schema should belong to before creating one.
- Do not modify generated codes.

## Time field rules
- For `updated_at`, use `DefaultUpdate` to ensure automatic updates on write.
- For time fields, use UTC helpers from `schemautil` (do not use local time).

## Repository rules
- Repository should always be interfaces.
- Only repository implementations can access `ent` package.

## Mysql compatibility
- Schemas should be compatible with both postgres and mysql, so avoid using something like `String(65535)` because mysql doesn't support that.