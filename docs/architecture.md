# 架构设计

TradeMind 采用 monorepo 组织，核心由 Go backend、React admin、Node collector、PostgreSQL 与 Redis 组成。

## 总体架构

```text
React + Ant Design Pro Admin
        ↓
Go Gin API
        ↓
PostgreSQL + Redis
        ↓
Node Playwright Collector
```

## 目录职责

```text
backend/    Go Gin API、业务模块、Provider、数据库迁移、队列 Worker
admin/      React + TypeScript + Ant Design Pro 管理后台
collector/  Node.js + TypeScript + Playwright 商品采集服务
docs/       项目文档
scripts/    本地开发编排脚本
```

## 后端分层

- `handler`：处理请求参数、鉴权上下文与响应。
- `service`：编排业务流程与事务。
- `providers`：封装 AI、存储、图片、平台、采集等外部能力。
- `modules`：按业务域组织认证、设置、商品、采集、AI、图片、店铺、订单、客服等模块。
- `queue` / worker：处理采集、图片、订单同步、客服同步、刊登、库存同步等异步任务。

## 管理端分层

- 页面使用 React + TypeScript。
- 表格优先使用 ProTable。
- 表单优先使用 ProForm。
- API 请求统一放在 services。
- 敏感配置展示必须脱敏。
- 前端不直接调用第三方 AI、平台或存储 API。

## 采集服务

Collector 是独立 Node.js 服务：

- 使用 Playwright 打开页面并解析商品数据。
- 不直接操作主业务数据库。
- 通过 HTTP 与 Go backend 通信。
- 每个采集源以 Collector Provider 形式接入。

## 数据与队列

- PostgreSQL 是默认数据库。首次接入保留旧库兼容流程，之后仅按序执行 [backend/migrations](../backend/migrations/) 中未登记的 SQL。规则见[版本化 SQL 迁移与启动锁](MIGRATION_LOCK_DESIGN.md)。
- Redis 用于异步任务队列、租约与部分状态协调。
- 敏感配置通过后端 AES-GCM 加密存储。

### 数据库对象命名

持久化表、索引、约束和触发器使用业务领域命名，不使用开发阶段、批次或验收编号。库存读取与 SKU 绑定使用 `inventory_*`、`sku_*`、`manual_binding_*`；平台凭据与 OAuth 使用 `platform_*`；生产保护控制使用 `production_*`。

旧版 `p9_*` / `p10_*` 表、历史图像任务子表 `ai_image_task_items` 以及带 `p7` 阶段号的性能索引，会在 `AutoMigrate` 创建当前模型前执行事务内原地重命名；图像任务子表的当前名称为 `image_task_items`。数据、主键和外键关系保持不变，关联索引、约束、触发器及不可变保护函数同步改名。旧名和新名同时存在时默认拒绝启动；唯一例外是同一表上的旧名与当前名索引经 `pg_get_indexdef` 确认除索引名外完全等价，此时只删除旧名重复索引。唯一性、表、访问方法、列、表达式或条件不同的索引仍 fail closed，禁止自动合并或覆盖数据。

该重命名不兼容仍引用旧表名的历史后端二进制。生产部署必须先备份并使用维护窗口或协调发布，确保迁移期间不混跑新旧后端；回滚应用版本前必须先执行经审核的反向表名迁移。

## 安全原则

用户、角色、店铺授权、密码和会话变更由 service 持有数据库事务，成功审计与业务数据一同提交。SQL 安全版本使旧令牌和会话在撤权后失效；OAuth 刷新还以店铺 TokenVersion 阻止旧回调覆盖撤销。AI 批次、图片任务及其商品/文件关联遵循相同租户边界；历史批次仅在完整子任务证据一致时回填归属，无法证明的行保持隔离。权限覆盖及迁移边界见 [RBAC 设计](RBAC_PERMISSION_DESIGN.md)。

- 不在代码中写死 API Key、Token、Secret、平台凭证。
- 日志禁止输出完整密钥、密码、Cookie、Token。
- AI、存储、平台能力必须由后端 Provider 调用。
- AI 客服默认只生成建议，外发必须人工确认。

## ERP 领域扩展

ERP 采用仓库、物流、供应商、采购、销售售后、结算和库存等明确领域模块渐进扩展。`logistics` 只维护租户级本地渠道与确定性费率规则；`shipping_channels`、`shipping_rate_templates` 保存可变主数据，订单模块用 `fulfillment_wave_freight_quotes` 保存人工确认的不可变版本快照，且不调用承运商。采购单、收货和采购退货状态机由 `procurement` 编排，订单明细级仅退款/退货退款由 `salesreturn` 编排，库存变化必须通过 `inventory` 领域事务内接口写入余额、不可变流水和兼容聚合库存。`settlement` 只接收人工确认的本地 CSV 并保存不可变平台费用事实，`profitability` 通过注入的只读契约消费 matched 费用，不直接拥有结算表。完整边界、状态机与库存迁移顺序见 [ERP 扩展架构](ERP_ARCHITECTURE.md)。

## 扩展方向

TradeMind 的主要扩展点包括：

- AI Provider
- Storage Provider
- Image Provider
- Platform Provider
- Collector Provider
- Prompt 模板
- 异步任务 Worker
