# Dify Gateway

## Overview

The Dify Gateway is a Caddy server that serves as the entry point for all requests to the Dify Services.

## Quick Start

```shell
make run
```

## Caddy Extensions

Here are all the extensions defined in the gateway.

| Extension               | Description             | Doc Link                                           |
| ----------------------- | ----------------------- | -------------------------------------------------- |
| dify_audit              | For audit logging       | TODO                                               |
| dify_credential_patcher | For credential patching | [Credential Patcher](./credential_patch/README.md) |
| dify_rbac               | For RBAC access checks  | TODO                                               |
