# Make Commands

只在仓库根目录保留一个 `Makefile`。具体逻辑在 `make-rules/*.sh`，通过 `make-rules/env.sh` 解析 `PROJECT_ROOT`（monorepo 根）与 `ENTERPRISE_ROOT`（`server/`）。后端命令均在 `cd server` 后执行；前端镜像构建读取 `web/` 子模块。

## Commands
1. make proto-gen $(WHAT)
   根据 proto 文件生成 types 文件.
   如果本地有 clang-format, protobuf 文件会被格式化
2. make generate 
   生成 ent schema, wire, dify client
3. make binary $(WHAT)
   构建二进制文件
4. make docker-image $(WHAT) $(REPO)
   构建 docker image（指定仓库前缀：`make docker-image WHAT=... REPO=…`，把 `…` 换成你当前 shell 里已导出的仓库前缀环境变量即可）。当 `WHAT=web` 时构建前端镜像（多架构 buildx，默认 `--push`；子模块 `web/` 需已 `git submodule update --init`）。
5. make web-docker-image $(REPO) $(TAG) $(PLATFORMS)
   构建前端镜像，等同于 `make docker-image WHAT=web`。保留用于向后兼容。
6. make test
7. make codegen
   生成 crd 的 client
8. make plugin-build-base
   构建插件基础镜像
9. make setup-envtest
   为 k8s controller 生成集成测试环境
10. make migration NAME=add_x [DB=enterprise|audit]
   根据 Ent schema 生成 PG 与 MySQL/TiDB 两套迁移文件（需要 Docker）
11. make migration-check [BASE=<git-ref>]
   校验迁移文件完整性、已发布文件不可变，并回放确认与 Ent 无漂移
12. make migrate-up|migrate-check|migrate-status [DB=enterprise|audit]
   用本地配置对数据库执行迁移、只读检查或输出状态；连接信息来自 `DB_*` 等环境变量

## Options
1. WHAT 是 cmd 或 pkg/apis/ 下的目录名称, 例如 make protogen WHAT=enterprise。在 protogen 时使用 pkg/apis 的目录名，在 binary 和 docker-image 中使用 cmd 下的目录名称

2. 下面是一些环境变量用来控制一些构建镜像时的行为

| Env                       | Default                         | Describe                        |
|--------------------------|----------------------------------|----------------------------------|
| ENTERPIRSE_INTERNAL_IMAGE | false                            | 镜像是否带有 internal 后缀         |
| ENTERPRISE_PUSH_AFTER_BUILD | false                          | 镜像构建完成后是否上传             |
| ENTERPRISE_BUILD_PLATFORM | linux/amd64,linux/arm64         | 构建平台                          |


3. REPO 用来改变镜像的默认前缀,默认值为 docker.io/langgenius
