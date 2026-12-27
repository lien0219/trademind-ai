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

`Container Images` GitHub Actions 工作流只允许从 `main` 发布。dev、PR、feature/fix/release 分支和非 main 的手动运行都会被拒绝；这些分支继续由既有 CI 做构建与测试。main 发布还必须通过工作流内的质量门禁（工作流策略、Admin/Collector 构建、Go 单元测试与构建），再通过三个镜像的平台、OCI revision 和 Trivy 门禁。数据库/Redis 集成和 Admin E2E 仍由既有 CI 工作流负责。三个服务镜像统一发布到一个容器包：

```text
ghcr.io/lien0219/trademind
```

backend、admin、collector 仍是三个独立镜像，各自拥有多架构 manifest digest；统一 Package 只改变 GHCR 仓库名，并通过 `backend-*`、`admin-*`、`collector-*` 标签隔离服务。

所有镜像均构建 `linux/amd64` 与 `linux/arm64`，并附带 OCI 元数据、SBOM 和 provenance。工作流会按子 manifest digest 分别拉取两个平台，校验源提交并执行 OS、library 与 secret 扫描；可修复的 CRITICAL/HIGH 漏洞、secret 命中或扫描器错误都会阻断候选。失败诊断只保留白名单中的 CVE、包名、版本、严重级别和 secret 数量，不保留 secret 匹配内容、源码行、镜像环境或扫描器自由文本。镜像版本的唯一来源是 [`deploy/IMAGE_VERSION`](../deploy/IMAGE_VERSION)，格式为不含 `+build` 元数据、最长 48 字符的 Docker tag 安全 SemVer。

如果首先失败的是 `Login to GHCR`，且错误为 `EOF`，该候选尚未进入镜像扫描。没有源码修复时，可等连接恢复后重跑失败任务；有修复时，应核对新提交的 `Container Images` 运行，而不是重跑旧提交。扫描和晋级门禁不变。

Admin 运行镜像固定 Nginx Alpine 版本，在运行阶段升级 Alpine 软件包，并对 BusyBox 及其拆分包、OpenSSL 运行库、Brotli 和 curl 设定已修复的最低版本。`apk --no-cache` 不会使 BuildKit 跳过层缓存；更新最低版本约束会让包安装层重新构建。Backend 使用 Go 1.26.10 编译，运行于保留 CA、时区、curl 和字体依赖的 Debian bookworm-slim。Collector 在独立构建阶段编译并仅部署生产依赖与 `dist`，运行阶段使用 Node 24 Bookworm slim 和 Playwright 1.64.1 匹配安装 Chromium 及系统依赖，以非 root 的 `node` 用户直接启动；浏览器 Profile 与 Storage State 目录仍作为可写持久化挂载点。Chromium 安装完成后，最终镜像会移除无需在生产环境使用的 npm CLI 及其捆绑依赖；Collector 仍使用 Node.js 直接启动。

| 标签 | 更新规则 | 用途 |
| --- | --- | --- |
| `<service>-sha-<full-commit>` | 每个 main 候选构建先写入 | 三个服务分别按完整提交定位，必须通过平台、revision 和 Trivy 门禁。 |
| `<service>-main` | 三个候选镜像都验证通过后移动 | 可移动的 main 验证标签，不用于不可变生产部署。 |
| `<service>-main-v<version>` | 当前 VERSION 首次通过完整门禁且未正式发布时自动创建，不覆盖已有版本 | 版本与 main 提交绑定的不可变正式引用，例如 `admin-main-v0.3.0`。 |

`<service>` 为 `backend`、`admin` 或 `collector`。使用 Compose 从统一 Package 拉取同一版本的完整服务组：

```env
TRADEMIND_BACKEND_IMAGE=ghcr.io/lien0219/trademind:backend-main-v0.3.0
TRADEMIND_ADMIN_IMAGE=ghcr.io/lien0219/trademind:admin-main-v0.3.0
TRADEMIND_COLLECTOR_IMAGE=ghcr.io/lien0219/trademind:collector-main-v0.3.0
```

```bash
docker compose -f docker-compose.full.yml pull backend admin collector
docker compose -f docker-compose.full.yml up -d --no-build
```

### 正式发布

