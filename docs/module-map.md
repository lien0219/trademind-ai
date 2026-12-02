# 模块关联索引

本文件用于帮助开发者和 AI Agent 判断“改一个点时还要检查哪些关联内容”。遇到不确定的改动，先查本表，再读取对应代码和文档。

## 通用原则

- 改代码时同步检查配置、示例、Docker、CI、文档和前端展示。
- 改公共契约时同步检查调用方，不只改定义处。
- 涉及敏感字段时同步检查加密、脱敏、日志和 `SECURITY.md`。
- 涉及较大模块或阶段性能力时同步更新 `docs/PROGRESS.md`。

## 关联检查表

| 改动类型 | 必须检查 / 同步 |
| --- | --- |
| 环境变量 | `.env.example`、`docker-compose.yml`、`docker-compose.full.yml`、`docs/env.md`、`docs/development.md`、`docs/docker-deployment.md` |
| 启动命令 / pnpm 脚本 | `package.json`、`README.md`、`README.en.md`、`docs/development.md`、`.github/workflows/*.yml` |
| Docker 部署 / 镜像发布 | `deploy/IMAGE_VERSION`、`docker-compose.full.yml`、`deploy/production/compose.yml`、`deploy/scripts/deploy-production.sh`、`backend/internal/health`、`backend/internal/database/migration_lock.go`、服务 Dockerfile、`.env.example`、`docs/env.md`、`docs/docker-deployment.md`、`scripts/release/validate-image-version.sh`、`scripts/release/validate-release-version.mjs`、`.github/workflows/docker.yml`、`.github/workflows/container-images.yml`、`.github/workflows/release.yml` |
| 后端 API | `backend/internal/api`、对应 handler/service/dto、`docs/api.md`、`admin/src/services`、`admin/src/types`、相关页面 |
| 用户、角色、店铺授权与撤权 | `backend/internal/modules/admin`、`adminuser`、`auth`、`operationlog`、`pkg/adminperm`、`pkg/passwordpolicy`、JWT、`database/migrate.go`、`shop` OAuth/state、`collectbrowserprofile` 租户迁移、Admin `Settings/Users`、`utils/password`、登录页、`OpsGroupLayout`、menuAccess/permission、RBAC/导航 E2E、隔离 PostgreSQL/Redis、`RBAC_PERMISSION_DESIGN.md`、`SECURITY_PERMISSION_CHECKLIST.md`；检查同事务/拒绝审计、安全版本、旧会话/Refresh、最后管理员竞争、删除与角色分配竞争、系统/有成员角色删除保护、新密码规则与安全随机/复制、未知/停用/跨租户角色、bootstrap 恢复身份、注册入口和权限目录失败时的禁用状态。 |
| 多租户生命周期、成员、邀请与切换 | `backend/internal/modules/admin/tenant.go`、`tenant_invitation.go`、`tenantmgmt`、`auth/tenant*`、`auth/session_service.go`、`middleware/jwt.go`、`pkg/adminperm`、`pkg/tasktenant`、`database/migrate.go`、`migrate_tenant_memberships.go`、`migrate_tenant_security.go`、`admin/src/pages/Platform/Tenants`、`admin/src/pages/Tenant`、`admin/src/components/layout/AppTopNav.tsx`、`admin/src/services/tenants.ts`、`tests/contracts`、隔离 PostgreSQL/Redis、`MULTI_TENANT_*.md`；检查服务端 tenant 来源、有效 membership 与租户状态、并行租户 RBAC/店铺授权、最后管理员保护、邀请 Token 单用/邮箱绑定、切换与旧 Session 撤权、生命周期并发/审计、跨租户 CRUD/聚合/导出、Worker/Webhook/文件/缓存边界、历史回填 tenant 0 规则、序列、备份恢复与人工验收。 |
| 统一返回 / 错误码 | `backend/internal/pkg/response`、所有调用方、`docs/api.md`、前端错误处理 |
| AI 批次 / 图片任务租户隔离 | `aioperationbatch`、`aiproductimage`、`imagetask/tenant_scope.go`、`operationdashboard`、`database/migrate_ai_operation_batch_tenant.go`、`admin/src/utils/menuAccess.ts`；检查批次和子任务、商品/图片/文件、Worker/租约/评分/清理的同租户条件，未知旧归属保留隔离、文字/图片权限分别授权，数据库迁移覆盖冲突与不完整证据。 |
| OAuth 刷新与撤销竞争 | `shop/oauth_refresh_fencing.go`、五个平台 bridge 与 Provider refresh、`platform.TestConnectionRequest.TokenVersion`、`operationlog`；凭据/状态/成功审计同事务，shop→token 锁顺序一致，过期刷新不能复活撤销结果；HTTP 和后台入口均需回归。 |
| 管理端页面 | `admin/config/routes.ts`、`admin/src/pages`、`admin/src/services`、`admin/src/types`、README 能力描述、相关 docs |
| 企业配置与个人偏好布局 | `Tenant/BusinessSettings`、`Tenant/PersonalPreferences`、`TmPageContainer`、`SectionCard`、`layoutTokens`、`admin/e2e/specs/tenant-management.spec.ts` / `localization.spec.ts`；页头与正文共用居中内容轨道，栅格必须铺满可用宽度，避免自动外边距导致收缩；检查五档视口及 1920 / 2560px 宽屏、控件最小可读宽度、标题栏上下净空与状态 / 历史操作对齐、提示与操作区间距；保留配置字段、版本、导入预览、权限与保存行为。 |
| 六语言与个人显示偏好 | `admin/src/i18n`、`components/LocaleBoundary`、`app.tsx`、`AppTopNav`、`Tenant/PersonalPreferences`、`utils/formatTime.ts`、`services/request.ts`、`tenantconfig/schema.go` / `personal.go`、`admin/e2e/specs/localization.spec.ts`、严格 i18n 审计；检查六语言资源、插值、热切换与持久化、过期租户响应、日期格式与时区、原始币种及 API 原始错误原因。翻译不能改变改密/预检/幂等分支；局部字典通过不能代表全站严格审计通过。 |
| 数据库模型 / 自动迁移 | `backend/internal/modules/**/model`、`backend/internal/database`、`docs/architecture.md`、`docs/PROGRESS.md` |
| ERP 仓库 / 库存账 / 订单库存 / 供应商 / 采购入库退货 / 销售售后 / 平台售后对账 / 退款执行 | `backend/internal/modules/warehouse`、`supplier`、`procurement`、`salesreturn`、`inventory/center_list.go`、`inventory/warehouse_stock.go`、`inventory/warehouse_ledger.go`、`inventory/order_inventory.go`、`inventory/order_warehouse_allocation.go`、`inventory/order_inventory_effect.go`、`inventory/warehouse_transfer.go`、`inventory/stocktake.go`、`order`、`ordersync`、`webhook`、`admin/src/pages/Procurement`、`admin/src/pages/SalesReturns`、`admin/src/pages/Inventory`、`admin/src/pages/Inventory/WarehouseLedger`、`admin/src/pages/Inventory/WarehouseTransfers`、`admin/src/pages/Inventory/Stocktakes`、`admin/src/pages/Orders`、`admin/src/pages/Orders/WarehouseAllocations`、`admin/src/services/procurement.ts`、`admin/src/services/salesReturns.ts`、`admin/src/services/inventory.ts`、`admin/src/services/orders.ts`、`admin/config/routes.ts`、数据库迁移、`adminperm`、API 契约、Admin E2E、`docs/ERP_ARCHITECTURE.md`；必须检查 tenant scope、店铺 view/operate scope、仓库范围、在手/预占/残次/在途/可售/可用语义、`product_skus.stock` 兼容投影、店铺 view/operate scope、仓库必选/平台默认仓、单订单单仓、金额最小单位、状态机 revision、候选快照 revision、补货建议快照 hash、收货/退货/调库/订单库存幂等、采购原收货及销售原扣减的累计可退额度与取消释放、退货审批/执行或收货分权、售后完成与资金结果分离、退款执行单/外部退款编号唯一、退款登记职责分离、平台终态确认、良品/残次品可售语义、仅退款零库存写、盘点快照与差异过账、预占/释放/出库/回补事务、库存 effect 和 movement 不可变性、已有 effect 后订单行/仓库锁定、平台同步行 ID/数量保留、平台售后事件键幂等与 payload hash、旧平台事件不回退快照、历史库存默认仓或待分配仓迁移、对账、物流包裹/事件租户隔离、权限/只读写请求安全和旧 `product_skus.stock` 兼容边界。补货建议重校验和草稿创建位于 `backend/internal/modules/procurement/replenishment_purchase_order.go`，Admin 人工确认位于 `admin/src/pages/Procurement/ReplenishmentSuggestions`；新增订单履约分仓候选与原子确认位于 `backend/internal/modules/order/warehouse_allocation.go` 和 `backend/internal/modules/inventory/order_warehouse_allocation.go`，订单履约对账查询位于 `backend/internal/modules/order/fulfillment_reconciliation.go`，物流事件位于 `backend/internal/modules/order/tracking_events.go`，平台售后快照和事件账本位于 `backend/internal/modules/salesreturn/platform_after_sale.go`，退款执行聚合、状态机和平台复核位于 `backend/internal/modules/salesreturn/refund_execution.go`；Admin 提供补货建议人工确认、履约分仓、分仓库存中心、平台售后只读对账及退款执行工作台，并保留订单/本地售后深链。 |
| 订单仓内履约 / 拣货波次 / 出库扫描复核 / 履约成本快照 / 本地运费试算 / 本地单据中心 | `backend/internal/modules/logistics`、`backend/internal/modules/order/fulfillment_wave_*`、`backend/internal/modules/order/fulfillment.go`、`backend/internal/modules/order/cost_snapshot.go`、`backend/internal/modules/order/router.go`、`backend/internal/modules/supplier/service.go` 的成本只读契约、`backend/internal/database/migrate.go`、`admin/src/pages/Orders/LogisticsChannels`、`admin/src/pages/Orders/FulfillmentWaves`、`admin/src/pages/Orders/FulfillmentPackVerification`、`admin/src/pages/Orders/FulfillmentDocuments`、`admin/src/pages/Orders/WarehouseAllocations`、`admin/src/services/logistics.ts`、`admin/src/services/fulfillmentWaves.ts`、路由/菜单权限、API 契约、后端测试、Admin 单元测试与 E2E、`docs/api.md`、`docs/ERP_ARCHITECTURE.md`；必须检查 tenant/store scope、同仓整单预占、目的国家/区域/邮编快照、渠道与模板编码不可变、整数最小货币单位、重量区间和起始千克计费、费率模板 revision、显式试算与人工选择、不可变报价快照、报价后称重/承运商变化重新确认、不可变订单/规格及版本化单据快照、履约成本快照与库存/发货/幂等事务原子性、每订单项唯一、来源候选审计、成本缺口不阻断发货、历史已履约订单不回填当前价格、快照 hash、库位/条码绑定快照、订单/逐件商品/面单扫描、完整数量校验、扫描审计不可变性、打印发起与重打原因审计、历史波次兼容、活动波次唯一归属、revision、动作与完成运行幂等、缺货阻断打包、部分完成持久化、直接履约旁路、取消保留预占、只读写请求安全以及 L0 下无 FIFO/移动加权/自动换汇/会计 COGS、无官方承运商面单/运单申请/打印机控制、无真实物流/平台写、无 Worker/自动重试/跨仓拆单。 |
| 平台结算账单 / 订单费用对账 | `backend/internal/modules/settlement`、`backend/internal/api/router.go`、`backend/internal/database/migrate.go`、`backend/internal/pkg/adminperm`、`admin/src/pages/Finance/SettlementReconciliation`、`admin/src/services/settlement.ts`、Finance 路由/菜单、API 契约、Admin 单元测试与 E2E、`docs/api.md`、`docs/ERP_ARCHITECTURE.md`；必须检查 tenant/store view/operate scope、预览零写入、2 MiB/1000 行限制、严格 CSV 表头、文件 SHA-256、幂等确认、外部交易号唯一与内容冲突、不可变交易、调整/冲正追加语义、整数最小货币单位、JavaScript 安全整数、交易金额关系、同订单多交易聚合、`matched|pending|mismatch|blocked` 失败关闭、导出 5000 组上限与公式注入防护，以及无真实平台/支付/银行调用、自动修复、付款、凭证、Worker 或重试。 |
| 仓库操作费率 / 订单费用台账 | `backend/internal/modules/warehousefee`、`backend/internal/modules/order/warehouse_fee_contract.go`、`backend/internal/api/router.go`、`backend/internal/database/migrate.go`、`backend/internal/pkg/adminperm`、`admin/src/pages/Finance/WarehouseFees`、`admin/src/services/warehouseFees.ts`、Finance 路由/菜单、API 契约、后端单元与 PostgreSQL 并发测试、Admin 单元测试与 E2E、`docs/api.md`、`docs/ERP_ARCHITECTURE.md`；必须检查 tenant/store view/operate scope、已履约且已打包复核的唯一最新事实、订单与费率币种一致、预览零写入、费率和波次 revision、计算 hash、订单与幂等键唯一、不可变快照、调整净额非负、一次性冲正、JavaScript 安全整数、失败重试稳定幂等键，以及无历史回填、每日仓储租金、WMS/仓储商、自动登记、换汇、应付、凭证、真实写入、Worker 或重试。 |
| 订单广告费用归属账 | `backend/internal/modules/advertisingfee`、`backend/internal/api/router.go`、`backend/internal/database/migrate.go`、`backend/internal/pkg/adminperm`、`admin/src/pages/Finance/AdvertisingFees`、`admin/src/services/advertisingFees.ts`、Finance 路由/菜单、API 契约、后端单元与 PostgreSQL 并发测试、Admin 单元测试与 E2E、`docs/api.md`、`docs/ERP_ARCHITECTURE.md`；必须检查 tenant/store view/operate scope、严格 CSV 表头、2 MiB/1000 行限制、店铺 IANA 时区、支付日与已支付/部分退款且未取消条件、币种一致、稳定订单排序、整数余数守恒、预览零写入、文件/来源/计算 hash、店铺日费用与订单归属唯一、不可变导入/来源/归属、幂等确认、调整净额非负、一次性冲正、`excluded|included|unknown` 结算覆盖失败关闭、利润只读适配，以及无真实广告 API/授权、自动拉取、计划任务、换汇、凭证、自动过账、Worker 或重试。 |
| 承运商运费账单 | `backend/internal/modules/freightfee`、`backend/internal/api/router.go`、`backend/internal/database/migrate.go`、`backend/internal/pkg/adminperm`、`admin/src/pages/Finance/FreightFees`、`admin/src/services/freightFees.ts`、Finance 路由/菜单、API 契约、`docs/api.md`、`docs/ERP_ARCHITECTURE.md`；必须检查 tenant/store view/operate scope、严格 CSV 表头、2 MiB/1000 行限制、零写入预览、已履约店铺下承运商和运单唯一匹配、文件/计算 hash 与稳定幂等、不可变批次和每包裹唯一实账、调整净额非负、一次性冲正、JavaScript 安全整数、币种错配留档但不进利润，以及不接承运商 API/运单申请/换汇/Worker/重试。 |
| 跨币种预估利润报表 / 企业历史汇率 | `backend/internal/modules/profitability/fx.go`、`fx_handler.go`、`backend/internal/database/migrate.go`、`admin/src/pages/Finance/CurrencyReport`、`admin/src/services/fxReport.ts`；人工确认的租户级不可变汇率、精确换算、来源缺口失败关闭、汇率审计与六语言；仅对 V6 原始利润做只读汇总，不触发外部写入。 |
| 订单预估利润 / 费用缺口 | `backend/internal/modules/profitability`、`backend/internal/modules/order/cost_snapshot.go`、`backend/internal/modules/settlement` 的 matched 费用读取契约、`backend/internal/modules/advertisingfee` 的有效广告归属读取契约、`backend/internal/modules/warehousefee` 的有效费用读取契约、`backend/internal/modules/freightfee` 的完整包裹运费实账读取契约、`backend/internal/api/router.go`、`backend/internal/pkg/adminperm`、`admin/src/pages/Finance/OrderProfits`、`admin/src/services/profitability.ts`、Finance 路由/菜单、API 契约、Admin 单元测试与 E2E、`docs/api.md`、`docs/ERP_ARCHITECTURE.md`；必须检查 tenant/store scope、只读与导出权限分离、decimal 到整数最小货币单位的精确转换、JavaScript 安全整数、已履约订单只读不可变成本快照、历史快照缺失不回退当前目录、未履约目录价明确为估算、唯一有效供应商绑定、成本快照解析状态与来源时间、唯一活动波次运费事实、仅全部包裹覆盖且币种一致的承运商实账替代本地报价、部分覆盖继续本地估价并标记 pending、成功退款账实一致、仅 matched 平台费、结构/币种有效的已确认仓库操作费和明确 `excluded` 的有效广告归属进入已知贡献额，`included`/`unknown`/损坏或缺失事实保持失败关闭、已知贡献额与完整利润分离、公式版本 V6、派生状态/导出 5000 单上限、CSV 公式注入防护以及无 FIFO/移动加权/自动换汇/会计 COGS/自动分摊/真实结算/平台写/Worker。 |
| 异步任务 / 队列 | 任务 model/service/worker、Redis 配置、健康检查、`.env.example`、`docs/env.md`、任务中心页面 |
| AI Provider | `backend/internal/providers`、AI settings、Prompt 模板、调用记录、`docs/provider.md`、`docs/provider-template.md` |
| Storage Provider | Provider 接口、文件上传 API、settings.storage、本地/对象存储文档、`docs/provider.md` |
| Image Provider | 图片任务、队列、settings.image、任务页面、`docs/provider.md` |
| Platform Provider | 店铺授权、Token 加密、平台配置、订单/库存/客服调用方、`docs/provider.md`、`SECURITY.md` |
| AI 客服自动回复 | `customerchat` tenant setting/policy/run model、`customersync` 动态轮询与入站触发、独立 Redis Worker、平台客服 Provider、AI Prompt/Gateway、失败事件、操作日志、Admin 运行设置与店铺策略页、`.env.example`、`docs/env.md`、`docs/CUSTOMER_AI_REPLY_SUGGESTION_DESIGN.md` |
| 告警中心 / 外部通知 | 业务告警 `backend/internal/modules/taskcenter`、系统告警 `backend/internal/modules/alerting`、settings `alert_notify`、Admin `TaskCenter/Alerts`、可观测性概览、`adminperm`、`docs/api.md` |
| 可观测性 / 指标入口 / SLO | `backend/internal/pkg/metrics` 结构化快照、`backend/internal/modules/alerting` 窗口告警、`backend/internal/modules/observabilitymod` 概览与 SLO、可信代理/CIDR 配置、`deploy/nginx/*.conf`、Admin `Ops/Observability`、API 契约、`.env.example`、`docs/env.md`、`docs/docker-deployment.md` |
| 数据库备份 / 灾难恢复 | 云数据库自动备份、加密、保留、PITR 与告警，运维平台隔离恢复演练、RPO/RTO 证据和审批；TradeMind 仅保留 `docs/DISASTER_RECOVERY_PLAN.md`、数据库回滚边界、部署级预生产脚本与人工验收门槛，不提供 Admin/API 管理能力 |
| 多平台 / 批量刊登 | `backend/internal/modules/productpublish`、`backend/internal/database/migrate_product_publish_tenant.go`、`docs/MULTI_PLATFORM_PUBLISHING_DESIGN.md`、`docs/PUBLISH_BATCH_MIGRATION.md`、`docs/api.md`（batch-targets / batches）、`admin/src/pages/Product/PublishBatch*`、`admin/src/pages/Product/PublishTasks`、`admin/src/constants/publishLabels.ts`、`admin/src/constants/publishLimits.ts`、`adminperm`、相关 CI 测试；修改时检查 tenant/store scope、权限、事务与 staging/production fail-closed。 |
| 运营任务真实抖店草稿写 | `backend/internal/modules/operationtask` 冻结草稿/审批/尝试/outbox、`backend/internal/modules/productpublish` 唯一 Worker 写链与恢复、`backend/internal/modules/productioncontrol` allowlist/gray/kill switch、`backend/internal/config` L3 fail-closed 校验、`backend/internal/providers/platform/douyinshop`、Redis 与任务回收器、Admin 运营任务页、API 契约、PostgreSQL/Redis/Admin E2E CI、`docs/env.md`、`docs/api.md`、两份人工验收清单 |
| Collector Provider | `collector/src/providers/source1688/access-guard.ts` 仅包含 1688 认证与挑战识别；`shared/page-guard.ts` 保持平台无关；单条与批次 `useBrowserProfile` 默认匿名、只允许显式选择；Pinduoduo URL 在 Admin/backend/Collector 均必须校验为带正数 ID 的 Pifa 商品详情。运行边界：`collect/source_gate.go`（Redis 共享派发槽）、`collect/providers.go`（实时目录与只读回退）、`collector/src/browser/collect-attempt.ts`（断连/超时关闭本次任务页）、`backend/internal/pkg/metrics/collect.go`（固定标签）。原有边界：`collector/`、`backend/internal/modules/collect`、`backend/internal/modules/taskcenter/failureclassifier`、`backend/internal/modules/productcheck`（兼容占位 SKU 的来源标记与发布就绪阻断）、采集任务 API、队列、raw 原始数据、Admin `Collect/Hub` 与 `Collect/Tasks`、`admin/src/utils/pinduoduoUrl.ts`、`COLLECTOR_SERVICE_TOKEN`、HTTP 请求限制、URL/DNS/WebSocket 出站保护、Docker 内部网络、`tests/contracts/collector-providers.json`（Node/Go 目录契约）、`docs/provider.md`、**1688 改解析时必读 [`docs/collector-1688-pitfalls.md`](collector-1688-pitfalls.md)** |
| 安全 / 密钥 / Token | `backend/internal/modules/securitymod`、`backend/internal/pkg/adminperm`、`backend/internal/modules/auth`、`backend/internal/modules/operationlog`、`admin/src/pages/Settings/Security`、`backend/internal/testing/integration`、加密、脱敏、环境模板、`SECURITY.md`、相关 settings 文档；全局密钥轮换仅允许 tenant 0 的有效系统管理员且禁止委派，控制状态与成功审计同事务，PostgreSQL 事务锁串行化控制，审计完整性查询使用当前认证租户；检查失败回滚、拒绝审计、并发、旧会话撤权和无权前端零敏感请求。 |
| CI / 分支 / PR 流程 | `.github/workflows`、`docs/branching.md`、`CONTRIBUTING.md`、`.github/PULL_REQUEST_TEMPLATE.md` |
| 开源治理 | `README.md`、`README.en.md`、`docs/README.md`、`CHANGELOG.md`、`.github/*` |
| AI 工作流 / Agent 规则 | `AGENTS.md`、`docs/ai-workflow.md`、`docs/ai-coding-rules.md`、`docs/README.md`、`docs/cursor-rules-usage.md`、`.cursorrules`、`.cursor/rules/README.md`、必要时新增或更新 `.cursor/rules/*.mdc`、`CONTRIBUTING.md`、PR 模板 |

