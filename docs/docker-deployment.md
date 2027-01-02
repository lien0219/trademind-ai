# Docker 部署说明

本文说明如何使用 Docker Compose 启动完整 TradeMind 项目。

## 组成服务

`docker-compose.full.yml` 包含：

- PostgreSQL 16
- Redis 7
- backend：Go Gin API
- admin：React 管理端，使用 nginx 托管并代理 `/api`
- collector：Node.js + Playwright 采集服务

## 快速启动

复制模板只适用于首次安装。空库先设置[管理员身份和密码](#默认管理员)，再配置采集令牌。已有环境保留原文件、主密钥和数据卷凭据。完整 Compose 在未显式提供 `POSTGRES_DB`、`POSTGRES_USER`、`POSTGRES_PASSWORD` 时使用对应的 `DB_NAME`、`DB_USER`、`DB_PASSWORD` 初始化新卷。已有卷不会自动改密。模板密码仅供隔离开发，生产 Compose 仍须显式注入三项 `POSTGRES_*`。

完整 Compose 向后端注入数据库主机和 Redis 地址，PostgreSQL 默认端口为 5432。正式部署请按[部署示例](env.md#按需部署配置)补充 `ADMIN_PUBLIC_URL` 和 `API_PUBLIC_URL` 的实际 HTTPS 地址、会话与跨域配置，并显式关闭开发功能。

完整 Compose 的 Collector 只接收列明的采集参数、目录与内部令牌。新增采集器进程参数时同步检查其服务的 `environment`，避免传入数据库密码、签名密钥或应用主密钥。

「站点与告警」的[系统告警恢复通知](env.md#系统告警恢复通知)从下一次恢复生效。

在「设置 → 系统设置 → 运行参数」保存后，批量限制从下次请求生效。其余参数需重启所有后端实例，单实例完整 Compose 可执行 `docker compose -f docker-compose.full.yml restart backend`。更改容器环境变量需重建相应服务。心跳和失联判定时间变更时需兼顾滚动重启中的新旧实例。上传和 Webhook 请求体上限也受代理约束，仓库部署 Nginx 示例的请求体上限为 20 MB。详见[生效时间](env.md#运行参数)。

```bash
cp .env.example .env
# 在 .env 中设置独立随机的 COLLECTOR_SERVICE_TOKEN（至少 32 字符）
docker compose -f docker-compose.full.yml up -d --build
```

Windows PowerShell：

```powershell
Copy-Item .env.example .env
# 在 .env 中设置独立随机的 COLLECTOR_SERVICE_TOKEN（至少 32 字符）
docker compose -f docker-compose.full.yml up -d --build
```

## GHCR 预构建镜像

`Container Images` 只允许 `main` 发布。已有匹配 Git Tag 与 GitHub Release 时，仅执行质量检查，不构建或推送镜像。未发布版本先在 runner 上构建本地 OCI 布局，逐服务验证后通过同次运行的临时 Actions artifact 传递（保留 1 天）。质量检查包含工作流策略、Admin/Collector 构建、Go 单元测试与构建；数据库/Redis 集成和 Admin E2E 仍由独立 CI 工作流负责。三个服务统一发布到一个容器包：

```text
ghcr.io/lien0219/trademind
```

backend、admin、collector 仍是三个独立镜像，各自拥有多架构 manifest digest；统一 Package 只改变 GHCR 仓库名，并通过 `backend-*`、`admin-*`、`collector-*` 标签隔离服务。

所有镜像均构建 `linux/amd64` 与 `linux/arm64`。工作流验证索引、镜像层、各架构服务名称、版本和源码提交，核对 SBOM 与 provenance，再按子 manifest digest 分别执行 Trivy OS、library 与 secret 扫描。可修复的 CRITICAL/HIGH 漏洞、secret 命中或扫描器错误均阻断发布。诊断只上传脱敏白名单字段，不保留原始扫描报告。镜像版本唯一来源是 [`deploy/IMAGE_VERSION`](../deploy/IMAGE_VERSION)，格式为不含 `+build` 元数据、最长 48 字符的 Docker tag 安全 SemVer。

管理端侧栏底部显示构建时从 `deploy/IMAGE_VERSION` 读取的版本号。更改版本后需重新构建管理端，后端和采集服务的实际版本请分别核对部署的镜像摘要。

点击版本号右侧的“检查更新”可查询 GitHub 最新正式版。此功能需要后端能通过 HTTPS 访问 `api.github.com`。查询不会更改当前版本或自动升级，网络不可用时仍可查看当前版本。

只有 `release.yml` 可写 GHCR。它会在写入前重新核对同次运行的三个完整 OCI 布局、提交与摘要。三个版本标签全部写入并回读验证后，才允许更新别名。历史镜像不清理，不迁移。

Admin 运行镜像固定 Nginx Alpine 版本，在运行阶段升级 Alpine 软件包，并对 BusyBox 及其拆分包、OpenSSL 运行库、Brotli 和 curl 设定已修复的最低版本。`apk --no-cache` 不会使 BuildKit 跳过层缓存；更新最低版本约束会让包安装层重新构建。

Backend 使用 [Dockerfile](../backend/Dockerfile) 指定的 Go 工具链编译，运行于保留 CA、时区、curl 和字体依赖的 Debian bookworm-slim。若 Trivy 报告的目标为 `app/trademind-backend`，`stdlib` 修复需升级构建镜像并重新编译，`golang.org/x/net` 等模块则需更新 [go.mod](../backend/go.mod) 和 `go.sum`。仅升级运行阶段的 Debian 软件包不能替换二进制中的依赖。

Collector 在独立构建阶段编译并仅部署生产依赖与 `dist`，运行阶段使用 Node 24 Bookworm slim 和 Playwright 1.64.1 匹配安装 Chromium 及系统依赖，以非 root 的 `node` 用户直接启动；浏览器 Profile 与 Storage State 目录仍作为可写持久化挂载点。Chromium 安装完成后，最终镜像会移除无需在生产环境使用的 npm CLI 及其捆绑依赖；Collector 仍使用 Node.js 直接启动。

| 标签 | 更新规则 | 用途 |
| --- | --- | --- |
| `<service>-sha-<full-commit>` | 正式版本验证后关联同一 digest | 精确定位已发布的源码提交，不作为候选标签。 |
| `<service>-main` | 正式版本验证后，仅当前 `origin/main` 顶端可移动 | 跟踪正式版，普通提交不会移动，不用于生产部署。 |
| `<service>-main-v<version>` | 当前 VERSION 首次通过完整门禁且未正式发布时自动创建，不覆盖已有版本 | 版本与 main 提交绑定的不可变正式引用，例如 `admin-main-v0.3.9`。 |

`<service>` 为 `backend`、`admin` 或 `collector`。以下以 `0.3.9` 为例，待对应 Release 发布后再拉取。从 `0.3.8` 升级时，保留该版本已验证的三个 `image@sha256` 引用，并在回滚前核对[数据库兼容性](DATABASE_ROLLBACK_BOUNDARY.md)。

```env
TRADEMIND_BACKEND_IMAGE=ghcr.io/lien0219/trademind:backend-main-v0.3.9
TRADEMIND_ADMIN_IMAGE=ghcr.io/lien0219/trademind:admin-main-v0.3.9
TRADEMIND_COLLECTOR_IMAGE=ghcr.io/lien0219/trademind:collector-main-v0.3.9
```

```bash
docker compose -f docker-compose.full.yml pull backend admin collector
docker compose -f docker-compose.full.yml up -d --no-build
```

### 正式发布

1. 在 `dev` 更新 `deploy/IMAGE_VERSION`、Changelog 和部署说明，通过既有流程合并到 `main`；版本必须是唯一的 Docker tag-safe SemVer。
2. 合并触发发布判断。版本已经发布时不再写入；尚未发布时无需手动勾选开关，也不要求本次提交修改过版本文件。任一服务构建、验证、扫描或质量检查失败都不会向 GHCR 推送候选，修复后可继续用该版本号。
3. 通过全部检查后，工作流创建或复用匹配提交的 annotated `v<version>` Git Tag，按已验证 digest 推送三个正式版本，再依次关联 SHA、main 别名并创建 Release。若 `origin/main` 已前进，中断补发不会回退 main 标签。不得覆盖已有版本、重绑提交或降级。
4. Git、GHCR 与 Release 不是一个事务。正式写入中断时，可能已有 Git Tag 或部分版本标签。优先在原运行中重跑失败作业；临时文件过期则重跑原提交的全部作业。若已有同提交 Git Tag 但缺 Release，已存在的正式镜像按 digest 只读取回并重验，缺失服务才重新构建。出现提交或摘要冲突时停止，不要强推标签。
5. 人工核对三个服务的版本、SHA 和 main 别名（若允许移动）分别与 Release 清单的 digest 一致。发布不触发部署。

需要严格可复现的部署时，使用 Release 清单中的完整 `image@sha256:<digest>` 引用：

```env
TRADEMIND_BACKEND_IMAGE=ghcr.io/lien0219/trademind@sha256:<backend-manifest-digest>
TRADEMIND_ADMIN_IMAGE=ghcr.io/lien0219/trademind@sha256:<admin-manifest-digest>
TRADEMIND_COLLECTOR_IMAGE=ghcr.io/lien0219/trademind@sha256:<collector-manifest-digest>
```

P10 预生产使用同一份 Release 的三个应用镜像摘要。

```env
PREPRODUCTION_API_IMAGE=ghcr.io/lien0219/trademind@sha256:<backend-manifest-digest>
PREPRODUCTION_ADMIN_IMAGE=ghcr.io/lien0219/trademind@sha256:<admin-manifest-digest>
PREPRODUCTION_COLLECTOR_IMAGE=ghcr.io/lien0219/trademind@sha256:<collector-manifest-digest>
```

公开仓库首次生成统一 Package 后，维护者需要在该 Package 的设置中确认可见性为 Public；工作流只使用仓库自带的 `GITHUB_TOKEN` 写入 GHCR，不保存 PAT 或镜像仓库密码。若 Package 仍为私有，拉取前使用具有 `read:packages` 权限的凭据登录 `ghcr.io`。迁移前的三个旧 Package 不会被工作流自动删除，确认不再被部署引用后再由维护者在 GitHub Package 设置中清理。

### 生产 Compose

`deploy/production/compose.yml` 只使用预构建镜像，不含 `build`、源码挂载或镜像默认值。把 Release 清单中的三个 digest 写入运行时 `.env`，再启动：

```env
TRADEMIND_BACKEND_IMAGE=ghcr.io/lien0219/trademind@sha256:<backend-manifest-digest>
TRADEMIND_ADMIN_IMAGE=ghcr.io/lien0219/trademind@sha256:<admin-manifest-digest>
TRADEMIND_COLLECTOR_IMAGE=ghcr.io/lien0219/trademind@sha256:<collector-manifest-digest>
```

```bash
# 在正式服务器仓库根目录准备 .env，放入同一 GitHub Release 的三个 digest。
# 先校验 Compose 和三个镜像引用的格式
bash deploy/scripts/deploy-production.sh --dry-run

# 仅在完成独立备份、恢复演练、版本核对和上线授权后执行：
TRADEMIND_PRODUCTION_APPROVED=yes TRADEMIND_PRODUCTION_BACKUP_CONFIRMED=yes \
  bash deploy/scripts/deploy-production.sh
```

生产脚本使用 Bash、Docker Compose 和 Python 3。`--dry-run` 在本地校验 Compose 配置及三个 `ghcr.io/lien0219/trademind@sha256:<64位digest>` 引用。对于旧 Release 中的 `镜像:标签@sha256:摘要`，填写引用时去掉标签并保留 `@sha256:摘要`。

实际启动前，脚本会核对已拉取镜像的服务名称、源码提交和发布版本。请从同一份正式 Release 复制三个引用，并记录外部备份核验和上线授权。生产 Compose 等待后端 `/health/ready` 通过后再启动 Admin。后端启动要求 PostgreSQL、Redis 和数据库迁移成功，业务 Provider 与 Worker 的验收使用人工验收清单。

健康检查失败时，暂停发布并检查数据库迁移兼容性。在**独立确认数据库向后兼容**后，可使用同一份上一版本 Release 的三个 Digest 执行应用镜像回滚。持久化数据恢复使用独立运维流程。

```bash
export TRADEMIND_PREVIOUS_BACKEND_IMAGE='ghcr.io/lien0219/trademind@sha256:<previous-backend-digest>'
export TRADEMIND_PREVIOUS_ADMIN_IMAGE='ghcr.io/lien0219/trademind@sha256:<previous-admin-digest>'
export TRADEMIND_PREVIOUS_COLLECTOR_IMAGE='ghcr.io/lien0219/trademind@sha256:<previous-collector-digest>'
TRADEMIND_PRODUCTION_ROLLBACK_APPROVED=yes bash deploy/scripts/rollback-production.sh --dry-run
TRADEMIND_PRODUCTION_ROLLBACK_APPROVED=yes \
  TRADEMIND_PRODUCTION_APPROVED=yes TRADEMIND_PRODUCTION_BACKUP_CONFIRMED=yes \
  bash deploy/scripts/rollback-production.sh
```

命令中的 `<previous-...-digest>` 为示例占位符，实际执行前必须替换为 Release 中的 64 位十六进制 Digest。脚本只负责应用镜像回滚；数据库迁移是否可逆、数据恢复和真实业务验证需要单独评估。

生产 Compose 的 PostgreSQL、Redis、上传目录和 Collector 浏览器 Profile 使用独立命名卷；健康检查和启动依赖继续生效。升级只替换三项镜像引用并执行 `pull`/`up -d`，不得使用 `down -v`。回滚时恢复上一份已验证的 digest 清单并重复相同命令，数据库和业务卷保持不变。

### 旧 Package 迁移清单

统一发布不会删除历史 `trademind-backend`、`trademind-admin` 或 `trademind-collector` Package，也不会移动其标签。维护者应按以下顺序迁移：

1. 列出生产、预生产和备份脚本中的旧 Package 引用，替换为统一 Package 的 digest 引用。
2. 通过 `deploy/production/compose.yml` 和预生产 Compose 完成一次隔离启动与健康检查。
3. 在 GitHub Package 页面确认旧 Package 不再被部署、回滚或外部脚本引用，并保留必要的历史 Release 记录。
4. 由维护者在 GitHub Package 设置中手动归档或删除旧 Package；工作流不执行删除操作。

## PostgreSQL 启动迁移

后端镜像内置 [版本化 SQL](MIGRATION_LOCK_DESIGN.md)。升级前保留可恢复的备份，先在隔离环境验证旧库兼容和重启。启动时自动执行，部署无需额外挂载 SQL 或设置新变量。出现 `database_migrate_failed` 时停止切流，核对 `schema_migrations` 和镜像版本。回滚前确认目标版本兼容当前结构并包含所有已登记的迁移文件，应用回滚不会撤销已提交的 SQL。

## 默认访问地址

| 服务 | 地址 |
| --- | --- |
| Admin | `http://127.0.0.1:8000` |
| Backend Health | `http://127.0.0.1:8080/health` |

Collector 不发布宿主机端口，只允许 backend 通过 Compose 内部网络访问；PostgreSQL 与 Redis 的宿主机映射仅绑定 `127.0.0.1`。

## 端口配置

可在 `.env` 中覆盖以下端口：

```env
ADMIN_PUBLISH_PORT=8000
BACKEND_PUBLISH_PORT=8080
POSTGRES_PUBLISH_PORT=5432
REDIS_PUBLISH_PORT=6379
```

完整环境变量说明见 [env.md](env.md)。修改 Docker 变量时必须同步唯一模板 `.env.example`、`docker-compose.full.yml`、本文档和 `docs/env.md`。

AI 客服自动回复使用 backend 已有 Redis 服务和独立 ready/processing 队列。队列名可在部署时覆盖，Worker 并发可在后台「运行参数」维护。消息同步、自动回复总开关和轮询间隔在 Admin「客服 / AI 自动回复」中管理并默认关闭。上线前先检查 `/health` 的 `customerAutoReplyQueue`：Redis、客服消息同步 Worker、轮询调度器和自动回复消费者必须均可用，再验证平台客服 Provider 的收取与发送契约、AI Provider 和店铺授权，最后在页面开启总开关并逐店确认开启。

运营任务中心的真实抖店能力默认保持 `PLATFORM_CAPABILITY_LEVEL=L0`。经独立发布工单批准的 L3 只允许人工审核后的 `save_as_platform_draft`：必须同时启用平台 Provider/网络/凭据/草稿写/Worker 开关、`PRODUCT_PUBLISH_QUEUE_ENABLED=true` 和 `WORKER_REAPER_ENABLED=true`，自动业务重试与库存 mutation 必须关闭，并在生产控制面完成单租户、单白名单店铺、两名不同管理员分别承担 Owner/Technical Lead 审批、active 灰度和 provider/tenant/shop/write kill switch 放行。部署、迁移、备份恢复、回滚、CI、真实凭据和真实平台人工验收完成前，不得把代码部署描述为已上线。

P5-V 可观测性默认使用 `OTEL_EXPORTER_OTLP_PROTOCOL=http/json`。Docker 本地试用不配置真实 telemetry backend 时，`OTEL_EXPORTER_OTLP_ENDPOINT` 保持为空并在 Admin 显示“未配置导出后端”；不要把 Mock Collector 验证写成生产 collector 已上线。

生产指标入口采用 Nginx 与 Gin 双层限制。`deploy/nginx/trademind.conf` 必须保留精确的 `location = /internal/metrics`，先写监控网段的 `allow`，最后 `deny all`；同一网段同步到 `METRICS_ALLOWLIST_CIDRS`。`HTTP_TRUSTED_PROXY_CIDRS` 只填写实际反向代理地址，不能填写全网段。修改后先执行 `nginx -t`，再从允许网段验证抓取成功，并从公网地址和伪造 `X-Forwarded-For` 请求验证返回 403。

日常部署请从根目录 `.env` 移除[测试资源和压测参数](env.md#测试资源)。完整 Compose 不再显式转发测试店铺绑定、演示兜底和性能诊断变量，但仍会通过 `env_file` 加载已有的 `.env`。负载测试只在隔离的 `APP_ENV=performance` 环境执行，测试结果不能作为生产容量证明。

## 安全配置

生产环境或公网部署前必须修改：

- `JWT_SECRET`（生产至少 32 字符）
- `PAGINATION_CURSOR_SIGNING_KEY`（生产必填，使用独立密钥）
- `REDIS_PASSWORD`（生产 Compose 必填，内置开发 Redis 默认无密码）
- `APP_MASTER_KEY`
- `ADMIN_BOOTSTRAP_PASSWORD`
- `COLLECTOR_SERVICE_TOKEN`（backend 与 Collector 使用同一个至少 32 字符的独立随机值）
- `POSTGRES_PASSWORD`
- `DB_PASSWORD`
- 所有第三方平台、AI、存储、Webhook、邮箱等密钥
- `HTTP_TRUSTED_PROXY_CIDRS` 与 `METRICS_ALLOWLIST_CIDRS`（按实际代理和监控网段收敛）

不要把真实密钥提交到仓库，也不要写入镜像。

## 常用命令

启动：

```bash
docker compose -f docker-compose.full.yml up -d --build
```

查看状态：

```bash
docker compose -f docker-compose.full.yml ps
```

查看日志：

```bash
docker compose -f docker-compose.full.yml logs -f backend
docker compose -f docker-compose.full.yml logs -f admin
docker compose -f docker-compose.full.yml logs -f collector
docker compose -f docker-compose.full.yml logs -f postgres
docker compose -f docker-compose.full.yml logs -f redis
```

停止并保留数据卷：

```bash
docker compose -f docker-compose.full.yml down
```

清空数据卷：

```bash
docker compose -f docker-compose.full.yml down -v
```

> `down -v` 会删除 PostgreSQL、Redis、上传目录等 Compose 管理的数据卷，请谨慎执行。

## 默认管理员

空库首次启动时，在 `.env` 中填写 `ADMIN_BOOTSTRAP_EMAIL` 或 `ADMIN_BOOTSTRAP_PHONE`。使用独立的强密码设置 `ADMIN_BOOTSTRAP_PASSWORD`，生产至少 12 个字符。已有账号请通过后台更改密码，升级保留原有恢复身份。

## 与本地开发 Compose 的区别

- `docker-compose.yml`：仅用于本地开发基础设施，包含 PostgreSQL + Redis。
- `docker-compose.full.yml`：用于完整 Docker 部署，包含 PostgreSQL + Redis + backend + admin + collector。

**1688 采集浏览器 Profile**：`docker-compose.full.yml` 使用 `trademind_full_collector_profiles` 与 `trademind_full_collector_storage_states` 命名卷持久化 1688 登录 Cookie（含 Login Data、Cookies、History、Local Storage、Session Storage 等 Chromium 用户数据），Collector 以 Playwright 镜像内置的非 root 用户运行。卷数据**必须纳入备份、禁止提交 Git**；本地 `collector/data/browser-profiles/` 同理。容器内默认无图形界面，首次登录建议在宿主机本地运行 collector（`COLLECTOR_HEADLESS=0`）并按受控流程把 Profile 导入命名卷；或在已配置远程桌面的 Linux 服务器上打开登录浏览器。

Collector 的 `/health` 保持无鉴权供容器编排探活，其余接口在 Token 缺失时返回 503、Token 不匹配时返回 401。采集目标只允许公网 HTTP/HTTPS 地址；私网、回环、链路本地、保留地址、DNS 解析结果和浏览器 WebSocket 请求都会在访问前复核。生产仍需用容器出站策略限制 Collector 只能访问业务所需公网目标。

两套 Compose 的服务、端口和数据卷应分开理解。

## 配置校验

CI 会执行轻量 Docker 配置检查：

```bash
bash scripts/release/validate-image-version.sh
docker compose -f docker-compose.full.yml config --quiet
```

本地修改镜像版本、Dockerfile、Compose 或 `.env.example` 后，建议先执行同样命令确认版本格式、语法和变量引用正确。真实多架构构建与 GHCR 推送由 `Container Images` 工作流执行。
# P10 Independent Pre-production

P10 maps pre-production to the existing `staging` profile and uses the separate `trademind-preproduction` Compose project. It does not reuse `docker-compose.yml`, `docker-compose.full.yml`, or production resources.

On first setup, copy `.env.example` to `.env` on the target host. Set `APP_ENV=staging`, then supply the host, database, Redis, session, safety and recovery settings in [the pre-production configuration contract](env.md#独立预生产). Preflight requires explicit assignments. Use the backend, Admin and Collector digests from one Release. Set the `PREPRODUCTION_*` secrets through the host's secret source.

```bash
node scripts/preproduction-preflight.mjs --mode config
bash deploy/scripts/deploy-preproduction.sh --dry-run
bash deploy/scripts/deploy-preproduction.sh
```

The dry run checks the configuration Compose will inject. Deployment verifies the role, revision and version of each pulled image before starting services. The readiness check verifies `/health/ready`, Admin's proxy to the API and the authenticated Collector connection. Only Admin exposes a host port. Point the pre-production HTTPS reverse proxy at `127.0.0.1:${PREPRODUCTION_ADMIN_BIND_PORT:-18000}` and use the same HTTPS origin for `ADMIN_PUBLIC_URL` and `API_PUBLIC_URL` with that proxy. The `/api/` prefix goes through the Admin image's built-in proxy.

Use the [manual acceptance checklist](PRODUCTION_MANUAL_ACCEPTANCE_CHECKLIST.md) to record the independent host, TLS ingress, operational credentials, service checks, deployment and teardown in the release work order.

The full-stack development Compose keeps [platform controls](env.md#旧变量兼容) at L0 by default. The backend rejects real capabilities at L0. It is only suitable for repository-side/manual fixture checks and must not be treated as the independent pre-production environment.

`bash deploy/scripts/backup-preproduction.sh` writes a PostgreSQL custom-format dump, a SHA-256 sidecar and metadata. Copy the three files together for recovery. `bash deploy/scripts/restore-preproduction.sh <verified.dump>` verifies the selected dump and restores it into an explicitly named new pre-production database. For application rollback, set all three `PREPRODUCTION_PREVIOUS_*_IMAGE` references and confirm database compatibility with `PREPRODUCTION_ROLLBACK_MIGRATION_COMPATIBLE=true`. `bash deploy/scripts/rollback-preproduction.sh --dry-run` validates the references. `bash deploy/scripts/rollback-preproduction.sh` starts the previous application images and retains the database and data volumes.

## MCP（可选）

无需新容器或端口，使用现有 backend 和 PostgreSQL。升级先按原有流程备份、执行迁移；Admin 代理需转发 `/api/mcp` 和 [OAuth 发现路径](mcp.md)。启用 OAuth 时设置 `ADMIN_PUBLIC_URL`、`API_PUBLIC_URL` 为外部 HTTPS origin，并保持反代的 Authorization 与 MCP 协议头。`docker-compose.full.yml` 默认 `MCP_ALLOW_TASK_DISPATCH=false`，不要为接入 MCP 改动平台网络、凭据或 Worker 开关。停用时先关闭租户服务、核对已提交任务，再回滚应用版本；不要删除数据卷或 MCP 审计表。

升级 MCP 1.1 前备份数据库，按既有启动迁移机制为四张 MCP 表增加策略额度、刷新摘要、审批预留、事件追踪与索引；先迁移后切换。紧急情况下在全部副本启用 `MCP_EMERGENCY_STOP=true` 并重启后端。不要回滚到不识别暂停/预算的旧二进制继续提供 MCP；回滚前应先关闭企业 MCP，并在代理阻断 MCP 与授权入口。