1. 在 `dev` 更新 `deploy/IMAGE_VERSION`、Changelog 和部署说明，通过既有流程合并到 `main`；版本必须是唯一的 Docker tag-safe SemVer。
2. 等待 main 的 CI、镜像构建、平台/revision 校验和 Trivy 门禁完成，并完成人工验收。
3. `main` 上首次通过全部镜像质量、安全与来源校验时，如果 `deploy/IMAGE_VERSION` 尚未生成对应正式 Git Tag 和 GitHub Release，即使版本号在此前失败的构建中已修改、此次合并未再修改版本号，也会自动晋级三个 `<service>-main-v<version>` 不可变标签并创建 `v<version>` annotated Git Tag 与 GitHub Release；无需手动勾选开关。已经发布的版本保持不可变，普通 main 提交只更新 `<service>-main` 和 `<service>-sha-*`。中断后的同一提交可使用 main 的 `workflow_dispatch` 重新运行；版本回退、Tag 冲突或 GitHub API 查询失败均会阻断发布。
4. Release 只在三个服务全部通过后生成；失败时保留候选 digest，可从同一提交安全重试，不会显示为成功 Release。正式标签只有 `<service>-main-v<version>`，不会生成 `*-latest` 或其他重复别名。

需要严格可复现的部署时，使用 Release 清单中的完整 `image@sha256:<digest>` 引用：

```env
TRADEMIND_BACKEND_IMAGE=ghcr.io/lien0219/trademind@sha256:<backend-manifest-digest>
TRADEMIND_ADMIN_IMAGE=ghcr.io/lien0219/trademind@sha256:<admin-manifest-digest>
TRADEMIND_COLLECTOR_IMAGE=ghcr.io/lien0219/trademind@sha256:<collector-manifest-digest>
```

P10 预生产使用同一份 Release 的三个应用镜像摘要。

```env
P10_API_IMAGE=ghcr.io/lien0219/trademind@sha256:<backend-manifest-digest>
P10_ADMIN_IMAGE=ghcr.io/lien0219/trademind@sha256:<admin-manifest-digest>
P10_COLLECTOR_IMAGE=ghcr.io/lien0219/trademind@sha256:<collector-manifest-digest>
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

AI 客服自动回复使用 backend 已有 Redis 服务和独立 ready/processing 队列。`.env` 仅保留队列名和 Worker 并发等基础设施参数；消息同步、自动回复总开关和轮询间隔在 Admin「客服 / AI 自动回复」中管理并默认关闭。上线前先检查 `/health` 的 `customerAutoReplyQueue`：Redis、客服消息同步 Worker、轮询调度器和自动回复消费者必须均可用，再验证平台客服 Provider 的收取与发送契约、AI Provider 和店铺授权，最后在页面开启总开关并逐店确认开启。

运营任务中心的真实抖店能力默认保持 `P10_CURRENT_ALLOWED_LEVEL=L0`。经独立发布工单批准的 L3 只允许人工审核后的 `save_as_platform_draft`：必须同时启用 P10 Provider/网络/凭据/草稿写/Worker 开关、`PRODUCT_PUBLISH_QUEUE_ENABLED=true` 和 `WORKER_REAPER_ENABLED=true`，自动业务重试与库存 mutation 必须关闭，并在生产控制面完成单租户、单白名单店铺、两名不同管理员分别承担 Owner/Technical Lead 审批、active 灰度和 provider/tenant/shop/write kill switch 放行。部署、迁移、备份恢复、回滚、CI、真实凭据和真实平台人工验收完成前，不得把代码部署描述为已上线。

P5-V 可观测性默认使用 `OTEL_EXPORTER_OTLP_PROTOCOL=http/json`。Docker 本地试用不配置真实 telemetry backend 时，`OTEL_EXPORTER_OTLP_ENDPOINT` 保持为空并在 Admin 显示“未配置导出后端”；不要把 Mock Collector 验证写成生产 collector 已上线。

生产指标入口采用 Nginx 与 Gin 双层限制。`deploy/nginx/trademind.conf` 必须保留精确的 `location = /internal/metrics`，先写监控网段的 `allow`，最后 `deny all`；同一网段同步到 `METRICS_ALLOWLIST_CIDRS`。`HTTP_TRUSTED_PROXY_CIDRS` 只填写实际反向代理地址，不能填写全网段。修改后先执行 `nginx -t`，再从允许网段验证抓取成功，并从公网地址和伪造 `X-Forwarded-For` 请求验证返回 403。

P7 性能数据集与负载测试只能在隔离 `APP_ENV=performance` 环境执行；普通 Docker 试用与生产部署必须保持 `PERFORMANCE_TEST_MODE=false`、`ALLOW_PERFORMANCE_DATASET=false`，不得把隔离压测描述为真实生产容量验证。

## 安全配置

生产环境或公网部署前必须修改：

- `JWT_SECRET`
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

默认管理员由 `.env` 中的以下变量决定：

```env
ADMIN_BOOTSTRAP_EMAIL=admin@example.com
ADMIN_BOOTSTRAP_PASSWORD=admin123456
```

首次登录后请尽快修改密码。生产环境不要使用示例密码。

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
docker compose -f docker-compose.full.yml config
```

