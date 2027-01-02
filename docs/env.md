# 环境变量说明

空库首次启动必须填写 `ADMIN_BOOTSTRAP_EMAIL` 或 `ADMIN_BOOTSTRAP_PHONE`，并建议设置独立强密码。两项都填时必须属于同一账号。它们指定 Root 恢复身份，后端启动时保持管理员与启用状态，并对恢复变更作事务审计及安全版本更新。普通运行环境不会用 `.env` 新密码覆盖已有数据库密码；修改密码使用用户管理的重置与首次改密流程。自助注册默认关闭。管理员可创建账号，另可通过[注册策略](api.md#账号注册与找回密码)启用仅邀请或开放注册。

`.env.example` 是唯一部署模板。根目录 `.env` 由 Git 忽略。业务设置保存在数据库中，配置入口见下表。

## 使用方式

本地开发：

```bash
cp .env.example .env
```

Windows PowerShell：

```powershell
Copy-Item .env.example .env
```

Docker 完整部署也使用同一模板：

```bash
cp .env.example .env
# 空库先设置管理员身份与初始密码，再设置至少 32 字符的独立随机 COLLECTOR_SERVICE_TOKEN
docker compose -f docker-compose.full.yml up -d --build
```

环境由 `APP_ENV` 选择。进程环境变量优先于 `.env`，CI、容器平台和 Secret Store 可安全覆盖模板值；禁止创建 `.env.local`、`.env.test.local`、`.env.staging`、`.env.production` 等变体。

## 配置归属与升级

新安装只复制一次根目录模板。额外配置见[按需部署配置](#按需部署配置)。升级时保留已有 `.env`，不要覆盖密钥、数据库卷凭据或显式开关。部分队列、自动重试和 Worker 开关在后端代码中缺省为开启，必须保留模板中的显式 `false`。生产和预生产还需填写各自的会话、安全、存储、资源隔离及镜像配置。

本机使用默认 PostgreSQL 和 Redis 时无需填写 `DB_HOST`、`DB_PORT`、`REDIS_ADDR`。连接其他实例时直接在 `.env` 中添加对应项。`ADMIN_PUBLIC_URL`、`API_PUBLIC_URL` 在普通本地开发中可留空，预生产和生产须显式设置 HTTPS 地址。保留 `DB_DRIVER=postgres` 供预生产预检使用。

旧配置中的 `COLLECT_BATCH_RETRY_ON_BLOCKED`、`CACHE_SINGLEFLIGHT_ENABLED`、`RATE_LIMIT_LOCAL_FALLBACK`、`TASK_ALERT_SCAN_LOOKBACK_MINUTES` 已无消费方，可以删除。任务重复失败时间窗在「站点与告警」维护。旧的 `AUTH_PASSWORD_REQUIRE_CHANGE_ON_ADMIN_RESET` 也可删除。管理员重置密码后，用户始终需要在下次登录时修改密码。

| 需要调整的内容 | 维护入口 |
| --- | --- |
| 会话有效期、登录锁定、批量上限、任务并发与超时、重试、心跳与回收、文件大小、告警扫描超时与冷却、Webhook 限制与轮询、抖店库存读取和离线 OAuth 状态有效期 | 设置 → 系统设置 → 运行参数 |
| 站点、时区、系统告警恢复通知和任务告警扫描间隔 | 设置 → 系统设置 → 站点与告警 |
| 1688 节流与超时重试、淘宝天猫和拼多多策略 | 采集设置。1688 未设置的参数继承部署配置，保存其他来源不会写死这些值 |
| AI、平台、存储、邮件和通知的业务配置 | 各自后台设置页。敏感值加密保存、脱敏显示 |
| 数据库、Redis、服务地址、主密钥、会话安全、网络边界、部署身份和能力开关 | 部署环境、Secret Store 或根目录 `.env`。后台不能借调整数值开通能力 |

### 系统告警恢复通知

Root 在「设置 → 系统设置 → 站点与告警」选择「开启通知」「关闭通知」或沿用部署设置。默认继承后端启动时读取的 `ALERT_RECOVERY_ENABLED`，未配置时为开启。选择继承时页面显示当前实例的部署默认值。升级无需导入旧值。

保存后，从下一次系统告警恢复开始生效，无需重启。关闭只停止新增恢复通知，告警仍会正常触发、恢复，已入队的投递和重试保持原策略。设置读取失败时记录警告并跳过本次恢复通知。此项不改变 `ALERTING_ENABLED`、任务中心告警扫描或邮件、Webhook 等外部渠道。

### 运行参数

有安全设置访问权限的账号也可在「设置 → 安全设置 → 登录策略」维护下表前五项。两处共用同一组值，修改后需重启后端。安全设置中的「预留配置」仅保存空闲超时、强制 HTTPS 和运维回调密钥，当前版本未将三项接入运行逻辑。

有平台设置管理权限的 Root 在全局 `settings` 表中维护 `tenant_id=0`、`group_key=runtime_limits`。下表环境变量名转小写即为 `item_key`。在部署允许的范围内，后台保存的非空值优先，其次依次为进程环境、根目录 `.env` 和代码默认值。空白输入框显示本次启动读取的部署默认值。清空后保存即可恢复继承，显式填写相同数值会固定该值。启动不导入旧值，不需要迁移表或批量写库。

| 参数 | 兼容环境变量 | 代码默认 | 后台整数范围 | 生效时间 |
| --- | --- | ---: | ---: | --- |
| 访问令牌有效期（分钟） | `AUTH_ACCESS_TOKEN_TTL_MINUTES` | 15 | 1–1440，最多为部署值 | 重启后端 |
| 安全会话刷新令牌有效期（天） | `AUTH_REFRESH_TOKEN_TTL_DAYS` | 7 | 1–30，最多为部署值 | 重启后端 |
| 连续失败次数上限 | `AUTH_LOGIN_MAX_ATTEMPTS` | 5 | 2–10，最多为部署值 | 重启后端 |
| 失败计数重置间隔（分钟） | `AUTH_LOGIN_WINDOW_MINUTES` | 15 | 1–1440，至少为部署值 | 重启后端 |
| 账号锁定时长（分钟） | `AUTH_ACCOUNT_LOCK_MINUTES` | 30 | 1–1440，至少为部署值 | 重启后端 |
| 采集链接数 | `COLLECT_BATCH_MAX_URLS` | 50 | 1–500 | 下次请求 |
| 刊登商品数 | `PUBLISH_BATCH_MAX_PRODUCTS` | 100 | 1–500 | 下次请求 |
| 刊登目标数 | `PUBLISH_BATCH_MAX_TARGETS` | 20 | 1–100 | 下次请求 |
| 刊登任务总数 | `PUBLISH_BATCH_MAX_TASKS` | 300 | 1–1000 | 下次请求 |
| 采集并发 | `COLLECT_WORKER_CONCURRENCY` | 2 | 1–32 | 重启后端 |
| 图片并发 | `IMAGE_WORKER_CONCURRENCY` | 2 | 1–32 | 重启后端 |
| 订单同步并发 | `ORDER_SYNC_WORKER_CONCURRENCY` | 1 | 1–32 | 重启后端 |
| 客服消息同步并发 | `CUSTOMER_MESSAGE_SYNC_WORKER_CONCURRENCY` | 1 | 1–32 | 重启后端 |
| 客服自动回复并发 | `CUSTOMER_AUTO_REPLY_WORKER_CONCURRENCY` | 1 | 1–8 | 重启后端 |
| 商品刊登并发 | `PRODUCT_PUBLISH_WORKER_CONCURRENCY` | 1 | 1–32 | 重启后端 |
| 库存同步并发 | `INVENTORY_SYNC_WORKER_CONCURRENCY` | 1 | 1–32 | 重启后端 |
| 采集请求超时（秒） | `COLLECTOR_TIMEOUT_SECONDS` | 120 | 1–300 | 重启后端 |
| 采集任务租约（秒） | `COLLECT_TASK_TIMEOUT_SECONDS` | 600 | 60–7200 | 重启后端 |
| 图片超时（秒） | `IMAGE_TASK_TIMEOUT_SECONDS` | 120 | 1–3600 | 重启后端 |
| 订单同步超时（秒） | `ORDER_SYNC_TASK_TIMEOUT_SECONDS` | 120 | 1–3600 | 重启后端 |
| 客服消息同步超时（秒） | `CUSTOMER_MESSAGE_SYNC_TASK_TIMEOUT_SECONDS` | 120 | 1–3600 | 重启后端 |
| 刊登超时（秒） | `PRODUCT_PUBLISH_TASK_TIMEOUT_SECONDS` | 180 | 1–3600 | 重启后端 |
| 库存同步超时（秒） | `INVENTORY_SYNC_TASK_TIMEOUT_SECONDS` | 120 | 1–3600 | 重启后端 |
| 采集重试次数 | `COLLECT_MAX_RETRIES` | 3 | 1–10 | 重启后端 |
| 采集初始间隔（秒） | `COLLECT_RETRY_BASE_DELAY_SECONDS` | 30 | 1–3600 | 重启后端 |
| 采集最大间隔（秒） | `COLLECT_RETRY_MAX_DELAY_SECONDS` | 600 | 1–86400 | 重启后端 |
| 图片重试次数 | `IMAGE_MAX_RETRIES` | 2 | 1–10 | 重启后端 |
| 图片初始间隔（秒） | `IMAGE_RETRY_BASE_DELAY_SECONDS` | 30 | 1–3600 | 重启后端 |
| 图片最大间隔（秒） | `IMAGE_RETRY_MAX_DELAY_SECONDS` | 300 | 1–86400 | 重启后端 |
| 心跳间隔（秒） | `WORKER_HEARTBEAT_INTERVAL_SECONDS` | 10 | 1–300 | 重启后端 |
| 失联判定时长（秒） | `WORKER_STALE_AFTER_SECONDS` | 30 | 10–3600 | 重启后端 |
| 回收检查间隔（秒） | `WORKER_REAPER_INTERVAL_SECONDS` | 15 | 5–3600 | 重启后端 |
| 旧任务回收超时（秒） | `WORKER_LEGACY_RUNNING_TIMEOUT_SECONDS` | 1800 | 300–86400 | 重启后端 |
| 任务告警扫描超时（秒） | `TASK_ALERT_SCAN_LOCK_TTL_SECONDS` | 120 | 10–3600 | 重启后端 |
| Webhook 请求体上限（KiB） | `WEBHOOK_MAX_BODY_KB` | 512 | 1–4096 | 重启后端 |
| 单文件上限（MB） | `UPLOAD_MAX_MB` | 10 | 1–100 | 重启后端 |
| 告警默认冷却（秒） | `ALERT_DEFAULT_COOLDOWN_SECONDS` | 300 | 1–86400 | 重启后端 |
| Webhook轮询间隔（秒） | `WEBHOOK_WORKER_INTERVAL_SECONDS` | 3 | 1–300 | 重启后端 |
| 抖店请求超时（秒） | `PLATFORM_PROVIDER_REQUEST_TIMEOUT_SECONDS` | 30 | 1–120 | 重启后端 |
| 连接与 TLS 超时（秒） | `PLATFORM_PROVIDER_CONNECT_TIMEOUT_SECONDS` | 5 | 1–120 | 重启后端 |
| 响应头超时（秒） | `PLATFORM_PROVIDER_RESPONSE_HEADER_TIMEOUT_SECONDS` | 15 | 1–120 | 重启后端 |
| 响应大小上限（字节） | `PLATFORM_PROVIDER_MAX_RESPONSE_BYTES` | 2097152 | 65536–10485760 | 重启后端 |
| 每台主机连接数上限 | `PLATFORM_PROVIDER_CONCURRENCY` | 2 | 1–10 | 重启后端 |
| 每页刊登商品数 | `PLATFORM_SKU_PAGE_SIZE` | 50 | 1–100 | 重启后端 |
| 单次读取页数上限 | `PLATFORM_PAGINATION_LIMIT` | 100 | 1–100 | 重启后端 |
| 离线 OAuth 状态有效期（秒） | `PLATFORM_OAUTH_STATE_TTL_SECONDS` | 600 | 60–1800 | 重启后端 |

- 会话和登录锁定只允许收紧部署策略。访问令牌时长用于新签发的令牌，刷新令牌用于安全会话。安全会话登录和强制改密使用失败计数与锁定保护。两次失败间隔超过重置间隔时重新计数，达到上限后锁定。旧版登录流程不执行安全会话登录锁定。重启不会改写已签发令牌的过期时间或现有锁定的截止时间。
- 部署收紧后超出范围的已保存值保留在库中，该实例继承部署值。页面提示当前值，可清空或调整。部署再次放宽后仍在范围内的已保存值会恢复生效。若部署策略与后台允许范围没有交集，该项隐藏。各实例应保持部署策略一致。
- 抖店请求、连接与分页参数只影响手动库存读取。`PLATFORM_SKU_PAGE_SIZE` 对本地刊登商品分页，每件商品可对应多个 SKU。单次读取仍限 100 个 SKU。离线 OAuth 只用于开发和测试，修改有效期仅影响重启后新建的状态。以上参数都无法授权平台访问或改变 L0 等级。旧部署中的连接和响应头超时可继续继承，后台新增覆盖限于 120 秒内。
- 批量限制从下次采集提交、刊登检查或创建开始读取。已打开的页面可刷新以更新提示。读取失败时停止创建。租户上限继续生效，淘宝天猫在继承时沿用独立上限，有全局覆盖时取更小值。刊登同时限制商品数、目标数与两者乘积。
- 其他参数在服务初始化前读取。页面的当前值属于响应请求的后端实例，多副本需逐个重启。修改部署环境变量需要重新加载进程环境，Compose 应重建对应容器。保存不会更改已有任务快照，不会启动队列或开放真实平台访问。
- 失联判定时长必须大于心跳间隔。多实例调整时，先确认新旧实例的心跳间隔都小于失联判定时长。回收检查间隔决定检查频率，旧任务超时用于缺少租约的历史任务及库存待处理任务。现有队列、心跳与回收开关保持独立。
- 任务告警扫描超时限制单次扫描时长。扫描间隔仍在「站点与告警」设置。Webhook 上限同时约束 HTTP 读取和服务层校验，不能改变验签和时间戳策略。
- 每组重试的初始间隔不得超过最大间隔。修改环境中的其中一个默认值时，先确认能和已保存的另一个值配合。冲突的覆盖会阻止启动，恢复原部署默认值后可在后台调整。采集租约实际至少为采集服务请求超时加 60 秒。上传还受反向代理请求体限制。

### 可选部署参数索引

下列项按需在部署环境中设置。保留兼容名称便于排查旧部署。隔离测试、压测和诊断参数见[测试资源](#测试资源)。

| 用途 | 可选变量 |
| --- | --- |
| 启动与日志 | `APP_NAME`、`APP_VERSION`、`GIN_MODE`、`TRADEMIND_REPO_ROOT`、`LOG_LEVEL`、`LOG_FORMAT`、`LOG_INCLUDE_SOURCE`、`LOG_MAX_FIELD_LENGTH`、`DB_SLOW_QUERY_THRESHOLD_MS`、`DB_TRACE_ENABLED` |
| 会话与登录 | `AUTH_COOKIE_SAME_SITE`、`AUTH_LOGIN_IP_RATE_LIMIT`、`AUTH_REFRESH_RATE_LIMIT`、`AUTH_PASSWORD_MIN_LENGTH` |
| 轮换密钥 | `JWT_ACTIVE_KEY_ID`、`JWT_ACTIVE_SECRET`、`JWT_PREVIOUS_KEY_ID`、`JWT_PREVIOUS_SECRET`、`JWT_ROTATION_GRACE_MINUTES`、`APP_MASTER_ACTIVE_KEY_ID`、`APP_MASTER_ACTIVE_KEY`、`APP_MASTER_PREVIOUS_KEYS` |
| 开发与演示租户 | `ENABLE_DEV_DEFAULT_TENANT`、`DEV_DEFAULT_TENANT_ID`、`ENABLE_DEMO_DEFAULT_TENANT`、`DEMO_DEFAULT_TENANT_ID` |
| 跨域和限流 | `CORS_ALLOWED_METHODS`、`CORS_ALLOWED_HEADERS`、`CORS_EXPOSED_HEADERS`、`CORS_MAX_AGE`、`RATE_LIMIT_REDIS_PREFIX` |
| 文件边界 | `UPLOAD_MAX_FILES`、`UPLOAD_MAX_IMAGE_PIXELS`、`UPLOAD_MAX_IMAGE_WIDTH`、`UPLOAD_MAX_IMAGE_HEIGHT`、`UPLOAD_MAX_ANIMATION_FRAMES`、`PRIVATE_DOWNLOAD_URL_TTL_SECONDS`、`EXPORT_DOWNLOAD_URL_TTL_SECONDS`、`SENSITIVE_DOWNLOAD_URL_TTL_SECONDS` |
| 队列名称 | `IMAGE_QUEUE_NAME`、`PRODUCT_PUBLISH_QUEUE_NAME`、`INVENTORY_SYNC_QUEUE_NAME` |
| 资源预算 | `WORKER_CONCURRENCY_DEFAULT`、`WORKER_QUEUE_CAPACITY`、`WORKER_MAX_INFLIGHT`、`WORKER_PREFETCH`、`WORKER_SHUTDOWN_TIMEOUT_SECONDS` |
| 采集器进程 | `COLLECTOR_PROFILE_DIR`、`COLLECTOR_SNAPSHOT_DIR`、`COLLECTOR_BATCH_1688_CONCURRENCY`、`COLLECTOR_PDD_AUTH_CHECK_URL`、`COLLECTOR_DEBUG_AUTH` |
| 拼多多登录态检测 | `COLLECTOR_PDD_AUTH_GOODS_TEST_URL` 是采集器检查登录态时使用的备用商品页地址，优先使用有效的 `COLLECTOR_PDD_AUTH_CHECK_URL`、当前商品链接和后台配置的检测地址 |

## 按需部署配置

只添加适用于当前环境的项目。开发环境沿用本机地址和默认会话策略。未显式设置时，本机开发使用 `legacy_local_storage`，预生产和生产使用 `secure_session`。切换会话模式和 Secure Cookie 需要在部署端配置。生产和预生产需配置 HTTPS 地址、会话、跨域、对象存储和四个开发开关。镜像选择见[Docker 部署说明](docker-deployment.md)，独立预生产还需设置[隔离与恢复参数](#独立预生产)。

```env
# 本机连接其他数据库或 Redis 时，按需改写下列默认地址和端口
DB_HOST=127.0.0.1
DB_PORT=5432
REDIS_ADDR=127.0.0.1:6379
REDIS_DB=0

# 生产 Compose 必填。已有卷沿用原凭据，完整本地 Compose 默认复用 DB_*。
POSTGRES_DB=
POSTGRES_USER=
POSTGRES_PASSWORD=

# 生产和预生产。填写各自的 HTTPS 地址和 Cookie 域，跨域来源填写管理端地址。
ADMIN_PUBLIC_URL=
API_PUBLIC_URL=
AUTH_SESSION_MODE=secure_session
AUTH_SECURE_COOKIE=true
AUTH_COOKIE_DOMAIN=
STORAGE_PROVIDER=s3
CORS_ALLOWED_ORIGINS=
CORS_ALLOW_CREDENTIALS=true
ENABLE_SWAGGER=false
ENABLE_DEV_ROUTES=false
ENABLE_DEMO_SEED=false
ENABLE_DEBUG_ENDPOINTS=false
```

正式部署还需填写 `PAGINATION_CURSOR_SIGNING_KEY`、`APP_MASTER_KEY`、`JWT_SECRET`、`ADMIN_BOOTSTRAP_PASSWORD`、`REDIS_PASSWORD` 和 `COLLECTOR_SERVICE_TOKEN`。生产 Compose 另需 `POSTGRES_DB`、`POSTGRES_USER`、`POSTGRES_PASSWORD` 及三个不可变镜像引用。已有卷的凭据不会被初始化变量更新。只设置 `APP_ENV` 无法满足生产启动校验。

本机内置开发 Redis 默认无密码。仅在服务端已开启认证时填写 `REDIS_PASSWORD`。使用已有数据库时先核对实际地址和账号，不能根据模板替换本机凭据。进程环境、容器初始化参数和已有数据卷中的真实账号可能不同。

## 安全规则

- 不提交 `.env`。
- 生产环境必须替换 `JWT_SECRET`、`APP_MASTER_KEY`、`ADMIN_BOOTSTRAP_PASSWORD`、数据库密码。
- AI API Key、平台 Secret、Access Token、Refresh Token、Webhook Secret 不应写入环境模板，优先通过后台 settings 加密保存。
- 日志不得输出完整密钥、Token、Cookie 或密码。

## 后端基础配置

| 变量 | 示例 / 默认 | 服务 | 敏感 | 说明 |
| --- | --- | --- | --- | --- |
| `APP_ENV` | `development` | backend | 否 | 主运行环境使用 `development` / `test` / `staging` / `production`；既有 `demo` / `performance` 仅用于受控演示和隔离压测。 |
| `APP_HTTP_ADDR` | `:8080` | backend | 否 | Go API 监听地址。 |
| `APP_MASTER_KEY` | 空 / 64 位 hex | backend | 是 | AES-GCM 主密钥，用于 settings 敏感配置加密。 |
| `ADMIN_BOOTSTRAP_EMAIL` | 空 / `admin@example.com` | backend | 否 | 初始管理员邮箱。 |
| `ADMIN_BOOTSTRAP_PHONE` | 空 | backend | 否 | 初始管理员手机号。 |
| `ADMIN_BOOTSTRAP_PASSWORD` | 空 / 示例密码 | backend | 是 | 初始管理员密码，生产必须强密码。 |
| `MCP_EMERGENCY_STOP` | `false` | backend | 否 | 全局停止 MCP 请求、签发与审批；重启生效，不删除任何数据。 |
| `MCP_ALLOW_TASK_DISPATCH` | `false` | backend | 否 | 允许管理员显式授权人工确认后的采集与 AI 任务，不启动任何 Worker 或配置真实凭据。 |
| `JWT_SECRET` | `change-me-in-production` | backend | 是 | JWT 签名密钥。生产使用至少 32 字符的独立随机值。 |
| `PAGINATION_CURSOR_SIGNING_KEY` | 空 | backend | 是 | 分页游标签名密钥。开发可空，生产启动时必须非空。 |
| `JWT_EXPIRE_HOURS` | `168` | backend | 否 | 兼容旧版登录。仅在访问令牌分钟数非正且使用旧版登录时回退到此项。 |
| `UPLOAD_MAX_MB` | `10` | backend | 否 | 单文件上传大小上限。 |

## 可观测性与 OTLP

| 变量 | 示例 / 默认 | 服务 | 敏感 | 说明 |
| --- | --- | --- | --- | --- |
| `OBSERVABILITY_ENABLED` | `true` | backend | 否 | 是否启用日志、指标、追踪等可观测性基础能力。 |
| `OBSERVABILITY_MODE` | `local` / `hybrid` | backend | 否 | 本地、Prometheus、OTel 或混合模式。 |
| `OBSERVABILITY_ENVIRONMENT` | `development` | backend | 否 | 低基数环境标签。 |
| `METRICS_ENABLED` | `true` | backend | 否 | 是否注册并暴露 Prometheus 指标。生产环境必须开启。 |
| `METRICS_PATH` | `/internal/metrics` | backend | 否 | 内部指标路径；部署层必须使用精确路径匹配，禁止经通用 API 代理公开。 |
| `METRICS_INTERNAL_ONLY` | `true` | backend | 否 | 是否启用应用层 CIDR 访问控制；生产环境必须为 `true`。 |
| `HTTP_TRUSTED_PROXY_CIDRS` | `127.0.0.1/32,::1/128` | backend | 否 | Gin 可信反向代理 CIDR。只配置实际代理地址；staging/production 拒绝无效 CIDR 与 `0.0.0.0/0`、`::/0`。 |
| `METRICS_ALLOWLIST_CIDRS` | `127.0.0.1/32,::1/128` | backend | 否 | 允许抓取指标的客户端 CIDR，需与 Nginx `location = /internal/metrics` 的 allowlist 一致。 |
| `TRACING_ENABLED` | `false` | backend | 否 | 是否启用 tracing。真实 OTLP backend 未配置时保持 `false` 或本地 Mock 验证。 |
| `OTEL_SERVICE_NAME` | `trademind-api` | backend | 否 | OTLP resource `service.name`。 |
| `OTEL_SERVICE_VERSION` | 空 | backend | 否 | OTLP resource `service.version`。 |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | 空 | backend | 否 | OTLP/HTTP endpoint；代码会规范化为 `/v1/traces`。为空表示真实 telemetry backend 验证 Deferred。 |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `http/json` | backend | 否 | P5-V 使用标准 OTLP/HTTP JSON。 |
| `OTEL_EXPORTER_OTLP_HEADERS` | 空 | backend | 是 | 可选 header 列表，格式 `k=v,k2=v2`；不得提交真实 Token，日志不得输出。 |
| `OTEL_EXPORTER_OTLP_INSECURE` | `true` / `false` | backend | 否 | 本地 Mock Collector 可为 `true`；生产建议 `false`。 |
| `OTEL_TRACE_SAMPLE_RATIO` | `0` / `0.1` | backend | 否 | 采样比例，生产上限由配置校验限制。 |
| `OTEL_EXPORT_TIMEOUT_SECONDS` | `10` | backend | 否 | 单次导出超时，代码限制最大 30 秒。 |
| `OTEL_EXPORT_QUEUE_SIZE` | `1024` | backend | 否 | OTel batcher 有界队列大小。 |
| `OTEL_EXPORT_BATCH_SIZE` | `128` | backend | 否 | 单批导出数量，不得超过队列大小。 |
| `OTEL_EXPORT_RETRY_MAX` | `2` | backend | 否 | 429/5xx 受控重试次数，上限 5。 |
| `ALERTING_ENABLED` | `true` | backend | 否 | 是否启用内部告警规则评估与投递重试；生产环境必须为 `true`。 |
| `ALERT_DEFAULT_COOLDOWN_SECONDS` | `300` | backend | 否 | 同一告警指纹的默认冷却时间。 |
| `ALERT_RECOVERY_ENABLED` | `true` | backend | 否 | [系统告警恢复通知](#系统告警恢复通知)的部署默认值。后台显式选择优先。 |

## Webhook 入站（公开 HTTP）

| 变量 | 示例 / 默认 | 服务 | 敏感 | 说明 |
| --- | --- | --- | --- | --- |
| `WEBHOOK_MAX_BODY_KB` | `512` | backend | 否 | `POST /api/v1/webhooks/:platform/:eventType` 请求体上限（KiB），可在[运行参数](#运行参数)调整。 |
| `WEBHOOK_MAX_CLOCK_SKEW_SECONDS` | `300` | backend | 否 | 允许的时间戳时钟偏差；超时或远未来时间戳返回 `WEBHOOK_TIMESTAMP_EXPIRED`。 |
| `WEBHOOK_WORKER_INTERVAL_SECONDS` | `3` | backend | 否 | DB 轮询 `webhook_events.status=queued` 的间隔秒数。 |

## 数据库

| 变量 | 示例 / 默认 | 服务 | 敏感 | 说明 |
| --- | --- | --- | --- | --- |
| `DB_DRIVER` | `postgres` | backend | 否 | 默认 PostgreSQL；仅遗留库或明确要求时用 MySQL。 |
| `DB_HOST` | `127.0.0.1` / `postgres` | backend | 否 | 数据库地址。 |
| `DB_PORT` | `5432` | backend | 否 | PostgreSQL 默认 5432。 |
| `DB_USER` | `trademind` | backend | 否 | 数据库用户。 |
| `DB_PASSWORD` | 仅限隔离开发库的示例值 | backend | 是 | 数据库密码；真实值只写入 `.env` 或 Secret Store。 |
| `DB_NAME` | `trademind` | backend | 否 | 数据库名。 |
| `DB_TIMEZONE` | `UTC` | backend | 否 | 数据库时区。 |
| `MIGRATION_RUN_ON_STARTUP` | `true` | backend | 否 | 启动始终执行[数据库迁移](MIGRATION_LOCK_DESIGN.md)。本地 PostgreSQL 设为 `false` 仅跳过加锁。`staging` 和 `production` 始终加锁。 |
| `MIGRATION_LOCK_TIMEOUT_SECONDS` | `120` | backend | 否 | PostgreSQL 分配固定会话并等待迁移锁的预算。 |
| `DB_MAX_OPEN_CONNECTIONS` | `100` | backend | 否 | P7 数据库连接池最大打开连接数；生产非法配置 fail-fast。 |
| `DB_MAX_IDLE_CONNECTIONS` | `10` | backend | 否 | P7 数据库连接池最大空闲连接数。 |
| `DB_CONN_MAX_LIFETIME_SECONDS` | `3600` | backend | 否 | P7 单连接最大生命周期。 |
| `DB_CONN_MAX_IDLE_TIME_SECONDS` | `900` | backend | 否 | P7 空闲连接最长保留时间。 |
| `DB_QUERY_TIMEOUT_MS` | `5000` | backend | 否 | P7 查询超时预算；逐步接入仓储查询。 |
| `DB_TRANSACTION_TIMEOUT_MS` | `10000` | backend | 否 | P7 事务超时预算；必须大于等于查询超时。 |
| `POSTGRES_DB` | `trademind` | docker postgres | 否 | 完整 Compose 缺省沿用 `DB_NAME`。 |
| `POSTGRES_USER` | `trademind` | docker postgres | 否 | 完整 Compose 缺省沿用 `DB_USER`。 |
| `POSTGRES_PASSWORD` | 示例密码 | docker postgres | 是 | 完整 Compose 缺省沿用 `DB_PASSWORD`。生产 Compose 要求显式提供全部三项 `POSTGRES_*`。 |

## Redis

使用 Redis 7，与 Compose 和 CI 保持一致，也适用于 `TEST_REDIS_URL` 指向的隔离实例。OAuth 状态消费使用 `GETDEL`。`staging` 和 `production` 要求 Redis 连接成功才会继续启动，运行期间 Redis 异常会使 `/health/ready` 返回 503。

| 变量 | 示例 / 默认 | 服务 | 敏感 | 说明 |
| --- | --- | --- | --- | --- |
| `REDIS_ADDR` | `127.0.0.1:6379` / `redis:6379` | backend | 否 | Redis 地址。 |
| `REDIS_PASSWORD` | 空 | backend | 是 | Redis 密码。 |
| `REDIS_DB` | `0` | backend | 否 | Redis DB 编号。 |

## Collector

| 变量 | 示例 / 默认 | 服务 | 敏感 | 说明 |
| --- | --- | --- | --- | --- |
| `COLLECTOR_BASE_URL` | `http://127.0.0.1:3100` | backend | 否 | Go API 调用 Collector 的基础地址。 |
| `COLLECTOR_TIMEOUT_SECONDS` | `120` | backend | 否 | 后端调用 Collector 超时；普通采集任务上限 300 秒，淘宝/天猫可按 `gotoTimeoutMs + 90s` 放宽，但不超过该上限。 |
| `COLLECTOR_SERVICE_TOKEN` | 空 | backend / collector | 是 | 后端与 Collector 共用的内部 Bearer Token。Collector 除 `/health` 外的接口均要求该 Token；production 必须使用至少 32 字符的独立随机值，完整 Compose 启动时必须显式提供。 |
| `COLLECTOR_HTTP_ADDR` | `:3100` / `:3001` | collector | 否 | Collector 监听地址。 |
| `COLLECTOR_MAX_REQUEST_BODY_BYTES` | `1048576` | collector | 否 | Collector JSON 请求体上限，允许 1 KiB 至 16 MiB；非法配置回退为 1 MiB。 |
| `COLLECTOR_REQUEST_TIMEOUT_MS` | `15000` | collector | 否 | HTTP 请求接收超时，允许 1-120 秒；不限制 Playwright 页面采集执行时长。 |
| `COLLECTOR_HEADERS_TIMEOUT_MS` | `10000` | collector | 否 | HTTP 请求头接收超时，允许 1-60 秒。 |
| `COLLECTOR_GOTO_TIMEOUT_MS` | `45000` | collector | 否 | Playwright 页面打开超时。 |
| `COLLECTOR_HEADLESS` | `1` | collector | 否 | 是否无头浏览器运行；本地打开登录浏览器时可设为 `0`。 |
| `COLLECTOR_BROWSER_PROFILE_DIR` / `BROWSER_PROFILE_ROOT` | `data/browser-profiles`（相对 collector 包根目录） | collector | 否 | 1688 持久化 Profile 根目录（1688 使用子目录 `1688`）。相对覆盖值均按 collector 包根目录解析；Docker 通常设为 `/workspace/data/browser-profiles`。 |
| `COLLECTOR_STORAGE_STATE_DIR` | `data/storage-states` | collector | 否 | Playwright storageState 导出目录（预留）。 |
| `COLLECTOR_1688_AUTH_CHECK_URL` | 按需设置 | collector | 否 | 登录态检测时用于探测的商品详情 URL。 |
| `COLLECTOR_USER_AGENT` | 按需设置 | collector | 否 | 可选 UA 覆盖。 |

本地 `pnpm dev` 会从根 `.env`（不存在时从 `backend/.env`）读取 Collector 配置；进程环境变量优先。若 `COLLECTOR_SERVICE_TOKEN` 为空，开发启动器只为当前 backend/collector 会话生成随机 Token，不会写回配置文件；单独启动两个服务时必须显式提供相同 Token。

## 队列与任务

| 变量前缀 | 示例变量 | 服务 | 说明 |
| --- | --- | --- | --- |
| `COLLECT_*` | `COLLECT_QUEUE_ENABLED`、`COLLECT_WORKER_CONCURRENCY`、`COLLECT_QUEUE_NAME`、`COLLECT_BATCH_MAX_URLS`、`COLLECT_BATCH_CONCURRENCY_1688`、`COLLECT_BATCH_DELAY_MIN_MS_1688`、`COLLECT_BATCH_DELAY_MAX_MS_1688`、`COLLECT_BATCH_RETRY_ON_TIMEOUT`、`COLLECT_BATCH_MAX_RETRIES_1688` | backend | 采集任务队列、批量 URL 限制、来源派发与重试。settings **`collector`** 分组可覆盖 1688 批量项。来源并发与最小派发间隔同时约束单条和批次，批次随机延时仍单独保留。见 [派发与异常恢复](provider.md#采集派发与异常恢复)。 |
| `IMAGE_*` | `IMAGE_QUEUE_ENABLED`、`IMAGE_TASK_TIMEOUT_SECONDS` | backend | 图片任务队列与单次任务 Provider 调用超时。 |
| `TRANSLATE_FONT_PATH` | — | backend | 可选。图片文字翻译程序绘制所用字体（TTF/TTC）；未设置时自动查找 Noto CJK / 微软雅黑 / 内置英文字体。Docker 镜像默认安装 `fonts-noto-cjk`。 |
| `ORDER_SYNC_*` | `ORDER_SYNC_QUEUE_ENABLED`、`ORDER_SYNC_QUEUE_NAME` | backend | 平台订单同步任务。 |
| `CUSTOMER_MESSAGE_SYNC_*` | `CUSTOMER_MESSAGE_SYNC_QUEUE_NAME`、`CUSTOMER_MESSAGE_SYNC_WORKER_CONCURRENCY`、`CUSTOMER_MESSAGE_SYNC_TASK_TIMEOUT_SECONDS` | backend | 客服消息同步 Redis 队列基础设施；自动同步开关在 Admin「客服 / AI 自动回复」中管理。 |
| `CUSTOMER_AUTO_REPLY_*` | `CUSTOMER_AUTO_REPLY_QUEUE_NAME`（默认 `customer:auto:reply:tasks`）、`CUSTOMER_AUTO_REPLY_WORKER_CONCURRENCY`（默认 `1`） | backend | AI 客服自动回复的独立 Redis 队列基础设施。总开关和轮询间隔改由 Admin 页面持久化管理，默认关闭；仅低风险消息可自动发送，失败不自动重试。 |
| `PRODUCT_PUBLISH_*` | `PRODUCT_PUBLISH_QUEUE_ENABLED`、`PUBLISH_BATCH_MAX_PRODUCTS`（100）、`PUBLISH_BATCH_MAX_TARGETS`（20）、`PUBLISH_BATCH_MAX_TASKS`（300） | backend | 商品刊登任务队列与批量矩阵上限。L3 抖店草稿写要求 `PRODUCT_PUBLISH_QUEUE_ENABLED=true`。 |
| `INVENTORY_SYNC_*` | `INVENTORY_SYNC_QUEUE_ENABLED` | backend | 库存同步任务。 |
| `WORKER_*` | `WORKER_HEARTBEAT_ENABLED`、`WORKER_REAPER_ENABLED` | backend | 多实例 Worker 心跳、过期判断和回收。L3 抖店草稿写要求 `WORKER_REAPER_ENABLED=true`，以便进程中断后将未知平台结果转入人工核对。 |
| `TASK_ALERT_*` | `TASK_ALERT_SCAN_ENABLED`、`TASK_ALERT_SCAN_INTERVAL_SECONDS` | backend | 任务告警扫描。 |
| `PAGINATION_*` | `PAGINATION_DEFAULT_LIMIT`、`PAGINATION_MAX_LIMIT`、`PAGINATION_MAX_OFFSET`、`PAGINATION_CURSOR_SIGNING_KEY` | backend | P7 列表分页默认值、最大 limit、深 offset 保护与 Cursor HMAC 签名密钥；production 必须显式配置签名密钥。 |
| `RATE_LIMIT_*` | `RATE_LIMIT_ENABLED`、`RATE_LIMIT_MODE`、`RATE_LIMIT_FAIL_MODE`、`RATE_LIMIT_POLICY_VERSION` | backend | P7 HTTP 限流配置；production 禁用需显式审批变量。 |
| `CACHE_*` | `CACHE_ENABLED`、`CACHE_DEFAULT_TTL_SECONDS`、`CACHE_MAX_ENTRIES` | backend | 缓存容量和默认有效期校验。 |
| `EXPORT_*` | `EXPORT_BATCH_SIZE`、`EXPORT_MAX_ROWS`、`EXPORT_MAX_BYTES`、`EXPORT_MAX_CONCURRENT` | backend | P7 导出批量、行数、字节数和并发上限。 |
| `PPROF_*` | `PPROF_ENABLED`、`PPROF_INTERNAL_ONLY` | backend | P7 Profiling 安全开关；production 禁止 public pprof。 |

新增队列变量时，还要同步健康检查说明、任务中心页面和 `docs/PROGRESS.md`。

数据库自动备份、加密、保留、PITR、备份告警和恢复演练由云数据库与运维平台配置，不再通过 TradeMind backend 环境变量管理。仓库内独立预生产备份/隔离恢复目标变量只服务于外部部署级发布验收，不会恢复已退役的应用内管理能力。

## Docker 镜像与端口

完整 Compose 默认构建并使用 `local/trademind-*:local`。切换到 GitHub Actions 发布的预构建镜像时设置：

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `TRADEMIND_BACKEND_IMAGE` | `local/trademind-backend:local` | backend 完整镜像引用；受控部署使用 `image@sha256:<manifest-digest>`。 |
| `TRADEMIND_ADMIN_IMAGE` | `local/trademind-admin:local` | admin 完整镜像引用；受控部署使用 `image@sha256:<manifest-digest>`。 |
| `TRADEMIND_COLLECTOR_IMAGE` | `local/trademind-collector:local` | collector 完整镜像引用；受控部署使用 `image@sha256:<manifest-digest>`。 |

这三个变量只供 Docker Compose 解析镜像地址，不会作为业务配置传入容器。GHCR 标签、manifest digest 和版本来源见 [Docker 部署说明](docker-deployment.md#ghcr-预构建镜像)。

生产部署使用 `deploy/production/compose.yml`，不提供本地镜像默认值，也不执行 Docker build。三个 `TRADEMIND_*_IMAGE` 变量必须是同一份 Release 清单中的 `ghcr.io/lien0219/trademind@sha256:<manifest-digest>`；生产校验脚本会拒绝旧 Package、`local/*` 和可移动标签。数据库、Redis、上传文件和 Collector 浏览器状态使用生产专用命名卷，密码、JWT、主密钥和 Collector Token 只在运行时注入。

完整 Compose 支持在部署环境中覆盖以下宿主机端口。

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `ADMIN_PUBLISH_PORT` | `8000` | 管理端宿主机端口。 |
| `BACKEND_PUBLISH_PORT` | `8080` | 后端 API 宿主机端口。 |
| `POSTGRES_PUBLISH_PORT` | `5432` | PostgreSQL 宿主机回环端口，仅绑定 `127.0.0.1`。 |
| `REDIS_PUBLISH_PORT` | `6379` | Redis 宿主机回环端口，仅绑定 `127.0.0.1`。 |

完整 Compose 不发布 Collector 宿主机端口；backend 仅通过 Compose 内部网络的 `http://collector:3001` 访问。Collector 容器以非 root 用户运行，浏览器 Profile 与 Storage State 分别保存在 `trademind_full_collector_profiles`、`trademind_full_collector_storage_states` 命名卷中。需要本地交互式登录时，单独启动本地 Collector 并使用与本地 backend 一致的 `COLLECTOR_SERVICE_TOKEN`。

## 新增变量检查清单

新增或修改环境变量时必须检查：

- `.env.example`
- `docker-compose.yml`
- `docker-compose.full.yml`
- `docs/env.md`
- `docs/development.md`
- `docs/docker-deployment.md`
- `README.md` / `README.en.md` 中的启动说明
- 相关代码默认值与安全校验

## 独立预生产

只在独立预生产主机上补充下列项目。首次部署复制根目录 `.env.example` 到 `.env`，升级保留原文件。开发、测试和正式生产均无需填写这段配置。预检只读取目标环境的实际赋值，不读取文档或注释。

1. 在原有配置里设置 `APP_ENV=staging`、独立的 `DB_NAME`（含 `staging` 或 `preproduction`）和 `DB_USER`。将 `ADMIN_PUBLIC_URL` 和 `API_PUBLIC_URL` 指向预生产 HTTPS 反向代理。两者都要与相应的生产地址区分。
2. 设置 `AUTH_SESSION_MODE=secure_session`、`AUTH_SECURE_COOKIE=true`、独立且与生产无上下级关系的 `AUTH_COOKIE_DOMAIN`，以及非本地的 `STORAGE_PROVIDER`。`CORS_ALLOWED_ORIGINS` 填管理端的同一 HTTPS 来源，`CORS_ALLOW_CREDENTIALS=true`。显式关闭[按需部署配置](#按需部署配置)中的四个 `ENABLE_*` 开发开关，保持启动迁移开启和 L0 能力关闭。
3. 清空通用的 `DB_PASSWORD`、`REDIS_PASSWORD`、`APP_MASTER_KEY`、`JWT_SECRET` 和 `COLLECTOR_SERVICE_TOKEN`，包括开发占位值。通过主机密钥源注入对应的 `PREPRODUCTION_DB_PASSWORD`、`PREPRODUCTION_REDIS_PASSWORD`、`PREPRODUCTION_APP_MASTER_KEY`、`PREPRODUCTION_JWT_SECRET` 和 `PREPRODUCTION_COLLECTOR_SERVICE_TOKEN`。采集令牌需至少 32 个不含空格的可打印 ASCII 字符。下方 `*_REF` 只填 `managed://`、`external://` 或 `docker-secret://` 引用。
4. 补全下面的非敏感标识。部署标识以 `trademind-preproduction-` 开头并附加独立实例名。数据库和 Redis 各自的预生产、生产、测试标识必须两两不同。`PRODUCTION_*` 用于比对隔离与禁止生产恢复。三个当前镜像使用同一 Release 的不同不可变摘要。回滚时另填三个上一版本摘要，并在确认数据库兼容后设置 `PREPRODUCTION_ROLLBACK_MIGRATION_COMPATIBLE=true`。

```env
PREPRODUCTION_ENVIRONMENT_PURPOSE=preproduction
PREPRODUCTION_DEPLOYMENT_ID=
PREPRODUCTION_COMPOSE_PROJECT_NAME=trademind-preproduction
PREPRODUCTION_ADMIN_BIND_PORT=18000
PRODUCTION_ADMIN_PUBLIC_URL=
PRODUCTION_API_PUBLIC_URL=

PREPRODUCTION_DATABASE_PURPOSE=preproduction
PREPRODUCTION_DATABASE_ID=
PRODUCTION_DATABASE_ID=
PREPRODUCTION_TEST_DATABASE_ID=
PREPRODUCTION_REDIS_PURPOSE=preproduction
PREPRODUCTION_REDIS_ID=
PRODUCTION_REDIS_ID=
PREPRODUCTION_TEST_REDIS_ID=

PREPRODUCTION_SECRET_SOURCE=managed
PREPRODUCTION_DB_PASSWORD_REF=
PREPRODUCTION_REDIS_PASSWORD_REF=
PREPRODUCTION_APP_MASTER_KEY_REF=
PREPRODUCTION_JWT_SECRET_REF=
PREPRODUCTION_COLLECTOR_SERVICE_TOKEN_REF=
PRODUCTION_COOKIE_DOMAIN=
PREPRODUCTION_SESSION_NAMESPACE=
PRODUCTION_SESSION_NAMESPACE=

PREPRODUCTION_MIGRATION_TARGET=preproduction
PREPRODUCTION_BACKUP_TARGET=preproduction
PREPRODUCTION_RESTORE_TARGET=preproduction_restore
PREPRODUCTION_RESTORE_ENABLED=false
PRODUCTION_RESTORE_ENABLED=false
PREPRODUCTION_BACKUP_DIR=
PREPRODUCTION_RESTORE_DATABASE_NAME=

PREPRODUCTION_API_IMAGE=
PREPRODUCTION_ADMIN_IMAGE=
PREPRODUCTION_COLLECTOR_IMAGE=
PREPRODUCTION_PREVIOUS_API_IMAGE=
PREPRODUCTION_PREVIOUS_ADMIN_IMAGE=
PREPRODUCTION_PREVIOUS_COLLECTOR_IMAGE=
PREPRODUCTION_ROLLBACK_MIGRATION_COMPATIBLE=false
```

上方片段默认禁止恢复。预检要求事先确认独立恢复目标并显式设置 `PREPRODUCTION_RESTORE_ENABLED=true`，`PRODUCTION_RESTORE_ENABLED` 必须保持 `false`。执行备份时指定受保护目录，恢复时指定全新数据库名，例如 `trademind_preproduction_restore_01`。使用 `node scripts/preproduction-preflight.mjs --mode config` 检查标识，再用 `bash deploy/scripts/deploy-preproduction.sh --dry-run` 检查 Compose 实际注入的配置。参见[部署与回滚](docker-deployment.md)。

### 旧变量兼容

已有 `P10_*` 无需批量改名。升级时每项只使用一个名称。非空新旧值去除首尾空白后不一致，后端或预生产预检会拒绝继续，并仅指出冲突变量。相同名称仍沿用进程环境优先。切换版本时先更新后端和脚本，再逐项更名，保留密钥与显式开关。旧 API 路由、错误码和数据表保持原样。

| 原名 | 现用名称 |
| --- | --- |
| `P10_CURRENT_ALLOWED_LEVEL`、`P10_REAL_PLATFORM_NETWORK_ENABLED` | `PLATFORM_CAPABILITY_LEVEL`、`PLATFORM_REAL_NETWORK_ENABLED` |
| 其余平台开关、授权和库存读取参数 | `P10_` 替换为 `PLATFORM_`，例如 `P10_SKU_PAGE_SIZE` 对应 `PLATFORM_SKU_PAGE_SIZE` |
| `P10_PRODUCTION_*`、`P10_PREPRODUCTION_*` | 去掉 `P10_`，例如 `P10_PREPRODUCTION_RESTORE_ENABLED` 对应 `PREPRODUCTION_RESTORE_ENABLED` |
| 其余独立预生产项 | `P10_` 替换为 `PREPRODUCTION_`，例如 `P10_API_IMAGE` 对应 `PREPRODUCTION_API_IMAGE` |

## 测试资源

仅向 CI 作业或隔离测试进程注入下列变量。请从已有的根目录 `.env` 中移除这些项，完整 Compose 会把该文件载入后端容器。部署模板和后台系统设置均不提供测试配置。

- `TEST_DATABASE_URL` 与 `TEST_REDIS_URL` 只能指向隔离的测试资源或 CI service container。
- `ADMIN_E2E_BASE_URL` 可选用于 Admin Playwright Test 复用已启动的本机预览，例如 `http://localhost:8000`。仅接受 `http` / `https` 的 `localhost`、`127.0.0.1` 或 `[::1]` origin；设置后 Playwright 不启动 `webServer`，未设置时仍使用默认 `http://127.0.0.1:8001`。
- PostgreSQL 集成测试要求 `APP_ENV=test`；`test:db`、`test:backend:integration` 与库存套件还包含 PostgreSQL/Redis 联合 Worker 回归，应同时提供两个隔离 URL。Redis URL 必须包含大于 0 的测试 DB 编号。
- 本地测试数据库可不存在；项目不会自动创建或重建 `trademind_test`。
- GitHub Actions 可以在作业内临时创建同名数据库，作业结束后随 service container 销毁。
- 未提供安全隔离 URL 时，不在本地运行对应集成测试，且绝不回退到开发库或生产资源。

### 隔离压测与 Webhook 测试

| 用途 | 进程变量与约束 |
| --- | --- |
| 性能压测 | 仅在隔离的 `APP_ENV=performance` 环境按需启用 `PERFORMANCE_TEST_MODE` 和 `ALLOW_PERFORMANCE_DATASET`，两者默认关闭。使用 `EXTERNAL_PROVIDER_MODE=mock`。 |
| 压测上限 | `PERFORMANCE_DATASET_MAX_ROWS`、`PERFORMANCE_TEST_MAX_VUS`、`PERFORMANCE_TEST_MAX_DURATION_SECONDS` |
| 压测账号 | `P7_PERF_DEFAULT_TENANT_ID`、`P7V2_PERF_ADMIN_PASSWORD`、`P7V2_PERF_TENANT_ADMIN_PASSWORD`、`P7V2_PERF_OPERATOR_PASSWORD`、`P7V2_PERF_READONLY_PASSWORD`、`P7V2_PERF_DISABLED_PASSWORD` |
| 性能诊断 | `P7_DIAGNOSTICS_ENABLED` 默认关闭。临时启用时将 `P7_DIAGNOSTIC_DIR` 指向仓库外的临时目录，完成后清理。 |
| 诊断参数 | `P7_DIAGNOSTIC_RUN_ID`、`P7_DIAGNOSTIC_ROLE`、`P7_DIAGNOSTIC_BUFFER`、`P7_DIAGNOSTIC_RUNTIME_SNAPSHOT_INTERVAL_MS`、`P7_DIAGNOSTIC_PG_SAMPLE_INTERVAL_MS` |
| 测试验签 | `WEBHOOK_ENABLE_TEST_VERIFIER` 默认关闭。`internal-test` 仅用于开发、测试和已启用压测模式的隔离环境。`P7V2_WEBHOOK_TEST_SECRET` 仅供测试验签。 |
| 测试店铺绑定 | `DOUYIN_WEBHOOK_TEST_SHOP_BINDING_ID` 可用于开发和测试，演示环境还需显式开启 `ENABLE_DOUYIN_WEBHOOK_DEMO_FALLBACK`。预生产和生产禁止设置测试绑定或开启兜底。 |

## Repository-side Runtime Controls

The project is in production maintenance, while repository runtime controls remain fail closed at `L0` unless separately approved and activated externally. The template keeps capability flags explicit. Numeric overrides are listed under [运行参数](#运行参数).

| Variable | Default | Purpose |
| --- | --- | --- |
| `PLATFORM_CAPABILITY_LEVEL` | `L0` | Runtime capability level. Repository default is L0; L1 permits controlled reads. L3 is accepted only for the separately approved platform-draft write profile. |
| `PLATFORM_OFFLINE_OAUTH_ENABLED` | `false` | Enables development/test-only offline OAuth fixtures. Forbidden in staging/production. |
| `PLATFORM_LOCAL_CREDENTIAL_KEY` | empty | Development/test-only local key material. Never commit a value; forbidden in staging/production. |
| `PLATFORM_LOCAL_CREDENTIAL_KEY_REF` | `local-development-v1` | Non-secret local key reference. |
| `PLATFORM_OAUTH_REDIRECT_ALLOWLIST` | empty | Comma-separated exact redirect URI allowlist. |
| `PLATFORM_DOUYIN_API_BASE_URL` | empty | Trusted config only; when present it must be official HTTPS host `openapi-fxg.jinritemai.com`. |
| `PLATFORM_REAL_PROVIDER_ENABLED` | `false` | Real Provider feature flag; rejected when true at L0. |
| `PLATFORM_REAL_NETWORK_ENABLED` | `false` | Real network feature flag; rejected when true at L0. |
| `PLATFORM_REAL_CREDENTIALS_ENABLED` | `false` | Real credential feature flag; rejected when true at L0. |
| `PLATFORM_REAL_INVENTORY_READ_ENABLED` | `false` | Real read feature flag; rejected when true at L0. |
| `PLATFORM_REAL_PRODUCT_DRAFT_WRITE_ENABLED` | `false` | Allows only reviewed Douyin `save_as_platform_draft` writes at L3. It never permits online publish or inventory mutation. |
| `PLATFORM_INVENTORY_MUTATION_ENABLED` | `false` | Inventory mutation guard; must remain false. |
| `PLATFORM_BACKGROUND_WORKER_ENABLED` | `false` | Platform Worker guard; required only for the approved L3 platform-draft profile. |
| `PLATFORM_AUTOMATIC_RETRY_ENABLED` | `false` | Automatic business retry guard. It must remain false for real platform-draft writes. |

The committed template remains L0 and fail closed. A release work order may set L3 only after CI, backup/restore/rollback rehearsal, real-platform acceptance and two different administrators acting as Owner and Technical Lead have approved the same gray scope. L3 startup additionally requires the Provider/network/credential/draft-write/Worker flags, `PRODUCT_PUBLISH_QUEUE_ENABLED=true`, `WORKER_REAPER_ENABLED=true`, an enabled one-tenant/one-shop allowlist, an active gray policy, and provider/tenant/shop/write kill switches all released. `PLATFORM_AUTOMATIC_RETRY_ENABLED` and `PLATFORM_INVENTORY_MUTATION_ENABLED` remain false. Configuration alone does not mean the feature is live; the database controls and runtime guards are re-evaluated before every platform call.

### MCP 客户端与授权

可选 OAuth 使用已有 `API_PUBLIC_URL` 和 `ADMIN_PUBLIC_URL`，须配置为完整 HTTPS origin（本机允许 HTTP 回环），不得带路径。两者不全时仅可使用独立令牌。`TRADEMIND_MCP_URL` 与 `TRADEMIND_MCP_TOKEN` **仅由客户端**注入本地 stdio 子进程；不要写入项目 `.env`、Docker 容器、日志或命令行。见 [MCP](mcp.md)。
