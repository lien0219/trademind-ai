# TradeMind 文档中心

项目已进入生产维护阶段。工作区只保留当前开发、部署、运维和人工验收所需文档；历史阶段报告、一次性门禁报告和运行证据不再保存在当前工作树中，必要时从 Git 历史查询。

## 使用与部署

- [本地开发](development.md)
- [Docker 部署](docker-deployment.md)
- [生产镜像发布与迁移](docker-deployment.md#旧-package-迁移清单)
- [环境变量与后台运行参数](env.md)
- [API 契约](api.md)
- [TradeMind MCP 接入与权限](mcp.md)
- [多租户架构](MULTI_TENANT_ARCHITECTURE.md)
- [多租户安全控制](MULTI_TENANT_SECURITY.md)
- [多租户迁移](MULTI_TENANT_MIGRATION.md)
- [多租户运维](MULTI_TENANT_OPERATIONS.md)
- [多租户验收状态](MULTI_TENANT_ACCEPTANCE.md)
- [ERP 扩展架构](ERP_ARCHITECTURE.md)
- [AI 客服回复设计](CUSTOMER_AI_REPLY_SUGGESTION_DESIGN.md)
- [客服中心设计](CUSTOMER_SERVICE_CENTER_DESIGN.md)
- [Provider 扩展](provider.md)
- [系统架构](architecture.md)

## 生产运维

- [生产边界](PRODUCTION_CAPABILITY_BOUNDARY.md)
- [预生产架构](PREPRODUCTION_ARCHITECTURE.md)
- [人工验收清单](PRODUCTION_MANUAL_ACCEPTANCE_CHECKLIST.md)
- [风险登记](PRODUCTION_RISK_REGISTER.md)
- [可观测性架构](OBSERVABILITY_ARCHITECTURE.md)
- [PostgreSQL 版本化 SQL 迁移与启动锁](MIGRATION_LOCK_DESIGN.md)
- [数据库回滚边界](DATABASE_ROLLBACK_BOUNDARY.md)
- [灾难恢复计划](DISASTER_RECOVERY_PLAN.md)

## 工程协作

- [AI 工作流](ai-workflow.md)
- [AI 编码规则](ai-coding-rules.md)
- [模块关联索引](module-map.md)
- [任务检查清单](task-checklist.md)
- [分支与 PR](branching.md)
- [当前维护状态](PROGRESS.md)
- [用户与权限设计及覆盖矩阵](RBAC_PERMISSION_DESIGN.md)
- [权限安全检查及人工验收](SECURITY_PERMISSION_CHECKLIST.md)

## 验收约定

- 自动化测试只通过 `.github/workflows/` 持续执行；不得删除工作流依赖的核心测试。
- 功能、页面和业务流程的最终签收由人工按验收清单完成。
- 本地不要求创建测试数据库；CI 使用隔离的 PostgreSQL/Redis service container。
- 不为单次阶段、批次或验收创建持久化 gate、fixture 报告、截图报告或 `artifacts/` 证据。
