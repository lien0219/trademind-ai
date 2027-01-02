# API 契约

## MCP

管理接口使用 Admin Bearer、正租户上下文和原有响应结构；路径前缀 `/api/v1/tenant/mcp`。详见 [工具清单与授权](mcp.md)。

| 方法 | 相对路径 | 约束 |
| --- | --- | --- |
| GET | 根路径 | `policy, tools, clients, reviews, events, canManage, canCreate, endpoint, oauth`；管理者可查企业客户端和事件，其余仅本人，待确认仅本人。 |
| PUT | `/policy` | 企业管理员及 `settings.manage`，`{enabled, tools, rpm, version, dailyLimit, concurrency, heavyLimit, batchLimit, retentionDays, aiBudget, aiReserve}`；版本冲突 409，关闭或移除工具会撤销受影响的授权。 |
| POST | `/clients` | 非只读成员，`{name, tools, days, redirect?, note?, rpm?, dailyLimit?}`；工具必须是已开放且拥有权限的子集。`{client, token}` 中个人令牌只返回一次；OAuth 返回空 token。 |
| POST | `/clients/:id/revoke` | 本人或同企业管理员；返回 `{revoked:true}`。 |
| POST | `/reviews/:id/decide` | 本人，严格 `{decision:"approve"或"reject",policyVersion?}`（AI 任务批准时必传预览返回的策略版本），不接收替换参数；返回 `reviewId, tool, status, resultId`，重复决定 409。 |
| POST | `/clients/:id/manage` | `{action:pause/resume/rotate/edit,revision,grant?}`；编辑时提供完整授权，OAuth 回调不可变；轮换或编辑独立授权仅一次返回新令牌。 |
| GET | `/stats` | 按租户及本人范围统计当日完成次数、延迟、近七日趋势、错误和调用分布；企业管理员另见预留总额。 |
| GET | `/events` | `page,pageSize` 上限 100，按 `clientId,action,status,kind,start,end,traceId,reviewId` 过滤，日期 UTC 包含结束日。 |
| GET | `/reviews/:id/preview` | 本人待确认业务预览；不返回平台配置，不提交审批。 |
| POST | `/reviews/:id/reconcile` | 仅核对本人任务并记录状态，不再次派发。 |
| GET | `/diagnostics` | 可选本人 `clientId`，在进程内握手和列出有效工具，不验证外部链路。 |
| POST | `/consent` | 仅配置 OAuth 时注册。本人确认 `{client_id, redirect_uri, resource, state, code_challenge}`，返回一次性跳转 `location`。 |

`POST /api/mcp` 是独立的 MCP JSON-RPC 入口，不套 Admin envelope，不接受 Admin JWT；无状态，GET 返回 405。授权无效 401、来源不允许 403、超限 429。发现与交换接口采用 OAuth 原生响应而非业务 envelope。

## 用户与权限

完整权限矩阵、资源范围和迁移边界见 [RBAC 设计](RBAC_PERMISSION_DESIGN.md)，复查步骤见[权限检查](SECURITY_PERMISSION_CHECKLIST.md)。以下路径均以 `/api/v1` 为前缀。

