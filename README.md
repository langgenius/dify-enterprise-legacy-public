# Dify Enterprise Legacy

**English** · [简体中文](README.zh-CN.md)

This repository contains the enterprise services and administration UI for the previous generation of Dify Enterprise. Customers and partners can inspect the code, diagnose issues and maintain their own deployments.

## License and permitted uses

**[Dify Enterprise Legacy License v1.0](LICENSE) (source available)** imposes the following conditions on covered software.

- **Allowed** — Royalty-free internal production use across tenants and workspaces, private modifications, AI-assisted troubleshooting and paid maintenance. Clients must be able to revoke provider access and retain their deployment.
- **Allowed with conditions** — Charge for access to a specific application such as a support bot if customers only access that application’s functionality. Share copies and public forks for free with the license, applicable notices and marked changes. License distributed changes under the same terms.
- **Written permission from LangGenius required** — Selling, renting, paid sublicensing, commercial bundling or offering a hosted substitute to third parties, even for free or through a white-label service or general-purpose platform API. Do not claim official endorsement without authorization.

The license text governs. Separate component licenses and existing service contracts still apply. The Legacy license itself promises no support or security updates.

## Local development

Start with the [development setup](dev/README.md) and [Makefile reference](docs/makefile.md). The [server](server/) and [admin UI](web/) live in this repository. Default license verification requires a separately supplied `libdify_verify.wasm`. Point `ENTERPRISE_VERIFY_LIB_SOURCE` at an authorized local copy. Publishing the source does not supply the file or change runtime checks.

## Architecture and contributions

- **[Kratos](https://go-kratos.dev/)**: A comprehensive microservice framework for building robust, production-ready applications. It provides components for transport (HTTP/gRPC), configuration, logging, metrics, and more.
- **[Domain-Driven Design (DDD)](https://martinfowler.com/tags/domain%20driven%20design.html)**: We adhere to DDD principles to manage complexity in this large software project. Code is organized by domain, separating business logic from infrastructure concerns. Also see [Shared Kernel](./docs/shared-kernel.md)
- **[Google Wire](https://github.com/google/wire)**: Used for compile-time dependency injection. It helps us build and maintain a clean, decoupled architecture by automatically generating initialization code. See `wire.go` files for usage.
- **[Ent](https://entgo.io/)**: A simple yet powerful entity framework for Go. We use it for schema management, data access, and graph traversal, ensuring type-safe interactions with the database. See `ent/schema` for definitions.
- Run the linter before submitting a PR. See [Effective Go](https://go.dev/doc/effective_go) and [Google’s review guidelines](https://google.github.io/eng-practices/review/reviewer/standard.html).

## Plugin connector

See [image pull secrets](docs/How-to-generate-connector-secret.md) and [GitHub personal access tokens](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens).

## Install protoc

Run this command from the repository root to install the prebuilt protoc 28.3 binary. Add `~/.local/bin` to PATH. Alternatively, download [the release](https://github.com/protocolbuffers/protobuf/releases/tag/v28.3) and follow the [installation guide](https://protobuf.dev/installation/).

```sh
bash -c 'cd server && source hack/lib/protoc.sh && enterprise::protoc::install'
```

## Lint and format

Run from the repository root.

```sh
curl -sSfL https://raw.githubusercontent.com/golangci/golangci-lint/HEAD/install.sh | sh -s -- -b $(go env GOPATH)/bin v2.1.6
(cd server && golangci-lint run -c hack/configs/golangci-lint.yaml ./...)
```

On macOS, install the Protobuf formatter with Homebrew.

```sh
brew install clang-format
```

## Related repositories

[RBAC](https://github.com/langgenius/dify-rbac-legacy-public) · [Docker Compose](https://github.com/langgenius/dify-enterprise-legacy-docker-compose-public) · [Helm](https://github.com/langgenius/dify-enterprise-legacy-helm-public)
