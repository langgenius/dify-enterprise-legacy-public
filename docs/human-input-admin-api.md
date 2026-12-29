# EE Human Input 管理 API 设计

本设计覆盖部署级 IM Channel、手动联系人同步、部署内用户查询和 Organization 默认 IM 绑定。IDL 位于 `server/pkg/apis/enterprise/v1/{im_channel,contact,im_sync,member}.proto`，protobuf package 为 `dify.enterprise.api.enterprise`，Go package name 为 `v1`；错误复用同目录 `enterprise_error.proto` 中的统一 `ErrorReason`，沿用现有 Dashboard 路径前缀。

不提供 Email Channel、Platform / External Contact 管理、工作区 override、工作流编辑或运行接口。Contact 没有 workspace / platform / external 分类字段；不能通过增加过滤条件取得这些工作区投影。

这组 API 已接入 EE 服务，交付与验证记录见 [human-input-admin-delivery.md](human-input-admin-delivery.md)。Dify internal API 是部署前置依赖；不能通过 EE 本地访问表或调用 workspace console API 绕过。

能力、查询参数与响应结构优先依据 Dify 已实现的管理 API 及概要；spec 与其冲突时修订 spec。Protobuf 的 typed message、enum、oneof、Timestamp 表达，以及已经确定的 FieldMask / 凭据空串语义继续保留。

## 责任与关键约束

1. IM 专用 RPC 要求 EE Dashboard 登录和企业管理员权限；部署范围由服务端确定，不接受 Organization ID、workspace ID、Dify tenant owner 或 actor 参数。Members 沿用现有鉴权与成员筛选。
2. EE 通过 typed internal HTTP client 调用 Dify application service。Dify 独占 Channel、Contact、identity、binding 和 sync 的业务与持久化。
3. 同一部署最多存在一个当前 IM Channel。读取不会测试 provider、同步联系人或修复 Contact projection。
4. Channel 编辑、删除、替换和已保存配置测试必须携带 Channel ID 与不透明的 `expected_config_version`；过期请求不能修改任何状态。
5. 只有显式 replacement 可以更换 provider 或 provider tenant；普通编辑必须保留 Channel ID、现有 identities 和 bindings。
6. Contact 是 Dify Account 的部署级投影，通过稳定的 Contact ID 对外引用，Account 关联由 Dify 内部维护；workspace membership 变化不能改变 Contact ID。
7. 绑定只能选择当前 Channel 下已经同步的内部 `identity_id`，不能提交自由文本 provider user ID。EE 管理的是 Organization 默认绑定。
8. 响应和审计事件不包含凭据。人工操作通过 EE AuditRecorder middleware 拦截，默认使用 no-op。同步创建向 Dify 传递可信 sys_user ID。

只生成并注册 Kratos HTTP handler，不为本能力注册 gRPC server。现有代码实际依赖 `github.com/go-kratos/kratos/v3`；IDL 使用标准 `google.api.http`，不引入 gRPC-Gateway。

## RPC 与 HTTP 映射

以下路径统一加 `/v1/dashboard/api/integrations/im`。Human Input v2 是业务版本；EE Dashboard 仍使用现有 `/v1/dashboard/api` API 前缀。

| Service / RPC | HTTP | 用途 |
| --- | --- | --- |
| `EnterpriseIMChannel.ListIMChannelProviders` | `GET /channel-providers` | 读取 IM provider 枚举集合 |
| `ListIMChannels` | `GET /channels` | 发现当前 Channel；未配置时 `channels` 为空 |
| `GetIMChannel` | `GET /channels/{channel_id}` | 读取指定当前 Channel 的安全配置 |
| `CreateIMChannel` | `POST /channels` | 使用完整凭据首次创建 |
| `UpdateIMChannel` | `PATCH /channels/{channel_id}` | 按字段掩码编辑当前配置 |
| `DeleteIMChannel` | `DELETE /channels/{channel_id}` | 删除配置；版本放在 query |
| `ReplaceIMChannel` | `POST /channels/{channel_id}:replace` | 显式替换，返回新 Channel ID |
| `TestIMChannel` | `POST /channels:test` | 测试完整的新配置 |
| `TestSavedIMChannel` | `POST /channels/{channel_id}:test` | 测试当前版本或临时编辑 |
| `EnterpriseIMSync.CreateIMSyncRun` | `POST /sync-runs` | 创建或复用当前 active run |
| `GetLatestIMSyncRun` | `GET /sync-runs/latest` | 读取当前 Channel 最近一次同步 |
| `ListLatestIMSyncRunResults` | `GET /sync-runs/latest/records` | 按指定结果分类分页读取 |
| `EnterpriseContact.GetContact` | `GET /contacts/{contact_id}` | 读取一个部署级用户及其默认绑定 |
| `ListIMIdentities` | `GET /identities` | 搜索可选的已同步 IM identity |
| `SetContactIMBinding` | `PUT /contacts/{contact_id}/bindings` | 创建或替换默认绑定 |
| `DeleteContactIMBinding` | `DELETE /contacts/{contact_id}/bindings` | 删除默认绑定 |