本地修改镜像版本、Dockerfile、Compose 或 `.env.example` 后，建议先执行同样命令确认版本格式、语法和变量引用正确。真实多架构构建与 GHCR 推送由 `Container Images` 工作流执行。
# P10 Independent Pre-production

P10 maps pre-production to the existing `staging` profile and uses the separate `trademind-preproduction` Compose project. It does not reuse `docker-compose.yml`, `docker-compose.full.yml`, or production resources.

On first setup, copy `.env.example` to `.env` on the target host. Set `APP_ENV=staging` and fill the host, database, Redis and recovery identities from [the pre-production configuration contract](env.md#p10-pre-production-contract). Use the backend, Admin and Collector digests from one Release. Set the `PREPRODUCTION_*` secrets through the host's secret source.

```bash
node scripts/preproduction-preflight.mjs --mode config
bash deploy/scripts/deploy-preproduction.sh --dry-run
bash deploy/scripts/deploy-preproduction.sh
```

The dry run checks the configuration Compose will inject. Deployment verifies the role, revision and version of each pulled image before starting services. The readiness check verifies `/health/ready`, Admin's proxy to the API and the authenticated Collector connection. Only Admin exposes a host port. Point the pre-production HTTPS reverse proxy at `127.0.0.1:${P10_ADMIN_BIND_PORT:-18000}` and use the same HTTPS origin for `ADMIN_PUBLIC_URL` and `API_PUBLIC_URL` with that proxy. The `/api/` prefix goes through the Admin image's built-in proxy.

Use the [manual acceptance checklist](PRODUCTION_MANUAL_ACCEPTANCE_CHECKLIST.md) to record the independent host, TLS ingress, operational credentials, service checks, deployment and teardown in the release work order.

The full-stack development Compose explicitly passes the P10 L0 variables listed in [`env.md`](env.md). It rejects non-L0 and all real Provider/network/credential/read, mutation, Worker, and automatic-retry flags. It is only suitable for repository-side/manual fixture checks and must not be treated as the independent pre-production environment.

`bash deploy/scripts/backup-preproduction.sh` writes a PostgreSQL custom-format dump, a SHA-256 sidecar and metadata. Copy the three files together for recovery. `bash deploy/scripts/restore-preproduction.sh <verified.dump>` verifies the selected dump and restores it into an explicitly named new pre-production database. For application rollback, set all three `P10_PREVIOUS_*_IMAGE` references and confirm database compatibility with `P10_ROLLBACK_MIGRATION_COMPATIBLE=true`. `bash deploy/scripts/rollback-preproduction.sh --dry-run` validates the references. `bash deploy/scripts/rollback-preproduction.sh` starts the previous application images and retains the database and data volumes.

## MCP（可选）

无需新容器或端口，使用现有 backend 和 PostgreSQL。升级先按原有流程备份、执行迁移；Admin 代理需转发 `/api/mcp` 和 [OAuth 发现路径](mcp.md)。启用 OAuth 时设置 `ADMIN_PUBLIC_URL`、`API_PUBLIC_URL` 为外部 HTTPS origin，并保持反代的 Authorization 与 MCP 协议头。`docker-compose.full.yml` 默认 `MCP_ALLOW_TASK_DISPATCH=false`，不要为接入 MCP 改动平台网络、凭据或 Worker 开关。停用时先关闭租户服务、核对已提交任务，再回滚应用版本；不要删除数据卷或 MCP 审计表。

升级 MCP 1.1 前备份数据库，按既有启动迁移机制为四张 MCP 表增加策略额度、刷新摘要、审批预留、事件追踪与索引；先迁移后切换。紧急情况下在全部副本启用 `MCP_EMERGENCY_STOP=true` 并重启后端。不要回滚到不识别暂停/预算的旧二进制继续提供 MCP；回滚前应先关闭企业 MCP，并在代理阻断 MCP 与授权入口。
