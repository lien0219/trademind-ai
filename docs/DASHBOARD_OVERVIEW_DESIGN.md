# Dashboard 运营总览设计（Phase F6）

## 定位

`/dashboard/product-operations`（菜单名 **运营总览**）是全项目运营入口，不是复杂 BI。

- 只读 DB 聚合，不调用外部平台 API
- 不自动同步订单 / 库存 / 发送客服
- 不加载 raw / Prompt / 平台 raw 大字段
- 可选模块独立降级。草稿完整性为主接口必需数据，读取失败返回 500，健康接口仍可返回其它模块。

## API

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/dashboard/product-operations` | 完整看板（KPI / 待办 / 漏斗 / 异常 / 最近动态） |
| GET | `/api/v1/dashboard/overview` | 模块化 overview + 10 张顶部卡片 |
| GET | `/api/v1/dashboard/todos` | 统一待办流（P0/P1/P2） |
| GET | `/api/v1/dashboard/health` | 子系统健康摘要 + 配置风险 |

## 顶部卡片（overview.cards）

1. 采集失败
2. 商品草稿
3. AI 待复核
4. 发布检查问题
5. 刊登任务异常
6. 订单异常
7. 库存异常
8. 客服待回复
9. 失败任务
10. 配置风险

每张卡片：`count` / `status` / `priority` / `link` / `emptyHint`。

## RBAC

- `admin` 仅聚合当前租户
- `operator` / `readonly`：按 `user_store_permissions` 过滤订单、客服、库存、刊登、商品（通过 platform config / publication 关联）
- 查询参数 `shopId` 可与 scope 叠加

## 模块

`backend/internal/modules/operationdashboard`

- `service.go` — 聚合逻辑
- `overview.go` — overview / todos / health
- `scope.go` — 店铺 scope 辅助

## 读取成本与诊断

设 N 为去重后的非空授权店铺数。原看板循环读取四类预警，每次至少一次分组计数和一次分页。当前按每批最多 128 店顺序读取，每批分别计算本地低库存及缺货、平台差异、最新同步失败。管理员未指定店铺按一批处理。以下是正常路径的代码推算，排除权限、设置读取和其他模块。

| 店铺数 | 原核心 SQL 下限 | 新汇总 SQL |
| --- | ---: | ---: |
| 1 | 8 | 3 |
| 50 | 400 | 3 |
| 129 | 1032 | 6 |

库存策略每次聚合读一次。汇总不查分页明细、错误正文或变更日志。完整模式对有低库存的批次按需增加一条样本查询，跨批次合计最多 10 个候选，按批内 SKU 更新时间选取。无可用事件时间就不生成动态。样本无需代表全店最新事件的严格排名。计数成功、部分批次失败、全部失败及授权为空分别处理，样本失败不覆盖已完成计数。

看板总预算 20 秒，单次来源最多 4 秒，保留调用者更短的期限。可选来源扣除 500 毫秒回包余量后最多使用剩余时间的三分之一。没有余量就停止启动新的可选查询。父请求取消直接结束。慢读达到 1 秒或发生异常时，查看 `dashboard source` 的 `source`、`status`、`duration_ms` 和可用的 `traceId`。库存部分失败还记录批次数和样本是否失败。日志不写 SQL 参数、凭据或业务正文。配置组仅在一次构建中复用。

完整视图将采集商品数和新增数归入同一次商品条件聚合，文案、图片的失败次数和最近时间各合并读取。相较前版完整路径最多减少 4 条 SQL。草稿完整性与下钻共用表达式，每个候选商品的 SKU 检查合并为一个相关聚合。汇总省略动态与卡片时间，健康仅需阻塞数时省略其他草稿投影。查询数按源码路径统计，计划中的扫描次数和临时文件量需要独立核验。

隔离 PostgreSQL 测试 `TestInventoryPostgresDashboardAggregatePlans` 构造 129 店、258 条刊登、516 个绑定和含热点绑定的 2572 条历史任务，再加入 505 条订单同步失败、部分成功订单、256 个草稿、1024 个规格和 512 张图片。对库存、失败任务、订单异常及商品完整性的实际参数化语句执行 `EXPLAIN (ANALYZE, BUFFERS, TIMING OFF, FORMAT JSON)`。递归核对访问的关系、输出行数，记录关系节点返回行数乘循环次数、排序节点、共享缓冲、临时块和执行时长。该行数不含被过滤的每一行。测试不限定连接算法或扫描类型，同时核对跨来源深页、游标、513 项授权过滤和草稿完整性计数。检查已有刊登 SKU、租户、状态和时间索引后保留现有迁移。没有本地隔离库实测，执行计划与结果交由 CI。生产 p95、并发吞吐、索引写放大和迁移锁影响须另行验证。

## 前端

- 页面：`admin/src/pages/Dashboard/ProductOperations/index.tsx`
- 服务：`admin/src/services/dashboard.ts`
- 兜底：`admin/src/constants/dashboardDefaults.ts`