Channel create/update/replacement 直接返回 `IMChannel`，省略 Dify JSON 响应中的 `summary` 包装。其余响应保留对象边界：Channel detail 为 `{summary, credentials}`，Channel delete 为 `{channel_id}`；Contact detail 为 `{contact, im_binding_details}`，binding PUT 为 `{contact}`，binding delete 为 `{}`；sync create/latest 为 `{run}`。identity 和同步结果列表使用 `{data, page, limit, total}`。HTTP 成功响应统一为 200，绑定删除的 `google.protobuf.Empty` 编码为 `{}`。

IM 专用接口省略固定的 `kind=im` 和 `connection_mode=custom_app`；部署级绑定省略固定的 Organization scope，不返回 workspace scope。安全凭据读取仍用 provider-specific identifier / `has_*` 字段表达 Dify 的脱敏信息。除此之外不为响应另造业务结构。

## Channel 与凭据编辑

`IMChannelCredentials` 通过 `oneof` 选择六种 provider。Feishu 与 Lark 共享字段结构，但使用不同的 oneof 分支，不能把二者视为同一 provider。输入不再携带容易与 oneof 冲突的第二个 provider discriminator。

`IMChannelConfiguration` 是独立的安全读取模型，只返回 app/client/corp/tenant/agent identifier 和可选 secret 的 `has_*` 状态。必填 secret 在已保存的有效配置中必然存在，不返回占位字符串、masked value 或可回传的 redaction marker。

创建、replacement 和新配置测试必须提交该 provider 的完整必填凭据，不能从已保存配置补全。`verification_token`、`encrypt_key`、`app_token` 使用普通 `string`，空字符串表示未配置，省略字段与显式提交空串等价。Dify 校验必填凭据和秘密值格式，包括非空限制以及 Slack bot token 和非空 app token 的 `xoxb-` / `xapp-` 前缀、Teams tenant/client ID 的 UUID 格式和 WeCom agent ID 的正整数字符串格式。provider 权限与当前部署 transport 的兼容性由 Dify 检查；有效 transport 要求 app token 时，未配置该 token 仍会被拒绝。

编辑使用非空 `FieldMask`，路径相对于 `credentials`，例如 proto 路径 `slack.client_secret`：

| 字段情况 | 语义 |
| --- | --- |
| 路径不在 mask 内 | 保留该字段的已保存值；忽略请求中该字段的值 |
| 路径在 mask 内，提交有效值 | 替换该字段 |
| 路径在 mask 内，`verification_token`、`encrypt_key` 或 `app_token` 为空串或省略 | 清除该字段的已保存值 |
| 路径在 mask 内，必填字段为空，或非空秘密值只包含空白字符 | 由 Dify 校验 |

只允许当前 provider 分支的已知叶子字段；拒绝 `*`、provider 根路径、跨 provider 路径和空 mask。EE 将未选择的叶子字段映射成 Dify 的 `Unchanged`，将上述三个可选凭据的选中空串映射成 Dify 的未配置值 `None`；Dify 合并、校验并加密完整凭据。EE 不读取秘密值来完成合并，也不依赖这些字符串的字段 presence 判断保留还是清除。

示例使用项目当前 codec 的标准 ProtoJSON / lowerCamelCase 字段名。`FieldMask` 的 JSON 值使用 lowerCamelCase 路径字符串：

