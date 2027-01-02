# TradeMind 路线图

项目以 AI 商品运营和多平台跨境 ERP 为主线。当前交付及功能验收见[维护状态](PROGRESS.md)，正式版本变化见 [CHANGELOG](../CHANGELOG.md)。以下方向不预设发布版本或交付日期。

## 维护优先级

1. **保障已有业务。** 优先修复数据正确性、租户隔离、权限、稳定性和恢复问题。保持[采集与平台接入](provider.md)、[AI 商品运营](AI_OPERATION_WORKBENCH_DESIGN.md)和[客服回复](CUSTOMER_AI_REPLY_SUGGESTION_DESIGN.md)的人工确认与失败处理边界。
2. **保持 ERP 各环节可核对。** 按[已实现范围](ERP_ARCHITECTURE.md#当前已实现范围)维护采购、库存、履约、售后、结算和经营分析。存量库存写入按[兼容迁移规则](ERP_ARCHITECTURE.md#库存兼容迁移)逐步收敛，保留历史差异。
3. **降低升级风险。** 持续维护[部署说明](docker-deployment.md)、[数据库迁移](MIGRATION_LOCK_DESIGN.md)、[多租户运维](MULTI_TENANT_OPERATIONS.md)和[灾难恢复](DISASTER_RECOVERY_PLAN.md)，复查受影响的升级与回滚路径。

## 待独立评审的方向

- **平台接入**需按平台与能力分别评审新增 Provider、平台售后同步、换货、真实支付退款与平台结算。
- **财务扩展**以现有本地应收应付、费用归属和收付核对为基础，单独评审完整结算、会计凭证和更复杂的核算。
- **仓储与自动化**涉及独立 WMS 或 OMS、复杂 BI、自动化规则、自动补货和自动上架。这些能力均需明确业务范围与授权。

具体扩展以[ERP 架构与非目标](ERP_ARCHITECTURE.md#当前非目标)为准。接入真实平台前另行核对[生产能力边界](PRODUCTION_CAPABILITY_BOUNDARY.md)与[验收要求](PRODUCTION_MANUAL_ACCEPTANCE_CHECKLIST.md)。
