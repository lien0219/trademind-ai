# 库存一致性设计（P2）

> 本地库存以 **append-only 台账 + 订单效应表 + 版本化同步任务** 保证可审计、可重试、可去重。

## 核心表

### `inventory_change_logs`（台账）

只追加审计流水，记录每次本地库存变更：

| 字段 | 说明 |
| --- | --- |
| `change_type` | `manual_adjust` / `order_deduct` / `platform_sync` 等 |
| `before_stock` / `after_stock` / `delta` | 变更前后与差值 |
| `ref_order_id` / `ref_order_item_id` | 订单关联 |
| `business_event_key` | **全局唯一**（`uniqueIndex`），防重复记账 |

### `order_inventory_effects`（订单扣减效应）

每个 `(order_item_id, product_sku_id, effect_type)` 唯一（`ux_oie_item_sku_effect`）：

- `deduct` / `restore`；状态 `pending` / `success` / `failed` / `skipped`。
- 成功行关联 `inventory_change_log_id`。
- 已成功扣减的行再次请求 → **跳过**（幂等）。

## `business_event_key` 约定

与 `idempotency` key 对齐，写入台账前设置：

| 场景 | 推荐格式 |
| --- | --- |
| 订单扣减 | `inventory-deduct:{orderId}:{orderItemId}:{skuId}` |
| 订单回滚 | `inventory-restore:{orderId}:{orderItemId}:{skuId}` |
| 手工调整 | `inventory-adjust:{skuId}:{changeLogId}` 或时间戳批次号 |
| 平台同步流水 | `inventory_sync:{taskId}:{leaseVersion}` |

唯一约束保证 Worker 重试、API 重复提交不会产生第二条台账。

## 订单扣减流程

`DeductInventoryForOrder`：

1. 按订单行遍历，SKU 行级 `SELECT FOR UPDATE`。
2. 检查 `order_inventory_effects` 是否已有 `success`。
3. 默认按在手扣除残次和其他订单预占后的数量校验。库存不足记录失败，要求所有行成功的履约事务整体回滚。保留现有负库存策略。
4. 成功 → `inventory_change_logs` + 更新 `product_skus.stock` + `success` effect。

预占、释放、扣减和恢复核对原效应的订单、行、规格、数量和来源仓。全额恢复按原扣减量执行，与实物退货在规格锁下互斥。实物收货按仓库流水累计数量，残次品同样消耗可退额度。缺少匹配流水或重放凭据不一致时中止，不推断历史数量。提交后仅调度本次发生变化的规格，调度异常单独核对。

订单同步完成后可选自动扣减；失败进入订单异常工作台 `inventory_deduct_failed`。

## 版本同步（`stockVersion`）

出站 `inventory_sync_tasks`：

- `input.stockVersion` = `targetStock`（当前目标库存快照）。
- `idempotency.InventoryPush(shopId, skuId, stockVersion)` 作为业务幂等键。
- `lock_version` 参与 Worker claim，防止并发双推。

### Pending/Running 去重

批量创建同步任务时，`blockingPublicationSKUSet` 检测同 `publication_sku_id` 已有 pending/running 任务：

- 默认 **跳过** 并记 `duplicate_pending_running_task`；
- `force=true` 保留强制新建语义。未知结果仍会阻止新建，同一刊登不能并发执行，后续普通失败不解除核对要求。

抖店路径额外要求 SKU 绑定完成（`inventorySyncReady`）。

## 平台推送副作用

平台请求在数据库事务外执行。成功时同一事务核对租约和绑定更新时间，再写入刊登库存、同步流水和批次计数。已确认失败只有在有镜像库存依据时才写零差值失败流水。结果未知时不构造同步成功流水，详见[恢复说明](TASK_RELIABILITY_DESIGN.md#库存同步的提交与恢复)。

## 订单与实物退货的核验

- 检查已有成功预占、扣减、释放、恢复效应与当前订单行的 SKU 归属。效应引用了变更记录时，按租户、订单行、SKU、仓库、业务事件和数量变化核对记录与流水。兼容既有未引用记录的旧效应，不据此生成缺失流水。
- 全额恢复前检查订单的已完成实物售后、收货效应及逐行退回记录。即使库存侧两类流水同时缺失，也不能忽略已完成的实物售后。收货时可售品与残次品共用原扣减上限，残次入库的可售增量为零。同仓同规格若有无法关联订单行的退货流水，停止相关回补，先查明流水归属。
- 实物售后完成时核对明细、售后效应、仓库流水、变更记录和处置方式。重复完成按持久化证据核验，不再调用库存写入。遇到缺口时按租户、订单行、售后单和业务事件核对原件，禁止自动补账、校准或重复回补。
- 预占、扣减、整单回补和实物收货在写入前检查整数边界。异常的负预占或负损坏数不给出正可用量。退货可选项核对原订单行的 SKU，回放还要求原订单行、退货行、入库效应、仓库流水与兼容日志相符。缺失或重绑的历史凭据不补写。

## 与订单同步的边界

- 订单 upsert **不**自动改本地 SKU 库存（除显式策略触发扣减）。
- 库存推送 **不**回写订单状态；两侧通过 `order_inventory_effects` 关联可追溯。

## 同步写回与回收

有刊登副作用时先锁定刊登规格，再校验任务执行身份、租约、目标库存、商品、店铺、刊登及批次。成功镜像同时复查外部店铺标识、授权状态、平台、外部商品与规格标识、绑定状态、规格编码和商品有效性。镜像、同步流水、任务及批次更新同事务提交。平台已受理而本地无法确认时保留人工核对要求。发送前与成功提交时还核对授权行 ID、版本、更新时间、重新授权标记、商品及刊登更新时间、SKU 和镜像库存。账号标识不变的轮换也可能使提交失效。任务目标、批次、执行身份或期限失效时不写镜像和流水。不能靠取消本地上下文撤销已经发出的请求。未持久化入队时的全套绑定版本，无法证明排队前后没有发生过变更。

活跃与终态批次详情均按授权后的同一只读快照核对全部成员分桶，取消计入失败、跳过沿用批次值。读取不写修复记录、不伪造时间或终态审计。列表仍使用持久计数，直到后续迁移或终态核验前可能与详情不同。处置步骤见[任务可靠性](TASK_RELIABILITY_DESIGN.md#故障窗口与只读排查)。

## 验收

重复扣减 skipped；`business_event_key` 唯一防双记账；pending 推送默认去重。API 重试见 `POST /api/v1/inventory-sync/tasks/:id/retry`。