```json
{
  "expectedConfigVersion": "<opaque-token>",
  "credentials": {"slack": {"clientSecret": "<new-secret>"}},
  "updateMask": "slack.clientSecret"
}
```

清除 Slack app token：提交 `credentials: {slack: {appToken: ""}}` 和 `updateMask: "slack.appToken"`；省略 `appToken` 也具有相同效果。若 mask 中没有 `slack.app_token`，即使提交空串也保留已保存值。创建、replacement 和新配置测试中的这三个空串同样映射成 Dify 的 `None`。不使用 `null` 或 `{"type":"unchanged"}` 定义额外的 JSON 协议。ProtoJSON 的 `null` 按 Protobuf 的字段缺失规则解码为空串，清除意图仍只由 mask 决定。

`TestSavedIMChannel` 要求调用方在 `credentials` 中选择已保存的 provider。测试已保存值时，传入该 provider 的空对象并省略 `update_mask`，例如 `credentials: {feishu: {}}`。省略 mask 时，Dify 只收到 provider 和保留已有值的指令。测试临时编辑时，传入选中的字段和非空 `update_mask`。Dify 校验当前 provider 和版本。测试不写入配置、版本或连接状态，随后保存仍需重新执行 CAS。

缺少/格式错误的版本返回 400；当前 ID 不存在返回 404；合法但过期的版本返回 409。EE 不把配置版本当作可递增数字，也不自动以新版本重试管理写操作。Dify 内部的初始 revision 仍是 1，普通更新递增，replacement 从新 Channel 的 revision 1 开始。

普通更新发现 provider 或 provider tenant 改变时返回 `HUMAN_INPUT_REPLACEMENT_REQUIRED`（409），不能自动替换。无法确认 provider tenant 时返回安全的配置/连接错误，不把失败解释为已获准替换。replacement 必须原子切换新 Channel；旧 Channel 的 identity、默认绑定、override 和同步结果不能再作为当前数据返回。删除同样使旧 Channel 的数据退出当前查询。两者均不自动触发同步。

`event_transport_mode` 是 Dify 部署配置，不进入管理 API 的请求或响应。webhook URL 由 Dify 从部署配置推导，无法通过管理请求修改；无需 webhook 时 `webhook_url` 为空字符串。列表和详情中的状态是已保存快照，不代表实时健康检查。

两种 Channel 测试都将预期 provider 失败映射为 HTTP 200 与 `INVALID_CREDENTIALS / CONNECTION_FAILURE`；成功为 `CONNECTED`。字段校验、CAS、鉴权和未预期异常仍通过 Kratos error 返回。测试覆盖 Dify 的凭据、租户、权限及有效 transport 检查，不虚构没有上游数据的逐项检查结果。

## Contact 与绑定

`Contact.id` 是联系人查询、绑定编辑和同步结果关联使用的稳定标识。Contact 与 Dify Account 的对应关系由 Dify 内部维护。用户资料修改、启停和删除继续使用现有 member API，本设计不增加 Contact CRUD。

`GET /v1/dashboard/api/members` 沿用 Members 的邮箱搜索、筛选、排序和分页。响应中的 `im_contacts_by_account_id` 以本页 Account ID 为键，每项包含稳定的 `contact_id` 和当前 Channel 的 Organization 默认绑定摘要。未绑定成员的 `im_bindings` 是空数组。空页跳过 Dify 查询。

Contact 详情只返回当前可用的 Account-backed Contact，不可用时返回 404。失去某个 workspace 的 membership 不影响部署级 Contact 的可见性。`joined_at` 来自 `Account.created_at`。`GetContactResponse.im_binding_details` 返回各绑定的 identity 明细。Members 摘要和绑定 PUT 只返回绑定 ID 和 provider。

同步条目使用 `ContactSummary`，其中的 `created_at` 是 Contact 创建时间，与完整部署用户视图的 `joined_at` 不同。数据在 run 内冻结，不能当作当前 Contact 可用性的证明。

`ListIMIdentities` 只查询当前 Channel 的同步身份，provider 由服务端根据当前 Channel 确定，不接受 provider 参数，也不查询历史 Channel。`keyword` 沿用 Dify 对 provider user ID、display name、email 的搜索。这里的 IM identity 是 provider 通讯录记录，不是另一个 Contact 类型；`binding_status` 仅计算 Organization 默认绑定，不能因 workspace override 而把身份判断为全局不可用。