| 方法 | 路径 | 契约 |
| --- | --- | --- |
| GET / POST | `/admin/users` | `user.manage`，当前租户列表/建号；新账号必须先修改临时密码 |
| GET / PATCH | `/admin/users/:id` | 同租户及用户管理权限；编辑显示名、角色、启停 |
| DELETE | `/admin/users/:id` | 同租户有效系统管理员的 `user.manage`；软删除账号、清除店铺授权、安全版本递增与审计同事务；不能删除自己或最后有效管理员；成功 `{deleted:true}` |
| PUT | `/admin/users/:id/store-permissions` | 全量替换授予列表；空数组撤销全部；目标用户及每家店铺都校验租户 |
| POST | `/admin/users/:id/reset-password` | 成功返回一次 `temporaryPassword`；旧凭据立即失效；日志不含密码 |
| GET / POST | `/admin/roles` | 含成员数的角色列表/新建自定义角色；系统权限不可委派 |
| PATCH | `/admin/roles/:code` | 修改名称、描述、权限和 enabled；系统角色拒绝，停启均使成员旧凭据失效 |
| DELETE | `/admin/roles/:code` | 同租户有效系统管理员的 `user.manage`；只允许无未删除成员的自定义角色；有成员返回 HTTP 409 / code 40001，系统角色返回 400；成功 `{deleted:true}` |
| GET | `/admin/permissions` | 返回可委派权限目录，不能靠提交未展示键绕过后端白名单 |
| POST | `/auth/change-required-password` | 验证临时密码、完成强制改密，成功后再登录 |
| DELETE | `/auth/sessions/:id` | 仅撤销当前登录用户的指定会话及关联 Refresh Token |
| POST | `/auth/sessions/revoke-others`、`/auth/logout-all` | 仅影响当前登录用户；事务审计失败整笔回滚并返回 500 |
| POST | `/auth/logout` | Refresh 仅撤销匹配当前用户/会话的记录；撤销与成功审计同事务；数据库查询或审计失败返回错误，成功后清理 Cookie |
| GET | `/auth/profile` | 权限来自服务端；非零租户管理员不返回 `security.key.rotate` |
| GET | `/security/keys/rotation/status`、`/security/keys/references`、`/security/keys/rotation/:id`、`/security/keys/rotation/:id/progress` | 要求[全局管理员身份及轮换权限](RBAC_PERMISSION_DESIGN.md#权限矩阵)，普通租户管理员和自定义角色均拒绝 |
| POST | `/security/keys/rotation/prepare`、`/security/keys/rotation/start`、`/security/keys/rotation/:id/pause`、`resume`、`verify` | 同上；成功审计和控制状态同事务，审计失败返回 500 并回滚；预检/启动仍要求确认短语；暂停/恢复的任务不存在或状态不匹配返回 404，不产生成功审计 |
| GET / POST | `/security/audit/integrity/status`、`/security/audit/integrity/verify` | `audit.read`，只验证当前认证租户的审计链 |

### 账号注册与找回密码

以下路径以 `/api/v1` 为前缀。注册策略控制新账号注册，已有账号接受邀请见[多租户](#多租户)。关闭注册不关闭找回密码。

| 方法 | 路径 | 契约 |
| --- | --- | --- |
| GET | `/auth/registration-policy` | 公开返回 `{mode}`。有效值为 `closed`、`invite_only`、`open`，配置缺失、无效或读取失败时按 `closed` 处理。 |
| GET / PUT | `/settings/registration-policy` | 要求平台级 `settings.manage` 授权。PUT 提交 `{mode}`，更新与审计同事务，成功返回 `{mode}`。 |
| POST | `/auth/send-email-code` | 提交 `email` 和 `scene`（`register` 或 `password_reset`），可指定 `locale`。仅邀请注册还需 `invitationToken`。成功返回 `{ok:true}`，不表示邮件已送达。 |
| POST | `/auth/register` | 提交 `email`、`code`、`password`、`confirmPassword`，可指定 `locale`。仅邀请时还需与邮箱和验证码匹配的 `invitationToken`，成功后按邀请加入企业。开放时新建个人工作空间。成功返回 `{ok:true}`。 |
| POST | `/auth/reset-password` | 提交 `email`、`code`、`newPassword`、`confirmPassword`。仅有效的非 Root 账号可使用找回验证码。成功后撤销旧会话与刷新令牌，返回 `{ok:true}`。 |

`closed` 模式下，格式有效的注册请求及 `register` 场景的发码请求返回 HTTP 403。注册成功不会授予平台管理权限。

## 多租户

以下路径均以 `/api/v1` 为前缀。业务请求的 tenant context 取自已验证的 JWT/Session；请求 body 中的 `tenantId` 只用于切换目标。平台控制面要求已启用的 `platform_operators` 身份；目前没有应用内平台运营者授权管理 API。

| 方法 | 路径 | 权限与契约 |
| --- | --- | --- |
| GET | `/auth/tenants` | 返回当前身份有效 membership 且租户为 active 的可切换租户，以及 `currentTenantId`。 |
| POST | `/auth/tenants/switch` | JSON `{tenantId}`；服务端重新校验租户和 membership，创建 tenant-bound Session 并撤销旧 Session/凭据；拒绝暂停租户、停用成员或非成员。 |
| GET / POST | `/platform/tenants` | 平台运营者分页查询/创建租户。创建需要 `code`、`name`、`ownerEmail`、`idempotencyKey`；租户、owner membership 和成功审计事务提交。可选 `ownerPassword` 只用于新建 owner，首次登录需改密；邀请/创建本身不会启用公开注册。 |
| GET / PATCH | `/platform/tenants/:id` | 平台运营者读取详情/更新租户元数据；写入提交当前 `version`，冲突时拒绝。 |
| PATCH | `/platform/tenants/:id/status` | 平台运营者提交 `{status,version}`；按合法生命周期迁移并撤销暂停/归档/关闭租户成员凭据；状态变化与成功审计同事务。 |
| GET | `/platform/tenants/:id/audit` | 平台运营者查看租户最近最多 200 条操作日志。 |
| GET / PATCH | `/tenant/current` | 查询当前租户；`settings.manage` 可按 `version` 更新资料。 |
| GET / PATCH | `/tenant/members`、`/tenant/members/:id` | `user.manage` 查询成员或更新当前租户成员角色、状态及店铺权限。最后一位有效管理员受保护；变更会使成员旧凭据失效。 |
| POST | `/tenant/members/leave` | 当前成员退出；最后一位有效管理员不能退出。 |
| GET / POST / DELETE | `/tenant/invitations`、`/tenant/invitations/:id` | `user.manage` 管理邀请。创建返回 `{invitation, token, emailSent}`，数据库仅存 Token 摘要。邀请绑定邮箱、角色、店铺授权和有效期。具备邮件服务与有效管理端地址时尝试发信，`emailSent=false` 不撤销已创建的邀请。 |
| POST | `/tenant/invitations/accept` | 已认证用户提交 `{token}`；仅在邮箱匹配且邀请有效时单次接受，返回 `{tenantId}`，不提供匿名注册。 |

成员和邀请端点同时保留 `/tenant/current/members`、`/tenant/current/invitations` 兼容别名。成功响应统一采用 `code`、`message`、`data`、`traceId` envelope。租户生命周期、身份/Session 模型、迁移和回滚边界见[多租户架构](MULTI_TENANT_ARCHITECTURE.md)、[安全控制](MULTI_TENANT_SECURITY.md)与[迁移手册](MULTI_TENANT_MIGRATION.md)。

关键成功审计与业务写入同事务，拒绝/失败审计在回滚后单独写入；日志持久化失败明确返回 500。无模块权限为 403，不可见的跨租户/未授权资源通常为 404。角色、状态、授权及密码变更增加 SQL 安全版本，旧 Access、Refresh 和历史会话不可重用。

新建账号和首次强制改密的新密码统一要求 12–72 位可打印 ASCII 字符，必须包含英文字母和数字，可含英文符号；中文、全角、空格及控制字符均拒绝。旧密码仍按原样验证。前端在本地安全随机生成 20 位密码并提供显式复制；密码重置由后端生成符合规则的一次性临时密码，只在成功响应中返回。删除后历史业务及审计保留；重复删除返回 404。审计或数据库错误时删除整笔回滚并返回 500。

Amazon、Douyin、Lazada、Shopee、TikTok 的店铺 OAuth 刷新以请求前捕获的 TokenVersion 校验提交；凭据、授权状态及刷新成功审计同事务。撤销后到达的旧刷新结果明确失败，不能恢复授权；Provider 持久化失败不得继续把新 Token 当作成功结果使用。

AI 批次、商品图片批次与图片任务的读取需要 `product.view`，写入按文字/图片操作要求 `ai_text.apply` / `ai_image.apply`，并同时验证批次、子任务和输入资源的租户。客服消息同步按 `customer.view` / `customer.operate` 授权并校验店铺范围；运营总览的批次、图片、采集、刊登和客服聚合限定当前租户。

本文件记录 TradeMind 后端 API 的公共约定。新增、删除或修改接口时，必须同步检查后端 handler / service / DTO、前端 services / types / 页面，以及本文档。

## 基础约定

- 基础路径：`/api/v1`
- 健康端点包括 `GET /health` 和 `GET /api/v1/health`（综合诊断）、`GET /health/live`（存活）及 `GET /health/ready`（就绪）。在 `staging` 和 `production`，Redis 缺失或不可访问时就绪端点返回 503。
- 可观测性（需权限）：`GET /api/v1/observability/overview` 返回 `overallStatus`、受保护指标端点、活跃系统告警、最近告警窗口评估、SLO 评估和 telemetry 导出摘要。OTLP 状态区分等待首次导出、最近成功和最近失败，未完成首次导出不会显示为健康。总体状态只表示当前可观测性运行情况，不表示系统已经完成生产发布。系统告警统一在 Admin 告警中心处置，`GET /api/v1/observability/alerts` 支持 `page`、`pageSize`（最大 200）、`status`、`severity`、`module`，并返回 `items[]` 与 `pagination`，旧 `limit` 参数继续兼容；列表字段为 `id`、`ruleId`、`severity`、`status`、`module`、`summary`、`occurrenceCount`、`lastSeenAt`；`POST /api/v1/observability/alerts/:id/ack` 确认告警，`POST /api/v1/observability/alerts/:id/silence` 必须提交 `reason` 与 1-720 小时的 `durationHours`；内部指标：`GET /internal/metrics`，由 Nginx 精确路径与 Gin CIDR 双层保护。固定返回聚合占位值的旧 `/http`、`/tasks`、`/providers`、`/security` 接口不再注册。
- 鉴权：管理端受保护接口使用 `Authorization: Bearer <token>`
- 返回格式：统一 JSON 响应，核心字段为 `code`、`message`、`data`、`traceId`
- 敏感信息：接口不得返回完整 API Key、Token、Secret、Cookie 或密码
- P7-C3 cursor 列表：Product、Order、Inventory Center、Task Center、Webhook Event、Operation Log 支持 `cursor` + `limit`，响应额外返回 `items`、`nextCursor`、`hasMore`、`limit`；旧 `page` / `pageSize` / `list` / `pagination` 兼容保留。超过深 offset 返回 `pagination_offset_too_deep`；cursor 篡改、跨租户/店铺或筛选变化分别返回 `pagination_cursor_signature_invalid`、`pagination_cursor_scope_mismatch`、`pagination_cursor_filter_mismatch`。P7-C4 隔离 Medium PostgreSQL 六类分页 runtime、Query Plan、N+1、Provider 限流、Permission Cache 失效与 Linux Race 证据已关闭；Load/Soak/Regression 仍 pending P7-V2。

## Webhook 入站（公开，无 JWT）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/api/v1/webhooks/:platform/:eventType` | 平台 Webhook 接收：限体、`Content-Type: application/json`、签名/时间戳校验、幂等持久化、快速 ACK；异步由 DB 轮询 Worker 处理。开发可用 `platform=internal-test`（需 `WEBHOOK_ENABLE_TEST_VERIFIER=true`）。成功 `message=accepted`，`data.eventId` / `duplicate`。 |

## Webhook 事件（管理端）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/webhook-events` | 受保护的 Webhook 事件列表；支持 `platform`、`status`、`eventType`、`shopId`、`start`、`end`、`cursor`、`limit`。只返回元数据、摘要和状态，不返回 `payloadBody` 或签名原文。 |

签名头：`X-Webhook-Signature` 或 `X-TradeMind-Signature`；时间戳：`X-Webhook-Timestamp` / `X-TradeMind-Timestamp`（unix 秒或 RFC3339）。`internal-test` 签名为 HMAC-SHA256 hex（payload = `"{unix}.{rawBody}"`）。失败码含 `WEBHOOK_SIGNATURE_*`、`WEBHOOK_TIMESTAMP_EXPIRED`、`WEBHOOK_PAYLOAD_TOO_LARGE` 等，**不**成功 ACK。

示例：

```json
{
  "code": 0,
  "message": "ok",
  "data": {},
  "traceId": "request-id"
}
```

## 认证

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/api/v1/auth/login` | 管理员登录，支持邮箱或手机号。 |
| `POST` | `/api/v1/auth/logout` | 退出登录，客户端丢弃 token。 |
| `GET` | `/api/v1/auth/profile` | 当前管理员信息。 |

## 版本检查

登录后可调用 `GET /api/v1/version/latest`，无需选择企业，无查询参数和请求体。成功时 `data.version` 为官方 GitHub 最新正式版的版本号，格式为 `X.Y.Z`，不含 `v` 前缀。当前管理端版本由构建时注入。

每个后端实例合并并发查询，成功结果缓存 1 分钟。GitHub 不可用、超时或返回无效版本时响应 HTTP 503，业务码 `50301`，`data` 为 `null`。失败结果不缓存。

## 设置

系统设置沿用 Root 的平台设置管理权限和全局租户 0。GET 与 PUT 保留 `data.items`，新增可选 `data.runtimeLimits` 和 `data.collectorDefaults`。前者按[运行参数](env.md#运行参数)的环境变量名转小写索引，每项包含部署默认值 `default`、当前实例值 `active`、整数上下限 `min` / `max` 和是否需要重启 `restart`。后者只包含 1688 采集策略的五个部署默认值，类型为字符串。客户端遇到旧服务端时不展示运行参数表单。抖店读取和离线 OAuth 的数值键使用 `platform_` 前缀，旧 `P10_*` 仅用于部署兼容。密钥、回调地址、能力等级与开关均不在此组。

会话与登录保护支持 `auth_access_token_ttl_minutes`、`auth_refresh_token_ttl_days`、`auth_login_max_attempts`、`auth_login_window_minutes` 和 `auth_account_lock_minutes`。使用响应中的 `min` 和 `max` 校验，后台只能收紧部署限制。保存后重启后端生效。部署收紧时越界的旧值仍在 `items` 中，`active` 返回当前实际生效值，传空字符串恢复继承。

GET 与 PUT 另返回布尔值 `data.alertRecoveryDefault`，表示当前实例的[系统告警恢复通知](env.md#系统告警恢复通知)部署默认值。字段为 `false` 时仍可编辑，字段缺失时客户端隐藏选项。覆盖值在 `items` 的 `system.alert_recovery_enabled`，限定全局租户 0、非加密、`valueType="boolean"`。仅接受字符串 `"true"`、`"false"` 和 `""`，依次表示开启、关闭和恢复继承。无记录时也继承。重复、加密、非法值或错误类型返回 400。全局设置和审计同事务保存，生效时间为下一次系统告警恢复。

通过原有 PUT 只提交发生变化的项。以下请求调整采集链接数、清除文件上限覆盖并关闭系统告警恢复通知。

```json
{
  "items": [
    { "tenantId": 0, "groupKey": "runtime_limits", "itemKey": "collect_batch_max_urls", "itemValue": "30", "valueType": "number", "isEncrypted": false },
    { "tenantId": 0, "groupKey": "runtime_limits", "itemKey": "upload_max_mb", "itemValue": "", "valueType": "number", "isEncrypted": false },
    { "tenantId": 0, "groupKey": "system", "itemKey": "alert_recovery_enabled", "itemValue": "false", "valueType": "boolean", "isEncrypted": false }
  ]
}
```

省略项保持原值。空字符串恢复继承。对 `runtime_limits`，未知键、重复项、加密项、越界或非规范整数字符串、重试初始间隔大于最大间隔、失联判定时长小于或等于心跳间隔均返回 400。只传一侧时会合并另一侧已保存的值或部署默认值，再校验。心跳、失联判定、回收、扫描超时和 Webhook 请求体上限在后端重启后生效。无权限或指定非零租户返回 403。保存和审计在同一事务内完成。

业务页沿用各自的读取权限。`GET /api/v1/collect/providers` 的可批量来源可返回 `batchMaxItems`，已合并来源和租户上限。`GET /api/v1/product-publish/targets` 可返回 `batchLimits`，包含 `maxProducts`、`maxTargets` 和 `maxTasks`。检查与创建请求各自重新读取上限，无需向业务操作员开放系统设置。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/settings` | 读取系统设置。 |
| `PUT` | `/api/v1/settings` | 保存系统设置，敏感字段必须加密。 |
| `POST` | `/api/v1/settings/test-ai` | 经 **AI Gateway** 测试 `settings.ai`（支持 `openai` / `openai_compatible` / `deepseek` / `qwen`）。各服务商 **`{provider}_api_key` / `{provider}_base_url` / `{provider}_model`** 独立存储；可选 JSON：`provider`、`base_url`、`model`、`api_key`（写入当前 provider 对应项；`****` 占位则沿用已保存密钥）、`timeout_sec`，用于**未保存前**用当前表单试连；空 body 仅用库内配置。成功 `data`：`ok`、`message`、`provider`、`model`、`latencyMs`。 |
| `POST` | `/api/v1/settings/test-storage` | 测试 Storage Provider 配置。 |
| `POST` | `/api/v1/storage/test-public-access` | 上传探针图片并通过匿名 HTTP 验证公网可访问性（HTTPS、`image/*`、无登录跳转）；需 `settings.manage`；失败返回 `STORAGE_PUBLIC_*` 错误码。 |
| `POST` | `/api/v1/settings/storage/public-check` | 同上（P1 别名） |
| `GET` | `/api/v1/settings/storage/public-check/latest` | 最近一次公网测试结果（未执行时 `not_run`） |
| `POST` | `/api/v1/settings/test-image` | 测试 `settings.image` 图片 Provider 配置。可选 JSON：`provider`、`testMode`（`config_only` \| `live`，默认 `config_only`）、`settings`（表单覆盖项，支持未保存先测；脱敏 `****` 占位符会忽略并沿用已保存密钥）。成功 `data`：`ok`、`message`、`provider`、`latencyMs`、`supportedTasks`、`configStatus`。不返回 API Key。 |
| `POST` | `/api/v1/settings/test-ocr` | 测试 `settings.image` 中的 OCR 配置。可选 JSON：`provider`（`ai_vision` / `paddleocr` / `baidu` / `aliyun` / `tencent`）、`settings`（表单覆盖项，支持未保存先测；脱敏密钥占位符会忽略）。`paddleocr` 会用后端生成的测试图调用 OCR 服务，检查连通性、文字 `blocks` 与 `bbox`；成功 `data`：`ok`、`message`、`provider`、`latencyMs`、`blocks`、`bboxOk`。 |

## ERP 采购基础

所有接口均需 JWT、租户上下文和对应权限。采购状态写使用 `expectedRevision` 防止并发覆盖；收货使用调用方生成的稳定 `idempotencyKey`，同一采购单下同键同 payload 返回原结果，同键不同 payload 返回 `409`。

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| `GET` | `/api/v1/warehouses` | `warehouse.view` | 当前租户仓库列表。 |
| `POST` | `/api/v1/warehouses` | `warehouse.manage` | 创建仓库；JSON：`code`、`name`、`isDefault`。 |
| `PUT` | `/api/v1/warehouses/:id` | `warehouse.manage` | 更新仓库名称、启停状态和默认仓；JSON：`name`、`status`、`isDefault`。默认仓必须启用，同租户默认仓在事务内唯一切换。 |
| `GET` | `/api/v1/logistics/channels` | `logistics.view` | 当前租户物流渠道列表。渠道只含本地主数据，不含承运商凭据。 |
| `POST` | `/api/v1/logistics/channels` | `logistics.manage` | 创建本地物流渠道；JSON：`code`、`name`、`carrier`。编码在租户内唯一且创建后不可变。 |
| `PUT` | `/api/v1/logistics/channels/:id` | `logistics.manage` | 按 `expectedRevision` 更新名称、承运商和启停状态；并发版本不一致返回 `409`。 |
| `GET` | `/api/v1/logistics/rate-templates` | `logistics.view` | 当前租户本地运费模板列表，包含渠道与可选仓库标签。 |
| `POST` | `/api/v1/logistics/rate-templates` | `logistics.manage` | 创建运费模板；按渠道、可选仓库、2 位国家/地区代码、可选区域/邮编前缀、闭合重量区间匹配，金额字段为整数最小货币单位。基础费覆盖起始重量，超出部分按每个起始千克计费。 |
| `PUT` | `/api/v1/logistics/rate-templates/:id` | `logistics.manage` | 按 `expectedRevision` 更新模板资料与状态；模板编码不可变，并发版本不一致返回 `409`。 |
| `GET` | `/api/v1/warehouses/:id/locations` | `warehouse.view` | 查询指定仓库库位；默认仅返回启用库位，传 `includeInactive=true` 可包含停用库位。 |
| `POST` | `/api/v1/warehouses/:id/locations` | `warehouse.manage` | 创建库位；JSON：`code`、`name`、可选 `zone`。编码在租户仓库内唯一且创建后不可变。 |
| `PUT` | `/api/v1/warehouses/:id/locations/:locationId` | `warehouse.manage` | 更新库位资料和状态；JSON：`name`、可选 `zone`、`status=active|inactive`。 |
| `GET` | `/api/v1/products/:id/skus/:skuId/warehouse-balances` | `inventory.view` | 读取当前租户下该规格的分仓余额；返回仓库名称、在手、预占、在途、残损、可用量和版本。 |
| `POST` | `/api/v1/products/:id/skus/:skuId/adjust-stock` | `inventory.operate` | 人工调整所选仓库的在手库存；JSON：`warehouseId`、`stock`、`idempotencyKey`、可选 `reason` / `remark`。同键同 payload 幂等返回，同键不同 payload 返回 `409`；仓库余额、不可变流水、兼容变更日志与 `product_skus.stock` 兼容聚合字段在同一事务提交，并保留尚未迁移订单路径形成的差额，不创建平台同步任务。 |
| `GET` | `/api/v1/inventory/warehouse-ledger/reconciliation` | `inventory.view` | 分页对账仓库可售合计（各仓在手减残次）与 `product_skus.stock` 兼容投影；返回仓库在手、残次、可售、差异和余额数，支持 `page`、`pageSize`、`status=matched|unmigrated|mismatch`。 |
| `POST` | `/api/v1/inventory/warehouse-ledger/migrate-legacy` | `inventory.operate` | 重复安全地迁移一批尚无仓库余额的历史规格；JSON：`limit`（默认 100，最大 500）。优先进入启用的默认仓，没有默认仓时创建/复用租户级 `PENDING_ALLOCATION` 待分配仓。 |
| `GET` | `/api/v1/inventory/warehouse-placements` | `inventory.view` | 查询指定仓库的 SKU 条码/库位绑定；必须提供 `warehouseId`，可选 `productSkuId`、`includeInactive=true`。 |
| `POST` | `/api/v1/inventory/warehouse-placements` | `inventory.operate` | 创建单仓 SKU 绑定；JSON：`warehouseId`、`productSkuId`、可选 `locationId`、`barcode`、`status`。同仓同 SKU 只能有一条绑定，启用条码在仓内不可重复。 |
| `PUT` | `/api/v1/inventory/warehouse-placements/:id` | `inventory.operate` | 更新绑定的库位、条码和状态；不会改写历史波次快照。 |
| `GET` | `/api/v1/inventory/warehouse-transfers` | `inventory.view` | 分页查看当前租户调拨单；支持 `page`、`pageSize`、`status`。 |
| `GET` | `/api/v1/inventory/warehouse-transfers/:id` | `inventory.view` | 查看调拨单明细和当前 revision。 |
| `POST` | `/api/v1/inventory/warehouse-transfers` | `inventory.operate` | 创建单仓到单仓调拨草稿；JSON：`idempotencyKey`、`sourceWarehouseId`、`targetWarehouseId`、`reason`、`remark`、`items[]`，第一版每个 SKU 仅允许一条明细。 |
| `POST` | `/api/v1/inventory/warehouse-transfers/:id/submit` | `inventory.operate` | 草稿提交审批；JSON：`expectedRevision`、`idempotencyKey`、可选 `reason`。 |
| `POST` | `/api/v1/inventory/warehouse-transfers/:id/approve` | `inventory.approve` | 审批调拨单；与调拨创建、发出和收货分离，支持 reviewer 职责分离。 |
| `POST` | `/api/v1/inventory/warehouse-transfers/:id/dispatch` | `inventory.operate` | 发出调拨，校验可用库存并把源仓在手转入在途；事务内写不可变流水。 |
| `POST` | `/api/v1/inventory/warehouse-transfers/:id/receive` | `inventory.operate` | 目标仓收货，把源仓在途转为目标仓在手；同一 action 幂等。 |
| `POST` | `/api/v1/inventory/warehouse-transfers/:id/cancel` | `inventory.operate` | 取消草稿、待审批或已审批调拨；发出后不可取消。 |
| `GET` | `/api/v1/inventory/stocktakes` | `inventory.view` | 分页查看当前租户盘点单；支持 `page`、`pageSize`、`status`。 |
| `GET` | `/api/v1/inventory/stocktakes/:id` | `inventory.view` | 查看盘点快照、实盘数量和当前 revision。 |
| `POST` | `/api/v1/inventory/stocktakes` | `inventory.operate` | 创建盘点中草稿；JSON：`idempotencyKey`、`warehouseId`、`reason`、`remark`、`items[]`。创建时记录仓库余额快照并确保历史 SKU 已进入仓库账。 |
| `PATCH` | `/api/v1/inventory/stocktakes/:id/items/:itemId` | `inventory.operate` | 录入或更正一条实盘数量；JSON：`expectedRevision`、`idempotencyKey`、`countedOnHand`、`remark`。同键同 payload 幂等返回，同键不同 payload 返回 `409`。 |
| `POST` | `/api/v1/inventory/stocktakes/:id/submit` | `inventory.operate` | 提交盘点审核；所有明细必须已有实盘数量。 |
| `POST` | `/api/v1/inventory/stocktakes/:id/approve` | `inventory.approve` | 审核盘点结果；与盘点创建、录入和过账职责分离。 |
| `POST` | `/api/v1/inventory/stocktakes/:id/post` | `inventory.operate` | 过账盘点差异；校验快照版本，事务内更新仓库在手、不可变流水、兼容聚合和变更日志；快照过期返回 `409` 且不产生部分写入。 |
| `POST` | `/api/v1/inventory/stocktakes/:id/cancel` | `inventory.operate` | 取消盘点中、待审核或已审核盘点；过账后不可取消。 |
| `GET` | `/api/v1/suppliers` | `supplier.view` | 当前租户供应商列表；无 `pii.read_full` 时电话和邮箱脱敏。 |
| `POST` | `/api/v1/suppliers` | `supplier.manage` | 创建供应商；JSON：`code`、`name`、`contactName`、`phone`、`email`。 |
| `PUT` | `/api/v1/suppliers/:id` | `supplier.manage` | 更新供应商名称、启停状态和联系方式；JSON：`name`、`status`、`contactName`，可选 `phone`、`email`，敏感字段省略时保留原值，响应继续按权限脱敏。 |
| `GET` | `/api/v1/suppliers/:id/skus` | `supplier.view` | 查询供应商关联的本地商品规格及供应商货号、采购价、起订量和交期。 |
| `POST` | `/api/v1/suppliers/:id/skus` | `supplier.manage` | 绑定本地 SKU；JSON：`productSkuId`、`supplierSkuCode`、`unitCostMinor`、`currency`、`minOrderQty`、`leadTimeDays`。 |
| `GET` | `/api/v1/purchase-orders` | `procurement.view` | 采购跟单分页，支持 `page`、`pageSize`、`orderNo`、`supplierId`、`warehouseId`、`status`、`minWaitingDays`、`pendingSkuId`。 |
| `GET` | `/api/v1/procurement/payables` | `procurement.view` + `procurement.payable_view` | 见 [统一应付工作台](#统一应付工作台)。可选 `supplierId`、`warehouseId`、`mode=summary`；全企业预测用 `mode=forecast`。 |
| `GET` | `/api/v1/purchase-orders/:id/payable` | `procurement.view` + `procurement.payable_view` | 只读核对收货、退货与应付明细。 |
| `POST` | `/api/v1/purchase-orders/:id/payable-entries` | 同上 + `procurement.payable_record` | 仅登记已核实事实，见 [采购应付](#采购应付与供应商对账)。 |
| `GET` | `/api/v1/procurement/supplier-statement` | `supplier.view` + `procurement.view` + `procurement.payable_view` | 必填 `supplierId`，按币种汇总已确认余额。 |
| `GET` | `/api/v1/procurement/supplier-performance` | `procurement.view` + `supplier.view` | 必填 `supplierId`；返回同租户供应商最近审批记录的分币种收货、退货、订单原额和同规格采购价变化。 |
| `GET` | `/api/v1/procurement/replenishment-suggestions` | `procurement.view` | 安全库存/补货建议工作台；可选 [周转分析](#库存周转与交期参考) `analysisDays`、`risk`（另需 `inventory.view`）；必须提供 `warehouseId`，支持 `keyword`、`status=actionable|not_needed|blocked_inventory_mismatch|blocked_inventory_unmigrated|blocked_supplier_missing|blocked_supplier_selection`、`page`、`pageSize`；`format=csv` 导出当前筛选结果（最多 5000 行）。计算口径为 `warningStock - (available + inTransitTransfer + pendingPurchase)`；唯一有效供应商时按起订量向上取整，多个供应商时返回候选供人工选择。兼容投影按全局仓库可售合计对账；库存账不一致/未迁移或无供应商时返回阻断状态。GET 不产生写入。 |
| `POST` | `/api/v1/purchase-orders` | `procurement.manage` | 幂等创建采购单；JSON：`idempotencyKey`、`supplierId`、`warehouseId`、`currency`、`remark`、`items[]`。明细含 `productSkuId`、可选 `supplierSkuId`、`quantity`、`unitCostMinor`。 |
| `POST` | `/api/v1/purchase-orders/from-replenishment` | `procurement.manage` | 人工确认补货建议后创建一张本地采购草稿；JSON：`idempotencyKey`、`warehouseId`、`supplierId`、`remark`、`items[]`，明细含 `productSkuId`、`supplierSkuId`、`quantity`、`suggestionHash`。服务端重新计算目标仓缺口、库存投影、供应商资料、币种和起订量；建议过期、被阻断、供应商或数量不匹配时返回 `409`，整笔不创建。成功仅为 `draft`，不自动提交、审批、收货，不调用供应商或真实平台，不启动任务。 |
| `GET` | `/api/v1/purchase-orders/:id` | `procurement.view` | 采购单及明细；明细附带租户内商品标题、规格编码和规格名称作为只读展示字段。 |
| `POST` | `/api/v1/purchase-orders/:id/submit` | `procurement.manage` | 草稿提交审批；JSON：`expectedRevision`、可选 `reason`。 |
| `POST` | `/api/v1/purchase-orders/:id/approve` | `procurement.approve` | 审批采购单；JSON 同上。 |
| `POST` | `/api/v1/purchase-orders/:id/cancel` | `procurement.manage` | 取消尚未收货的采购单；JSON 同上。 |
| `POST` | `/api/v1/purchase-orders/:id/close` | `procurement.manage` | 关闭已审批或部分收货采购单；JSON 同上。 |
| `POST` | `/api/v1/purchase-orders/:id/receipts` | `procurement.receive` | 分批收货；JSON：`expectedRevision`、`idempotencyKey`、`items[]`，明细含 `purchaseOrderItemId`、`quantity`。采购明细、收货记录、库存余额、库存流水和兼容聚合库存在同一事务提交。 |
| `GET` | `/api/v1/purchase-orders/:id/returnable-receipt-items` | `procurement.view` | 查询原收货明细的已收、有效退货占用和剩余可退数量；已取消退货不占用额度。 |
| `GET` | `/api/v1/purchase-returns` | `procurement.view` | 采购退货分页列表；支持 `page`、`pageSize`、`status`、`purchaseOrderId`。 |
| `POST` | `/api/v1/purchase-returns` | `procurement.manage` | 幂等创建采购退货草稿；JSON：`idempotencyKey`、`purchaseOrderId`、必填 `reason`、`remark`、`items[]`，明细含 `goodsReceiptItemId`、`quantity`。所有未取消退货单共同占用原收货可退额度。 |
| `GET` | `/api/v1/purchase-returns/:id` | `procurement.view` | 采购退货详情及原收货关联明细。 |
| `POST` | `/api/v1/purchase-returns/:id/submit` | `procurement.manage` | 提交退货审批；JSON：`expectedRevision`、`idempotencyKey`、可选 `reason`。 |
| `POST` | `/api/v1/purchase-returns/:id/approve` | `procurement.approve` | 审批采购退货；审批人与最终执行人必须为不同账号。 |
| `POST` | `/api/v1/purchase-returns/:id/complete` | `procurement.return` | 执行退货；校验仓库可用量，单事务扣减仓库在手、写不可变流水、兼容库存投影和变更日志。库存不足整笔回滚。 |
| `POST` | `/api/v1/purchase-returns/:id/cancel` | `procurement.manage` | 取消草稿、待审批或已审批退货并释放原收货可退额度；完成后不可取消。 |

金额字段均为整数最小货币单位。`400` 表示字段或租户资源无效，`404` 表示资源在当前租户不可见，`409` 表示 revision、状态、超收/超退、库存不足、库存账差异、职责分离或幂等冲突。采购工作台位于采购菜单下，库存账迁移与对账位于库存菜单下；这些 API 不触发真实平台库存同步，也不包含供应商退款或财务结算。

### 收付登记的重复请求

超时后可用相同身份、原幂等键和完全相同的命令核对原登记结果。修改金额、实际发生日、单据、版本或冲正对象应视作不同命令。重复请求核对原摘要、流水身份、序号与时间，应付另核对供应商、依据摘要格式和退货金额。保留既有摘要和原币整数精度。冲正追加凭据，原始流水和历史预测快照保持不变。凭据冲突时先刷新核对，禁止自动补录。

### 统一应付工作台

`GET /api/v1/procurement/payables` 仅接受非零租户，按可选 `supplierId`、`warehouseId`（非零 UUID）缩小范围。仅查询本企业 `received` 和 `closed` 单据，按单复用下节台账口径。未知参数、重复字段、非法 ID 或模式返回 400，权限不足 403。候选超过 2000 单返回 413，不能以部分结果替代全量。只读可重复读事务按 100 单分批读取，超时 12 秒。无付款、审批、修改库存或自动重试行为。

- 结果 `asOf` 为 UTC 查询时刻，`total` 为全部候选单数。`counts` 提供 `overdue`、`dueToday`、`nextSeven`、`credit`、`unconfirmed`、`blocked` 六项单数。`mode=summary` 仅返回这些信息和空 `orders`，供运营待办使用；不发送金额、凭据编号或经办人。未有任务不代表所有应付款均已结清。
- `mode=forecast` 仅用于未限定供应商或仓库的全企业汇总，不能与这两项筛选组合。返回空 `orders`、计数和分币种 `forecast`，见[销售应收与资金预测](#销售应收与资金预测)。默认明细与 `mode=summary` 不附加此字段。
- 默认 `orders[]` 为逐单状态、金额、账龄、到期日、供应商与仓库 ID、`openingMinor` 和 `payments`，不含原凭据或写入版本。`payments` 是 UTC 登记月份到整数金额字符串的映射；有效期初加有效付款必须等于 `paidMinor`。未确认或凭据异常订单不计入金额；多付不抵扣别单。名称及商品标识按额外权限提供。`currency`、`view`、`status`、`payableMonth`、`payableGroup` 为 `/finance/payables` 页面参数，不传到后端。
- 付款计划只看有未付余额的单据。今日以 UTC 自然日判定，未来 7 天和未来 30 天分别为明日起第 1–7、1–30 天，两段重叠不可相加。逾期与今日到期单列，30 天后从第 31 天起。账龄按末次收货日计，0–30、31–60、61–90、91 天及以上互斥，不能替代逾期天数。
- 支出是当前仍生效的 `payment` 金额，按原登记月统计，**不是银行流水**。不计期初、冲正行或已被冲正的原付款；跨月冲正后原月重查会变化。退货只改变应付或多付，不等于收到供应商退款。仅当所有实际收货行均可追溯至同一可见商品时才归入商品；跨商品、缺失或不可见的单据列为未归属，不估算拆分。币种独立汇总，采购金额仍采用百分之一单位的整数字符串。

### 采购应付与供应商对账

仅非零租户。此处只登记本地采购货款，不含税费、运费、预付款分摊、跨单抵扣、跨币种换算、真实收付款、供应商退款、会计凭证或催款通知。所有 `*Minor` 为采购口径的非负整数**字符串**（每单位 100），不通过 JS 浮点数。录入时间 `createdAt` 不是外部实际转账时间。

- 单据 `GET` 返回 `purchaseOrderId`、`purchaseOrderNo`、`supplierId`、`currency`、`status` 与可空的 `receivedMinor`、`returnedMinor`、`paidMinor`、`outstandingMinor`、`creditMinor`。`receipts[]`、`returns[]` 按单展示 `id`、`number`、`at`、`amountMinor`，金额使用原采购行单价和实际收货或已完成的原收货关联退货数量。未完成退货不抵扣。只接受 `received` 或有收货的 `closed` 订单，未收余量不入账。单据、行、时间、数量、版本或登记证据异常为 `blocked`，不展示部分金额；无有效期初为 `unconfirmed`，已付、未付、多付均 `null`。缺记录不当作欠款。
- 设余额为收货原额 − 已完成退货抵扣 − 有效期初及后续已付合计。未付和多付分别取余额与相反数的非负部分。零为 `settled`，多付为 `credit`；未付按 UTC 自然日与 `dueDate` 比较，状态为 `open`、`due_today` 或 `overdue`。仅未付状态的 `ageDays`（自末次收货）和 `overdueDays`（超过约定日）有账龄意义。退货后多付不自动退款或冲抵其他订单。
- 登记 `POST` 使用严格 JSON，上限 4096 字节。必传 `kind`、`currency`、`amountMinor`、`reference`、`expectedVersion`（最近一次单据 GET 的 `version`）、`idempotencyKey`（8–128 位字母数字或 `:_-`）。凭据编号 `reference` 为企业内唯一，首位字母或数字，后续允许字母、数字与 `._/-`，最长 64，统一转大写；只填内部凭据标识，不传银行账户、个人身份信息或密钥。
  - `confirm`：仅尚未确认时登记已核实的期初已付总额，必须显式提供金额（未付为 `"0"`），不超过收货原额。另传必填 `dueDate`（`YYYY-MM-DD`，UTC）。
  - `payment`：追加本次**已发生**的付款，正金额且不大于当前未付余额。不能为已结清或多付单登记付款。
  - `reverse`：另传 `reverses`，仅能全额冲正最近仍有效记录 `reversibleId`，金额必须与原记录相同。逆序冲正到期初时恢复待确认。不得删除原记录或复用旧凭据号。
- 成功返回新增记录（`id`、`sequence`、`actorId`、`kind`、`amountMinor`、`returnedMinor`、`reference`、`createdAt` 等）。同租户、同人、同单、同幂等键与相同规范化参数重放原结果，不再记账或审计；无效字段 400，权限不足 403，单据或供应商不可见 404，版本变化、超付、凭据重复、幂等冲突或顺序不符 409。结果不确定时先刷新核对。服务端在锁定采购单和关联退货后复算，记账和审计同事务提交。
- 供应商对账单在只读一致快照中读取同租户 `received`、`closed` 采购单。`orders[]` 含逐单金额与状态；`currencies[]` 按原币列 `count`、`outstandingMinor`、`overdueMinor`（未付的子集）、`creditMinor`。`unconfirmed`、`blocked` 计数独立列出且不计入金额。超过 500 张候选单返回 413，不能用部分数据充当全部余额。

### 库存周转与交期参考

库存健康：在下述 GET 请求附加 `health=1`，必须指定 `analysisDays`，不可与 CSV 合用；沿用采购和库存双权限。返回 `health.total`、`counts`（各风险的 SKU 数）、`excessUnits`（滞销及高覆盖可用件数）、`quoteMinor`（按当前唯一有效供应商报价估算，分币种的最小单位整数字符串）、`unpriced`（未纳入报价估算的规格数）。先按仓库、关键词、状态选取，再统计健康度，最后按风险和页码筛选明细。全部为 `short_history` 或 `ledger_gap` 时不显示滞销数量结论。估值非财务库存账，不创建采购草稿，不影响原建议哈希。关键词命中的原始候选上限 5000 个规格，超限返回 413；读取超时 15 秒。

`GET /api/v1/procurement/replenishment-suggestions?warehouseId=<UUID>&analysisDays=30&risk=lead_shortfall`。基础查询仍只需 `procurement.view`。分析与带分析的 CSV 还需 `inventory.view`，权限不足返回 403。周期只接受 7、30、90，传 `risk` 必须指定周期；非法组合返回 400。Admin 有权限时默认 30 天，选择“仅补货建议”后不发送分析参数。`analysisDays=off` 仅供前端页面 URL 恢复状态，不是 API 参数值。

- 时间范围为 `[analysisAsOf − days × 24 小时, analysisAsOf)`，`analysisAsOf` 为 UTC 查询时刻。每行 `analysis` 至少有 `days`、`risk`。库存与待收量来自同一个只读快照。基础建议和分析均排除已删除的调拨单、供应商及规格绑定；旧建议在确认时按原规则重新校验。筛选在分页与 5000 行导出上限检查之前执行。另一次导出会按新的时刻重新查询。
- `outbound` 仅计该仓该规格订单实际扣减的正件数，要求流水与成功库存效果的租户、仓、商品、规格、订单行、事件键和数量相符。预占、释放、调拨、采购退货、盘点和调整不算订单出库。`salesReturns` 为销售退货入仓流水件数，`refundRestores` 为订单退款回补件数，分别列示，均不冲减出库。不是净销量或金额周转。
- `dailyOutbound` = 出库件数 / 天数。`averageOnHand` = 各段在手量 × 持续时长之和 / 窗口时长，含预占及残次。`turnover` = 出库件数 / 平均在手量，分母为零时省略。日均出库、周转次数保留至 3 位小数，平均在手量至 2 位。
- `coverageDays` = 当前可用量 / 日均出库；`projectedCoverageDays` 的分子再加待收采购和入仓在途调拨。计算用未舍入的日均值，覆盖天数向下取至 2 位小数。无出库不计算覆盖或交期，不以无限大或 0 替代。
- 仅有一个供应商绑定且 `leadTimeDays` 在 1–3650 天时，`leadDemand` = 向上取整（出库件数 × 交期 / 周期天数）；`leadGap` = max(0, 交期需求 + 安全库存 − 可用 − 待收采购 − 在途调拨)。`referenceQuantity` 再按起订量的整数倍向上取整；起订量无效或结果超过 1,000,000 时省略。此情景假设全部在途和待收均及时到货，不是到货承诺。**不覆盖原预警库存缺口、建议采购量、建议哈希或草稿输入。**

Admin 补货试算仅在浏览器计算，不是新 API 参数。要求库存记录可核实、正出库、唯一有效供应商，并以原始出库件数重新核对 `leadDemand`、`leadGap` 和 `referenceQuantity`。试算日均 = `outbound / days × (1 + 出库变化百分比 / 100)`，变化范围 −90% 至 +200%。现货耗尽日从 `analysisAsOf` 按可用库存和试算日均估计，不含到货；缺查询时间不推算日期。试算安全库存取原安全库存和缓冲天数（0–90）对应需求向上取整的较大值。交期需求同样向上取整，分别按全部按时到货与零到货重算缺口，均按起订量向上取整；超出原数量上限不展示结果。试算不改变原建议或写请求。

每行仅有一个主风险，按以下顺序判断：

1. `ledger_gap`：库存投影阻断、流水不连续、版本/余额或订单效果不符等；`short_history`：目标仓历史不足或缺少期初锚点。这两类只返回周期和风险，不将缺失填成 0。
2. `out_of_stock`：可用为零。否则无出库为 `no_outbound`，仅 90 天持续有在手量且无出库为 `slow_moving`（该筛选仅适用 90 天，不代表一直可售）。
3. 有出库，计入在途和待收仍有交期缺口为 `lead_shortfall`；仅计入后才够为 `inbound_dependent`。其余按现货可覆盖至少 90 天 `high_cover`、现货满足交期及安全库存 `covered` 或缺少唯一有效交期 `lead_unknown` 区分。

`format=csv` 不传周期仍为原 17 列；带周期追加周期、风险码及上述 12 个指标，未知值留空，有凭据的零保留 `0`。分析不回填历史，不启动采购、发货或外部调用。

### 采购跟单和供应商表现

- `GET /api/v1/purchase-orders`：`orderNo` 为最长 64 字符的单号片段，`%`、`_` 按字面匹配；状态使用原采购单枚举。`minWaitingDays` 接受 1–3650 的正整数，仅匹配已审批待收货和部分收货的订单，从审批时刻起按满 24 小时计，最早审批在前。未选择天数时仍按创建时间倒序。`pendingSkuId` 要求同时传 `warehouseId`，只返回该仓库和规格实际还有未收数量的订单。非空 ID 必须为非零 UUID；非法条件返回 400。
- `followUp` 是订单号、供应商、仓库及可选待收规格范围的全量统计，不受分页、状态或等待天数二次筛选影响。`pendingApproval`、`approved`、`partial` 为互斥订单数；`waitingSevenDays` 为后两者中审批后已满 7 天的子集，不可相加。指定待收规格时 `pendingSkuQuantity` 是该规格待收件数，`pendingSkuLabel` 是可用时的当前规格编码或名称。补货建议与此查询复用同一在途采购明细条件，读取时间不同可能产生变化。
- 列表行可选 `progress` 返回整单 `ordered`、`received`、`outstanding`，特定规格查询另返回行内 `pendingSkuQuantity`。`waitingDays` 只在未收齐且审批时间有效时存在；缺少明细、数量不合法或状态矛盾时省略进度。关闭单的余量不再计入待收，已完成退货不改写原收货量。列表不返回全部采购明细。
- `GET /api/v1/procurement/supplier-performance?supplierId=…`：单一供应商、全部仓库，按审批时间倒序取最近 100 张 `approved`、`partially_received`、`received`、`closed` 的非删除订单，缺少审批时间的记录排在最后。`sampleSize` 包含排除单，`hasMore` 表示有更早采购记录。无权限返回 403，不可见供应商返回 404。结果不包含联系人、电话、密钥或单据幂等键。
- `currencies[]` 按币种返回核验通过的 `orderCount`、`amountMinor`（原始订单总额，整数字符串，按采购模块两位小数展示，未扣退货，非应付）、`ordered`、`received`、`outstanding`、`returned`、`fullyReceived`。`returnRateBps` 为已完成退货数量 / 已收数量，四舍五入至基点；未收货不返回。`averageReceiptHours` 仅统计已全部收货单，从审批到最后一笔收货的平均时长，四舍五入为整小时；无样本时不返回。未记录历史承诺交期，不计算逾期或准时率。
- `excluded[]` 提供原单 `id`、`purchaseOrderNo` 和 `reason`：`receipt_mismatch`、`return_mismatch`、`invalid_approval_time`、`invalid_receipt_time`、`invalid_currency` 或 `amount_mismatch`。存在排除单时暂停整个样本比价。`priceChanges[]` 仅列同一 SKU 同币种最近两次审批价格不同且先后顺序明确的记录，含两张原单 ID、编号和原币单价；不以供应商当前报价替代。只读统计不触发收货、退货、库存或财务写入。

## 订单库存生命周期

分仓确认和本地出库可在请求中断后使用相同幂等键人工续办。有效租约仍会阻止并发执行。出库波次遇到仍在处理的订单时保持该订单已打包，刷新波次后可在租约释放或到期时续办。

订单、订单明细和库存 effect 均按当前租户隔离。订单库存只支持单订单单仓：手工订单首次应用库存时必须提供启用的 `warehouseId`；平台订单首次处理时绑定当前租户启用的默认仓。已有成功库存 effect 后不能修改订单仓库、该明细的数量和绑定规格或删除明细。订单删除前必须先完成释放或回补。自动规格匹配与两个人工绑定入口共用订单锁和库存事实校验。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/orders` | 订单列表（需要 `order.view`）；支持订单、支付、履约、库存 effect 和同步状态筛选。 |
| `GET` | `/api/v1/orders/warehouse-allocations` | 履约分仓工作台列表（需要 `order.view`）；只返回已付款、未履约订单，支持 `page`、`pageSize`、`keyword` 和 `assignment=all|allocated|unallocated`。候选状态为 `allocated`、`allocatable` 或 `blocked`；未分仓订单同时返回版本化推荐规则、推荐仓依据和候选排名。 |
| `GET` | `/api/v1/orders/:id/warehouse-allocation` | 只读计算单订单的单仓候选（需要 `order.view`）；返回版本化推荐规则、候选排名、理由，以及按 SKU 聚合的需求、可用量、缺口和 64 位 revision。查询不会创建仓库余额或修改库存；阻断订单可从 Admin 详情跳转现有异常工作台处置。 |
| `POST` | `/api/v1/orders/:id/warehouse-allocation` | 人工确认分仓（需要 `order.operate`）；JSON：`warehouseId`、`expectedRevision`、`idempotencyKey`。事务内重新校验候选、绑定订单仓库并整单预占；任一 SKU、库存投影、仓库状态、revision 或可用量异常均返回 `409` 且整笔回滚。同键同 payload 重放成功结果，不调用真实平台或物流接口。 |
| `POST` | `/api/v1/orders` | 创建订单（需要 `order.operate`）；可含 `warehouseId`、`items[]`、`deductInventory`、`syncInventory`。当创建后应用库存且为手工订单时仓库必填。若订单已持久化但库存处理失败，返回 `409`，`data` 包含 `orderId`、`order` 和 `inventoryDeduction`，可在详情中重试。 |
| `GET` | `/api/v1/orders/:id` | 订单详情（需要 `order.view`）；返回订单级 `warehouseId` 与库存生命周期摘要。 |
| `PUT` | `/api/v1/orders/:id` | 更新订单基础字段（需要 `order.operate`）；可提交 `warehouseId` / `setWarehouseIdNil`，有库存 effect 后不得改变仓库。 |
| `POST` | `/api/v1/orders/:id/deduct-inventory` | 按订单状态应用库存（需要 `order.operate`）：已支付/处理中增加 `reserved`，已发货/已履约扣减 `on_hand` 并消费预占。JSON：`warehouseId`、`syncInventory`。 |
| `POST` | `/api/v1/orders/:id/restore-inventory` | 取消/退款补偿（需要 `order.operate`）：发货前释放 `reserved`，已出库订单回补 `on_hand`。JSON：`warehouseId`、`syncInventory`、`reason`。 |
| `POST` | `/api/v1/orders/:id/shipments` | 新增人工物流记录（需要 `order.operate`）；JSON：`carrier`、`trackingNo`、可选 `trackingUrl`、`status`。 |
| `GET` | `/api/v1/orders/:id/shipments` | 只读查询当前租户订单的物流包裹（需要 `order.view`）；按创建时间返回包裹列表。 |
| `GET` | `/api/v1/orders/:id/shipments/:shipmentId/events` | 只读查询包裹物流事件时间线（需要 `order.view`）；返回 `shipment`、按发生时间倒序的 `events` 和当前 `provider`。L0 默认仅为 `local`，不轮询真实承运商。 |
| `POST` | `/api/v1/orders/:id/shipments/:shipmentId/events` | 人工追加本地物流事件（需要 `order.operate`）；JSON：`eventKey`、`status`、可选 `occurredAt`、`location`、`description`、`source`、`rawData`。同一包裹同一事件键同 payload 幂等重放，不同 payload 返回 `409`；已送达/已退回包裹不可倒退。敏感 raw 字段会在存储前脱敏，不调用真实平台写接口。 |
| `POST` | `/api/v1/orders/:id/fulfill` | 单订单单仓履约 V1（需要 `order.operate`）。仅允许已支付订单，所有明细必须绑定本地 SKU；JSON：调用方生成的 `idempotencyKey`（最长 128，需保持稳定）、可选 `warehouseId`、`carrier`（最长 128）、`trackingNo`（最长 255）和可选 `trackingUrl`（最长 2048，仅 `http` / `https`）。库存实际扣减、发货单创建、订单状态 `shipped` / `fulfilled` 和幂等成功记录在同一事务提交；同键同 payload 重放原发货结果，同键不同 payload 返回 `409`。不调用真实物流平台，不启动 Worker/自动重试，不支持跨仓拆单。 |
| `POST` | `/api/v1/orders/fulfillment-batch` | 旧批量履约兼容接口（需要 `order.operate`）。仍按顺序复用单订单履约事务，但不再作为 Admin 主流程；订单存在活动拣货波次时返回 `409`，防止绕过拣货和打包复核。 |
| `GET` | `/api/v1/fulfillment-waves` | 拣货波次分页列表（需要 `order.view`）；支持 `page`、`pageSize`、`keyword`、`status`、`warehouseId`，按当前租户及账号可见店铺过滤。 |
| `GET` | `/api/v1/fulfillment-waves/:id` | 波次详情（需要 `order.view`）；返回不可变订单/规格快照及当前拣货、缺货、打包、履约结果。仓库停用后仍保留历史标签。 |
| `GET` | `/api/v1/fulfillment-waves/:id/documents` | 波次出库单据快照分页列表（需要 `order.view`）；支持 `page`、`pageSize`，按版本倒序返回当前租户及账号可见店铺范围内的本地快照摘要。 |
| `GET` | `/api/v1/fulfillment-waves/:id/documents/:documentId` | 读取一个不可变单据版本（需要 `order.view`）；返回生成时冻结的波次、仓库、订单、SKU、库位、拣货/缺货及本地包裹字段，并附带浏览器打印发起记录。 |
| `POST` | `/api/v1/fulfillment-waves/:id/documents` | 基于指定波次 revision 生成新的本地单据快照版本（需要 `order.operate`）；JSON：`expectedRevision`、`idempotencyKey`。事务锁定波次、校验租户/店铺操作范围并保存快照 hash；已取消波次不可新建版本，同键同 payload 返回原版本。接口不申请运单号、不生成承运商官方面单、不调用真实物流或平台。 |
| `POST` | `/api/v1/fulfillment-waves/:id/documents/:documentId/print-events` | 登记操作员已发起一个版本的浏览器打印（需要 `order.operate`）；JSON：`documentType=pick_list|packing_list|sku_labels|package_labels`、`copies`（1–100）、可选 `reason`、`idempotencyKey`。同版本同类型再次登记视为重打并强制至少 2 字原因。该事实不声明物理打印成功，也不控制打印机。 |
| `POST` | `/api/v1/fulfillment-waves` | 从同一仓库的已付款、未履约且整单预占完成的订单创建波次（需要 `order.operate`）；JSON：`idempotencyKey`、`warehouseId`、`orderIds`（1–50 个，不重复）、可选 `remark`。创建事务冻结订单/规格快照并写活动归属，同一订单不能进入两个活动波次。缺少订单行规格编码时使用租户内绑定的本地规格编码。没有可用编码或仓库条码时，阻止创建该波次。 |
| `POST` | `/api/v1/fulfillment-waves/:id/start` | 开始拣货（需要 `order.operate`）；JSON：`expectedRevision`、`idempotencyKey`。仅 `draft` 可进入 `picking`。 |
| `GET` | `/api/v1/fulfillment-waves/:id/orders/:orderId/freight-quotes` | 本地只读运费试算（需要 `order.view`）；查询参数 `weightGrams`。按订单目的国家/区域/邮编、波次仓库和启用模板返回候选、模板 revision、整数最小单位金额及计算说明；目的国家不完整或无匹配模板时失败关闭。不会调用承运商。 |
| `POST` | `/api/v1/fulfillment-waves/:id/orders/:orderId/freight-quotes/confirm` | 人工确认一个本地报价（需要 `order.operate`）；JSON：`expectedRevision`、`idempotencyKey`、`rateTemplateId`、`rateTemplateRevision`、`weightGrams`。事务内锁定波次和订单，重算并验证模板版本后保存不可变目的地/渠道/费率快照并递增波次 revision。同键同 payload 安全重放；模板或波次已变化返回 `409`。 |
| `POST` | `/api/v1/fulfillment-waves/:id/picks` | 记录拣货结果（需要 `order.operate`）；JSON：`expectedRevision`、`idempotencyKey`、`lines[]`，每项含 `lineId`、`pickedQuantity`、`shortageQuantity`，可带 `scannedBarcode`、`scannedLocationCode`。波次行创建时冻结绑定；若行配置了条码/库位，提交值必须匹配，否则返回 `409`。成功动作写入 revision 幂等事实和不可变扫描审计记录。 |
| `POST` | `/api/v1/fulfillment-waves/:id/orders/:orderId/pack` | 历史波次兼容打包入口（需要 `order.operate`）；JSON：`expectedRevision`、`idempotencyKey`、`carrier`、`trackingNo`、可选 `trackingUrl`。扫描复核功能上线后创建的新波次会返回 `409`，必须改用 `verify-pack`；历史波次仍可继续完成，不做危险回填。 |
| `POST` | `/api/v1/fulfillment-waves/:id/orders/:orderId/verify-pack` | 对新波次中的一个已完全拣货订单执行出库扫描复核（需要 `order.operate`）；JSON：`expectedRevision`、`idempotencyKey`、`scannedOrderNo`、`carrier`、`trackingNo`、可选 `trackingUrl`、`packageCode`、可选正整数 `actualWeightGrams`、`lines[]`（`lineId`、`scannedCode`、`verifiedQuantity`）。订单号、冻结条码（未配置时用冻结 SKU 编码）、整行数量及面单条码与运单号必须全部匹配；成功后在同一事务标记订单已打包、递增 revision，并追加不可变复核/逐行扫描事实。接口不扣库存，也不调用真实物流、打印机、电子秤或平台。 |
| `POST` | `/api/v1/fulfillment-waves/:id/complete` | 明确完成已打包订单（需要 `order.operate`）；JSON：`expectedRevision`、`idempotencyKey`。逐单调用既有本地履约事务，成功后扣减预占、创建发货单并释放该订单的波次归属；失败保留为 `partial`，不自动重试。完成运行以服务端 revision 固定幂等身份，浏览器刷新后可安全恢复，且并发请求只能有一个租约持有者。 |
| `POST` | `/api/v1/fulfillment-waves/:id/cancel` | 取消未履约完成的波次（需要 `order.operate`）；JSON：`expectedRevision`、`idempotencyKey`。取消只释放波次归属，明确保留订单库存预占，后续释放仍由既有订单取消/库存补偿流程处理。 |
| `GET` | `/api/v1/orders/:id/inventory-effects` | 查询订单库存 effect（需要 `order.view`），支持 `page`、`pageSize`；每条记录含 effect 类型、仓库、数量和兼容库存前后值。 |
| `GET` | `/api/v1/orders/fulfillment-reconciliation` | 只读订单履约库存对账工作台（需要 `order.view`）；支持 `page`、`pageSize`、`orderNo`、`warehouseId`、`status`、`fulfillmentStatus`、`reconciliationStatus=matched|pending|mismatch|blocked`，返回预占/出库/释放/回补的 expected 与 actual、发货单和 effect 数量及最后库存动作时间；部分退款不推导整单释放/回补预期，实物退货由销售售后库存事实记录；详情时间线同时展示已完成的出库扫描复核事实。 |
| `GET` | `/api/v1/orders/:id/fulfillment-reconciliation` | 只读订单履约库存对账详情（需要 `order.view`）；返回订单状态、履约仓库、各库存动作数量、发货单/effect 数量、最后库存动作时间和按时间排序的 effect、库存流水、发货单时间线；`mismatch` / `blocked` 可跳转订单异常工作台。 |

分仓候选要求全部明细已绑定本地 SKU、单一启用仓可满足整单可用量，并要求各 SKU 的仓库可售合计与 `product_skus.stock` 兼容投影一致。只读推荐规则 `single_warehouse_default_first_v1` 按“整单可满足、默认仓优先、仓库编码稳定排序”生成候选排名和理由；它不自动绑定仓库或拆单。revision 绑定订单、SKU 数量、仓库状态、余额版本和投影快照；确认事务还会按余额版本复核并发变化。波次只消费已完成的整单单仓分配，不做自动分仓、跨仓拆单或库存重算。预占不会提前修改 `product_skus.stock`；波次完成时的实际出库和后续回补会在同一事务更新仓库余额、不可变 `inventory_movements`、兼容变更日志、`order_inventory_effects` 与兼容聚合字段。重复处理按订单行和 effect 类型幂等，旧成功扣减 effect 会在首次补偿时绑定租户与仓库。`syncInventory` 只沿现有库存同步任务与 fail-closed 平台边界处理，不代表已经向真实平台写入库存。

## 销售售后 / 退货退款 V1

销售售后按当前租户隔离，只允许使用具有成功订单扣减 fact 的明细。所有未取消售后单共同占用累计可退数量，整单库存已回补的数量不可再次发起售后。退款金额使用整数最小货币单位，仅作业务事实记录。

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| `GET` | `/api/v1/orders/:id/sales-returnable-items` | `sales_return.view` | 查询订单明细的成功扣减、整单回补、有效售后占用和剩余可退数量；已取消售后不占用额度。 |
| `GET` | `/api/v1/sales-returns` | `sales_return.view` | 售后分页列表；支持 `page`、`pageSize`、`status`、`type=refund_only|return_refund`、`orderId`。 |
| `POST` | `/api/v1/sales-returns` | `sales_return.manage` | 幂等创建售后草稿；JSON：`idempotencyKey`、`orderId`、`type`、必填 `reason`、`remark`、`items[]`。明细含 `orderItemId`、`quantity`、`refundAmountMinor`；退货退款还必须提供 `disposition=sellable|damaged`，仅退款的处置为空。 |
| `GET` | `/api/v1/sales-returns/:id` | `sales_return.view` | 售后详情、订单/仓库标签和原扣减数量。跨租户读取返回 `404`。 |
| `POST` | `/api/v1/sales-returns/:id/submit` | `sales_return.manage` | 提交售后审批；JSON：`expectedRevision`、`idempotencyKey`、可选 `reason`。 |
| `POST` | `/api/v1/sales-returns/:id/approve` | `sales_return.approve` | 审批售后单；审批人与最终完成/收货人必须为不同账号。 |
| `POST` | `/api/v1/sales-returns/:id/complete` | `sales_return.receive` | 完成本地售后流程，但不代表资金已退款。仅退款不写库存；退货退款按明细收货到原订单仓，良品增加可售投影，残次品同时增加在手与残次库存、可售量不变。状态、action、余额、独立 effect、movement 和兼容日志在同一事务提交。 |
| `POST` | `/api/v1/sales-returns/:id/cancel` | `sales_return.manage` | 取消草稿、待审批或已审批售后并释放累计可退占用；完成后不可取消。 |

上述接口不执行支付退款，不调用真实平台售后或库存接口，不支持换货、自动重试、Worker 或自动采购。`400` 表示字段无效，`404` 表示当前租户不可见，`409` 表示 revision、状态、累计超退、仓库、职责分离或幂等冲突。

## 平台售后同步 / 退款对账 V1

平台 Webhook 的售后/退款事件只保存为当前平台事实快照和不可变事件账本，供人工核对；不会自动创建本地售后单，也不会调用支付或平台写接口。

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| `GET` | `/api/v1/sales-return-reconciliation` | `sales_return.view` | 平台售后事实分页列表；支持 `page`、`pageSize`、`platform`、`platformShopId`、`shopId`、`orderNo`、`platformStatus`、`reconciliationStatus`、`start`、`end`。仅返回脱敏事实和本地订单/售后关联，不返回原始 payload。 |
| `GET` | `/api/v1/sales-return-reconciliation/:id` | `sales_return.view` | 平台售后事实详情、最近事件和对账说明；跨租户或越权店铺返回 `404`。 |

平台售后事件要求外部售后单号、平台订单号、状态、退款金额、币种和事件号；字段不完整会保留 Webhook 处理错误，不会被当作成功。相同事件号 payload 改变返回幂等冲突，较旧 `platformUpdatedAt` 事件只记账不回退当前快照。对账状态为 `matched`、`pending`、`mismatch` 或 `blocked`；本地售后关联只按同订单、类型、币种和金额核对，不产生任何写请求。

## 退款执行 / 资金事实闭环 V1

退款执行单把“售后流程已完成”与“资金退款结果”拆开。V1 只允许登记已在外部完成的退款结果，或根据已同步的只读平台终态确认本地结果；所有 POST 都只写本地数据库，不调用支付 Provider、真实平台售后写接口，不启动 Worker，也不自动重试。

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| `GET` | `/api/v1/refund-executions` | `sales_return.view` | 分页查询当前租户、授权店铺内的退款执行单；支持 `page`、`pageSize`、`status=pending|succeeded|failed|unknown|cancelled`、`salesReturnId`、`orderId`。列表返回当前平台复核结果。 |
| `GET` | `/api/v1/refund-executions/:id` | `sales_return.view` | 查询退款执行详情、不可变操作事件和按当前平台快照派生的复核结果；跨租户或越权店铺返回 `404`。 |
| `POST` | `/api/v1/sales-returns/:id/refund-execution` | `sales_return.refund` | 为已完成售后创建唯一退款执行单；JSON：`idempotencyKey`、可选 `platformAfterSaleId`。金额、币种、订单和店铺只从售后/订单事实复制，调用方不能覆盖。 |
| `POST` | `/api/v1/refund-executions/:id/result` | `sales_return.refund` | 人工登记外部执行结果；JSON：`expectedRevision`、`idempotencyKey`、`result=succeeded|failed|unknown`、`externalRefundId`、`executedAt`、`reason`。成功必须填写外部退款编号；失败或未知必须填写说明。 |
| `POST` | `/api/v1/refund-executions/:id/confirm-from-platform` | `sales_return.refund` | 用只读平台事实确认 `pending` 或 `unknown` 执行单；JSON：`expectedRevision`、`idempotencyKey`、`platformAfterSaleId`、`reason`。平台事实必须已安全关联同一售后单，类型、金额、币种一致且状态为可识别终态。 |
| `POST` | `/api/v1/refund-executions/:id/cancel` | `sales_return.refund` | 取消尚未登记结果的执行单；JSON：`expectedRevision`、`idempotencyKey`、必填 `reason`。外部退款已发生时不得使用。 |

每个售后单最多一个退款执行单；租户内非空 `externalRefundId` 唯一。状态动作使用 revision、稳定幂等键、请求 hash、行锁和条件更新保护，成功动作写入不可变 `refund_execution_events`。售后审批人不得登记或按平台事实确认自己审批的退款结果；非管理员还必须具有对应店铺的 operate/manage 授权。`400` 表示字段无效，`404` 表示租户或店铺范围不可见，`409` 表示状态、revision、职责分离、平台事实、外部退款编号或幂等冲突。

## 平台结算账单导入与订单费用对账 V1

V1 只接收操作员明确选择店铺后上传的本地 CSV，不调用平台、支付或银行接口。预览接口只解析、校验并查询重复交易，不写数据库；确认接口要求提交预览返回的文件 SHA-256 和稳定幂等键，在一个事务中写入不可变导入批次与交易事实。单文件最多 2 MiB、1000 条数据，表头必须严格为：

```text
external_transaction_id,order_no,currency,order_gross_minor,platform_fee_minor,settlement_amount_minor,settled_at
```

金额均为 JavaScript 安全整数范围内的最小货币单位；`order_gross_minor` 不得为负，`settlement_amount_minor` 必须等于 `order_gross_minor - platform_fee_minor`。同一订单可有多笔交易；调整或冲正必须使用新的 `external_transaction_id`，并以 `order_gross_minor=0` 和有符号平台费用表达。租户、店铺、平台和外部交易号共同防止重复计费；完全相同的既有交易会跳过，内容不同的同号交易会使整批失败。

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| `POST` | `/api/v1/settlement-imports/preview` | `settlement.import` + 店铺 operate/manage | multipart：`file`、`shopId`。返回文件 hash、有效性、新增/重复数、逐行预览和校验问题；数据库零写入。 |
| `POST` | `/api/v1/settlement-imports` | `settlement.import` + 店铺 operate/manage | multipart：`file`、`shopId`、`expectedFileHash`、`idempotencyKey`。服务端重新解析并核对预览 hash，原子追加导入批次与交易；相同请求安全重放。 |
| `GET` | `/api/v1/settlement-reconciliation` | `settlement.view`；CSV 需 `settlement.export` | 按订单聚合不可变结算交易；支持 `page`、`pageSize`、`orderNo`、`platform`、`shopId`、`currency`、`status=matched\|pending\|mismatch\|blocked`、`start`、`end`，`format=csv` 导出最多 5000 组。 |
| `GET` | `/api/v1/settlement-reconciliation/:id` | `settlement.view` | 返回聚合金额、差异说明和全部原始交易；跨租户或越权店铺返回 `404`。 |

`matched` 表示店铺、平台、币种、聚合交易总额和本地订单金额一致；未找到本地订单为 `pending`；订单金额、币种或平台不同为 `mismatch`；店铺/交易事实缺失、多币种或金额不安全为 `blocked`。Operator 可查看、导入和导出，Reviewer 可查看和导出，Readonly 只能查看。该能力不更新或删除已导入交易，不自动修复差异，不生成付款、收款、应收应付或会计凭证，不启动 Worker 或重试。

## 销售应收与资金预测

平台结算对账只说明本地订单和账单是否匹配，不证明款项已经或尚未到账。应收单独按对账组登记，不回填历史期初、不修改结算、退款或订单，也不发起转账。

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| `GET` | `/api/v1/settlement-receivables` | 非零租户、`settlement.view` + `settlement.receivable_view`，限可见店铺 | 可选 `shopId`、`id`（对账组 UUID）或 `mode=summary`。`id` 与汇总互斥。禁止重复、未知参数。不分页，超过 5000 组返回 413；单次可重复读快照，按 200 组分批，超时 15 秒。 |
| `POST` | `/api/v1/settlement-receivables/:id/entries` | 同上 + `settlement.receivable_record`、有效操作人、非只读、店铺 operate/manage | 严格 JSON，最多 4096 字节。只追加本地记录，成功返回本条登记；操作日志同事务。 |

**查询。** `asOf` 为 UTC 时间，`total` 为对账组数，`counts` 含 `unconfirmed/review/blocked/overdue/dueToday/excess` 六类互斥提醒，`forecast` 为原币到期计划，`allStores` 仅全企业未限定店铺和单号时为真。`rows` 默认含对账行、状态、金额、账龄和 `canRecord`，汇总时为空数组；单组才返回可用的 `version`、登记历史 `entries` 和可冲正的 `lastReceipt`。越权或与所选店铺不符的单组返回 404。平台、币种、单号、状态筛选在 `/finance/receivables` 本地完成，不改变全企业预测。

- 店铺和本地订单须与结算平台、币种及金额匹配，订单有付款依据，结算净额非负。完成退货有正退款时，必须有匹配、成功的退款执行。现有售后金额存在固定百分之一展示口径，非两位小数币种有正退款时不猜测换算。证据不完整、冲突或时间异常时为 `blocked`，不得登记。
- 首次为 `unconfirmed`，不假定历史未收。结算调整或退款等依据变化后，在资料可核对时转 `review`，保留原记录。上述三种状态的 `netMinor/receivedMinor/outstandingMinor/excessMinor` 均为 `null`；未确认或异常时 `openingMinor/installmentsMinor` 也为 `null`。新增金额字段为原币最小单位的十进制整数字符串，原有对账行金额仍为数值。
- 已确认时 `receivedMinor` 为最近期初加未冲正的到账记录；未收和多收单独取正差，不跨单抵扣。状态为 `pending/partial/due_today/overdue/settled/excess`。有未收余额时 `ageDays` 自首笔结算 UTC 日起算，`overdueDays` 按约定到期日计算。

**登记。** 必填 `kind`、`shopId`、`currency`、`amountMinor`（规范非负整数字符串，单笔及已收合计不超过 JS 安全整数）、`reference`（1–64 位，字母数字开头，可含 `._/-`，转大写后企业内唯一，只填内部凭据编号）、`expectedVersion`（详情返回的 64 位小写十六进制版本）、`idempotencyKey`（8–128 位字母数字或 `:_-`）。同操作人同键同请求重放返回原记录；版本过期、凭据重复或金额冲突返回 409。结果不明先重查，不自动重试。

- `confirm`、`review` 明确填期初已收（含 `"0"`）和 `dueDate`（UTC `YYYY-MM-DD`），复核只替换期初与约定，不覆盖分次回款。无退款用 `refundTreatment=none`；有退款时 CSV 无法证明是否已扣，须选 `included`（已扣，不再减）或 `deduct`（未扣，从结算金额扣一次）。不得形成负应收。
- `receipt` 登记实际到账，必须大于零且不超过未收；`reverse` 须带 `reverses`，只能全额冲正最后一笔仍有效的分次回款。两者不接受到期日或退款口径。

**资金预测。** 销售应收的资金预测、运营待办的收支差额和经营现金流共用下述 `GET /api/v1/finance/cash-flow`。前两者使用 `view=summary` 和当日 UTC 起止日期。每次响应的回款、付款与差额来自同一个只读事务，跨页面重新加载可能得到不同的 `asOf`。仅同时具备两侧读取权限的管理员可查看全企业差额。按原币展示 `today`、`seven`、`thirty`，分别累计今日、今日至第 7 天、今日至第 30 天。某币种存在待确认、待复核或异常单据时，该币种不提供净额，保留可核实的单侧金额并展示缺口。逾期、多收多付、期初现金及其他收支不参与预计收支，预测不代表银行余额。

PostgreSQL 下应收、应付单侧台账与经营现金流分别以各自只读可重复读事务的第一条语句确定 UTC 截止时刻。经营日报与周报仍按企业时区划分。单侧请求只能返回该方向的明细与分组。汇总按来源检查单据和流水去重、实际发生日、入账时刻与余额守恒。缺失实际发生日仍计入缺失项，冲正沿用原账本回放。实际口径缺日时隐藏当期及上期净额，不影响凭据完整的未来到期窗口。客户端发现当日汇总的 UTC 日期与 `asOf` 不一致时提示重试，不自动重查。

原应收 `mode=summary` 与应付 `mode=forecast` 的单侧 `forecast` 保持兼容。其中 `overdue`、`today`、`nextSeven`、`nextThirty` 是整数字符串。后两项从明日起算，窗口重叠，不可相加。应收按币种精度，采购按百分之一。运营待办的单侧笔数均用 `mode=summary` 查询，不能拼接独立请求推导跨来源差额。

## 经营现金流

**读取约束**。同一响应使用一份 PostgreSQL 可重复读快照和 UTC 截止时刻。按来源分别核对单据、收付流水 ID、原始及冲正编号、操作者和登记时间。回放检查冲正目标与顺序，冲正保留在历史中，余额只计期初和有效收付。合法分次收付、退款或退货后的多收多付保留为单独余额，超额部分不进入到期预测。未确认、待复核、存在冲突或缺实际日的金额沿用原有缺口处理。冲突拒绝，不能用零替代未知金额。

应收与应付各自在投影时检查流水数，合并也限制 100000 条原始收付流水，含已冲正原流水。达到范围上限时缩小查询范围，超限直接拒绝。金额按原币最小单位计算，跨来源仅按相同币种对齐精度。Admin 用整数字符串和 `BigInt` 核对每个币种的趋势与当期合计，汇总模式无趋势。企业趋势缺失净额时展示空缺，保留已知收付分项。单侧权限或局部范围不能取得全企业净额。历史快照继续使用原始预测窗口复盘，不回填原始凭据。

**日期与历史兼容。** 原回款和应付登记命令增加 `occurredOn`，只允许 `receipt` 和 `payment` 提交非空值。新版 Admin 必填，显式选择 UTC `YYYY-MM-DD`，不早于 1900 年，不晚于登记日。旧调用可省略，历史空值保持未知，`settlement_receipt_entries`、`purchase_payable_entries` 各加一列可空 `occurred_on varchar(10)`，不回填。字段在命令与凭据 JSON 末尾，空时 `omitempty`，旧序列化字节、`receiptDigest`、`payableHash`、旧版本和幂等重放不变；有值时参与 `CommandHash` / `RequestHash`、重放校验与后续版本。同键改日期拒绝。原期初、复核、冲正顺序、退款核验及退货核价规则不变。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/finance/cash-flow` | 统一汇总、趋势、分析与分页明细；同一响应共享 `asOf`，无写入。 |
| `POST` | `/api/v1/finance/cash-flow/snapshots` | 仅接受 `currency`、`days`（7 或 30）、`idempotencyKey`（非零 UUID），不接受金额、范围、任意回溯日期。返回快照元数据。 |
| `GET` | `/api/v1/finance/cash-flow/snapshots` | 当前企业按生成时间和 ID 倒序，`page` 从 1 起，每页 20。 |
| `GET` | `/api/v1/finance/cash-flow/snapshots/:id` | 按原始预测窗口和币种重读实际凭据；`sources` 按 `page` 分页，每页 20，`total` 为全部来源数。 |

遵循原 envelope 和[原模块权限](RBAC_PERMISSION_DESIGN.md)。只读查询为 PostgreSQL `REPEATABLE READ`，两侧共用数据库时钟，20 秒超时；销售按 200 组、采购按 100 单批读，按业务范围和币种预筛后最多 5000 组、2000 单、10 万收付事件；日期筛选在完整回放之后。超限 413，不得把部分来源当全量。参数错误 400，越权 403，证据冲突 409，不可用 503。分页是每次查询当前一致视图，不跨 HTTP 请求锁定数据；并发写入后应重新核对 `asOf`。

- 必填 `start`、`end`（UTC 闭区间，最多 366 日，不能晚于今日）；`basis=actual` 默认只按实际发生日，`registered` 单独按 `createdAt` 的 UTC 日期。按 `interval=day|week|month` 分桶，周一为首日，趋势仅含有有效凭据的桶。`previous` 是紧邻同长度自然日，含今日的当期可能不完整。销售 `settledAt`、收货日、`dueDate`、原单创建时间都不是实际收付款日。
- `currency` 为三位大写码；`direction=in|out`、`platform`、`shopId`、`supplierId`、`warehouseId` 可选。平台或店铺只看回款；供应商或仓库只看付款；混用拒绝。`group=party` 按平台或供应商合并，默认细分至店铺或收货仓。只有管理员具备两侧查看权限且未限定任一单侧范围才返回 `enterprise=true`。受限用户只按授权店铺读回款。所有 URL 参数均不得携带凭据号、账户或密钥。
- `view=overview` 无凭据明细，`summary` 仅分币种汇总，`entries`（默认）为区间有效凭据，`reversed` 按原凭据所选日期追溯冲正。`missing` 为全部有效但无发生日凭据；`documents|open|largest|overdue|long|dueToday|due7|due30|excess|excluded` 按当前台账筛选，不受期间约束；`long` 复用超过 90 天的逾期档，`largest` 按原币未结余额降序。`page` 从 1 起，`size` 默认 20、最大 100。明细稳定排序，以方向、原单 ID、凭据 ID 打破同日同时间并列。`total` 是过滤后的全部明细数，汇总不按页计算。
- `currencies` 分币种，`scale=max(2, 币种精度)`，整数十进制字符串。销售按实际最小货币单位、采购按百分之一放大到同一精度，Go `big.Int` 与前端 `BigInt`，不截断、不换汇。`current.net=in-out`，只计已核实台账仍有效的分次凭据。期初、复核、冲正本身均不入流；跨期冲正使原期间剔除原凭据，不是历史当日余额重建。退货及退款按原台账只改变应付或应收，不直接生成资金事件。未知或不可比省略，已知零为 `"0"`；有排除项不出合并净额，缺实际日不出实际净额。日均按区间自然日四舍五入，环比为本期减上期，基期非正或跨符号不算百分比。
- `incoming/outgoing` 及 `groups` 为当前可核实的整单集合。已收付 `paid` 包括期初；完成率 `(confirmed-open)/confirmed` 逐单封顶，不以多收抵扣其他单。到期为到期日不晚于今日，逾期为早于今日且有未结余额。逾期金额占比为逾期余额/到期单确认金额；单数占比为逾期单/到期单。平均逾期天数只取当前逾期单。`aging` 是未结金额按未逾期、1–7、8–15、16–30、31–60、61–90、超过 90 天分档，不等于自结算或收货算起的账龄。零分母显示不可计算。
- 单笔周期为实际日减首笔平台结算日或末次实际收货日，保留负天数；同时给首末日期，不拆分到批次或商品。平均与最长按有效有日期的单笔；加权为 `Σ(金额×天数)/Σ金额`。提前、到期当日、延迟相对约定到期日。整单仅对无期初金额、无日期缺失、无退款退货、无超额且结清的单据使用最晚有效发生日。周期使用当前完整台账，不随区间裁剪；期间金额排名和占比只用筛选期。采购多付的 `creditSince` 是按当前有效支付登记与已完成退货推导的保守记录起日，不是银行资金占用时长；无独立凭据对账状态，不自动判定长期未核对。
- `today`、`seven`、`thirty` 仅包含当前确认未结余额，分别为今天、今天至第 7 天、今天至第 30 天，互相重叠，不计逾期。日报、周报单列对应日历日期的 UTC 资金区间，利润保持原报表时区，不相减。未授予跨台账导出权限，不提供 CSV。

**历史预测。** 手动保存使用 `enterprise_due_v1`，仅全企业原币，窗口为生成日的**次日**至第 7 或 30 日，避免把保存前已发生的当日款项计入实际。后端在同一事务重算到期余额，冻结来源单、版本、到期日、金额、冲正计数、排除数与缺口 `max(0,预计付款−预计回款)`，与操作日志一并追加；无有效单据拒绝。`cash_forecast_snapshots` 按租户与幂等键唯一，保存操作者、UTC 生成时间、起止、币种、规则、内容及摘要，最大 8 MiB；同键同人同参数重放，不重算旧内容。无更新删除 API，GORM 和 PostgreSQL 触发器拒绝修改与删除。无自动保存和外部写入。

复盘仅认可同范围、同币种、同窗口实际日的当前有效收付。`ongoing` 未结束不出最终值；`incomplete`（排除项、实际日缺失或原来源消失等）不出偏差；`complete` 下回款、付款及净额各自为实际减预计，比较预计与实际缺口。逐单显示新增、版本变化、冲正、退款退货或到期条件变化、仍未结及提前/延迟。后续调整只改变实际复盘，不改历史预测。无快照时不推算过去，不提供准确率或任意历史时点重放。

## 仓库操作费台账 V1

V1 只根据本地已完成履约和打包扫描复核事实登记每单出库基础费、按件拣货费和按包裹打包费。费率卡按租户、仓库和编码唯一，修改时提交 `expectedRevision` 并追加不可变修订；预览只读取费率修订和最新已履约波次，要求订单币种与费率币种一致，数据库零写入。确认必须原样提交费率修订、波次 revision、计算 hash 和稳定幂等键，服务端在事务内重新锁定并计算后，按订单保存唯一不可变费用快照。

金额均为 JavaScript 安全整数范围内的最小货币单位。调整只能追加有符号、非零事实，调整后净额不能为负；冲正只能引用一条原始调整并追加其相反数，同一调整只能冲正一次。快照、调整和冲正没有更新或删除接口。Operator 和 Admin 可管理，Reviewer 与 Readonly 只能查看；非管理员读取按店铺 view 范围限制，预览、确认、调整和冲正按店铺 operate/manage 范围限制，幂等重放也重新校验该范围。

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| `GET` | `/api/v1/warehouse-fee-rate-cards` | `warehouse_fee.view` | 查询当前租户费率卡；支持 `warehouseId` 和 `includeInactive=true`。 |
| `GET` | `/api/v1/warehouse-fee-rate-cards/:id` | `warehouse_fee.view` | 查询费率卡当前投影及全部不可变修订。 |
| `POST` | `/api/v1/warehouse-fee-rate-cards` | `warehouse_fee.manage` | 创建费率卡；JSON：`warehouseId`、`code`、`name`、`currency`、`outboundBaseFeeMinor`、`pickingFeePerItemMinor`、`packingFeePerPackageMinor`。 |
| `PUT` | `/api/v1/warehouse-fee-rate-cards/:id` | `warehouse_fee.manage` | 追加新修订并移动当前投影；JSON：`expectedRevision`、`name`、`currency`、三项费率和 `status=active\|inactive`。仓库和编码不可修改。 |
| `GET` | `/api/v1/warehouse-operation-fees/candidates` | `warehouse_fee.view` + 店铺 view | 查询最新已履约、已形成打包扫描复核事实的订单；支持 `page`、`pageSize`、`orderNo`、`warehouseId`。 |
| `POST` | `/api/v1/warehouse-operation-fees/preview` | `warehouse_fee.manage` + 店铺 operate/manage | JSON：`orderId`、`rateCardId`、`rateCardRevision`。返回费率分解、履约来源和 `calculationHash`；数据库零写入。 |
| `POST` | `/api/v1/warehouse-operation-fees` | `warehouse_fee.manage` + 店铺 operate/manage | JSON：预览三字段、`waveRevision`、`calculationHash`、`idempotencyKey`。服务端重算后原子保存不可变快照；同请求安全重放。 |
| `GET` | `/api/v1/warehouse-operation-fees` | `warehouse_fee.view` + 店铺 view | 分页查询已确认快照和调整后净额；支持 `page`、`pageSize`、`orderNo`、`warehouseId`、`currency`。 |
| `GET` | `/api/v1/warehouse-operation-fees/:id` | `warehouse_fee.view` + 店铺 view | 查询不可变快照、费用分解及全部调整/冲正事实；越权范围返回 `404`。 |
| `POST` | `/api/v1/warehouse-operation-fees/:id/adjustments` | `warehouse_fee.manage` + 店铺 operate/manage | 追加费用调整；JSON：非零 `amountMinor`、`reason`、`idempotencyKey`。 |
| `POST` | `/api/v1/warehouse-operation-fees/:id/adjustments/:adjustmentId/reverse` | `warehouse_fee.manage` + 店铺 operate/manage | 一次性冲正原调整；JSON：`reason`、`idempotencyKey`。 |

该能力不计算每日仓储租金，不回填历史履约订单，不接 WMS 或仓储服务商，不自动登记、分摊、换汇、重试、付款、生成应付/凭证，也不执行真实平台、物流或支付写请求。

## 订单广告费用归属账 V1

V1 只导入本地广告费用 CSV，不连接广告平台。CSV 必须严格使用 `spend_date,currency,spend_minor,settlement_coverage` 表头，最多 2 MiB/1000 行；`settlement_coverage` 只能为 `excluded|included|unknown`。预览以店铺配置的 IANA 时区计算当地日，读取当日订单但数据库零写入；仅已支付或部分退款、未取消、支付日和币种一致且尚未归属的订单纳入。订单按支付时间、订单号和 ID 稳定排序，整数余数从排序首项开始分配，保证订单归属总额与费用行总额严格相等。

确认必须原样提交文件 hash、计算 hash 和稳定幂等键。服务端在事务中锁定店铺与订单并重新解析、复算后，追加不可变导入、日费用和订单归属事实；同店铺日期/币种和同订单均有唯一约束。后续更正只能追加非零有符号调整，净额不得为负；冲正只能追加原调整的相反数且每条调整只能冲正一次。Operator 和 Admin 可导入、调整，Reviewer 与 Readonly 只能查看；所有读写均按租户和店铺 view/operate 范围失败关闭。

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| `POST` | `/api/v1/advertising-fee-imports/preview` | `advertising_fee.import` + 店铺 operate/manage | multipart：`file`、`shopId`。返回文件/计算 hash、逐费用行和纳入/排除订单明细；数据库零写入。 |
| `POST` | `/api/v1/advertising-fee-imports` | `advertising_fee.import` + 店铺 operate/manage | multipart：`file`、`shopId`、`expectedFileHash`、`expectedCalculationHash`、`idempotencyKey`。服务端锁定并复算后原子追加事实。 |
| `GET` | `/api/v1/advertising-fee-imports` | `advertising_fee.view` + 店铺 view | 分页查询授权店铺内的导入记录；支持 `page`、`pageSize`。 |
| `GET` | `/api/v1/advertising-fees` | `advertising_fee.view` + 店铺 view | 分页查询订单归属及调整后净额；支持 `page`、`pageSize`、`orderNo`、`shopId`、`currency`、`settlementCoverage`。 |
| `GET` | `/api/v1/advertising-fees/:id` | `advertising_fee.view` + 店铺 view | 查询不可变归属来源及全部调整/冲正事实；越权范围返回 `404`。 |
| `POST` | `/api/v1/advertising-fees/:id/adjustments` | `advertising_fee.manage` + 店铺 operate/manage | 追加调整；JSON：非零 `amountMinor`、`reason`、`idempotencyKey`。 |
| `POST` | `/api/v1/advertising-fees/:id/adjustments/:adjustmentId/reverse` | `advertising_fee.manage` + 店铺 operate/manage | 一次性冲正原调整；JSON：`reason`、`idempotencyKey`。 |

广告归属是运营估算，不是订单级会计实际成本。只有明确声明平台结算未包含广告费的 `excluded` 事实可进入预估利润；`included` 防止重复计费并返回口径不一致，`unknown` 保持阻断。该能力不提供真实广告 API、授权、自动拉取、计划任务、换汇、凭证、自动过账、Worker 或重试。

## 承运商运费账单 V1

操作员在店铺 operate/manage 范围内上传本地 CSV，严格表头为 `external_line_id,carrier,tracking_no,amount_minor,currency,billed_at`，最多 2 MiB/1000 行。金额是 JavaScript 安全整数范围内的非负最小货币单位；`billed_at` 必须是带时区的 RFC3339。预览不写数据库，按所选店铺、承运商和运单号唯一匹配已履约包裹；缺失或多重匹配会阻断整批，重复运单行不能导入。确认时服务端重算文件与匹配 hash，并在事务中复核后追加不可变批次和每包裹唯一账单。相同来源安全重放，同一包裹不能导入第二笔最终账单；更正只能追加有符号调整或一次性冲正，净额不得为负。订单币种不同的实账可留档，但不参与利润。

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| `POST` | `/api/v1/freight-fee-imports/preview` | `freight_fee.import` + 店铺 operate/manage | multipart：`file`、`shopId`；返回逐行匹配、重复、问题和币种提示，数据库零写入。 |
| `POST` | `/api/v1/freight-fee-imports` | `freight_fee.import` + 店铺 operate/manage | multipart：`file`、`shopId`、`expectedFileHash`、`expectedCalculationHash`、`idempotencyKey`；服务端复算并原子追加批次与账单。 |
| `GET` | `/api/v1/freight-fee-imports` | `freight_fee.view` + 店铺 view | 分页查询不可变导入批次。 |
| `GET` | `/api/v1/freight-fees` | `freight_fee.view` + 店铺 view | 分页查账；支持 `orderNo`、`trackingNo`、`shopId`、`currency`、`status=confirmed\|mismatch`。 |
| `GET` | `/api/v1/freight-fees/:id` | `freight_fee.view` + 店铺 view | 返回账单与追加调整/冲正事实；越租户或越店铺范围返回 `404`。 |
| `POST` | `/api/v1/freight-fees/:id/adjustments` | `freight_fee.manage` + 店铺 operate/manage | JSON：非零有符号 `amountMinor`、`reason`、`idempotencyKey`。 |
| `POST` | `/api/v1/freight-fees/:id/adjustments/:adjustmentId/reverse` | `freight_fee.manage` + 店铺 operate/manage | JSON：`reason`、`idempotencyKey`；同一调整只允许冲正一次。 |

只有已履约订单当前全部包裹都存在币种一致且结构有效的运费实账时，订单预估利润 V6 才以承运商实账净额替代本地运费估价。覆盖不完整时仍以本地估价计算已知贡献额，并将利润标记为 `pending`；币种冲突标记为 `mismatch`，异常账本事实标记为 `blocked`。系统不自动换汇，不调用承运商 API、不申请运单、不新增 Worker 或重试。

## 经营利润分析

`GET /api/v1/finance/profit-analysis` 使用 `order_profit.view`，按当前租户和授权店铺只读查询。筛选项为 `orderNo`、`platform`、`shopId`、`warehouseId`、`currency`、`start`、`end` 及 V6 完整性 `status`。先限制原始候选集再筛选派生状态，不按订单列表页码截断。明细候选超过 5000 单、看板候选超过 30000 单或合计金额超出 JavaScript 安全整数范围时返回 `413`，需缩小范围。参数无效或请求 `format=csv` 返回 `400`。原明细导出仍使用 `order_profit.export`。

- `data` 含 `calculatedAt`、`formulaVersion`、订单索引 `orders` 和 `groups.shop|platform|product|sku`。每组按稳定标识 `key` 和原币 `currency` 隔离，`label` 仅用于展示。`orderIds` 指向去重订单，`unattributedOrderIds` 表示在当前维度无法唯一归属的订单。订单详情 `productCostLines` 增补可选 `productId`。
- 已核实表示经营分析所需的本地凭据齐全。订单需未取消，付款状态为已付、部分退款或全额退款，已履约或已退回，V6 全部组件可用且同币，使用履约时冻结的采购目录成本与覆盖全部包裹的承运商实账。退款须符合 V6 成功执行记录和订单退款状态。快照仍是当时目录价，无法证明会计实际成本。
- `verifiedProfitMinor` = 订单收入 − 商品成本 − 承运商运费 − 成功退款 − 对账平台费 − 已确认广告归属 − 仓库操作费。组内 `verifiedRevenueMinor`、`verifiedProfitMinor` 仅合计已核实订单，`marginBps` 按利润合计除以对应收入合计计算。无已核实订单时三者均为 `null`，实际零金额保留 `0`。`verifiedCount` 和 `pendingCount` 单独返回。待核算订单有 `pendingReason`，可用 `orderId` 查订单预估详情和凭据。
- `grossMarginBps` = (净收入 − 商品成本) / 净收入 × 10000，净收入为订单收入扣除成功退款。比率向零截断为基点，分母非正或结果无法安全表示时返回 `null`。低毛利筛选只比较已核实订单的有效毛利率，默认严格低于 10%，可在页面临时改为 1–100 的整数百分比。
- 同一订单在每个组只记一次。跨商品或跨 SKU、缺少标识时，相关维度的已核实列只记待核算；用户主动试算的金额单列。跨组订单可以在多个组出现，勿跨组累加订单数。店铺与平台仍独立按整单判定。亏损商品只包括当前筛选范围同币种下无待核算订单且已核实利润合计为负的商品。

### 经营看板与异常复核

- `mode=overview` 只返回按原币分组的 `overview` 和计算信息，`orders` 和四组明细为空数组。按订单时间（缺失则创建时间）的 UTC 日期分组，未知日期单列，不补空白日期。`days` 按日期升序；仅相邻自然日且利润都已知才计算日差额。界面日期筛选按浏览器当地日选取起止时刻，边界日可能不完整。
- `completeBps` = 已核实订单数 / 总订单数 × 10000。`knownPendingRevenueMinor` 单列待核算订单的已知订单额，未知收入数为 `unknownRevenueCount`，不等于应收或实收。`fees` 仅合计已核实订单的六类费用，费用占比按已核实收入计算。`gapCounts`/`orders[].gaps` 可记录多个缺口，同一类别每单一次：收入、履约成本、物流、退款、平台、广告、仓库、付款、币种冲突、阻断及跨组归属等。不同类别不能相加作为待核算订单数。已核实整单也可能存在商品归属缺口。
- 服务端生产接线使用只读可重复读事务，按 `(created_at, id)` 降序游标每批 500 单计算，同一事务读取订单和所有费用。单次限时 20 秒；明细组成员总数限 100000，试算候选明细行限 25000。超限或读取失败不交付部分金额。大范围请先看汇总，再缩小时间或店铺范围查单。

- Admin 点击看板缺口后按原币重新请求明细，再按 `gaps` 过滤，仍适用明细上限；看板和明细是两次独立读取。运费、仓库费、平台结算和广告按 `orderNo` 查询，结果需核对店铺与订单，不能将搜索命中视为唯一归属。退款执行按 `orderId` 查询，商品成本查原订单快照。页面 URL 仅恢复筛选、视图与阈值，不代表已确认费用分摊。刷新前后单数只反映当前筛选范围，不等于已解决单数。
- SKU 定价试算在浏览器使用同一次明细结果，不调用定价写接口。只接受订单均可直接归属、同币、正收入、件数合计为正且六项费用与原单及汇总利润相符的组。保留平台费正负号，不使用分摊金额。假设件数和费用总额不变，保本单价 = `ceil(六项费用合计 / verifiedUnits)`，目标单价 = `ceil(六项费用合计 × 100 / (verifiedUnits × (100 − 目标利润率百分数)))`，试算利润 = 目标单价 × 件数 − 六项费用合计。以原币最小单位计算，目标利润率取 0–99 的整数，历史均价四舍五入仅供展示。费用合计为负、凭据不齐或超出安全整数不出价；费用合计为零保留零保本价，不反推目标价。不是实际在售价格或平台费率报价。

### 按仓库查看经营建议

这是管理端的只读组合视图，不增加接口或报表参数。补货页已有仓库分析时，具备 `procurement.view`、`inventory.view`、`order_profit.view` 的用户可主动请求一次经营利润明细；仅点击对比时额外请求相邻的上一期。每次都指定仓库和时间，不请求分摊，不用分页结果拼凑完整报表。每期候选上限仍为 5000 单。两个报表和库存分别读取，不承诺同一数据库快照。

- **范围**：库存按仓库的出库时间统计，利润按获授权店铺的下单时间（缺失时为创建时间）统计。以 `analysisAsOf` 截至微秒为右开边界，向前取 7、30 或 90 个 24 小时；利润接口的 `end` 为边界前一微秒（含）。不能将两种件数相减作为库存差异。
- **证据**：按补货当前页 `productSkuId` 匹配利润报表规格键，按原币分别展示；仅使用已核实且通过定价试算同口径校验的订单组。单币种排名使用全期可见的合格规格，非补货当前页。至少五组时，原始件数前 20%（含并列）且至少三单为高销量。两期相同规格、相同币种都可核实时才显示件数增减；未知保持空缺，不能据此认定新品、增长趋势或停销。
- **行动**：高销量亏损先核对费用和保本价；高销量盈利且存在已核实的交期缺口时优先试算补货。其他已核实缺口单独显示；依赖到货时先核对在途及待收。库存有余量的潜力款沿用商品表现口径。多币种不合并推算采购量。仅凭仓库确认的 90 天连续有货且无出库可提示滞销，不能由利润缺单推断。历史不足、库存账阻断等先复核。
- **跳转**：利润页链接传仓库、时间、币种与 `productSkuId`，规格 ID 仅用于浏览器筛选 SKU 汇总和定价试算，不影响后端权限、候选上限、订单列表或 CSV。切换分析维度或清除规格标签后取消定位。试算不写回业务数据。

### 费用分摊试算

显式确认后以 `allocation=sales_units_v1` 请求原 GET，与 `mode=overview` 互斥；未知规则返回 400。仅本次筛选有效，改变范围须重新确认。没有分摊写接口、持久化或自动过账。

1. 必须整单已核实且跨商品或跨规格。商品、SKU、明细 ID 和数量必须有效，行销售额必须为正、可精确转换且合计与订单收入相等。商品成本直接来自对应履约快照。逐售后单核对同租户已完成售后明细与成功退款，退款必须回到原订单行及 SKU，不按比例猜测。
2. 平台费和广告费按行销售额，运费和仓库费按件数模拟（不是包裹实际重量或履约工时）。各项按最小货币单位用最大余数法分配，余数并列按明细 ID 升序；负平台费按绝对值分摊再恢复符号。行利润之和须与整单利润一致。
3. `orders[].allocation` 含行收入、件数、六项费用及试算利润；失败仅返回 `allocationIssue`，不生成部分试算。`allocatedProfitMinor`、`allocatedCount` 只汇总跨组试算，不叠加已核实单组金额，不进入亏损、经营表现、完整率或 CSV。

### 商品表现与本地诊断

- `verifiedUnits` 为可直接归属的已核实订单原始件数，非净销量。商品与规格分币种独立分类：有缺口为待核算，完整且负利润为亏损；同币种至少五组时，已核实件数前 20%（含并列）、至少三单且利润为正标为畅销；其他至少两单且经营利润率不低于 20% 标为潜力，其余常规。无出库/滞销需在库存健康按完整仓库历史判断，不用销售缺失推断。
- AI 经营诊断在浏览器对当前完整明细集合运行一维近邻离群检测，不调用外部模型。按原币和费用分别取至少 12 笔正收入、已核实订单的费用占比，计算到第 5 个邻居的距离。仅当高于样本中位数至少 500 基点且距离不低于 `max(500 基点, 3 × 同组距离中位数)` 时提示复核。偶数样本取上中位数，显示样本量、占比、对照值和复核动作。异常并非因果结论，不会触发改价、采购、扣费或外发。

## 订单预估利润与费用缺口 V6

V6 按订单动态汇总现有只读事实，不落库利润，不生成会计凭证，也不执行自动费用分摊。订单收入从 `orders.total_amount` 的 decimal 文本按币种精度转换为整数最小单位；新完成的本地履约会在库存扣减、发货单、订单状态和幂等完成的同一事务中，为每个订单明细冻结一条不可变成本快照。快照记录数量、订单/成本币种、供应商及供应商 SKU 标识、目录来源时间、采集时间和 `resolved|missing|ambiguous|currency_mismatch|invalid` 状态。成本缺失、多绑定或币种不一致会随快照落库但不阻断发货；快照基础设施写入失败则整笔履约回滚。

已履约订单只读取履约成本快照，缺失快照的历史订单返回 `historical_cost_snapshot_missing`，不使用当前采购价静默回填；未履约订单仍使用当前唯一有效供应商采购价并标记为目录估算。两者都不是 FIFO、移动加权平均或会计实际成本，系统不自动换汇。运费默认使用同一订单唯一未取消波次的最新已确认本地报价；仅当承运商账单完整覆盖全部当前包裹且实账币种与订单一致时，V6 才以承运商实账净额替代该估价。部分覆盖仍使用本地估价并标记 `pending`，币种冲突为 `mismatch`，异常账本为 `blocked`。退款只计入已成功且与本地售后金额、币种一致的退款执行事实；平台费用只读取 `matched` 的不可变结算交易聚合。仓库操作费只读取通过结构校验、调整/冲正关系有效且币种与订单一致的已确认快照净额。广告费用只读取事实完整、币种一致且 `settlement_coverage=excluded` 的确认归属净额；`included` 为 `mismatch`，`unknown` 或损坏事实为 `blocked`。缺失或不可消费费用不作为零值冒充实账。

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| `GET` | `/api/v1/order-profits` | `order_profit.view`；CSV 需 `order_profit.export` | 分页查询当前租户、授权店铺内的订单预估利润；支持 `page`、`pageSize`、`orderNo`、`platform`、`shopId`、`warehouseId`、`currency`、`status=complete\|pending\|mismatch\|blocked`、`start`、`end`。传 `format=csv` 导出当前筛选结果。派生状态筛选和导出必须先把候选范围收窄到最多 5000 单，超出返回 `413`。 |
| `GET` | `/api/v1/order-profits/:orderId` | `order_profit.view` | 查询订单的费用组件、缺口、商品成本依据，以及履约成本快照、履约波次、供应商、退款执行、结算对账、广告费用导入/来源/归属/调整、仓库操作费快照与调整关联；成本行返回 `costBasis`、`snapshotId`、`resolutionStatus`、`capturedAt`、来源供应商字段和候选数量，跨租户或越权店铺返回 `404`。 |

所有返回金额均为 JavaScript 安全整数范围内的最小货币单位。`knownContributionMinor` 只减去已经可靠取得的成本和费用，包括对账一致的平台费、有效仓库操作费和明确未被结算覆盖的有效广告归属；只有全部组件可用时才返回 `estimatedProfitMinor` 和 `estimatedMarginBps`，否则二者保持 `null`。CSV 的商品成本、运费和退款列在没有任何已知金额且数据缺失时留空，保留已确认的零金额和部分已知金额。CSV 同时单列展示平台费用、广告费用及仓库操作费的原始最小币种单位金额；缺失或不可用的费用保留空字段，不按零值导出，便于核对已知贡献额。列表、详情和 CSV 都使用公式版本 `order_profit_estimate_v6`。利润模块没有 POST/PUT/PATCH/DELETE 路由，不调用真实平台、广告平台、承运商或支付接口，不启动 Worker、重试、自动分摊或真实结算流程。

## 跨币种历史报表快照

- `POST /api/v1/finance/fx-snapshots?baseCurrency=CNY&platform=...&shopId=...`：企业管理员且具有订单利润导出权限才能保存；以同一租户及店铺访问范围生成报表，保存完整 JSON、SHA-256 哈希和历史计算版本；8 MiB 上限。
- `GET /api/v1/finance/fx-snapshots`：企业管理员拥有利润读取权限时获取最近 50 条当前租户快照元数据。
- `GET /api/v1/finance/fx-snapshots/:snapshotId`：企业管理员拥有利润读取权限时按当前租户读取不可变历史报告，重新验证 SHA-256 与行数。
- 快照记录与操作审计在同一事务内写入，不提供修改或删除 API；保存后新增汇率不会回写该历史报告。尚非会计凭证。

## 采购成本、运费及退款的独立跨币种核验

仅在 V6 原始来源状态为 `supplier_cost_currency_mismatch`、`freight_currency_mismatch` 或 `sales_return_currency_mismatch` 时，另外读取订单所在租户的事实记录；所有明细、数量、来源唯一性及业务状态必须通过验证。已履约采购使用履约成本快照；尚未履约的供应商报价必须是唯一来源，且报价更新不晚于订单时间。运费优先使用经核对的承运商实账及完整包裹覆盖，否则采用唯一有效本地运费报价，不将部分包裹估价视为完整费用。退款仅使用已成功执行、与完成售后金额币种一致的唯一执行记录。

转换使用订单时间对应的企业历史汇率，每个来源金额在报表币种最小单位进行精确有理数舍入；原金额/币种、事实 ID、汇率 ID 与生效时间保存在 `componentRates`。若缺少或无法核实任何必要事实或汇率，整单不进入完整利润汇总，V6 的 `status` 和原始金额保持不变。

## 已确认异币种费用的独立换算（预估报表）

在保留 V6 原始利润与状态不变的前提下，跨币种预估报表对 **仅因币种不一致** 的平台结算费、广告费、仓库操作费重新读取对应租户、订单归属且状态已确认的原币种事实，并按订单时间匹配企业人工登记的历史汇率。仅当 **所有** 费用及收入均具有完整可核对依据时，才独立计算报表基准币种利润。缺少对应汇率时标记 `rate_missing`，来源缺失、状态未确认或其它 mismatch 继续 `source_incomplete`，不计入利润合计。

逐项证据在 JSON 的 `calculationMethod`、`componentRates` 和 CSV 同名列中保存原币金额、原币种、换算额、汇率 ID 与生效时间，历史快照也保存同样的数据。此规则只读，不更新 V6、资金事实或原始订单；**供应商采购成本、退款、运费等未核验的异币种来源仍保持阻断**，不得将其视为已完成。

## 跨币种预估利润（仅人工确认汇率）

- `GET /api/v1/finance/fx-rates?baseCurrency=CNY`：`order_profit.view`，列出当前租户的最近 100 条已登记汇率，不跨租户读取。
- `POST /api/v1/finance/fx-rates`：`settings.manage` 且须当前企业管理员；请求 `fromCurrency`、`toCurrency`、`rate`（十进制字符串）、`effectiveAt`（RFC3339）、`evidence`（来源依据）；按币种对及生效时间追加不可变记录，使用事务审计，不提供编辑/删除或自动抓取。
- `GET /api/v1/finance/fx-report?baseCurrency=CNY`：`order_profit.view`；支持与原利润列表一致的筛选及 `format=csv`（需要 `order_profit.export`）。沿用 5000 订单上限、租户和店铺隔离，保留原始金额、换算金额、汇率 ID 和生效时间。

采用订单下单日期之前最新已登记的有效汇率，精确有理数换算、最终最小单位四舍五入（中点远离零）。没有订单日期、缺少有效汇率或费用来源不完整时不计入合计，明确标示原因，不将空值改为零值。不反向推导汇率、不使用当前汇率静默回填历史记录。换算报表是动态预估（不是会计凭证），不会修改原始 V6 利润数据或触发平台写入。

## 图片 AI

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/image/providers` | 图片 Provider 能力矩阵（`status` / `supportedTasks` / 难度等，不含密钥）。 |
| `POST` | `/api/v1/image/tasks` | 创建图片任务；创建时校验 Provider 与 `taskType` 组合。 |
| `GET` | `/api/v1/image/tasks` | 图片任务列表。 |
| `GET` | `/api/v1/image/tasks/:id` | 图片任务详情。 |
| `POST` | `/api/v1/image/tasks/:id/retry` | 重试失败任务。 |
| `GET` | `/api/v1/image/tasks/:id/translate-edit-state` | 图片文字翻译人工编辑态：返回原图、已擦除底图、结果图、图片尺寸与可编辑文字块（译文、排版框、擦除框、样式）。 |
| `POST` | `/api/v1/image/tasks/:id/manual-render` | 图片文字翻译人工兜底渲染：按人工编辑后的文字块重新擦除原文并规则重绘译文，结果上传 Storage Provider 并回写任务为 `success_with_review`。 |
| `GET` | `/api/v1/image/tasks/:id/items` | 任务子项列表（源图→结果图、评分 JSON）。 |
| `POST` | `/api/v1/image/tasks/:id/apply` | 将成功任务结果写入 `product_images`（不覆盖原图）。 |
| `GET` | `/api/v1/image/tasks/monitor` | 队列与任务监控快照。 |
| `POST` | `/api/v1/ai/image/tasks` | 创建 AI 图片任务（与 `/image/tasks` 等价）。 |
| `GET` | `/api/v1/ai/image/tasks` | AI 图片任务列表。 |
| `GET` | `/api/v1/ai/image/tasks/:id` | AI 图片任务详情。 |
| `GET` | `/api/v1/ai/image/tasks/:id/translate-edit-state` | 与 `/image/tasks/:id/translate-edit-state` 等价，用于管理端 AI 图片任务页。 |
| `POST` | `/api/v1/ai/image/tasks/:id/manual-render` | 与 `/image/tasks/:id/manual-render` 等价，用于管理端 AI 图片任务页。 |
| `POST` | `/api/v1/ai/image/task-items/:id/save-to-product` | 将任务子项结果保存为新商品图（`applyMode`: main/detail/marketing/ai_generated）。 |
| `POST` | `/api/v1/ai/image/task-items/:id/set-as-main` | 将任务子项结果设为主图（`is_best_main`）。 |
| `POST` | `/api/v1/ai/image/score` | 同步商品图评分（返回 overall/clarity/cleanliness 等维度）。 |

`translate_image_text`（图片文字翻译）读取「设置 → 图片 AI 设置」里的 OCR 配置：`ai_vision` 使用当前 AI 设置中的视觉模型；`paddleocr` 使用本地 PaddleOCR 服务；`aliyun` 会真实调用阿里云 OCR；`tencent` 会真实调用腾讯云 OCR，支持 `GeneralBasicOCR` 与 `GeneralFastOCR`。该任务采用严格 OCR 模式：配置哪个 OCR Provider 就必须实际调用哪个 Provider；OCR 未配置、配置不完整、调用失败或未识别到文字时任务直接失败，不会自动改用其他 OCR。详情输出会包含 `ocr.provider`、`ocr.apiName`、`ocr.configuredOcrProvider`、`ocr.actualOcrProvider`、`ocr.textBlocksCount`、`ocr.averageConfidence`、`ocr.filteredBlocksCount`、`ocr.errorMessage`、`ocr.blocks`、`ocr.groups`、`layout.layoutTemplate` 与 `renderQuality`。每个 OCR block 会补充 `blockClass`、`standardTranslation` 与 `compactTranslation`；顶层会补充 `blockClassifications`、`eraseBBoxCount`、`layoutBBoxCount`、`badgeCount`、`abnormalBadgeCount`、`backgroundPatchScore`、`overlapScore` 与 `finalQualityStatus` 分级：`success`（商用分≥85）、`success_with_review`（75–84，可下载，保存到商品前建议人工检查）、`failed_render_validation`（<65 或中文残留/溢出/遮挡商品主体等硬失败）。调试输出：`debugOriginalUrl`、`debugMaskUrl`、`debugErasedUrl`、`debugFinalUrl`（对应 original/mask/erased/final.png）。65–74 分同任务内自动质量重试一次（`qualityAutoRetried`）。人工兜底使用 `translate-edit-state` 读取可编辑块，再用 `manual-render` 基于原图/已擦除图重新擦除原文并规则重绘译文；输出会记录 `manualEdit`（baseImage、blocks、editedAt、editedBy、eraseMode 等），任务回写为 `success_with_review`。`layout` 还包含 `eraseMode`、`eraseAreaRatio`、`patchAreaRatio`、`flatFillRatio`、`largePatchDetected`、`retryStrategies`、`simulation` 等渲染诊断；顶层同步输出 `configuredOcrProvider`、`actualOcrProvider`、`ocrBlocksCount`、`ocrAverageConfidence`、`detected_source_blocks`、`translated_blocks`、`rendered_blocks`、`target_language_present`、`source_language_residue`、`overflow_blocks`、`style_mismatch_count`、`patch_area_ratio`、`render_quality_score`、`overall_confidence` 便于任务详情和批量排查。`renderQuality` 包含 `textAppliedScore`、`sourceTextRemovedScore`、`layoutScore`、`styleConsistencyScore`、`readabilityScore`、`productPreservationScore`、`commercialUsabilityScore`、`passed` 与 `warnings`；当出现异常 badge、文字重叠、背景补丁、原文残留、版面失衡或商用评分不达标时，任务会以 `low_quality` 返回，不应推荐保存到商品图片或设为主图/详情图。

## 文件

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/api/v1/files/upload` | 上传文件。 |
| `GET` | `/api/v1/files` | 文件列表。 |
| `DELETE` | `/api/v1/files/:id` | 删除文件。 |

## 商品

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/products` | 商品草稿列表；支持 `operationStep`（`collect_review` / `title` / `description` / `images` / `pricing` / `sku_review` / `publish_check` / `ready`）筛选，并在列表行返回轻量 `operationProgress` 摘要。 |
| `POST` | `/api/v1/products` | 创建商品草稿。 |
| `GET` | `/api/v1/products/:id` | 商品详情。 |
| `GET` | `/api/v1/products/:id/operation-progress` | 商品运营进度摘要；只读聚合商品、图片、SKU 与既有发布前检查，不调用平台 API、不创建任务、不修改商品。 |
| `PUT` | `/api/v1/products/:id` | 更新商品草稿。 |
| `DELETE` | `/api/v1/products/:id` | 删除或归档商品。 |
| `POST` | `/api/v1/products/:id/skus` | 创建 SKU 元数据；需 `product.write`。JSON 可含 `skuCode`、`skuName`、`attrs`、价格字段与 `imageUrl`，不得含 `stock`；新 SKU 的兼容聚合库存固定从 `0` 开始。 |
| `PUT` | `/api/v1/products/:id/skus/:skuId` | 更新 SKU 元数据；需 `product.write`，不得通过 `stock` 修改库存。 |
| `PUT` | `/api/v1/products/:id/skus/:skuId/stock-settings` | 更新 `warningStock` 与 `safetyStock`；需 `product.write`，不修改在手库存。 |
| `DELETE` | `/api/v1/products/:id/skus/:skuId` | 删除 SKU；需 `product.write`。 |
| `GET` | `/api/v1/product-skus/search` | 已认证的本地 SKU 搜索；仅返回可信认证上下文所属 Tenant 的 SKU。Query 保持 `keyword`、`productId`、`limit`（默认 20、最大 50），响应保持 `data.list`。 |
| `POST` | `/api/v1/products/:id/apply-ai-title` | 应用 AI 标题；body 支持 `aiTitle`、`taskId`、`expectedUpdatedAt`、`sourceSnapshotHash`，冲突时返回 `AI_CONTENT_APPLY_CONFLICT`，不会静默覆盖人工修改。 |
| `POST` | `/api/v1/products/:id/undo-ai-title` | 安全撤销最近一次 AI 标题应用；若应用后字段又被人工修改，返回 `AI_CONTENT_UNDO_CONFLICT`。 |
| `POST` | `/api/v1/products/:id/apply-ai-description` | 应用 AI 描述；body 支持 `aiDescription`、`taskId`、`expectedUpdatedAt`、`sourceSnapshotHash`，冲突时返回 `AI_CONTENT_APPLY_CONFLICT`。 |
| `POST` | `/api/v1/products/:id/undo-ai-description` | 安全撤销最近一次 AI 描述应用；若应用后字段又被人工修改，返回 `AI_CONTENT_UNDO_CONFLICT`。 |

SKU 元数据写接口只允许访问当前租户可见商品；跨租户商品统一按 `404` 处理。`POST` / `PUT .../skus` 一旦收到 `stock` 即返回 `400`，库存调整必须改用需 `inventory.operate` 的分仓接口 `POST /api/v1/products/:id/skus/:skuId/adjust-stock`。手工新建与采集导入 SKU 的 ERP 兼容投影从 `0` 开始；采集来源库存只保留在原始 SKU 元数据中。历史导入数据继续通过有界库存账迁移接口处理。

### 采集证据与草稿当前状态

- `GET /api/v1/products` 可组合 `quality`、`missingField`（见下方采集接口）、`operationStep` 和 `updatedFrom` / `updatedTo`。两个时间参数均为可选 RFC 3339，按 `updated_at` 包含端点，格式错误或起止反向返回 400。筛选在分页前执行，条件变化须重新获取游标。管理端 `source=dashboard` 仅为导航来源；`productSource` 才映射到 API 的 `source`。
- 非空、非 `manual` 来源的草稿列表与详情提供 `collectQuality`，结构同采集任务 `resultQuality`。这是草稿保存的**原始采集记录**，并非当前内容是否已修复。历史草稿未回填；缺少证据为 `unknown`。人工来源不推断采集质量。新导入的自定义、拼多多及淘宝/天猫结果保留与任务一致的规范化质量证据。
- `operationStep=sku_review` 定位当前含兼容占位规格的草稿（含早期 `source=product-level-price`）。`operationStep=ready` / `publishable=1` 表示处于草稿或就绪状态且**基础资料完整**；`operationStep=publish_check` / `readiness=blocked` 表示非归档商品存在基础资料问题。检查来源、有效标题（4–180 个字符，不含“未命名”）、至少 20 字符的描述、可用非 SKU 图片、币种、实际规格和各规格的正销售价。标题和描述沿用原始标题与 AI 描述的回退规则。价格兼容规格不代表来源真实规格。
- 运营进度新增 `basicReady`。轻量列表不执行完整发布检查，不再推断 `publishReady=true`；详情进度需要实际草稿检查通过且无阻断才可能返回 `publishReady=true`，检查服务失败时返回错误。以上均不替代指定平台和店铺的正式发布检查、审批与写入门控。

### 本地 SKU 搜索安全合同

`GET /api/v1/product-skus/search` 必须经过认证，并从可信认证上下文取得正数 `TenantID` 与有效、启用的 Tenant Membership。普通列表、关键词、`productId`、排序和 `limit` 窗口均强制按 `products.tenant_id` 隔离；缺少认证/可信 Tenant 时返回 `401 authentication_required`，Membership 无效或不匹配时返回 `403 permission_denied`，且不会执行 SKU 搜索 SQL。

- `keyword` 仅搜索 SKU Code、SKU Name 和 Product Title；`productId` 只在当前 Tenant 内匹配。
- 跨 Tenant `productId` 返回相同成功 Envelope 下的空 `list`，不泄露 Product 是否存在。
- `tenantId`、`tenant_id` 及其他客户端 Tenant 选择字段在当前 Query 解析方式下被忽略（若未来改为严格绑定也可拒绝），绝不参与数据范围。
- 现有 API 不包含 Barcode/Status 搜索、Count、Offset/Keyset Pagination 或分页元数据；本次安全修复不扩展这些合同。
- 响应 DTO、字段名、字段类型、`data.list` 结构及 Request ID/Trace ID 行为保持不变。

**批量 AI 文案（Phase A3.1）**

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/api/v1/products/ai-text/batches/check` | 创建前检查；返回 `summary` + 每商品×类型 `items`（`ready` / `warning` / `blocked`）。 |
| `POST` | `/api/v1/products/ai-text/batches` | 创建批次；支持 `operationTypes`: `title` / `description`；幂等键 `idempotencyKey`；**不自动应用**。 |
| `GET` | `/api/v1/products/ai-text/batches` | 批次列表。 |
| `GET` | `/api/v1/products/ai-text/batches/:id` | 批次详情 + 复核子项；query `status` 筛选。 |
| `POST` | `/api/v1/products/ai-text/batches/:id/retry-failed` | 重试失败、pending、running 子项（含服务重启后的孤儿项）。 |
| `POST` | `/api/v1/products/ai-text/batches/:id/cancel-pending` | 取消 pending 子项。 |
| `POST` | `/api/v1/products/ai-text/batches/:id/apply-selected` | 批量应用；body `itemIds[]`；逐条冲突保护，`partial_success`。 |
| `POST` | `/api/v1/products/ai-text/batches/:id/undo-applied` | 撤销本批次已应用项。 |
| `POST` | `/api/v1/products/ai-text/items/:id/regenerate` | 单条重新生成。 |
| `POST` | `/api/v1/products/ai-text/items/:id/update-edited-text` | 保存编辑文案。 |
| `POST` | `/api/v1/products/ai-text/items/:id/apply` | 单条应用；冲突 409 + `AI_CONTENT_APPLY_CONFLICT`。 |
| `POST` | `/api/v1/products/ai-text/items/:id/reject` | 放弃建议。 |

批量文案的检查和读取使用 `product.view`，创建、重试、取消、重新生成、编辑、应用、拒绝和撤销使用非只读 `ai_text.apply`。新批次按已核实商品的企业归属保存；列表、详情、子项操作要求同租户且整批商品都可见。不对历史归属不明的记录作推断。新建时会再次检查当前商品，遇到 `blocked` 不生成部分批次。`warning` 可继续人工复核。预检和创建共用同一份 `productIds`、`operationTypes` 和 `options`；`keywords`、`forbiddenWords` 是字符串数组。重新生成和手动重试从批次恢复原始检查要求，无法解析时停止。`keywords_missing` 仅提示核实，不自动补写商品信息。

批次详情可选 `linkedUsage: { reportedTasks, tokenInput, tokenOutput }`。仅统计当前结果关联、商品和任务类型一致、状态成功并且有完整正值输入/输出用量的去重任务。复核列表的状态筛选不改变该统计。无可核实记录时省略，不以零代替未知。分母为批次 `itemCount`，不是所有历史尝试；不累计已被替换的结果，不按模型价格估算费用，也不代表 Provider 账单。

设计见 [`BATCH_AI_TEXT_OPERATION_DESIGN.md`](BATCH_AI_TEXT_OPERATION_DESIGN.md)。

### 批量 AI 图片（Phase A3.2）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/api/v1/products/ai-images/batches/check` | 创建前检查；body 含 `productIds`、`imageIds`、`operationTypes`；返回每图×处理方式 `items`。 |
| `POST` | `/api/v1/products/ai-images/batches` | 创建批次；**不自动应用**；幂等键 `idempotencyKey`。 |
| `GET` | `/api/v1/products/ai-images/batches` | 批次列表。 |
| `GET` | `/api/v1/products/ai-images/batches/:id` | 批次详情 + 复核子项。 |
| `POST` | `/api/v1/products/ai-images/batches/:id/retry-failed` | 重试失败 / pending / running 子项。 |
| `POST` | `/api/v1/products/ai-images/batches/:id/cancel-pending` | 取消 pending 子项。 |
| `POST` | `/api/v1/products/ai-images/batches/:id/apply-selected` | 批量应用；body `itemIds[]`、`applyMode`。 |
| `POST` | `/api/v1/products/ai-images/batches/:id/undo-applied` | 撤销本批次已应用项。 |
| `POST` | `/api/v1/products/ai-images/items/:id/regenerate` | 单条重新处理。 |
| `POST` | `/api/v1/products/ai-images/items/:id/apply` | 单条应用；body `applyMode`；冲突 409。 |
| `POST` | `/api/v1/products/ai-images/items/:id/reject` | 放弃结果。 |

`operationTypes`：`quality_check` / `remove_watermark` / `remove_logo` / `white_background` / `optimize_background` / `translate_text` / `select_best_main`。设计见 [`BATCH_AI_IMAGE_OPERATION_DESIGN.md`](BATCH_AI_IMAGE_OPERATION_DESIGN.md)。

| `POST` | `/api/v1/products/:id/images/select-best-main` | 自动评分并选择最佳主图；JSON `mode`: `score_only` / `recommend` / `auto_set`。 |
| `POST` | `/api/v1/products/:id/sync-images` | 将商品外链图片（如淘宝 alicdn）下载并保存到当前 Storage Provider；JSON `scope`: `all` / `main` / `detail`（默认 `all`）。 |
| `POST` | `/api/v1/pricing/calculate` | 单 SKU 发布价试算（不写入数据库）。 |
| `POST` | `/api/v1/products/:id/pricing/apply` | 对商品 SKU 应用定价规则；`confirm=false` 仅预览，`confirm=true` 更新 `product_skus.price`。 |
| `POST` | `/api/v1/products/pricing/batch-apply` | 批量应用定价规则；需 `productIds` 或 `filters`，空条件须 `confirmAll=true`。 |

`GET /api/v1/products/:id` 商品详情会返回统一商品草稿视图：基础字段 `source`、`sourceUrl`、`title`、`originalTitle`、`aiTitle`、`description`、`aiDescription`、`currency`、`status`；图片字段 `mainImages`、`descriptionImages`；结构字段 `attributes`、`skuGroups`、`skus`；价格 / 库存聚合字段 `costPrice`、`salePrice`、`stock`；采集与发布字段 `collectWarnings`、`publishStatus`；高级调试字段 `raw` / `rawData`。前端普通视图只展示标准字段与 warning，`raw` 仅用于高级详情。

`operationProgress` 统一使用实际数据实时计算：采集结果、标题、描述、图片、价格、通用参数、发布检查、刊登草稿准备。返回字段包括 `completionPercent`、`currentStep`、`currentStepLabel`、`nextActionLabel`、`nextActionKey`、`nextActionUrl`、`completedSteps`、`pendingSteps`、`blockers`、`warnings`、`publishReady`、`updatedAt`。列表摘要只返回完成度、当前步骤、下一步入口、阻断/建议数量和可刊登状态；列表聚合批量读取图片、SKU 与图片任务状态，禁止逐行调用平台或自动创建任务。

**定价试算与确认。** 试算使用 `product.view`，确认写入需要非只读 `product.write`；按当前租户与已授权商品范围查询。批量指定 `productIds` 时按去重后的明确选择处理，不能静默丢弃不可见或不存在的商品/规格；按筛选试算仅支持 `status`、`source`、`keyword`。管理端有日期、采集质量、缺失字段、AI 待补或运营进度筛选时要求先勾选商品；无条件试算全部可见商品须显式勾选。单次商品数与 SKU 数均受 `batch_max_size` 限制。

- `confirm=false` 不写库，返回 `previewRevision`。`preview[]` 新增 `costBasis=sku_cost|manual|current_price|missing`、`basePrice`（实际参与计算的原始基数）、`currency`（商品币种）、`shippingCost`（按规则换算后）、`placeholder`、`belowProtection`。当前售价回退不是采购成本，管理端不展示其预估利润或利润率；本地试算不是结算账单，不修改成本和库存。
- 管理端使用原请求参数、`confirm=true` 和 `previewRevision` 明确确认。后端在事务中按固定顺序锁定商品和 SKU，重新核对商品范围、有效规则、币种、价格和版本。试算变化返回 HTTP 409 / `data.errorCode=PRICING_PREVIEW_CHANGED`，要求重新试算；缺少依据或币种、占位规格、价格不为正、舍入后未达到保护要求的版本化申请不提交。查询越界返回 404，选择无效或过大返回 400。旧客户端不传版本时保留原确认接口，但不提供预览一致性保证；版本不是权限凭证或幂等键。

`pricing.rule` 支持：`costSource`（`collected` / `manual`）、`manualCostPrice`、`markupType`（`fixed` / `percent` / `multiplier` / `none`）、`markupAmount`、`markupPercent`、`markupMultiplier`、`shippingCost`、`weight`、`shippingCostPerWeight`、`platformCommissionPercent`、`exchangeRate`、`minProfit`、`minMarginPercent`、`minPublishPrice`、`roundingMode`（`none` / `integer` / `.9` / `.95` / `.99` / `9.99` / `19.90`）。试算返回 `landedCost`、`commissionFee`、`estimatedProfit`、`profitMarginPercent`；应用后写入 `product_skus.price` 并写操作日志。

`settings` 分组 **`pricing`**：默认加价方式/比例/倍率、固定运费、按重量运费单价（预留）、平台佣金、最低利润、最低利润率、汇率、尾数、平台覆盖、`batch_max_size`（默认 500）。**不**创建刊登任务、**不**调用平台 API。

发布前检查 `GET /api/v1/products/:id/readiness` 返回兼容字段 `status=ready|warning|blocked`，并新增 `result=passed|warning|failed`，以及用户可见 `statusLabel` / `resultLabel`。每个 `checks[]` 项含 `title`、`message`、`severity`（同 `level`）与 `technicalDetails.rawCode`（内部码，前端默认折叠）。采集生成的价格兼容占位 SKU 会返回 `sku.compatibility_placeholder` 错误：占位行不代表来源页面观察到的实际规格，检查会阻止创建刊登任务；删除占位行并按来源页面核对后新增实际规格，再重新检查。`failed` 阻止创建刊登任务；`warning` 可继续但前端必须人工确认。采集 warning 码（如 `DETAIL_IMAGES_INCOMPLETE`）在后端统一中文化。

**多平台刊登中心（Phase A1.2）**

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/products/:id/publish-targets` | 可刊登平台、店铺与能力分级（`real_draft_create` / `local_draft_only` / …） |
| `POST` | `/api/v1/products/:id/publish-targets/check` | 多目标独立预检查；body 含 `targets[]`、`commonConfig`、`targetConfigs` |
| `POST` | `/api/v1/products/:id/publish-targets/create-drafts` | 批量创建非抖店刊登草稿；请求只要包含 `douyin_shop` 就在幂等/批次/任务写入前整单拒绝，抖店必须进入运营任务中心。 |
| `GET` | `/api/v1/product-publish/targets` | 全局可刊登平台与店铺（批量向导） |
| `POST` | `/api/v1/product-publish/batch-targets/check` | 多商品 × 多目标矩阵预检查；body 含 `productIds[]`、`targets[]`、`commonConfig`、`overrides` |
| `POST` | `/api/v1/product-publish/batch-targets/create-drafts` | 多商品批量创建非抖店刊登草稿；请求只要包含 `douyin_shop` 就在任何本地写入前整单拒绝。 |
| `GET` | `/api/v1/product-publish/batches` | 多商品刊登批次列表 |
| `GET` | `/api/v1/product-publish/batches/:id` | 批次详情与子任务（仅创建者可访问，历史无 `createdBy` 批次兼容） |
| `POST` | `/api/v1/product-publish/batches/:id/retry-failed` | 只重试失败的非抖店子任务；批次含抖店任务时整批拒绝且不修改任务状态。每个旧任务的认领与替代任务创建在同一事务中，替代失败时旧任务保持 `failed`。 |
| `POST` | `/api/v1/product-publish/batches/:id/cancel-pending` | 只取消 pending 子任务；任务状态、批次计数与批次状态在同一事务中更新。 |

**批量规模限制（Phase A2.1）**：环境变量 `PUBLISH_BATCH_MAX_PRODUCTS`（默认 100）、`PUBLISH_BATCH_MAX_TARGETS`（默认 20）、`PUBLISH_BATCH_MAX_TASKS`（默认 300，即商品数 × 目标数）。超限时 HTTP 400，message：`本次选择的商品和刊登目标较多，请分批创建刊登草稿。`

**权限与隔离**：采集/刊登读取需要 `product.view`，采集写入需要 `product.write`，创建刊登草稿需要 `publish.create_draft`，任务重试需要 `task.retry`，刊登 SKU 同步/绑定/解绑需要 `sku.bind`。商品、采集任务、刊登任务、publication 和批次均按当前 tenant 查询；店铺目标还要求对应店铺查看或操作授权，越权资源按未找到处理。

**幂等与原子性**：`create-drafts` 对相同 tenant + admin + 商品 + 目标 + 配置 hash 返回已有活跃批次；任务级 dedup 按 `tenant + product + platform + shop + config hash` 跳过已成功项。本地 publication、刊登任务和反向关联在同一事务中创建，多商品批次与其本地草稿也整体提交或回滚。

**配置校验（Phase A2.2）**：`batch-targets/check` 与 `create-drafts` 校验 `commonConfig` / `overrides`（数值非负、策略枚举、商品 / 平台 / 店铺越权与匹配）。失败时 HTTP 400，`code=40004`（`PUBLISH_CONFIG_INVALID`），`data` 含 `title`、`message`、`technicalDetails.field`。

**`commonConfig` 结构**：嵌套 `price` / `image` / `inventory` / `package` + `remark`（详见 [`MULTI_PLATFORM_PUBLISHING_DESIGN.md`](MULTI_PLATFORM_PUBLISHING_DESIGN.md) §A2.2）。

**`overrides` 结构**：`products`、`platforms`、`shops`、`productTargets` 四层局部覆盖；合并优先级见设计文档。

**数据库**：显式 migration 见 [`docs/PUBLISH_BATCH_MIGRATION.md`](PUBLISH_BATCH_MIGRATION.md)。

详见 [`docs/MULTI_PLATFORM_PUBLISHING_DESIGN.md`](MULTI_PLATFORM_PUBLISHING_DESIGN.md)。

刊登任务 `POST /api/v1/products/:id/publish` 只为非抖店平台保存 `product_publish_tasks`，并在 `APP_ENV=staging|production` 固定拒绝传统直发，返回 `TRADITIONAL_PUBLISH_PRODUCTION_DISABLED`。`douyin_shop` 在任务写入前固定拒绝并返回 `DOUYIN_OPERATION_TASK_REQUIRED`。非抖店任务字段包括 `productId`、`targetPlatform`、`targetStoreId`、`status`（队列态，兼容旧值）、`publishStatus`（业务态：`draft` / `checking` / `ready` / `publishing` / `success` / `failed` / `cancelled`）、`publishMode`、`title`、`description`、`images`、`skus`、`price`、`currency`、`checkResult`、`platformPayload`、`platformResult`、`errorCode`、`errorMessage`、`createdAt`、`updatedAt`。平台字段映射快照包含 `platformTitle`、`platformDescription`、`platformImages`、`platformSkus`、`platformPrice`、`platformStock`、`platformCategory`、`platformAttributes`。

## AI

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/api/v1/ai/title-optimize` | AI 标题优化（同步/任务，见实现）。 |
| `POST` | `/api/v1/ai/description-generate` | AI 描述生成。 |
| `GET` | `/api/v1/ai/tasks` | AI 任务列表。 |
| `GET` | `/api/v1/ai/tasks/:id` | AI 任务详情。 |

### 客服与 AI 回复

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/customer/dashboard` | 客服中心汇总。 |
| `POST` | `/api/v1/customer/conversations/:id/ai/generate-reply` | 生成 AI 回复建议，不直接外发。 |
| `POST` | `/api/v1/customer/conversations/:id/send-platform-message` | 人工确认后外发；请求必须包含 `reply` 和唯一 `clientMessageId`，可带 `suggestionId`。 |
| `GET` | `/api/v1/customer/shops/:shopId/auto-reply-policy` | 查询店铺自动回复策略及部署总开关状态。 |
| `PUT` | `/api/v1/customer/shops/:shopId/auto-reply-policy` | 管理员显式更新店铺策略；启用时 `lowRiskOnly` 必须为 `true`。 |
| `GET` | `/api/v1/customer/shops/:shopId/auto-reply-runs` | 查询店铺最近 50 条自动回复处理记录。 |

自动回复默认关闭。`GET/PUT /api/v1/customer/auto-reply-setting` 管理租户级消息同步开关、自动回复总开关和 15–3600 秒轮询间隔；设置持久化到数据库并动态生效。只有两个总开关与店铺策略同时开启才生效。响应中的 `workerAvailable` 仅在 Redis 可探活、客服消息同步 Worker、自动回复轮询调度器和自动回复消费者均运行时为 `true`。轮询器通过数据库 `next_poll_at` 原子认领已启用店铺并创建增量同步任务，单店只允许一个 `pending/running` 任务。每条入站消息只创建一个幂等运行记录；Redis ready/processing 队列可恢复未确认任务。外发前会在会话锁内重新检查最新客户消息、人工回复、会话状态与频率限制。平台发送幂等租约在调用期间持续续期；平台成功并完成本地消息落库后，即使幂等元数据收尾失败也只重放本地消息，不会再次调用平台。`generating` 租约过期可恢复，`sending` 过期或平台发送结果未知则转 `human_required/platform_send_result_unknown`，写入统一失败任务中心且不自动重发。最近运行记录可选返回截断后的 `errorMessage`。

## Dev / Demo 种子（非 production）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/api/v1/dev/demo-seed/full-project-edge-cases` | **仅 dev/demo 环境**；需 **admin** 权限。写入订单 partial_success、库存同步失败、客服发送失败等样本；不调用真实外部平台。production 禁用。 |

## 采集

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/collect/providers` | 返回采集来源数组。`catalogOrigin=live` 表示本次已从 Collector 成功读取；`fallback` 只用于展示，所有行返回 `status=disabled` 和 `batchSupported=false`。目录可达不代表浏览器就绪或字段已通过验收。 |
| `POST` | `/api/v1/collect/tasks` | 创建采集任务。`source=custom` 时若 URL 属于已有 **available/beta** 专用采集器域名，返回业务码 **40002**，`data.errorCode=CUSTOM_COLLECT_PROVIDER_CONFLICT`，含 `recommendedProvider` 与 `message`。可选 `useBrowserProfile` 默认 `false`（匿名）；仅 `true` 时显式使用来源 Profile。匿名失败不会自动切换 Profile。 |
| `POST` | `/api/v1/collect/batches` | 创建采集批次。可选字段 `useBrowserProfile` 默认为 `false`（匿名会话）；仅 `true` 时显式使用来源 Profile。登录、验证、风控或访问拒绝失败不会自动回退到已保存 Profile，也不会自动重试。 |
| `GET` | `/api/v1/collect/tasks` | 采集任务列表。 |
| `GET` | `/api/v1/collect/tasks/:id` | 采集任务详情。 |
| `POST` | `/api/v1/collect/tasks/:id/retry` | 重试采集任务。 |
| `POST` | `/api/v1/collect/rules/ai-generate` | AI 根据商品 URL 生成自定义采集规则（分析页面摘要 → AI → 校验 → 自动规则测试）。1688 / AliExpress 等 **available/beta** 专用平台返回 **40002**。规则非法返回 **40003** `AI_RULE_INVALID`。 |
| `POST` | `/api/v1/collect/rules/ai-generate-and-save` | 同上并直接保存为 `collect_rule`。 |
| `GET` | `/api/collector/providers/1688/auth-status` | 1688 采集浏览器登录态检测（同 `/api/v1/collector/...`）。 |
| `POST` | `/api/collector/providers/1688/open-login-browser` | 打开持久化 Playwright 浏览器供 1688 手动登录。 |
| `GET` | `/api/collector/providers/pinduoduo/auth-status` | 拼多多登录态检测（兼容 GET；内部走 check-login 逻辑）。 |
| `POST` | `/api/v1/collect/providers/pinduoduo/check-login` | 拼多多登录态检测（推荐）。body 可选 `{ "url": "商品详情链接", "testUrl": "设置页检测链接" }`；检测优先级：body.url → 最近失败任务 URL → 设置 `collect_pinduoduo_auth_check_url` → 仅 pifa 首页（`homepage_only`）。 |
| `POST` | `/api/collector/providers/pinduoduo/check-login` | 同上（`/api/collector` 别名）。 |
| `POST` | `/api/collector/providers/pinduoduo/open-login-browser` | 打开拼多多采集浏览器手动登录；body 可选 `{ "url": "商品或 pifa 链接" }`（勿传无参 `mobile.yangkeduo.com` 首页）。 |
| `POST` | `/api/v1/collect/providers/taobao_tmall/check-login` | 淘宝/天猫登录态检测（批量采集开始前也会调用）。body 可选 `{ "url": "商品详情链接", "testUrl": "设置页检测链接" }`；未登录返回业务错误文案；需安全验证时阻止批量开始。 |
| `POST` | `/api/collector/providers/taobao_tmall/check-login` | 同上（`/api/collector` 别名）。 |
| `POST` | `/api/collector/providers/taobao_tmall/open-login-browser` | 打开淘宝/天猫采集浏览器手动登录；body 可选 `{ "url": "商品链接" }`。 |

新建单条或批次时，实时目录不可用返回 HTTP 503，不创建任务或写入队列。历史任务与配置仍可读。HTTP 429、登录/验证/访问拒绝以及 Collector 响应超时、断连或 Worker 中断造成的结果不确定均不会自动重放。仅 Collector 已返回完成的页面超时错误时，才沿用既有自动重试开关和来源策略。任务表单与商品 payload 不变，手动重试前须先核对上一轮是否结束。

`GET /api/v1/collect/tasks` 与 `GET /api/v1/collect/batches/:id/tasks` 支持可选 `quality=complete|partial|unknown` 与 `missingField=title|price|currency|mainImages|detailImages|attributes|skus|stock`。使用任一条件时只匹配成功任务；其他状态条件取交集。字段筛选合并历史别名与 `raw.accessReport.missingFields`，仅匹配部分结果。非法枚举返回 400；筛选不触发重试或重新采集。

成功任务在任务列表、详情及批次子任务响应中附带兼容性扩展字段 `resultQuality`：`status` 为 `complete`、`partial` 或 `unknown`；`missingFields` 列出已知缺失字段，`warningCount` 汇总去重后的质量提醒数量。历史结果缺少质量元数据时为 `unknown`，不推断为完整。任务 `status` 仍表示执行状态（如 `success` / `failed`），失败任务不会被改写为成功；成功只表示采集与导入任务执行完成，不代表字段完整。

`GET /api/v1/collect/batches/:id` 在存在部分结果时附带 `partialResultCount`，仅统计执行成功且质量为 `partial` 的子任务。同一详情接口用 `rateLimitedCount` 单独统计访问限流失败，不计入挑战/风控数；计数为零时可省略。该扩展不修改创建请求、标准商品 payload、任务状态机或导入语义，无数据库迁移；旧客户端忽略未知响应字段即可。

以上是 backend 鉴权代理接口。Collector 原生 `/v1/*` 不对浏览器或公网开放，除 `/health` 外均要求 backend 使用 `COLLECTOR_SERVICE_TOKEN` Bearer 鉴权；完整 Compose 不发布 Collector 宿主机端口。采集 URL 仅允许公网 HTTP/HTTPS，解析到私网、回环、链路本地、保留地址或在浏览器阶段转向受限地址时拒绝。

`GET /api/collector/providers/1688/auth-status` 返回示例：

```json
{
  "provider": "1688",
  "status": "ok",
  "loggedIn": true,
  "needVerification": false,
  "message": "1688 登录态正常",
  "lastCheckedAt": "2026-05-20T12:00:00.000Z",
  "profilePath": "/path/to/collector/data/browser-profiles/1688"
}
```

`status` 取值：`ok`（已登录）、`not_logged_in`（需要登录）、`wechat_auth_required`（微信扫码）、`app_redirect`（App 引导页）、`verification_required`（需验证）、`homepage_only`（仅首页可访问，无法确认登录）、`unknown`（暂时无法确认）。

拼多多 `check-login` 返回扩展字段（无 Cookie/HTML）：`profileKey`（`pinduoduo`）、`checkedUrl`、`finalUrl`、`accessStatus`、`urlType`（`wholesale_detail` | `goods_detail` | `homepage` | `app_redirect` | `unknown`）、`checkMode`、`evidence`（`hasProductTitle` / `hasPrice` / `hasMainImage` 等）。**仅当打开商品详情页且识别到标题/价格/主图之一，且无登录/微信/App 引导时** 才返回 `ok`；**pifa 首页可访问不判已登录**。

`POST open-login-browser` 与 `check-login` 使用同一 **`pinduoduo` Profile**（与 1688、custom 隔离）。采集浏览器登录窗口 **1280×900**。

## 店铺与平台

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/shops` | 店铺列表（现行路径；legacy `/stores` 已废弃）。 |
| `GET` | `/api/v1/shops/:id` | 店铺详情。 |
| `POST` | `/api/v1/shops/:id/sync-orders` | 手动触发订单同步。 |
| `POST` | `/api/v1/shops/:id/oauth/douyin/refresh` | 刷新抖店授权 Token（示例；各平台 OAuth 见下表）。 |

现行平台 Provider 与开放平台应用配置接口：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/platform/providers` | 返回已注册平台 Provider、能力、状态、`appConfigSchema` 与设置分组。`douyin_shop` 已注册为抖店 / Douyin Shop Provider。 |
| `GET` | `/api/v1/platform/settings/:platform` | 读取平台开放应用配置 schema 与脱敏后的当前值。敏感字段只返回 `****`。 |
| `PUT` | `/api/v1/platform/settings/:platform` | 保存平台开放应用配置。敏感字段加密存储，传入 `****` 表示保留原值。`douyin_shop` 会校验 App Key、App Secret、回调地址、环境与超时时间；发起 OAuth 还需要 `service_id`。 |
| `POST` | `/api/v1/platform/settings/:platform/test-connection` | 测试已保存的平台开放应用配置。`douyin_shop` 应用配置测试校验配置完整性与授权可用性，不做商品 / 订单 / 库存调用。 |
| `GET` | `/api/v1/shops/oauth/douyin/start` | 发起抖店 OAuth；生成 Redis state（10 分钟，绑定管理员、`platform=douyin_shop`、可选 `shopId`），返回 `redirectUrl`。 |
| `GET` | `/api/v1/shops/oauth/douyin/callback` | 抖店授权公开回调；校验 state，处理 `code` / `error`，换取 token，创建或更新 `shops` / `shop_auth_tokens`，成功跳转 `/settings/platforms?platform=douyin_shop&auth=success`。 |
| `GET` | `/api/v1/shops/:id/oauth/douyin/authorize-url` | 已有抖店店铺重新授权，返回 `redirectUrl`。 |
| `POST` | `/api/v1/shops/:id/oauth/douyin/refresh` | 使用加密保存的 refresh token 刷新抖店 access token，并用刷新响应校准店铺基础信息；失败时按场景标记 `expired` / `invalid`。 |
| `POST` | `/api/v1/shops/:id/oauth/douyin/revoke` | 本地解除抖店授权，清理 / 失效 token，保留历史数据。 |
| `POST` | `/api/v1/shops/:id/oauth/douyin/test` | 真实测试抖店店铺连接：检查授权、必要时刷新 token、读取并校准店铺基础信息；不返回 token 明文。 |
| `POST` | `/api/v1/shops/:id/oauth/douyin/sync-shop-info` | 手动同步 / 校准抖店店铺基础信息，复用 Phase 3 OpenAPI Client 与 token 自动刷新能力。 |
| `GET` | `/api/v1/platform/douyin/categories` | 读取本地缓存的抖店类目树；支持 `keyword`、`parentId`、`onlyLeaf`、`refresh=false`、`shopId`（仅 `refresh=true` 时用于手动刷新）。 |
| `POST` | `/api/v1/platform/douyin/categories/sync` | 使用已授权抖店店铺 token 同步类目缓存，body/query 传 `shopId`；写入 `platform_categories`，幂等 upsert。 |
| `GET` | `/api/v1/platform/douyin/categories/stats` | 返回抖店类目缓存数量、叶子类目数量和最近同步时间，供平台开放配置页展示。 |
| `GET` | `/api/v1/platform/douyin/categories/:categoryId/attributes` | 读取某个抖店类目的本地属性缓存；返回必填、可选项、属性值选项和同步时间，不返回 raw。 |
| `POST` | `/api/v1/platform/douyin/categories/:categoryId/attributes/sync` | 使用已授权抖店店铺 token 刷新某个叶子类目的属性缓存，body/query 传 `shopId`；写入 `platform_category_attributes`，幂等 upsert。 |
| `POST` | `/api/v1/platform/douyin/production-preflight` | 抖店上线前生产预检（配置、授权、开关、Storage 公网、数据状态）；body 可选 `{ "liveTest": true }` 对首家已授权店铺做 Token 刷新联调。 |
| `GET` | `/api/v1/platform/douyin/production-preflight/latest` | 读取最近一次预检结果（存于 settings `douyin_preflight.latest_result`）。 |
| `GET` | `/api/v1/platform/douyin/runtime-status` | 读取抖店运行状态（`normal` / `paused` / `emergency_disabled`）、原因与变更时间。 |
| `POST` | `/api/v1/platform/douyin/runtime-status/pause` | 暂停抖店任务；body `{ "reason": "..." }` 必填；记录 `douyin.platform.pause` 操作日志。 |
| `POST` | `/api/v1/platform/douyin/runtime-status/resume` | 恢复抖店运行；body `{ "reason": "..." }` 必填。 |
| `POST` | `/api/v1/platform/douyin/runtime-status/emergency-disable` | 紧急停用；阻止 Worker 调用抖店写接口；body `{ "reason": "..." }` 必填。 |
| `GET` | `/api/v1/products/:id/platform-configs/:platform` | 读取商品的平台刊登准备配置；`douyin_shop` 返回 `shopId`、`categoryId`、`categoryPath`、`platformAttributes`，以及已保存的 `mapping` / `lastMappedAt`。 |
| `PUT` | `/api/v1/products/:id/platform-configs/:platform` | 保存商品的平台刊登准备配置；`douyin_shop` 会校验类目必须为本地缓存中的叶子类目，并记录抖店类目/属性操作日志。 |
| `POST` | `/api/v1/products/:id/platform-configs/douyin_shop/build-mapping` | 根据当前商品草稿、抖店店铺/类目/属性配置生成并保存抖店刊登草稿预览；不调用抖店创建商品或图片上传接口。 |
| `GET` | `/api/v1/products/:id/platform-configs/douyin_shop/mapping` | 读取已保存的抖店刊登草稿映射。 |
| `PUT` | `/api/v1/products/:id/platform-configs/douyin_shop/mapping` | 保存人工调整后的抖店刊登草稿映射。 |
| `POST` | `/api/v1/products/:id/platform-configs/douyin_shop/validate` | 校验抖店刊登草稿映射；可传入临时映射 body，也可不传 body 校验已保存映射。 |
| `POST` | `/api/v1/products/:id/platform-configs/douyin_shop/images/upload` | 上传当前抖店刊登草稿中的待上传图片到抖店素材中心。body：`imageTypes`（`main` / `detail`）、`retryFailed`、`force`。外链会先下载并写入当前 Storage Provider，再通过后端 Douyin Client 上传；不创建抖店商品。 |
| `POST` | `/api/v1/products/:id/platform-configs/douyin_shop/images/:imageKey/retry` | 重试单张抖店图片上传。`imageKey` 可用 `localImageId`、`main:0` / `detail:0`、`storageKey` 或已有 `platformImageId`。 |
| `GET` | `/api/v1/products/:id/platform-configs/douyin_shop/images/status` | 读取当前抖店图片上传状态、Storage 状态、平台图片 ID / URL、失败原因和统计。 |
| `POST` | `/api/v1/products/:id/platform-configs/douyin_shop/create-draft` | 兼容保留但不再创建草稿。固定返回 HTTP 409，`data.errorCode=DOUYIN_OPERATION_TASK_REQUIRED`，且不写 publication、刊登任务或幂等记录。 |
| `GET` | `/api/v1/products/:id/platform-configs/douyin_shop/publish-tasks` | 列出当前商品的抖店刊登任务（分页）。 |
| `POST` | `/api/v1/product-publish/tasks/:id/cancel` | 取消 pending/running 刊登任务。 |

### 运营任务中心与唯一抖店草稿写链

所有运营任务写请求必须携带 `Idempotency-Key`，并使用登录管理员的租户上下文与细分 RBAC 权限。抖店生产任务的创建 payload 是严格意图：`schemaVersion=douyin_draft_v1`、`productId`、`shopId`、`publishMode=save_as_platform_draft`。服务在只读事务中冻结商品、SKU、平台请求和映射并计算 canonical JSON SHA-256；冻结内容提交人工审核后才允许执行，后续实时商品/映射变化不会替换已批准快照。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/api/v1/operation-tasks` | 创建运营任务；真实抖店商品任务会同步生成不可编辑的冻结平台草稿，等待人工审核，不自动执行。 |
| `GET` | `/api/v1/operation-tasks` | 按 `status`、`platform`、`taskType`、签名游标分页查询。 |
| `GET` | `/api/v1/operation-tasks/:taskId` | 返回任务、最新草稿/审批/尝试和基于 RBAC/状态机计算的 `allowedActions`。 |
| `POST` | `/api/v1/operation-tasks/:taskId/cancel` | 按 revision 取消未进入终态的任务。 |
| `POST` / `PATCH` | `/api/v1/operation-tasks/:taskId/drafts` / `drafts/latest` | 本地运营任务草稿版本操作；生产抖店冻结草稿固定拒绝编辑。 |
| `GET` | `/api/v1/operation-tasks/:taskId/drafts` | 读取版本摘要；生产草稿只暴露审核视图，不返回被冻结的 Provider 请求或敏感配置。 |
| `POST` | `/api/v1/operation-tasks/:taskId/approve` / `reject` | 人工审核指定 `draftVersion + draftPayloadHash`，按 task revision 防并发漂移。 |
| `POST` | `/api/v1/operation-tasks/:taskId/execute` | 只接受已审核生产草稿的 `adapterMode=production_draft`；事务内创建 execution attempt、下游刊登任务与 outbox。 |
| `POST` | `/api/v1/operation-tasks/:taskId/retry` | 仅允许明确 `retryable=true` 的已知失败；`result_unknown` 不可重试。 |
| `GET` | `/api/v1/operation-tasks/:taskId/attempts` / `events` | 查询执行尝试与审计时间线。 |
| `POST` | `/api/v1/product-publish/tasks/:id/recover-douyin-draft` | 需要 `operationtask.execute` 与店铺操作权限；仅下游任务、执行尝试和运营任务均为 `result_unknown` 时人工触发只读 `product.detail` 对账，否则固定 409 `DOUYIN_RECOVERY_NOT_ALLOWED`。不会重新创建；确认同一 `outer_product_id` 已存在时收敛为成功，否则保持不可重试的待核对状态。别名路径为 `/:id/douyin/recover`。 |

生产调用前 Worker 会重复验证运营任务/草稿/审批/尝试/下游任务绑定、冻结请求与映射副本 Hash、商品/店铺/SKU 数、L3 开关、已授权单店、单租户白名单、active 灰度、Owner 与 Technical Lead 两名不同管理员审批，以及 provider/tenant/shop/write kill switch。`result_unknown` 禁止自动重建。平台成功后的刊登任务、publication 与 SKU 更新在同一数据库事务内完成，运营任务终态可由待交付 outbox/消费后对账重放。

L3 只代表上述 `save_as_platform_draft` 能力；不包含正式发布、上架、库存写入、自动业务重试、无审核执行或多店扩容。默认 L0 和所有真实能力关闭。旧直接创建、传统 publish、多目标/批量创建、刊登任务重试和批次重试均不得成为抖店旁路，拒绝时不产生本地写入或状态修改。

### P10 生产控制面

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/p10/status` | 返回环境、能力开关、五级 kill switch、白名单、灰度、首版范围和 `productionReady`；状态不等于发布审批。 |
| `PUT` | `/api/v1/p10/controls/kill-switches` | 带 `expectedRevision` 更新 provider/tenant/shop/read/write kill switch；缺失控制行默认全部阻断。 |
| `PUT` | `/api/v1/p10/controls/allowlist` | 维护单租户、单店白名单；`enabled=true` 在数据库层全局最多一条。 |
| `PUT` | `/api/v1/p10/gray` | 保存单店灰度与 `maxSku<=100`，修改范围会重置审批。 |
| `POST` | `/api/v1/p10/gray/approve` | 由两名不同全局管理员分别以 `owner` 和 `technical_lead` 职责审批同一 revision。岗位真实性由发布工单核验。 |
| `POST` | `/api/v1/p10/gray/activate` / `pause` / `stop` | 激活、暂停或停止灰度；所有操作带 revision 并写安全审计。 |

配置默认 L0。L3 启动必须同时满足真实 Provider/网络/凭据/草稿写/Worker 开关、`PRODUCT_PUBLISH_QUEUE_ENABLED=true`、`WORKER_REAPER_ENABLED=true`，且自动业务重试和库存 mutation 关闭。CI、真实凭据工单、备份/恢复/回滚、灰度与人工验收未完成前，不得将 API 可用描述为已上线。

抖店 SKU 绑定校准与手动兜底（Phase 9.1 / 9.2，`product_publications.id` 或 `product_publication_skus.id` 为路径参数）：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/product-publications/:id/douyin/sku-bindings` | 读取当前 `product_publication_skus` 绑定状态汇总（`bound` / `skipped` / `unmatched` / `ambiguous` / `failed` 计数与行明细）；含 `platformSkus` 平台候选、`inventorySyncReady` / `inventorySyncBlockReason`。 |
| `POST` | `/api/v1/product-publications/:id/douyin/sync-sku-bindings` | 调用官方 `product.detail`（`show_draft=true`）拉取抖店 SKU 列表并校准本地映射，回写 `external_sku_id`、`bindStatus`、`bindConfidence`、`bindMessage`、`lastSyncedAt`；更新 `product_publications.skuBindingSyncedAt` 与 `raw_data.platformSkus` 缓存。已绑定 SKU 跳过；多候选标记 `ambiguous` 不强行绑定。 |
| `POST` | `/api/v1/product-publication-skus/:id/douyin/bind-sku` | 人工绑定抖店 SKU。body：`platformSkuId`（必填）、`platformSkuName`、`bindReason`（如 `manual`）。校验 publication 归属 `douyin_shop`、平台商品 ID 存在、SKU ID 非空、不与其他本地规格冲突；覆盖旧绑定时记录操作日志。成功后 `bindStatus=bound`、`bindConfidence=100`、`bindMessage=手动绑定`。 |
| `POST` | `/api/v1/product-publication-skus/:id/douyin/unbind-sku` | 解除绑定。body：`reason`（如 `manual_unbind`）。清空 `external_sku_id`，`bindStatus=unmatched`、`bindMessage=已手动解除绑定`。 |

错误码：`DOUYIN_PRODUCT_DETAIL_FAILED`、`DOUYIN_PRODUCT_NOT_FOUND`、`DOUYIN_PRODUCT_DETAIL_PERMISSION_DENIED`、`DOUYIN_SKU_BINDING_SYNC_FAILED`、`DOUYIN_SKU_BINDING_UNMATCHED`、`DOUYIN_SKU_BINDING_AMBIGUOUS`、`DOUYIN_SKU_MANUAL_BIND_FAILED`、`DOUYIN_SKU_MANUAL_UNBIND_FAILED`、`DOUYIN_PLATFORM_SKU_ID_MISSING`、`DOUYIN_SKU_BINDING_CONFLICT`、`DOUYIN_SKU_BINDING_REQUIRED`。

操作日志：`douyin.sku.binding.manual_bind`、`douyin.sku.binding.manual_unbind`、`douyin.sku.binding.recheck`、`douyin.sku.binding.conflict`（不记录 token / secret）。

抖店库存同步（Phase 9，复用既有 inventory 模块，无新增割裂路径）：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/products/:id/publication-skus` | 商品详情库存 Tab 读取刊登 SKU 映射与 `inventorySyncCapability`（`douyin_shop` 为 `beta`）。 |
| `POST` | `/api/v1/product-publication-skus/:id/sync-inventory` | 单 SKU 库存同步；body：`stock`、`options`、`fromInventoryAlert`。要求 `product_publications.external_product_id` 与 `product_publication_skus.external_sku_id` 已绑定。 |
| `POST` | `/api/v1/products/:id/sync-inventory` | 单商品多 SKU 库存同步；body：`shopId`、`skuIds[]`、`options`。 |
| `GET` | `/api/v1/inventory` | 分仓可用库存中心；支持 `warehouseId`、`stockStatus`、`skuBindStatus`、`syncStatus`、`hasException`、分页和 cursor 等筛选。返回当前范围的在手、预占、在途、残次、可售、可用库存，以及全局兼容投影、仓库余额数和 `matched|unmigrated|mismatch` 对账状态。`stockStatus` 按当前仓库范围的可用库存计算；平台同步状态仍沿用兼容投影，不会因本查询自动写平台。 |
| `GET` | `/api/v1/inventory/alerts` | 库存预警按租户、授权店铺和平台过滤。`alertType=low_or_out` 为低库存与缺货并集。显式未授权或非法店铺返回 403。 |
| `GET` | `/api/v1/inventory/effects` | 订单库存扣减/回滚影响（扣减记录页数据源）。 |
| `GET` | `/api/v1/inventory/logs` | 本地库存变更流水。 |
| `GET` | `/api/v1/inventory-sync/tasks` | 库存同步任务列表。核对历史时按 `shopId` 与 `productSkuId` 分页，客户端逐页匹配返回的 `publicationSkuId`。 |
| `GET` | `/api/v1/inventory-sync/tasks/:id` | 任务详情。按当前租户及店铺权限重新读取，历史输入输出中的敏感字段脱敏。 |
| `POST` | `/api/v1/inventory-sync/tasks/:id/retry` | 仅认领可重试的失败任务，保留原批次。 |
| `POST` | `/api/v1/inventory-sync/batches/:id/retry-failed` | 仅处理原批次的失败任务。含未知结果时整组拒绝，可另选已明确失败的任务。 |
| `POST` | `/api/v1/inventory-sync/batches/retry-failed-tasks` | `taskIds` 最多 100 项，认领和移入新批次在同一事务中。 |
| `POST` | `/api/v1/inventory/stock-settings/batch-preview` | 按可操作范围返回 `matchedCount`、`batchMaxSize`、`scopeDigest` 与分页 `sampleSkus`，每页最多 100 个规格。 |
| `POST` | `/api/v1/inventory/stock-settings/batch-update` | 复查授权和筛选。固定 `productSkuIds` 必须全部匹配，动态条件在提交时重新计算。请求可附带上次预览的 `scopeDigest`。 |
| `POST` | `/api/v1/inventory-sync/batches` | 批量库存同步（默认低并发）。 |

预览按库存读取权限和可操作店铺筛选，提交还要求库存写权限。预览直接给出 `inventory_stock_settings_batch_max_size` 的生效值，普通操作员无需读取系统设置。合法整数范围 1 至 5000，缺省或无效值回退到 500，读取失败时停止。必须显式 `confirm`。仅在匹配数严格超过阈值时要求 `confirmLarge`。未指定规格、商品、平台、店铺、关键词、库存状态、预警类型或仅已刊登且包含正常规格时要求 `confirmAll`。

`scopeDigest` 为 64 位小写十六进制摘要。它绑定租户、操作者、可写店铺、筛选条件、生效阈值、完整规格范围、预警线和刊登关联信息，分页参数不参与。提交沿用相同筛选，规格 ID 和预警类型按集合比较。服务端独立校验权限、重算范围和确认条件。摘要失效时返回 HTTP 400，重新预览并确认。滚动升级期间新旧实例的摘要可能不同。写请求超时先查预警线及操作日志，不自动重发。详情见[库存中心](INVENTORY_CENTER_DESIGN.md#预警线和同步确认)。

兼容旧客户端省略摘要，此时没有跨请求变化校验。旧后端可能忽略新请求字段，须先更新全部后端实例，再发布 Admin。回滚先撤回新版 Admin，再回退后端。无需数据库迁移。

所有同步批次详情在授权后的同一快照核对成员和持久跳过数，不修复历史记录。列表保留持久计数。已取消任务计入失败桶但不可重试。任务输入、输出和批次跳过原因对凭据脱敏，保留核对前缀及业务标识。平台已受理而本地提交未确认时按结果未知处理。批次调度错误可同时包含核对提示、已提交批次标识和确认数量。调度未确认与平台结果未知须分开处理，禁止依据错误文本自动发起写请求。

创建或重试已提交后，部分调度失败仍可能返回错误。按返回的任务 ID 或批次 ID 刷新，核对执行、未领取、失败与跳过项。按规格逐项提交的入口若中途失败，还要按商品和店铺核对先前已提交项。`pending` 不保证消息已入队，已确认调度数也不能当作平台成功数。`errorMessage` 以 `INVENTORY_SYNC_RESULT_UNKNOWN` 开头的失败任务均须先核对。后缀 `not sent, previous result unresolved` 表示本次未发送，需查此前同刊登任务。两类均禁止重试。既有 HTTP 请求和状态枚举不变。详见[核对顺序](TASK_RELIABILITY_DESIGN.md#诊断与计数)。

抖店 Provider 调用官方 `sku.syncStock`（`incremental=false` 全量更新）；受 `inventory_sync_enabled` 开关控制（默认关闭）。缺失平台 SKU ID 或 `bindStatus=unmatched/failed` 返回 `DOUYIN_SKU_BINDING_REQUIRED`；`bindStatus=ambiguous` 返回 `DOUYIN_SKU_BINDING_AMBIGUOUS`；绑定冲突返回 `DOUYIN_SKU_BINDING_CONFLICT`；不猜测同步。库存同步前须全部 SKU 处于可同步绑定状态（bound / skipped 且已有 `external_sku_id`）。

### P9 Inventory Sync Backend API（Batch 5）

Batch 5 的 fixture/mock-only 后端 API 使用 `/api/v1/inventory-sync`，复用现有认证、租户上下文、RBAC、审计和签名 keyset cursor。所有写请求必须带 `Idempotency-Key`；JSON body 必须为受限 `application/json`，拒绝未知字段和多余 JSON 值。该 API 不接收凭证、不调用真实 Douyin、不读写真实平台库存，也不启动 worker/cron/queue。

| Method | Path | Permission | Purpose |
| --- | --- | --- | --- |
| `POST` | `/api/v1/inventory-sync/runs` | `inventory_sync.run` | Create a fixture-backed sync run |
| `GET` | `/api/v1/inventory-sync/runs` | `inventory_sync.read` | Signed keyset run history |
| `GET` | `/api/v1/inventory-sync/runs/:runId` | `inventory_sync.read` | Safe run detail/statistics/error summary |
| `POST` | `/api/v1/inventory-sync/runs/:runId/rerun` | `inventory_sync.rerun` | Guarded retry of a failed/cancelled retryable run |
| `GET` | `/api/v1/inventory-sync/runs/:runId/snapshots` | `inventory_snapshot.read` | Immutable snapshot list and result filter |
| `GET` | `/api/v1/inventory-sync/snapshots/:snapshotId` | `inventory_snapshot.read` | Immutable snapshot detail |
| `GET` | `/api/v1/inventory-sync/bindings` | `sku_binding.read` | Tenant-scoped binding list |
| `GET` | `/api/v1/inventory-sync/bindings/:bindingId` | `sku_binding.read` | Safe binding detail |
| `GET` | `/api/v1/inventory-sync/bindings/:bindingId/history` | `sku_binding.read` | Calibration/manual decision history |
| `GET` | `/api/v1/inventory-sync/snapshots/:snapshotId/calibrations` | `sku_binding.read` | Versioned calibration candidates |
| `POST` | `/api/v1/inventory-sync/snapshots/:snapshotId/recalibrate` | `sku_binding.manage` | Idempotent controlled new calibration version |
| `GET` | `/api/v1/inventory-sync/manual-binding-requests` | `sku_binding.read` | Pending/status manual request list |
| `GET` | `/api/v1/inventory-sync/manual-binding-requests/:requestId` | `sku_binding.read` | Request and immutable decisions |
| `POST` | `/api/v1/inventory-sync/manual-binding-requests/:requestId/confirm` | `sku_binding.resolve_manual` | Revision-checked manual confirmation |
| `POST` | `/api/v1/inventory-sync/manual-binding-requests/:requestId/reject` | `sku_binding.resolve_manual` | Revision-checked manual rejection |
| `GET` | `/api/v1/inventory-sync/runs/:runId/audit-events` | `inventory_sync.audit.read` | Allowlisted tenant-scoped audit timeline |

List endpoints return `{items, nextCursor, hasMore, limit}` and never expose offset/page totals. DTOs intentionally omit raw provider cursors, checkpoints, payloads, credential fields, and idempotency hashes.

通用刊登任务查询接口（抖店写入只能由运营任务中心创建）：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/product-publish/tasks` | 刊登任务列表 |
| `GET` | `/api/v1/product-publish/tasks/:id` | 任务详情（含 `platformPayload` 平台提交内容、`platformProductId` 抖店商品 ID、`retryable` 是否可重试） |
| `POST` | `/api/v1/product-publish/tasks/:id/retry` | 仅 development/test 可重试明确可重试的非抖店 failed 任务；staging/production 固定返回 `TRADITIONAL_PUBLISH_PRODUCTION_DISABLED` 且不修改旧任务，抖店固定返回 `DOUYIN_OPERATION_TASK_REQUIRED` 且不修改状态。 |

`product_platform_publish_configs.mapped_images` 在抖店 Phase 6 保存扩展结构：

```json
{
  "mainImages": [
    {
      "localImageId": "",
      "sourceUrl": "",
      "storageUrl": "",
      "storageKey": "",
      "platformImageId": "",
      "platformImageUrl": "",
      "imageType": "main",
      "uploadStatus": "pending|processing|uploaded|failed|skipped",
      "errorCode": "",
      "errorMessage": "",
      "uploadedAt": "",
      "processed": false
    }
  ],
  "detailImages": []
}
```

抖店 OAuth / Client / 类目 / 映射 / 图片错误码：`DOUYIN_APP_CONFIG_INCOMPLETE`、`DOUYIN_OAUTH_STATE_INVALID`、`DOUYIN_OAUTH_DENIED`、`DOUYIN_OAUTH_CODE_MISSING`、`DOUYIN_TOKEN_EXCHANGE_FAILED`、`DOUYIN_TOKEN_REFRESH_FAILED`、`DOUYIN_SHOP_INFO_FAILED`、`DOUYIN_AUTH_EXPIRED`、`DOUYIN_PERMISSION_DENIED`、`UNKNOWN_DOUYIN_AUTH_ERROR`、`DOUYIN_API_ERROR`、`DOUYIN_RATE_LIMITED`、`DOUYIN_REQUEST_TIMEOUT`、`DOUYIN_RESPONSE_PARSE_FAILED`、`UNKNOWN_DOUYIN_ERROR`、`DOUYIN_CATEGORY_SYNC_FAILED`、`DOUYIN_CATEGORY_EMPTY`、`DOUYIN_CATEGORY_NOT_SELECTED`、`DOUYIN_CATEGORY_NOT_LEAF`、`DOUYIN_CATEGORY_ATTR_SYNC_FAILED`、`DOUYIN_REQUIRED_ATTR_MISSING`、`DOUYIN_CATEGORY_CACHE_STALE`、`DOUYIN_CATEGORY_PERMISSION_DENIED`、`DOUYIN_TITLE_MISSING`、`DOUYIN_TITLE_TOO_LONG`、`DOUYIN_DESCRIPTION_MISSING`、`DOUYIN_DESCRIPTION_NEEDS_REVIEW`、`DOUYIN_MAIN_IMAGE_MISSING`、`DOUYIN_MAIN_IMAGE_NOT_UPLOADED`、`DOUYIN_MAIN_IMAGE_UPLOAD_FAILED`、`DOUYIN_DETAIL_IMAGE_UPLOAD_PARTIAL_FAILED`、`DOUYIN_IMAGE_NEED_UPLOAD`、`DOUYIN_IMAGE_UPLOAD_EXPIRED`、`DOUYIN_IMAGE_NEED_SYNC`、`DOUYIN_DETAIL_IMAGE_EMPTY`、`DOUYIN_DETAIL_IMAGE_NEED_SYNC`、`DOUYIN_ATTR_VALUE_INVALID`、`DOUYIN_SKU_MISSING`、`DOUYIN_SKU_PRICE_INVALID`、`DOUYIN_SKU_STOCK_UNCONFIRMED`、`DOUYIN_SKU_ATTR_INCOMPLETE`、`DOUYIN_PRICE_MISSING`、`DOUYIN_PRICE_INVALID`、`DOUYIN_PROFIT_TOO_LOW`、`DOUYIN_STOCK_UNCONFIRMED`、`DOUYIN_STOCK_INVALID`、`DOUYIN_COLLECT_NEEDS_REVIEW`、`IMAGE_URL_NOT_ACCESSIBLE`、`IMAGE_DOWNLOAD_FAILED`、`IMAGE_READ_FAILED`、`IMAGE_FORMAT_UNSUPPORTED`、`IMAGE_SIZE_TOO_LARGE`、`IMAGE_DIMENSION_INVALID`、`IMAGE_PROCESS_FAILED`、`STORAGE_UPLOAD_FAILED`、`DOUYIN_IMAGE_UPLOAD_FAILED`、`DOUYIN_STORE_NOT_AUTHORIZED`、`DOUYIN_CREATE_PRODUCT_FAILED`、`DOUYIN_PRODUCT_PAYLOAD_INVALID`。API 错误响应 `data.errorCode` 返回业务码；callback 失败通过 `reason` query 返回。所有响应均不得返回 App Secret、access token 或 refresh token 明文。

## 抖店可观测性 / Health & Metrics（Phase 10.4）

> **不** 提供 Prometheus `/metrics`。抖店生产监控复用进程健康、任务中心、操作日志与运营看板。真实平台行为按 [`DOUYIN_E2E_CHECKLIST.md`](DOUYIN_E2E_CHECKLIST.md) 人工验收，结论记录在 PR 或发布工单，不向仓库提交测试报告产物。

### 进程健康（含抖店相关队列）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/health` | 匿名；`data.status` 为 `up` / `degraded`；含 `checks.database`、`checks.redis`、`customerMessageSyncQueue` 与 `customerAutoReplyQueue`；自动回复队列块包含 ready/processing 长度、Redis 探活、消息同步 Worker、轮询调度器和自动回复消费者状态 |
| `GET` | `/api/v1/health` | 同上 |

`data` 中与抖店 Worker 相关的块（队列启用时）：

| 字段 | 说明 |
| --- | --- |
| `orderSyncQueue` | 订单同步 Redis 队列深度、Worker 并发、`redisAvailable` |
| `productPublishQueue` | 商品刊登（含抖店草稿创建）队列 |
| `inventorySyncQueue` | 库存同步（含 `sku.syncStock`）队列 |
| `workers` | 各 Worker 心跳；`degraded=true` 时整体 `status=degraded` |

### 抖店运行态、健康与指标（Phase 10.4，无 Prometheus）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/platform/douyin/runtime-status` | `normal` / `paused` / `emergency_disabled`、原因与时间 |
| `GET` | `/api/v1/platform/douyin/health` | 抖店聚合健康：`overallStatus`（`healthy` / `degraded` / `unhealthy` / `disabled`）、`config` / `auth` / `storage` / `tasks` / `api` 分区、`grayRelease`、`runtime`；快照写入 settings `health_snapshot` |
| `GET` | `/api/v1/platform/douyin/metrics-summary` | 滚动 24h 内存指标（API 成功率/耗时、Token 刷新、任务 stale、刊登/订单/库存/SKU 计数等）；**非** Prometheus `/metrics` |
| `GET` | `/api/v1/platform/douyin/release-gate` | 发布检查返回 `overallConclusion` 和 `items[]`（`key` / `label` / `status` / `message`）。当前凭证项固定为 `blocked`，不能据此断言凭证缺失。管理端将 `发布候选` 及兼容值 `Release Candidate` 显示为“尚未满足发布条件” |
| `POST` | `/api/v1/platform/douyin/run-health-check` | 执行健康聚合 + taskcenter 抖店告警 scan；返回与 `GET .../health` 相同结构并持久化快照 |
| `POST` | `/api/v1/platform/douyin/production-preflight` | 上线预检；`data.blockedByRealCredentials` 为 true 时表示无真实凭证 |
| `GET` | `/api/v1/platform/douyin/production-preflight/latest` | 最近一次预检 JSON |

### 任务中心（失败 / 告警 / 摘要）

列表和摘要的 `totalFailed`、`retryableCount`、`byType`、`byPlatform` 基于完整筛选，`ignoredCount` 和 `handledCount` 在隐藏标记前统计。普通分页的 `total` 含该筛选下全部可见标准状态。游标签名仍绑定租户、授权、筛选和排序。单次请求中以同一时间判断租约和过期重试。复杂筛选逐个读取有界窗口，详见 [任务可靠性](TASK_RELIABILITY_DESIGN.md#失败统计与分页)。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/task-center/summary` | 失败任务与告警计数摘要 |
| `GET` | `/api/v1/task-center/failures` | 失败任务列表；`taskType` 含 `ai_text`（批量 AI 文案子项）；深链 `detailUrl` → `/product/ai-text-batches/:id?itemId=` |
| `GET` | `/api/v1/task-center/failures/:taskType/:id` | 失败详情（脱敏 raw） |
| `GET` | `/api/v1/task-center/alerts` | 站内告警列表 |
| `POST` | `/api/v1/task-center/alerts/scan` | 扫描并生成告警（dedupe） |
| `POST` | `/api/v1/task-center/alerts/:id/notify` | 手动触发已配置的邮件、通用 Webhook、飞书群机器人或企业微信群机器人通知；请求体可指定 `channels`，发送结果写入通知审计记录 |
| `GET` | `/api/v1/task-center/failure-categories` | 含 `sub:douyin_*` 分类 |

### 操作日志与运营看板

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/operation-logs` | 查询 `action`（如 `douyin.auth.success`）；不返回 Secret/Token |
| `GET` | `/api/v1/dashboard/product-operations` | 运营总览 KPI、漏斗、异常（只读 DB 聚合，不调平台 OpenAPI；含 RBAC 店铺 scope） |
| `GET` | `/api/v1/dashboard/overview` | 模块化 overview + 10 张运营卡片 |
| `GET` | `/api/v1/dashboard/todos` | 统一待办流（P0/P1/P2 优先级） |
| `GET` | `/api/v1/dashboard/health` | 子系统健康 + 配置风险摘要 |

看板漏斗保留兼容键 `readiness_pass`、`readinessPassedCount` 和 `publishable`，含义为上述基础资料完整数，不是平台发布检查通过数。`readinessBlocked` 为基础资料问题数。草稿质量计数查询出错时，总览与待办返回 500，不能将不可用解释为零异常。健康摘要仍按子模块降级。

**看板指标完整性。** `GET /api/v1/dashboard/product-operations?view=summary` 仅返回 `summary` 和 `metricIssues`，省去近期记录和异常时间查询。省略 `view` 时保留完整响应。四个看板入口继续要求 `product.view`，仅限当前租户和授权店铺。显式指定未授权店铺或全零 UUID 返回 403。空授权范围不会回退到企业库存。

- 商品运营、模块总览、统一待办的 `metricIssues` 按 `summary` 的 JSON 字段名标记异常。空对象表示本次汇总没有报告异常。旧版后端缺少该对象时不能推断读取健康度。
- `unavailable` 表示查询或依赖不可用，`partial` 表示多店铺统计仅部分成功，`restricted` 表示没有可见店铺或没有该指标的读取权限。有标记时数值仅为兼容字段，禁止把它当作完整数量、健康状态或下游计算依据。仅在无标记且值为有效非负整数时显示零项。该状态不覆盖最近动态等抽样记录。
- 商品运营的 `todos`、`exceptions`、`funnel` 与统一待办的 `items` 在受影响时附加 `issue`。模块总览卡片及健康摘要的 `status` 使用相同异常值。缺失指标不会覆盖其它已返回的结果。草稿质量查询失败仍按原有错误契约处理。
- `customerSendFailedCount` 要求 `customer.view`，按当前租户及店铺范围统计存在未解决发送失败或发送权限异常的会话。同一会话只计一次，与 `/customer/conversations?sendFailed=1` 共用过滤条件。待办只跳转到会话列表，不会自动重发。

- 商品运营完整响应可带 `recentIssue`。近期记录有来源读取失败或样本未能完整读取时返回 `partial`，保留可核实的记录，不改变已经核实的指标。无授权店铺时返回 `restricted`。汇总响应不读取近期记录。旧版客户端可忽略该字段。
- 库存统计和预警分页共用同一范围。管理员不指定店铺时按本地 SKU 去重并使用本地阈值。指定店铺或受限账号按店铺和 SKU 去重，优先用该店预警线。同一 SKU 在两家可见店可计两次，单店多条刊登只计一次。平台、店铺、平台库存与最新同步失败必须落在同一刊登绑定。最新时间并列时存在失败就计入。缺货和低库存互斥，低于安全线单独分类。库存为当前状态，不套用任务时间筛选。
- 订单异常以创建时间和未处理、未忽略的来源记录计数。失败任务按 `normalizedStatus=failed` 且未处理、未忽略计数，平台、店铺与更新时间同步到下钻。订单异常列表先按来源分页，再关联当前页明细。严重度和标记视图单独计数，关键词按窗口核对实际显示字段。客服列表将页面 `start/end` 转为接口 `updatedStart/updatedEnd`。
- `GET /api/v1/inventory/alerts?alertType=low_or_out` 与低库存加缺货使用同一条件。受限账号以 `source=inventory_alert` 创建库存同步批次需传 `shopId` 或 `publicationSkuIds`，提供多个筛选时取交集。服务端最多读取 5001 条候选以识别超过 5000 的请求。全局预警线批量预览和更新排除在范围之外仍有刊登的 SKU。同步任务读取按店铺过滤，混合授权批次不会返回全批数据。
- 请求取消或总预算耗尽返回 504。可选来源超时独立降级。健康接口单独标记草稿模块异常。旧响应缺少 `metricIssues` 时，Admin 保留导航并将数量标为不可用。非法计数和非法状态会使该来源进入可重试状态。受限项不提供可执行入口。

### 首页经营日报、周报与运营待办

以下是 `/dashboard/product-operations` 的 Admin 页面参数，不增加后端 API。默认商品运营保留原筛选与刷新。`view=day|week|todos` 切换至其它视图，均只读，不定期重查或发送消息。

- **日报和周报**：`reportDate=YYYY-MM-DD` 指定自然日或所在的周一至周日；默认今天。时区取企业设置，无设置时使用浏览器时区。仅发送 `platform`、`shopId` 及该周期的 `start`、`end` 到 `GET /api/v1/finance/profit-analysis?mode=overview`，按下单时间（缺失时用创建时间）统计，商品来源和商品更新时间不参与。完整周期的结束时间为下一自然日或周起点前一微秒；未结束的周期截至加载或刷新时刻，上一期取相同当地星期与时刻。仅手动对比时再查上一期。单期最多 30000 单候选，超过上限缩小范围；跳至明细仍受 5000 单限制。
- **核算**：`overviewCurrency` 仅选择已返回的原币，切换不重查，不跨币种计算。校验 V6 版本、完整率、待核算收入、已核实利润率和六项费用守恒。差额仅比较同币种已核实金额；没有同币种凭据、缺失金额或不安全的差额显示空缺，不以 0 替代。经营数值不是会计利润，缺口类别不能相加。按缺口、亏损商品、潜力款、规格利润跳转时保留精确区间及店铺、平台、币种。
- **运营待办**：显示当前权限内的积压情况，不沿用报表或商品筛选。由 `GET /api/v1/dashboard/product-operations?view=summary` 读取订单异常、库存预警、商品资料、客服和任务；`GET /api/v1/purchase-orders?page=1&pageSize=1` 的 `followUp` 提供全范围待审批与待收满 7 天的采购单数（非逾期判断）；当日 `mode=overview` 提供各原币待核算订单数。各来源分别加载，失败不补零，可单独重试。同一问题可能出现在多个分类，不计算总数。`queueDomain` 按业务类型筛选，`queuePriority=urgent|follow|improve` 按待办优先级筛选，`queueZero=1` 显示已核实零项。这三个参数只在当前页面使用。异常项默认保留，点击重试仅重新加载该数据源。

### AI 商品运营工作台（Phase A3.3）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/v1/ai/operation-workbench/summary` | 待办统计卡片（文案/图片/发布检查/刊登异常/今日已处理） |
| `GET` | `/api/v1/ai/operation-workbench/todos` | 分页待办列表；支持 `type` / `priority` / `platform` / `shopId` / `keyword` / 时间 |
| `GET` | `/api/v1/ai/operation-workbench/todos/:id` | 单条待办详情 |
| `POST` | `/api/v1/ai/operation-workbench/todos/refresh` | 重新聚合待办（只读，不写库、不调平台 API） |

## Operations API retirement

The application-level backup management, restore validation, release recorder and disaster-recovery drill recorder APIs have been retired. Backup execution, retention, encryption, point-in-time recovery, monitoring and restore drills are owned by the cloud database and operations platform. Existing historical operation tables are not exposed and are not dropped automatically.

## P7 Performance / Capacity API Status

The reusable P7 runtime work remains in backend configuration, database tables, pagination guards and local rate-limit middleware, but it does **not** expose public management APIs. Historical dataset/load/soak/race harnesses and generated evidence were removed from the production-maintenance working tree; no current result may be described as production performance verification.

Planned ops routes remain design-only until implemented with RBAC, re-authentication for writes and audit logging:

| 方法 | 路径 | 状态 | 说明 |
| --- | --- | --- | --- |
| `GET` | `/api/v1/ops/performance/overview` | planned | 聚合 API / DB / Worker / Provider 性能概览。 |
| `GET` | `/api/v1/ops/performance/regressions` | planned | 性能回归记录。 |
| `GET` | `/api/v1/ops/capacity/overview` | planned | 数据规模、连接池、Worker 容量与扩容建议。 |
| `GET` | `/api/v1/ops/rate-limits` | planned | 限流策略只读展示，不暴露 Redis key 或明文 PII。 |
| `PUT` | `/api/v1/ops/rate-limits/:policyId` | planned | 高权限、重认证、审计后修改受控策略。 |
| `GET` | `/api/v1/ops/quotas` | planned | Tenant / Shop / User / System 配额模板。 |
| `POST` | `/api/v1/ops/profiling/cpu` | planned | 内部高权限 profiling，duration 有上限，不返回任意路径。 |

Current code-level P7 endpoints affected: product and order list APIs reject excessive deep offset via P7 pagination guard; HTTP requests can be locally rate-limited when `RATE_LIMIT_ENABLED=true`.

## 修改 API 时的同步要求

- 后端：handler、service、DTO、权限和错误处理一起检查。
- 前端：`admin/src/services`、`admin/src/types`、相关页面字段和状态映射一起检查。
- 文档：同步本文档、`docs/module-map.md` 和必要的 README 能力描述。
- 安全：涉及密钥、Token、密码、Cookie 时同步 `SECURITY.md`。
- 任务：耗时接口必须使用任务状态，不应在 HTTP 请求中长时间阻塞。
## P3.2 Douyin Webhook Routing Addendum

For `platform=douyin_shop` / `douyin`, the public webhook route resolves the verified payload to a concrete shop binding before persistence. Accepted events carry `tenantId`, `internalShopId`, `platformShopId`, `appId`, and `bindingId` into `webhook_events` and downstream order upsert. Duplicate detection is scoped by `platform + tenant_id + platform_shop_id + event_id`, so the same platform `event_id` from two shops does not collide.

Resolution failures are non-success ACKs and may use codes such as `DOUYIN_WEBHOOK_SHOP_NOT_RESOLVED`, `DOUYIN_WEBHOOK_SHOP_AMBIGUOUS`, `DOUYIN_WEBHOOK_BINDING_REVOKED`, `DOUYIN_WEBHOOK_AUTHORIZATION_EXPIRED`, `DOUYIN_WEBHOOK_APP_BINDING_MISMATCH`, and `DOUYIN_WEBHOOK_TENANT_MISMATCH`.
