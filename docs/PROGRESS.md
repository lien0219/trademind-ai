# TradeMind 当前维护状态

## 功能人工验收

**现有功能已全部通过人工验收。** 维护者于 2027-01-02 确认，范围包括截至该日已交付的功能、页面和业务流程。后续新增或修改的行为按影响范围单独验收，在对应 PR 或工单记录结果。

项目处于生产维护阶段，优先保障稳定性、安全和数据正确性。ERP 按明确批准的业务范围逐步扩展，详见[路线图](roadmap.md)。

## 维护重点

| 范围 | 维护时要保留的行为 | 依据 |
| --- | --- | --- |
| 仪表盘与运营总览 | 仪表盘按 UTC 分日，经营日报按企业时区分日。实时汇总受店铺授权约束，缺失数据不能当作零值。 | [看板与统计口径](DASHBOARD_OVERVIEW_DESIGN.md) |
| 账号与企业 | 区分平台与租户权限，浏览器本地登录不计入服务端活跃会话。切换企业、停用成员或撤权后复核旧会话和店铺范围。 | [租户隔离](MULTI_TENANT_SECURITY.md) · [权限矩阵](RBAC_PERMISSION_DESIGN.md) |
| 商品采集与 AI | 以采集服务实际可用能力决定入口。保留来源缺失字段、人工复核、应用与撤销记录。 | [采集与 Provider](provider.md) · [AI 工作台](AI_OPERATION_WORKBENCH_DESIGN.md) |
| 仓库、采购与履约 | 分开核对仓库余额、SKU 库存投影和平台库存。中断恢复不得重复扣减、收货或出库。 | [ERP 架构](ERP_ARCHITECTURE.md) · [库存一致性](INVENTORY_CONSISTENCY_DESIGN.md) |
| 结算与资金 | 收付、冲正和汇率按原始凭据追溯。历史缺口保留待核对，预测不计入已实现收付。 | [ERP 核算边界](ERP_ARCHITECTURE.md) · [API 契约](api.md) |
| 客服与 MCP | 人工确认、权限检查和任务审计继续生效。自动外发默认关闭，外部结果未知时先核对。 | [客服回复](CUSTOMER_AI_REPLY_SUGGESTION_DESIGN.md) · [MCP](mcp.md) |
| 页面与提示 | 遵循[页面文案规范](ui-copywriting.md)，按当前状态说明可执行的操作和风险。功能签收、部署记录与业务审核分开。 | [管理端主规范](../.agents/skills/frontend-design/SKILL.md#13-文案规范) |
| 配置与升级 | 按参数核对即时生效或重启生效。数据库结构变更追加版本化 SQL，升级前验证历史数据和恢复方案。 | [运行参数](env.md#运行参数) · [迁移与启动锁](MIGRATION_LOCK_DESIGN.md) |

## 发布与生产边界

- **自动化回归**按目标提交核对 [GitHub Actions](../.github/workflows/)。人工验收不证明 CI、安全扫描或性能测试通过。
- **部署与恢复**按目标环境和发布工单核对[独立预生产](PREPRODUCTION_ARCHITECTURE.md)、[多租户上线条件](MULTI_TENANT_ACCEPTANCE.md)及[备份恢复与回滚](DISASTER_RECOVERY_PLAN.md)。镜像发布不代表部署完成。
- **真实平台**沿用 [L0 默认边界](PRODUCTION_CAPABILITY_BOUNDARY.md)，`productionReady=false`，`productionAcceptancePassed=false`。真实凭据、联网、灰度和写入须分别满足[生产验收要求](PRODUCTION_MANUAL_ACCEPTANCE_CHECKLIST.md)。L3 仅允许经审批的单店运营任务保存抖店平台草稿，不授权正式上架、库存写入、自动业务重试或多店扩容。

按[文档维护规范](README.md#文档维护规范)原位更新本页。版本变化查 [CHANGELOG](../CHANGELOG.md)，历次修改查 Git 历史。
