# TradeMind 文档中心

[当前维护状态与功能验收](PROGRESS.md) · [版本变化](../CHANGELOG.md) · [路线图](roadmap.md) · [文档维护规范](#文档维护规范)

## 常用入口

| 我要做什么 | 从这里开始 |
| --- | --- |
| 本地运行或演示 | [开发环境](development.md) · [环境变量与运行参数](env.md) · [演示数据](DEMO_DATASET.md) · [初始化](DEMO_SEEDING_GUIDE.md) · [演示流程](DEMO_SCRIPT.md) |
| 部署或升级 | [Docker 部署](docker-deployment.md) · [正式发布](docker-deployment.md#正式发布) · [旧镜像迁移](docker-deployment.md#旧-package-迁移清单) · [数据库迁移与启动锁](MIGRATION_LOCK_DESIGN.md) |
| 了解业务 | [仪表盘与运营总览](DASHBOARD_OVERVIEW_DESIGN.md) · [AI 商品运营](AI_OPERATION_WORKBENCH_DESIGN.md) · [ERP 业务范围](ERP_ARCHITECTURE.md#当前已实现范围) · [客服中心](CUSTOMER_SERVICE_CENTER_DESIGN.md) |
| 设置企业与权限 | [多租户架构](MULTI_TENANT_ARCHITECTURE.md) · [用户与权限矩阵](RBAC_PERMISSION_DESIGN.md) · [店铺授权](STORE_PERMISSION_DESIGN.md) · [安全控制](MULTI_TENANT_SECURITY.md) · [安全政策](../SECURITY.md) |
| 开发与集成 | [系统架构](architecture.md) · [模块边界](architecture/module-boundaries.md) · [API 契约](api.md) · [MCP](mcp.md) · [Provider 扩展](provider.md) · [实现模板](provider-template.md) |
| 复查变更 | [任务检查清单](task-checklist.md) · [权限用例](SECURITY_PERMISSION_CHECKLIST.md) · [多租户用例](MULTI_TENANT_ACCEPTANCE.md) · [人工验收清单](PRODUCTION_MANUAL_ACCEPTANCE_CHECKLIST.md) |
| 评估生产放行 | [能力边界](PRODUCTION_CAPABILITY_BOUNDARY.md) · [预生产架构](PREPRODUCTION_ARCHITECTURE.md) · [风险登记](PRODUCTION_RISK_REGISTER.md) · [数据库回滚](DATABASE_ROLLBACK_BOUNDARY.md) · [灾难恢复](DISASTER_RECOVERY_PLAN.md) |
| 排查故障 | [可观测性](OBSERVABILITY_ARCHITECTURE.md) · [服务目标](SLO.md) · [故障处理手册](runbooks/) · [多租户运维](MULTI_TENANT_OPERATIONS.md) |

## 业务专题

- **采集与 AI**　[自定义采集规则](custom-collect-rules.md) · [1688 常见问题](collector-1688-pitfalls.md) · [批量文案](BATCH_AI_TEXT_OPERATION_DESIGN.md) · [批量图片](BATCH_AI_IMAGE_OPERATION_DESIGN.md) · [图片异常恢复](AI_IMAGE_WARNING_RECOVERY_GUIDE.md) · [结果应用](AI_RESULT_APPLY_IDEMPOTENCY.md) · [撤销](AI_RESULT_UNDO_DESIGN.md)
- **刊登**　[多平台刊登](MULTI_PLATFORM_PUBLISHING_DESIGN.md) · [防重复提交](PUBLISH_IDEMPOTENCY_DESIGN.md) · [批次迁移](PUBLISH_BATCH_MIGRATION.md)
- **订单**　[订单中心](ORDER_CENTER_DESIGN.md) · [SKU 匹配](ORDER_SKU_MATCHING_UX.md) · [同步可靠性](ORDER_SYNC_RELIABILITY.md) · [部分成功](ORDER_SYNC_PARTIAL_SUCCESS_UX.md) · [异常处理](ORDER_EXCEPTION_WORKBENCH_DESIGN.md)
- **库存**　[库存中心](INVENTORY_CENTER_DESIGN.md) · [一致性](INVENTORY_CONSISTENCY_DESIGN.md) · [扣减记录](INVENTORY_DEDUCTION_RECORDS.md) · [同步](INVENTORY_SYNC_UX.md) · [失败任务](INVENTORY_FAILURE_TASKS.md)
- **采购、履约与财务**　[业务状态机](ERP_ARCHITECTURE.md#状态机) · [数据约束](ERP_ARCHITECTURE.md#核心数据约束) · [库存迁移](ERP_ARCHITECTURE.md#库存兼容迁移) · [运营与核算口径](ERP_ARCHITECTURE.md#运营读取边界)
- **客服**　[消息同步](CUSTOMER_MESSAGE_SYNC_UX.md) · [消息去重](CUSTOMER_MESSAGE_IDEMPOTENCY.md) · [AI 回复](CUSTOMER_AI_REPLY_SUGGESTION_DESIGN.md) · [失败任务](CUSTOMER_FAILURE_TASKS.md)

<details>
<summary>抖店接入、回调与受控验收</summary>

- [Provider 架构](DOUYIN_PROVIDER_ARCHITECTURE.md) · [能力限制](DOUYIN_CONTRACT_CAPABILITY_GATE.md) · [授权与令牌](DOUYIN_OAUTH_AND_TOKEN_LIFECYCLE.md) · [错误分类](DOUYIN_ERROR_CLASSIFICATION.md)
- [类目](DOUYIN_CATALOG_SYNC_DESIGN.md) · [图片上传](DOUYIN_IMAGE_UPLOAD_DESIGN.md) · [草稿映射](DOUYIN_PRODUCT_DRAFT_MAPPING.md) · [草稿幂等](DOUYIN_PRODUCT_DRAFT_IDEMPOTENCY.md)
- [订单](DOUYIN_ORDER_SYNC_DESIGN.md) · [订单回调](DOUYIN_ORDER_WEBHOOK_UPSERT_DESIGN.md) · [库存](DOUYIN_INVENTORY_ADAPTER.md) · [客服](DOUYIN_CUSTOMER_ADAPTER.md) · [重复数据修复](DOUYIN_DUPLICATE_DATA_REPAIR.md)
- [Webhook](DOUYIN_WEBHOOK_ADAPTER.md) · [应用密钥绑定](DOUYIN_WEBHOOK_APP_SECRET_BINDING.md) · [店铺识别](DOUYIN_WEBHOOK_SHOP_RESOLUTION.md) · [租户隔离](DOUYIN_WEBHOOK_TENANT_ISOLATION.md)
- [验收预检](DOUYIN_E2E_PRECHECK_GUIDE.md) · [端到端清单](DOUYIN_E2E_CHECKLIST.md) · [生产操作](DOUYIN_PRODUCTION_RUNBOOK.md) · [回滚](DOUYIN_ROLLBACK_RUNBOOK.md)

</details>

## 工程与运维

- **协作**　[贡献指南](../CONTRIBUTING.md) · [分支与 PR](branching.md) · [模块关联索引](module-map.md) · [AI 工作流](ai-workflow.md) · [AI 编码规则](ai-coding-rules.md) · [Cursor 规则](cursor-rules-usage.md)
- **管理端**　[页面文案规范](ui-copywriting.md) · [空状态](GLOBAL_EMPTY_STATE_GUIDE.md) · [导航权限](GLOBAL_NAV_PERMISSION_DESIGN.md) · [工作台链接与筛选](WORKBENCH_URL_STATE_DESIGN.md) · [配置状态](CONFIG_STATUS_CENTER_DESIGN.md)
- **租户与审计**　[多租户迁移](MULTI_TENANT_MIGRATION.md) · [操作审计](OPERATION_AUDIT_DESIGN.md) · [密钥管理](SECRET_MANAGEMENT_GUIDE.md)
- **开源协作**　[仓库展示](github-repo-presentation.md) · [发布前展示检查](open-source-presentation-checklist.md) · [赞助](sponsor.md)

<details>
<summary>任务可靠性、生产配置与存储</summary>

- [任务可靠性](TASK_RELIABILITY_DESIGN.md) · [租约与心跳](TASK_LEASE_AND_HEARTBEAT_DESIGN.md) · [过期 Worker 防护](STALE_WORKER_PROTECTION.md) · [多实例安全](MULTI_INSTANCE_SAFETY.md)
- [并发写入](CONCURRENT_WRITE_SAFETY.md) · [幂等设计](IDEMPOTENCY_DESIGN.md) · [业务幂等接入](DOMAIN_IDEMPOTENCY_INTEGRATION.md) · [Provider 故障处理](PROVIDER_RESILIENCE_DESIGN.md) · [熔断与限流](CIRCUIT_BREAKER_AND_RATE_LIMIT.md)
- [Webhook 接收](WEBHOOK_HTTP_RECEIVER_DESIGN.md) · [验签与防重放](WEBHOOK_SIGNATURE_AND_REPLAY_PROTECTION.md)
- [环境配置](ENVIRONMENT_PROFILE_GUIDE.md) · [生产配置](PRODUCTION_CONFIGURATION_DESIGN.md) · [域名与 HTTPS](PRODUCTION_DOMAIN_HTTPS_GUIDE.md) · [CORS](CORS_PRODUCTION_GUIDE.md) · [Nginx](NGINX_PRODUCTION_GUIDE.md) · [systemd](SYSTEMD_DEPLOYMENT_GUIDE.md)
- [生产存储](STORAGE_PRODUCTION_DESIGN.md) · [公网 URL](STORAGE_PUBLIC_URL_GUIDE.md) · [可访问性检查](STORAGE_PUBLIC_CHECK_GUIDE.md)

</details>

## 文档维护规范

**每项事实只在一处维护。** 先查[模块关联索引](module-map.md)，按[变更类型](ai-coding-rules.md#必须同步更新文档的场景)找到负责说明该行为的文档。其他页面链接到对应章节。

| 内容 | 写在哪里 | 更新方式 |
| --- | --- | --- |
| 产品能力、快速开始 | [中文首页](../README.md)和[英文首页](../README.en.md) | 同步用户可见的能力、命令和入口。版本变化写入 [CHANGELOG](../CHANGELOG.md)。 |
| 当前范围、功能签收、仍有效的限制 | [维护状态](PROGRESS.md) | 原位替换失效结论。保留未解决的风险和限制，移除已解决的待办。历史从 Git 查询。 |
| 使用步骤、配置、契约、故障处置 | 对应专题或[运维手册](runbooks/) | 写清适用范围、前提、操作和预期。涉及写入时说明权限、副作用和恢复方法。 |
| 计划与设计 | [路线图](roadmap.md)或模块设计 | 分开写已实现能力和待评审方案。[历史方案](superpowers/)中的版本和勾选项不作为当前发布或签收依据。 |
| 回归步骤与验证结果 | 可复用清单、PR、发布工单 | 清单只写条件、步骤和预期。具体版本、环境、结果及脱敏证据留在 PR 或工单。 |

### 验收记录

1. 维护者明确确认后，才在[功能人工验收](PROGRESS.md#功能人工验收)更新确认日期和适用范围。专项清单链接到此处，空复选框供下次复查使用。
2. 后续变更在 PR 或工单写明受影响的功能与关联流程、复查步骤和结果。区分已通过、未通过、待验收和受阻，记录失败或受阻原因。原有签收不覆盖新行为，纯文档修订不重置功能验收。
3. 分开记录本地实际检查、交由 CI 的回归、功能人工验收和目标环境放行。部署、真实平台读写、灰度、备份恢复与回滚分别按[生产边界](PRODUCTION_CAPABILITY_BOUNDARY.md)核对。

### 提交前自查

- 优先更新已有章节。独立主题才新建文件，按内容命名并补上本页入口。通用指南沿用 `kebab-case.md`，模块设计沿用 `DOMAIN_DESIGN.md`，故障手册放在 `runbooks/`。
- 合并重复说明时保留仍有效的限制和恢复步骤。移动文件或改标题时同步修正所有引用与锚点。
- 对照代码、配置和工作流核对命令、字段、权限与默认值。使用仓库相对链接，不写本机路径、密钥、业务数据、临时日志或单次验收报告。
- 在仓库根目录运行 `pwsh -NoProfile -File scripts/check-doc-links.ps1` 和 `git diff --check`，另行核对本次修改的相对链接和标题锚点。
