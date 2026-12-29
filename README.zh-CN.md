# Dify Enterprise Legacy

[English](README.md) · **简体中文**

本仓库包含旧版 Dify 企业服务和管理前端，供客户、合作伙伴和社区自行排障、修改和维护。

## 许可与用途限制

**[Dify Enterprise Legacy License v1.0](LICENSE)（源码可用，Source Available）** 对所涵盖的软件有以下限制。

- **可以**免费用于内部生产环境，包括多租户和多工作区。可私下修改、使用 AI Agent 排障，也可委托服务商收费部署和维护。客户须能撤销服务商权限并保留部署。
- **可以**向客户提供收费应用，例如客服机器人，前提是客户只能使用该应用的功能。免费分发或公开 Fork 时须附协议、保留声明、标明改动，并按相同条款授权所分发的修改。
- **须另获 LangGenius 书面许可**才能销售、出租、收费再许可、捆绑进商业软件，或向第三方提供同等托管平台，包括免费服务、白标服务和提供通用平台能力的 API。未经授权不得声称获得官方背书。

以上为摘要，详见[中文解读](docs/license.zh-CN.md)和英文协议。单独授权的组件仍按各自条款使用。Legacy 协议本身不承诺技术支持或安全更新，已有服务合同继续有效。

## 本地开发

先读[开发环境配置](dev/README.md)和 [Makefile 命令](docs/makefile.md)。后端位于 [server](server/)，管理前端位于 [web](web/)。默认授权校验需要单独提供 `libdify_verify.wasm`。请将 `ENTERPRISE_VERIFY_LIB_SOURCE` 指向获准使用的本地文件。公开此仓库不会自动提供该文件或变更运行时校验。

## 架构与开发规范

- [Kratos](https://go-kratos.dev/) 提供 HTTP、gRPC、配置和日志功能。
- 代码按[领域驱动设计](https://martinfowler.com/tags/domain%20driven%20design.html)组织，参见[共享内核](docs/shared-kernel.md)。
- [Google Wire](https://github.com/google/wire) 在编译时生成依赖注入代码，示例见各模块的 `wire.go`。
- [Ent](https://entgo.io/) 管理数据库模式和类型安全的数据访问。
- 提交前运行代码检查，参考 [Effective Go](https://go.dev/doc/effective_go) 和 [Google 代码评审指南](https://google.github.io/eng-practices/review/reviewer/standard.html)。

## 插件连接器

参阅[镜像拉取凭据](docs/How-to-generate-connector-secret.md)和 [GitHub 个人访问令牌](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens)。

## 安装 protoc

在仓库根目录运行下方命令安装预编译的 protoc 28.3。请将 `~/.local/bin` 加入 PATH。也可从 [Protobuf 发布页](https://github.com/protocolbuffers/protobuf/releases/tag/v28.3)下载并按[官方说明](https://protobuf.dev/installation/)安装。

```sh
bash -c 'cd server && source hack/lib/protoc.sh && enterprise::protoc::install'
```

## 检查与格式化

在仓库根目录运行。

```sh
curl -sSfL https://raw.githubusercontent.com/golangci/golangci-lint/HEAD/install.sh | sh -s -- -b $(go env GOPATH)/bin v2.1.6
(cd server && golangci-lint run -c hack/configs/golangci-lint.yaml ./...)
```

在 macOS 上可用下列命令安装用于格式化 Protobuf 文件的工具。

```sh
brew install clang-format
```

## 相关仓库

[权限服务](https://github.com/langgenius/dify-rbac-legacy-public) · [Docker Compose](https://github.com/langgenius/dify-enterprise-legacy-docker-compose-public) · [Helm](https://github.com/langgenius/dify-enterprise-legacy-helm-public)
