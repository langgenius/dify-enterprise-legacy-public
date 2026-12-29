---
name: config
description: Use when managing configuration files, schemas, templates, or environment-backed config fields.
---

# Usage

- **Schema**: Config schemas are defined in proto files under [pkg/apis/](/pkg/apis/), in subdirs whose names end with `-conf`. Edit the proto first, then run codegen (e.g. `make proto-gen WHAT=<conf-dir>`).
- **Templates**: Some services ship a config template in the image and render it at runtime from environment variables (e.g. [enterprise config](hack/configs/enterprise/config.yaml)). For any new config field, add a corresponding env placeholder in the template (e.g. `field_name: ${ENV_NAME:default_value}`) and document the env name.