## 前后端联动

后端 API 或 DTO 变化时，必须检查：

- `admin/src/services/**` 的请求路径、方法、参数、响应字段。
- `admin/src/types/**` 或页面内类型定义。
- ProTable / ProForm 字段名、枚举、状态文案和空状态。
- `docs/api.md` 的接口契约。

## 配置联动

新增配置时优先判断配置归属：

- 部署级固定配置：进入唯一模板 `.env.example`，Docker 需要时同步 Compose。
- 可变业务配置：优先进入 settings 表和后台设置页。
- 敏感业务配置：存库时必须 AES-GCM 加密，前端展示必须脱敏。

## 文档联动

- README 只保留首页重点和入口。
- 细节放入 `docs/`，并在 `docs/README.md` 增加入口。
- 新增 AI 规则或关联说明时，同步 `AGENTS.md`、`docs/ai-workflow.md` 和 `.cursor/rules/README.md`。
- 重复出现的坑、质量门槛或工具协作经验，应写回对应 pitfalls、模块文档、`docs/PROGRESS.md` 或 AI 规则，避免只停留在单次对话。
# 预生产基础设施

预生产入口包括 `deploy/preproduction/compose.yml`、`deploy/scripts/*preproduction*`、`deploy/scripts/verify-application-images.sh`、`scripts/preproduction-contract.mjs` 与 `.env.example`。同时检查 `tests/workflow/preproduction.test.ts`、`Docker Config CI`、`docs/PREPRODUCTION_ARCHITECTURE.md`、`docs/env.md`、`docs/docker-deployment.md` 和生产人工验收清单。

## Production Credential / Read-only / Control Modules

Changes under `backend/internal/modules/platformcredential`, `inventoryread`, or `productioncontrol` must be checked with backend routing, migration, `adminperm`, metrics/redaction, config validation, API/provider/security docs, environment templates, CI regression, and `PRODUCTION_MANUAL_ACCEPTANCE_CHECKLIST.md`. `inventoryread` may depend on exported inventory Provider/calibration/audit contracts. The only approved production-write architecture is operation task -> immutable reviewed draft -> transactional outbox -> product-publish Worker -> Douyin platform draft. Direct Douyin create, traditional publish, multi-target/batch paths and legacy retry APIs must fail before writes. Online publish, inventory mutation, automatic business retry and multi-shop expansion require separate product approval and are not implied by L3.
