# 库存中心设计（Phase F3）

## 路由

| 路径 | 说明 |
| --- | --- |
| `/inventory` | 库存中心主入口（SKU 维度汇总） |
| `/inventory/alerts` | 库存预警 |
| `/inventory/deductions` | 库存扣减记录（原 `/inventory/effects` 重定向至此） |
| `/inventory/sync-tasks` | 平台库存同步任务 |
| `/inventory/sync-batches` | 同步批次 |
| `/inventory/logs` | 本地库存流水 |

## API

- `GET /api/v1/inventory` — 库存中心列表（keyword / stockStatus / skuBindStatus / syncStatus / hasException 等）
- `GET /api/v1/inventory/alerts` — 预警列表
- `GET /api/v1/inventory/effects` — 扣减/回滚影响记录
- `GET /api/v1/inventory-sync/tasks` — 同步任务

## 字段

库存中心每行对应一个 **本地 product_sku**，展示：

- 本地库存取 `product_skus.stock` 兼容投影。仓库可售为各仓在手扣残次后下限为零，可用再扣预占并按仓取零下限，在途不计入可用。分仓过滤只选有该仓余额的 SKU。
- 预警阈值、库存状态
- SKU 绑定状态（bound / unbound / ambiguous / none）
- 平台同步状态摘要
- 最近扣减、最近同步、异常数量

## 预警、平台差异与批量范围

- 预警使用本地投影，平台差异对比相同刊登上的平台数量。空库存沿用零值投影，零或负数归缺货。正数且不高于有效安全线归低于安全线。其余正数不高于预警线归低库存。显式 `low_or_out` 只合并低库存和缺货，独立于通知开关。店铺阈值为零时保留零，仅在未配置时回退。
- 全店管理员未指定店铺按 SKU 计，受限范围或指定店铺按店铺与 SKU 计，重复刊登只增加展开项。筛选平台、店铺、商品和绑定必须一致，排除已删除刊登、已删除店铺和错误归属。每个绑定按创建时间取最新任务，同刻失败优先，再按 ID 排序。后续排队或成功覆盖旧失败。
- 批量同步按选中行提交 `publicationSkuIds` 和 `productSkuIds` 的交集，保留已应用的平台和店铺。受限账号从预警创建批次必须指定店铺或刊登 SKU。店铺可写范围由服务端重查。预警线是全局 SKU 属性，批量预览与提交排除范围外仍有有效刊登的 SKU，单店覆盖不随之修改。重新加载清空选择和预览。单行全局编辑仅在有商品写权限且未按店铺或平台收窄的企业管理员视图展示，避免将店铺覆盖值写入全局。商品接口在更新时核对企业、可操作店铺和有效刊登，单行与批量均按更新语句读到的库存计算状态。
- 创建同步批次时，同一请求内仅复用店铺与平台的校验结果，不保存解密后的凭据。失败重试按租户、店铺、任务、原批次、失败状态和更新时间条件更新。勾选重试在同一条语句变更归属和状态，成功后才交给原有调度逻辑。多条任务依次处理，遇到并发冲突应刷新核对已处理项。
- 同步任务列表先过滤店铺再计数，批次全量可见才允许查看全批信息，整批重试要求所有成员可操作。单任务只允许从失败状态条件更新，重复提交遇到已变更状态会拒绝。人工验收应拦截写请求，核对取消时零请求、确认时仅一次且绑定 ID 与选择一致。

## 原则

- 不自动同步平台库存
- 不自动补货、不创建采购单
- 技术字段默认折叠（详情 Drawer / 技术详情 Tab）
- 状态全部中文化

## 深链

- 订单详情 `?tab=inventory` → 库存影响 Tab
- `/inventory?productSkuId=:skuId` → 定位 SKU
- `/inventory/deductions?orderId=:orderId` → 订单扣减记录
- `/inventory/sync-tasks?productSkuId=:skuId&id=:taskId` → 同步任务

## 权限（F3 轻量 RBAC）

- 读取、调整和同步分别校验对应业务权限，店铺写入要求可操作授权。
- `readonly`：仅查看；后端拒绝 adjust-stock / sync / retry
