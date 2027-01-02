# 本地开发说明

TradeMind 由 Go backend、React Admin、Node collector、PostgreSQL 与 Redis 组成。

## 环境要求

- Node.js 20+
- pnpm 10.34+
- Go 1.26+
- Docker / Docker Compose，或与 `.env` 匹配的本机 PostgreSQL 和 Redis 7

本机与隔离测试 Redis 均使用 Redis 7，与 Compose / CI 保持一致。OAuth 状态消费依赖 `GETDEL`；Redis 5 和 6.0 不支持该命令，会导致授权回调或相关回归失败。

## 安装与启动

```bash
pnpm install
pnpm install:collector:browsers
pnpm dev
```

`pnpm dev` 启动 PostgreSQL/Redis、backend、Admin 和 collector。若 Docker 不可用，会检查 `.env` 指定的本机 PostgreSQL/Redis。
若未配置 `COLLECTOR_SERVICE_TOKEN`，该命令会仅为本次开发会话生成随机内部 Token，并同时传给 backend 与 collector；不会写回 `.env` 或输出 Token。单独启动 backend 与 collector 时，仍应在环境变量或 `.env` 中配置相同的非空 Token。

常用命令：

```bash
pnpm check:dev
pnpm dev:infra
pnpm dev:backend
pnpm dev:admin
pnpm dev:collector
pnpm dev:stop
pnpm dev:reset
pnpm build:admin
pnpm build:collector
```

`pnpm dev:reset` 会重置默认 Compose 数据卷，可能清空本地数据，执行前必须确认目标。

## 默认端口

| 服务 | 默认地址 |
| --- | --- |
| backend | `http://127.0.0.1:8080` |
| backend health | `http://127.0.0.1:8080/health` |
| Admin | 通常为 `http://127.0.0.1:8000`，以终端输出为准 |
| collector | `http://127.0.0.1:3100` |
| PostgreSQL | `127.0.0.1:5432` |
| Redis | `127.0.0.1:6379` |

## 环境变量

首次安装复制模板，空库需在启动前设置 `ADMIN_BOOTSTRAP_EMAIL` 或 `ADMIN_BOOTSTRAP_PHONE` 和独立的 `ADMIN_BOOTSTRAP_PASSWORD`。`pnpm dev` 在缺少根目录 `.env` 时自动复制，并为未设置内部令牌的本次开发会话生成临时令牌。保留已有开关、密钥和自定义值。本机默认数据库与 Redis 地址由开发脚本和后端提供，使用其他地址时按[部署示例](env.md#按需部署配置)添加对应项目。全局运行参数从「设置 → 系统设置 → 运行参数」调整，清空后保存恢复继承。参见[配置归属与升级](env.md#配置归属与升级)。

```bash
cp .env.example .env
```

Windows PowerShell：

```powershell
Copy-Item .env.example .env
```

不要提交 `.env`、真实密钥、Token、Cookie 或平台凭据。完整说明见 [env.md](env.md)。

## 测试与验收

- GitHub Actions 是自动化回归入口，持续运行前端、Collector、后端、契约、架构、PostgreSQL、Redis 和 Admin E2E 测试。
- 本地默认运行与改动相关的静态检查、配置检查和必要构建；完整自动化回归交由 CI。
- 功能、页面、文案、响应式和业务流程最终由维护者人工验收。
- 本地不要求存在 `trademind_test`，也不会自动重建。数据库集成测试由 CI service container 提供隔离数据库。
- 本地运行数据库集成测试时，仅在测试进程中设置 `APP_ENV=test`、`TEST_DATABASE_URL` 与 `TEST_REDIS_URL`。数据库名须包含独立的 test/e2e 标记，Redis 使用正数测试 DB。严禁连接开发库或生产库。详见[测试资源](env.md#测试资源)。
- `pnpm test:backend` 与直接运行 `go test ./...` 执行无需 PostgreSQL 的常规套件。PostgreSQL/Worker 回归通过 `integration` build tag 显式启用：使用 `pnpm test:db` 或 `pnpm test:backend:integration`；库存与并发 Race 使用 `pnpm test:db:inventory`、`pnpm test:db:inventory:race`。旧的 `inventorypostgres` tag 仍会包含共同的集成测试与辅助 fixture。
- `Project Tests` 的 backend integration 和 code quality 作业各自提供 PostgreSQL/Redis service container；后者的 affected 检查也会调用真实数据库测试，不能只为独立集成作业配置测试资源。

核心 CI 命令包括：

```bash
pnpm test:frontend
pnpm test:collector
pnpm test:contracts
pnpm test:backend
pnpm test:db
pnpm test:db:inventory
pnpm test:db:inventory:race
pnpm test:redis
pnpm architecture:test
pnpm workflow:test
```

Admin E2E 使用 Mock API，不访问真实平台；详情见 `.agents/skills/admin-e2e-testing/SKILL.md`。

## 分服务调试

### Backend

```bash
pnpm dev:backend
```

### Admin

```bash
pnpm dev:admin
```

### Collector

```bash
pnpm dev:collector
pnpm collect:test
```

`collect:test` 是需要显式 URL 的手动真实采集调试命令，会启动浏览器并访问目标页面；它不是 Mock/offline 测试，也不等同于生产平台验收。自动化采集回归使用 `pnpm test:collector`。

## 本地产物

`.playwright-mcp/`、`playwright-report/`、`test-results/`、截图和临时日志只用于当前排障，完成后清理，不提交 Git。不要新增阶段 gate 或长期运行证据目录。

## 生产能力边界

进入生产维护阶段不等于自动启用真实平台能力。真实凭据、真实网络、平台写入、Worker、自动业务重试和灰度仍由现有 fail-closed 配置与外部审批控制。

## 可选 MCP 接入

在 `backend` 下运行 `go build -o mcp-stdio ./cmd/mcpstdio` 构建本地桥接器；它从客户端环境读取 `TRADEMIND_MCP_URL` 和 `TRADEMIND_MCP_TOKEN`，不读取后端 `.env`。远程接入无需构建桥接器。开发代理转发 `/api` 和 OAuth 发现路径；企业服务默认关闭。`MCP_ALLOW_TASK_DISPATCH=false` 时不会注册采集和 AI 任务工具。见 [接入指南](mcp.md)。

MCP 管理页在「企业工作台 → MCP 服务」，诊断为本地 SDK 握手，不验证公网。`MCP_EMERGENCY_STOP` 默认为 false。运行环境需要先完成增量迁移；开发机不要在已有授权上直接测试轮换或写操作。