`SetContactIMBinding` 调用 Dify 的默认绑定原子替换命令：替换目标 Contact 旧默认绑定和所选 identity 旧 Organization 默认绑定，保留 workspace overrides。请求只提供 `identity_id`，响应是更新后的 `{contact}` 及其中的 binding 摘要，不是单个 binding 或 identity 详情。相同赋值重试保留 Binding ID；实际重绑使用新 ID。EE 不执行“先删后建”或本地全局唯一性判断。事务失败不能丢失任一原绑定。若命令由于并发修改失败，透传绑定冲突，不能自动抢占更新后的状态。

删除默认绑定只影响 Organization scope，找不到绑定返回 404，成功返回 `{}`。Dify 没有联系人 binding 测试管理 API；本设计不定义该 RPC，也不以 Channel test 或工作流 message-template test 代替。

## 同步与分页

创建 run 不接受客户端指定的 provider、revision 或 actor；Dify 捕获当前 Channel revision，创建新 run 或复用单一 active run。create/latest 均返回 `{run}`；`channel_config_version` 沿用 Dify 的 numeric revision，通过 Protobuf `int64` 表达，不能当作 Channel 写入的 opaque token。客户端通过 latest 接口轮询 `QUEUED / RUNNING / SUCCEEDED / FAILED`。终止前 `finished_at` 缺失；完成后 UI 使用它作为同步时间。run 不返回 `started_by`。EE 向内部同步创建请求注入认证管理员的 `started_by_sys_user_id`；按 Dify 响应中持久化的该 ID 查询当前 EE 姓名，输出 `initiator_display_name`。复用 active run 时保留原发起人，用户已删除时显示空姓名；Account 发起的 run 使用 Dify 提供的姓名。

结果必须指定 `ADDED / NOT_MATCHED / FAILED / REMOVED / SKIPPED` 之一。`UNSPECIFIED`、未定义 enum 数字以及 `ALL` 均不接受。每条 `IMSyncResult` 用 `oneof` 表达对应 payload，不组合互不相容的 nullable 字段。`REMOVED` 有三种稳定 reason；Failed 使用安全原因描述，Skipped 不增加 reason contract。

结果中的 Contact 是该次同步保存的 Account-backed 用户快照，不能通过工作区接口补查 Platform / External Contact。`IMDirectoryEntry` 是 provider observation，不是可提交为绑定来源的持久 identity。未匹配条目不会创建 Contact。

identity 和同步结果统一使用 `{data, page, limit, total}`：`page=0` 归一为 1，`limit=0` 归一为 20；拒绝负数和 `limit>100`，越界页返回空集合和准确 total。沿用 Dify 的页码分页，不引入 cursor。Channel 列表因为最多一条而不分页。

没有 Channel 时，identity 和 sync API 返回 404；有 Channel 但从未同步时，identity 列表为空，latest summary / results 返回 404。结果页沿用 Dify 响应，不额外添加 `run_id` 或重复 run summary；不提供 run-by-ID、历史列表或取消接口。summary 与结果为独立请求，本契约不承诺跨请求固定同一个 run。

## 错误与实现边界

所有失败使用 `enterprise_error.proto` 的统一 `ErrorReason` 和现有 Kratos `{code, reason, message, metadata}` 错误结构。只为 Dify 生产代码实际抛出且由管理 controller 转换的业务错误定义 `HUMAN_INPUT_*` reason，集中记录在 `2112xx` 专用区块，本次分配 `211201–211212`；区块前后使用注释分隔线，不再单独定义错误枚举或 proto 文件。

字段、mask 和版本格式校验，以及登录、权限和未预期异常继续复用 EE 既有错误。连接测试的预期 provider 失败仍通过成功响应中的 typed status 表达。保存配置时的 `ChannelProviderError` 在 Dify 中统一转换为 `400 bad_request`，EE 复用通用 400 reason，不新增 provider 配置错误或 502 reason。`IMWriteUnavailableError` 当前仅有声明、controller 捕获和测试注入，没有生产抛出路径，不为其预留业务码。

