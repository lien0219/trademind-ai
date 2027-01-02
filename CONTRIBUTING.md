# Contributing to TradeMind

欢迎提交 Bug 修复、功能、文档、Provider、采集规则和部署改进。

## 开发流程

1. Fork 仓库并从 `dev` 创建 `feat/*` 或 `fix/*`。
2. 阅读 `AGENTS.md`、`docs/ai-coding-rules.md`、`docs/module-map.md` 和相关 Skill。
3. 保持改动聚焦，按[文档维护规范](docs/README.md#文档维护规范)同步代码、配置和文档。
4. 提交 PR 到 `dev`；紧急线上修复按 `docs/branching.md` 处理。

```bash
git switch dev
git pull --ff-only origin dev
git switch -c feat/your-feature-name
```

## 验证与验收

- GitHub Actions 执行持续自动化回归；不得删除工作流依赖的核心测试或通过 skip 掩盖失败。容器镜像变更还必须分别通过 AMD64/ARM64 manifest 的漏洞和 secret 阻断扫描，诊断产物不得包含原始 secret 内容。
- 本地默认完成相关静态检查、配置检查、格式化和必要构建，完整自动化回归可交由 CI。
- Admin 用户可见文案变更运行 `pnpm check:ui-copy --strict`；六语言覆盖使用 `node admin/scripts/i18n-audit.mjs --strict --details`，增量检查不能替代全站严格审计。
- 产品、页面和业务流程最终由人工验收；PR 中写明人工步骤和结果。
- 本地不要求创建 `trademind_test`。数据库/Redis 测试必须使用隔离资源或 CI service container。
- 常规 `go test ./...` 与 `pnpm test:backend` 不启用 PostgreSQL 集成套件；使用 `pnpm test:db` 或库存/Race 命令时，必须同时提供 `APP_ENV=test` 和隔离的 PostgreSQL/Redis URL。修改 affected-quality 编排时，也要检查其作业内的 service container 和环境继承。
- 库存和 Worker 调整需逐步核对 Project Tests 中的普通集成、库存集成、库存集成 Race、Redis 和 OAuth。步骤独立报告，失败继续保留。Go CI 单独检查平台、订单同步、库存、刊登、Worker 和租约队列相关包的定向 Race。按 SHA 记录跳过项，执行计划只公开合成数据计数。
- RBAC/OAuth 修改需覆盖审计回滚、撤权、租户隔离与单次 state；`project-tests.yml` 使用 Redis service 执行 OAuth callback/state Race，不能以未注入 URL 后的 skip 作为通过证据。
- 不提交 `.playwright-mcp/`、`playwright-report/`、`test-results/`、截图报告、临时日志或阶段证据。

## PR 要求

- 说明变更、影响范围、风险、本地实际检查、交由 CI 的测试和人工验收。
- Go 改动执行 `gofmt`；前端/Collector 改动完成相关构建或说明未执行原因。
- 生产与独立预生产部署脚本通过 `Docker Config CI` 执行配置预检查。PR 中记录预检查、目标环境就绪验证和适用的回滚演练。
- API、部署、环境变量、配置或 Provider 变更同步相关文档。
- 正式版本由 `deploy/IMAGE_VERSION` 管理；发布新版本仍需主动更新该文件，使用不含 `+build` 元数据、最长 48 字符的 Docker tag 安全 SemVer，并同步 Changelog、部署说明和回滚引用。
- 不提交 `.env`、密钥、Token、Cookie、真实平台凭据或生产数据。
- 不新增一次性阶段 gate、长期运行证据或自动扩大的 baseline。

日常开发先通过 PR 集成到 `dev`，再通过 PR 合并到 `main`。命中 `Container Images` 路径规则或手动运行时，仅 `main` 的未发布版本构建临时 OCI 镜像。已发布版本保留质量检查，不推送镜像或更新标签。

三个服务的质量、双架构、OCI 来源、Trivy、SBOM、Provenance 和 digest 检查全部成功后，工作流创建或复用匹配提交的 `v<version>` Git Tag，先写入三个不可变 `<service>-main-v<version>`，再关联 SHA 和 main 别名并创建 GitHub Release。校验失败不向 GHCR 写入候选；修复后可用未发布的同一版本号重试。正式发布中断时，只允许同提交、相同已发布 digest 补发，见 [发布与恢复](docs/docker-deployment.md#正式发布)。

预生产和正式部署必须使用 Release 清单中的 `image@sha256:<manifest-digest>` 不可变引用。CI 通过或镜像发布不代表生产部署已完成，也不会自动切流、修改数据库或启用真实平台能力；产品和业务流程仍须人工验收。

## Commit Message

建议使用简洁 Conventional Commit：

```text
feat: add storage provider docs
fix: handle collector timeout error
docs: improve deployment guide
chore: simplify maintenance tooling
```

## 代码风格

- 后端：Go + Gin + GORM，业务通过 service 编排，第三方能力走 Provider。
- Admin：React + TypeScript + Ant Design Pro。
- Collector：Node.js + TypeScript + Playwright，不直接操作主业务数据库。
- 数据库：PostgreSQL；安全日志不得输出完整密钥或凭据。

项目使用 Apache-2.0 许可证。衍生作品应保留许可证并注明原项目：<https://github.com/lien0219/trademind-ai>
