# 订单异常工作台设计（Phase F2）

## 路由

`/orders/exceptions?orderId=&exceptionType=`

## 异常类型

| 类型 | 来源 |
| --- | --- |
| sku_unmatched | 未绑定 `product_sku_id` |
| sku_ambiguous | 多候选待确认 |
| insufficient_stock / inventory_deduct_failed | 库存影响流水 |
| inventory_sync_failed | 库存同步任务失败 |
| order_sync_partial_failed | `order_sync_tasks.status=partial_success` |

## 汇总、列表和详情

看板与列表使用同一组五个来源分支，包括订单行及其当前匹配、歧义匹配、库存影响、库存同步和订单部分同步。库存影响区分库存不足、扣减失败、恢复失败。按来源创建时间筛选，排除已软删除订单，标记键包含租户、异常种类、来源类型及原始 ID。默认仅显示未处理、未忽略项。列表摘要保留业务范围内的开放数量，严重度、关键词和已处理视图的分页总数另算。

默认非空页先聚合再读取当前页，按更新时间、来源 ID、来源类型、异常种类降序。只在分页后关联店铺、订单、行和 SKU。选择标记或严重度需要额外计数。关键词包含历史本地化提示，按 128 条窗口在同一快照中核对并统计。读取失败返回错误。详情复用来源键，写操作校验可操作店铺，标记与取消标记在事务内锁定来源。手工绑定成功导致来源消失时允许记录原异常的处理结果。

## 深链

| 方向 | URL |
| --- | --- |
| 异常 → 订单详情 | `/orders/:orderId` |
| 库存同步异常 → 同步任务 | `/inventory/sync-tasks?id=:taskId` |
| 订单同步异常 → 同步任务 | `/orders/sync-tasks?id=:taskId` |
| 异常 → 失败任务中心 | `/ops/task-center/failures?taskType=order_sync&keyword=:id` |
| 订单详情 → 异常 | `/orders/exceptions?orderId=:id` |

## 标记已处理

- **不等于**自动修复 SKU 或库存事实
- 仅更新 `order_exception_marks`，取消标记后仍存在的异常重新进入待处理列表。

## 人工绑定

- 必须确认弹窗
- 低置信度候选不自动绑定
- 不覆盖 `manual_bound`