客户端根据 reason 区分恢复行为，message 仅用于安全展示，不解析其文本。`HUMAN_INPUT_PROVIDER_CONFIGURATION_UPDATED` 要求重新读取配置；`HUMAN_INPUT_REPLACEMENT_REQUIRED` 要求显式调用 `ReplaceIMChannel`，不能自动用新版本重试编辑。`HUMAN_INPUT_IM_BINDING_CONFLICT` 只表示当前 Organization 事务冲突，workspace override 的 identity 复用本身不能判定为冲突。`HUMAN_INPUT_IM_SYNC_DISPATCH_UNAVAILABLE` 不表示没有创建 run，queued run 可能已经持久化。

PGV 注解只校验字段存在、ID 非空、分页区间和 enum 范围。EE 校验 mask 路径和保存态测试的请求结构，并将可选凭据的空串转成清除指令。Dify 校验凭据必填值和 provider 格式。

当前 enterprise 入口注册的 `contrib/encoding/json/v3` codec 使用 `DiscardUnknown: true` 和 `EmitUnpopulated: true`。本服务沿用 Dashboard 的默认解码。部署范围和同步发起人由服务端确定。本文的 message 字段“缺失”指 Protobuf presence 未设置，现有 codec 可以将其编码为 JSON `null`。ID 使用非空 opaque string，不假定所有标识符均为 UUID。

EE 审计范围为 Channel 管理（创建 / 编辑 / 替换 / 删除）、Contact 管理（创建绑定 / 更新绑定 / 解除绑定）和 IM 联系人同步。创建与更新绑定均通过 `SetContactIMBinding` 执行。查询、新配置测试和已保存配置测试不产生审计事件。Dashboard HTTP 响应携带 operation 和 correlation ID。

对上述审计操作，EE middleware 向 AuditRecorder 发送 human actor、operation、target/result ID、operation/correlation ID、时间和 outcome；默认 no-op，不实现存储。internal HTTP timeout 或网络失败不代表写操作没有提交，outcome 为 `unknown`。没有上游 operation 去重保证的写操作不得盲目重试。不得把本地 generated client 或 handler 注册等同于 Dify internal API 已存在。

Dify 配套内部 API 已提供 `/inner/api/enterprise/human-input/v2/*`，包含部署级 Channel、Contact、默认绑定及 sync。EE 通过 typed client 复用该实现。已保存配置测试按调用方选定的 provider 转发字段指令和原版本，由 Dify 执行 CAS。

## 契约验证

Go message、Kratos HTTP handler/client 与 PGV 校验代码位于 `server/pkg/apis/enterprise/v1/`，OpenAPI 位于 `server/pkg/apis/enterprise/openapi.yaml`，TypeScript HTTP client 位于 `web/server/api/enterprise/index.ts`。

在仓库根目录运行 `make proto-gen WHAT=enterprise` 可重新生成；Go 包验证命令为 `cd server && go test ./pkg/apis/enterprise/v1`。

已接入三个 HTTP service、Dashboard JWT/session/MFA/license 链路和 Wire。已通过真实 EE → Dify HTTP/service/SQLite 验证，provider、dispatch 和 EE 用户目录仍为受控替身；未运行本次代码的真实 provider、Redis/Celery 或部署级联调。详细命令及边界见交付记录。

## 与现有 spec 的冲突和范围差异

已按 Dify 管理 API 修订 spec store 中的 `human-input-ee-admin-api/spec.md`。下表记录原条款的修正，以及仍只适用于 workspace console 的范围差异；不修改那些有效的 workspace 规则。

