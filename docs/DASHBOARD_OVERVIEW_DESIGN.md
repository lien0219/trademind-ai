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

看板总预算 20 秒，单次来源读取预算 4 秒，保留调用者更短的期限。排查时先查看 `dashboard source` 的来源、耗时、超时与失败标记及 `dashboard inventory incomplete` 的失败批次数。禁止记录密钥、明文配置、原始 SQL 参数或平台错误正文。配置组只在一次同步构建期间复用，跨请求重新读取。

先核对刊登 SKU 外键、同步任务刊登 SKU、租户店铺和状态时间索引。隔离 PostgreSQL 套件对实际参数化统计语句执行 `EXPLAIN (FORMAT JSON)`，只检查聚合根节点与输出行数。评估索引时还需在授权的代表性数据副本中对比 `EXPLAIN (ANALYZE, BUFFERS)` 的扫描行数、排序落盘、缓冲区读取，以及端到端 p95。小样本执行计划和 SQL 条数无法证明生产容量。

## 前端

- 页面：`admin/src/pages/Dashboard/ProductOperations/index.tsx`
- 服务：`admin/src/services/dashboard.ts`
- 兜底：`admin/src/constants/dashboardDefaults.ts`