| Spec / 条款 | 现有要求 | 本设计及处理 |
| --- | --- | --- |
| `human-input-ee-admin-api`：读取当前 IM Channel、保存或更新、首次创建 | `GetIMChannel` 返回唯一配置或 `Not configured`；`UpsertIMChannel` 同时承担创建和更新 | 已改为 Dify 的 list/detail/create/update/replacement 操作与响应边界；空列表表达未配置，Get 按 ID 寻址 |
| 同上：替换当前 IM provider、platform tenant 变化或无法确认 | Upsert 隐式 replacement，无法确认 tenant 不变时也执行 replacement | 普通编辑不替换；必须显式调用 `ReplaceIMChannel`。无法确认 tenant 时失败且不写入。遵循参考代码和 `human-input-v2-im-channel-service` 的显式替换边界 |
| 同上：stale / mismatched Channel ID | stale 或不存在/不匹配的 Channel ID 都返回 409 | 当前资源不存在返回 404；版本过期返回 409，与参考代码的 ID-addressed 语义一致 |
| 同上：deployment transport | 只读模式包含 `DISABLED / WEBHOOK / STREAM`，要求管理响应输出模式 | 已删除管理响应中的 mode 要求；模式继续只由部署配置负责，API 不增加 Dify 没有返回的字段 |
| 同上：binding 创建、删除与测试 | 要求 binding 修改返回 identity 状态，额外要求 TestIMBinding | 已改为 Dify 的 PUT `{contact}`、DELETE `{}`，删除 binding 测试要求及所有对应类型 |
| 同上：从同步结果搜索 IM identity | `ListIMIdentities` 支持按 provider 与 IM user ID keyword 搜索 | 当前部署最多一个生效的 IM Channel，服务端据此确定 provider；请求只保留 keyword 和分页参数，不增加无效的 provider 选择 |
| 同上：Contact 查询 | 要求独立 name/email filter，没有明确 detail 与 binding summary 的边界 | 已改为 keyword 搜索和 `{contact, im_binding_details}` 详情；默认绑定保持摘要集合 |
| `human-input-channel-management-console-api`：Console v2 credential DTO、saved connection tests | 每个编辑字段必须出现；用 `unchanged` 保留、`null` 清除；safe read 使用 redacted marker | EE 用 FieldMask 表达编辑意图，可选凭据空串表示未配置或清除；安全读取类型不含秘密字段。仅 EE transport 不沿用 JSON marker；Dify 合并与加密语义保留 |
| 同上：canonical Channels resource、provider discovery | 同一路径列出 Email 与 IM；provider discovery 返回两种 provider 集合 | EE 只定义 IM Channel/provider API。属于本次明确的范围裁剪；原 workspace console API 可以保留 |
| `human-input-console-management-api`：workspace Contact directory APIs | 返回 workspace/platform/external 分组，提供 candidate/add/external CRUD/remove 和管理 batch | EE 保留部署级 Account-backed Contact 的 list/detail，裁掉 type/group、工作区生命周期和 Platform Contact 添加所用的 batch；原 workspace 能力保留 |
| `contact-directory-governance`：Contact 分类与生命周期、联系人分组与添加路径 | 当前 workspace 的类型和可见性由 membership/allow-list 决定，可返回 Platform / External | EE 查询不做 workspace-relative resolution；同部署用户无论加入哪个 workspace 都在同一部署目录中。原规则保留在 workspace console，不应用到本 API |
| `human-input-console-management-api`：draft preview/run/message-template test、node migration；`human-input-runtime-form-api` | 定义编排辅助、调试、表单运行相关接口 | 本次全部排除。这些是其他能力的 spec，不是 EE 必须补齐的接口 |
| `human-input-email-channel-management` 及 console API 的 Email 条款 | Email Channel 配置、测试和管理 | 本次全部排除；不扩展 Email API |

`human-input-ee-admin-api` 对“Account-backed Organization Contact、joined_at、latest-only sync、五类结果、企业管理员权限、Dify 唯一业务 owner”的要求与本次范围一致，保留。

## 参考依据

- 概要聊天：[梳理 HITLv2 管理界面 API](codex://threads/01a1aa75-94b2-7a91-bd3f-290ea74a3909)。
- Dify 代码根目录：`/Users/qg/.codex/worktrees/5ab7/dify`。主要依据为 `api/controllers/console/human_input_v2/{channel,providers,provider_updates,provider_views,config_version}.py`、`api/controllers/common/human_input_v2_contracts.py`、`api/services/human_input_v2/im_channel_service.py` 和 `im_contact_sync/{service,binding_service}.py`。
- Spec store：`/Users/qg/workspace/langgenius/dify-specs/openspec/specs/`；上述冲突表中的名称对应 `<spec-name>/spec.md`。
- [Kratos API definition](https://go-kratos.dev/docs/component/api/)。Context7 未在本会话提供，使用官方文档和项目现有依赖核对生成方式。
