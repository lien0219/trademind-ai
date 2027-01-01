# 任务可靠性设计（P2 / P2.2）

> 异步任务（采集、图片、订单同步、客服同步、刊登、库存同步）共享 DB 租约和心跳续期。是否允许重试或进入死信由各模块决定。库存同步不自动重放外部写入。
> 上述六个 Worker 均接入共享 `tasklease`（`TryClaim` / `TryClaimPendingOrRetrying`、`execution_id`、心跳续租、`ValidateLease` + `finish*Task` 守卫写回）。当前行为以代码与 CI 回归为准，历史矩阵可从 Git 历史追溯。

## 任务租约字段

各任务表共有：

| 字段 | 说明 |
| --- | --- |
| `locked_by` | Worker 实例 ID（`worker.GenerateWorkerID` / Registry） |
| `locked_until` | 租约到期 UTC 时间 |
| `lock_version` | 乐观锁版本，claim 时 `+1` |

Claim 条件：`status` 为 pending/retrying（且 `next_retry_at` 到期），且 `locked_by IS NULL OR locked_until < now`。

## 心跳与续期

- 租约 TTL 来自各队列 env（如 `COLLECT_TASK_TIMEOUT_SECONDS`、`ORDER_SYNC_TASK_TIMEOUT_SECONDS`）。
- 采集租约 ≥ `COLLECTOR_TIMEOUT_SECONDS + 60s` 余量。
- 后台 goroutine 每 **TTL/3**（最小 5s）刷新 `locked_until`。一次续期最多 10 秒，明确丢失租约后停止续期。数据库故障只记录任务、版本与执行 ID，外部请求仍可能已被接收。
- Worker 进程通过 `worker.Registry` 写 `worker_instances.last_heartbeat_at`（`WORKER_HEARTBEAT_ENABLED`）。停止时先取消在途心跳，再用最多 5 秒更新实例并记录审计。停止写入未确认时不记录成功。

## Reaper（过期回收）

`WORKER_REAPER_ENABLED` 定时扫描：

- `locked_until < now` 且仍 `running` → 标失败/重试或 `lease_expired` 事件。
- `WORKER_LEGACY_RUNNING_TIMEOUT_SECONDS` 清理无租约元数据的历史卡住行。

配置状态中心 **任务租约** 项标记为 ready。

## 库存同步的提交与恢复

1. 单任务、原批重试、选中另建批次最终进入 `retryInventoryGroup`。请求重查可操作店铺，批次读写要求覆盖整个批次。按任务 ID 顺序核对租户、店铺、原批次、失败状态、更新时间和 `lock_version`。同一刊登一次只允许选一条失败任务。锁定绑定后核对店铺，若另有待领取或运行任务、任一未核对的未知结果或已有更新的成功记录，拒绝重放旧目标。任意一项冲突即回滚整组，尚未投递。保留输入和既有输出，清除当前错误和旧租约。无输出时留存前次错误分类、版本和批次，不复制平台响应。
2. 数据库提交后才调度。`INVENTORY_SYNC_QUEUE_ENABLED` 开启时投递 Redis，关闭时沿用同步执行。队列不可用或回复丢失不会改为同步调用平台。只对同版本仍为 `pending` 的行标记投递未确认。请求取消时，未投递的余项按版本分块关闭。已被领取的行由 Worker 完成。返回错误后先按批次和任务查实，避免再次提交整个集合。
3. 新 Redis 消息带可选 `version`，初始版本零与历史消息兼容。旧版重试保留上一次执行 ID，新版重试清空该 ID 并增加版本。消费端拒绝过期尝试，领取按刊登、任务、批次的顺序加锁，复查同租户同刊登的其他执行。已有运行任务、结果未知、绑定丢失或较新的成功记录会阻止本次执行。冲突只关闭仍为相同版本的待领取行。成功领取时再次增加版本。租约过期不能续期。写回条件同时包含运行状态、所有者、执行 ID、版本和有效期限。升级前在隔离环境核对队列积压和混部兼容性，旧 Worker 不识别版本保护。
4. 仅在已有 `WORKER_REAPER_ENABLED` 开启时，每轮按更新时间和 ID 最多取 50 个超出 `WORKER_LEGACY_RUNNING_TIMEOUT_SECONDS` 的待领取任务。队列模式下有候选才查就绪队列长度，探测限时 2 秒。积压时保留候选，探测失败时返回错误。就绪队列为空不能排除消息已进入消费列表，最终只允许同版本且仍超龄的待领取行转失败。过期运行任务或长期缺少租约的运行任务记为结果未知。回收停机、持续积压、数据库不可用时需人工排查，禁止自动重投。
5. 外部调用超时、结果不匹配、执行中断或平台已接受但本地提交未获确认时，尽可能在有效租约内写入 `failed` 和 `INVENTORY_SYNC_RESULT_UNKNOWN`。失败中心标记人工核对并排除重试。先比对店铺、刊登、目标数量、平台记录和本地流水。既有接口没有自动解除未知结果的操作。

### 诊断与计数

1. 在当前企业和授权店铺内，按请求、任务、批次及刊登规格 ID 查询。先检查调度记录、队列积压、领取时间、执行 ID、版本和租约。请求取消后检查剩余任务，若有 `inventory_sync_dispatch_unconfirmed` 或清理失败告警，需回查数据库最终状态。
2. 对比同刊登历史任务、目标数量、平台操作记录、平台当前库存及本地同步流水。明确拒绝、本次未领取、外部结果未知应分别处理。带 `INVENTORY_SYNC_RESULT_UNKNOWN` 前缀的任务一律禁止重试，其中 `not sent, previous result unresolved` 表示本次未发出，须追查前序尝试。较新的普通失败、当前库存恰好相同或人工处理标记都不能证明此前执行结果。
3. 保留核对依据。只通过已有权限和重试入口处理允许重试的明确失败。当前没有解除未知结果或强制更改平台结果的接口。进程在数据库提交与 Redis 投递之间退出时仍可能遗留待领取任务。

- `inventory.sync.create`、`inventory.sync.retry` 记录已提交的任务和调度结果。`inventory.sync.running` 表示领取。只有 `inventory.sync.success` 表示执行成功且本地写回已提交。`inventory.sync_batch.create` 和 `inventory.sync_batch.retry_failed` 记录本次提交、确认调度、失败或未确认、跳过数量。调度失败后仍可有部分任务成功。按请求 ID、资源 ID、执行 ID、版本和前后批次定位，后台请求 ID 可能为空。数据库提交后若刷新失败，响应保留已提交任务或批次 ID。
- 成员迁移按批次 ID 顺序锁定并按状态分组核对，普通状态转换在批次行锁下增减计数。分桶无效或即将结束时，按明细状态重新分组核对。跳过项没有任务行，保留原数，负数拒绝更新。`totalCount = pendingCount + runningCount + successCount + failedCount + skippedCount`。已取消任务计入失败桶，但不可按失败任务重试。迁空且无跳过的批次为已取消。原批重试重新打开执行区间。首个 Worker 领取时记录开始时间，全部任务都在领取前调度失败时可有结束时间而无开始时间。批次记录反映当前成员，历史归属通过操作日志和原输入追溯。
- 库存调度审计使用独立的 2 秒超时，写入失败记录固定字段告警，不回滚已提交事实。财务的事务内审计仍须成功。日志不包含完整请求、凭据或 SQL 绑定值。
- 完成后若计数仍显示活跃任务，额外探测一条实际活跃明细。没有活跃明细时重新分组，防止历史分桶算术平衡却无法结束。真实任务仍在运行时，分桶偏差可能要到下次重算或终态才会纠正。

## 重试策略（`taskretry`）

默认 `Policy`：

| 次数 | 退避 |
| --- | --- |
| 1 | 立即 |
| 2 | 30s |
| 3 | 2m |
| 4 | 10m |
| 5 | 30m |

- `MaxAttempts = 5`，`JitterRatio = 0.15`，`MaxDelay = 30m`。
- `ShouldRetry(attempt, retryable)` 控制是否继续。
- HTTP 429 / 5xx / 超时 / 网络错误 → `retryable=true`。
- 权限、校验、幂等冲突 → `retryable=false`。

## 错误分类（节选）

| Code | Retryable |
| --- | --- |
| `timeout`, `network_error`, `provider_5xx`, `rate_limited` | 是 |
| `lease_expired`, `redis_temporary_failure` | 是 |
| `permission_denied`, `validation_failed`, `idempotency_conflict` | 否 |
| `credential_refresh_required` | 否 |

## Dead Letter（`dead_letter`）

- 采集任务定义 `StatusDeadLetter = "dead_letter"`。
- `taskretry.Policy.IsDeadLetter(attempt)`：attempt ≥ MaxAttempts 时进入死信语义。
- 失败任务中心：`DeadLetter=true` 时 `SafeRetry=false`，需人工处理或改参数后新建任务。
- 死信任务保留错误原因与 `retry_count`，不自动入队。

## 与幂等服务的协作

长耗时编排可并行使用 `idempotency.Service`：

1. `Acquire` 获得业务级执行权；
2. 任务租约保证单 worker 消费；
3. 成功 `Complete` 幂等记录，失败 `Fail(retryable)`。

## 运维

- Env：`WORKER_HEARTBEAT_*`、`WORKER_REAPER_*`、`COLLECT_TASK_TIMEOUT_SECONDS` 等见 `.env.example`。
- `/health` 查队列深度；失败任务中心筛 `lease_expired` / `rate_limited`。
- 多实例须 Redis 队列 + DB 租约。

## 失败统计与分页

`ListFailures` 与 `Summary` 在一次读取内固定分类时间。先按来源所属租户、商品或会话和店铺授权过滤。客服失败事件要求会话仍存在且同店。含店铺过滤时排除没有店铺维度的来源。处理标记以租户、任务类型和来源 ID 关联，标记数描述隐藏标记前的筛选范围。可见任务数由 `byType` 求和，`totalFailed` 只统计标准失败，`retryableCount` 由源任务的重试规则决定。订单部分成功可以重试，AI 质量提醒不因此获得重试权限。

PostgreSQL 对可直接映射的租约任务按状态、平台和标记分组。复杂分类、关键词、恢复状态、AI 和客服使用原分类器，每次最多读取 128 行。完整汇总需要扫描全部匹配候选，内存按来源窗口和页面控制。普通分页按更新时间、ID 降序再按来源类型排序，纯失败深页在 SQL 中先取联合键。复杂筛选的普通页和游标页均在一次遍历中分类、统计并选取页面。游标保留来源顺序，只推进已消费的位置。已耗尽来源和已过游标的记录仍贡献完整统计。订单与库存任务列表省略输入载荷。请求间发生更新时需刷新第一页重新核对。

看板按未处理且未忽略的 `normalizedStatus=failed` 计数。AI 运营工作台的有界待办只展示候选，完整统计以失败任务中心为准。人工核对多来源同刻、超过 500 条、标记后恢复、空授权和快速切换抽屉。CI 入口为 `taskcenter/summary_scope_test.go`、`merge_test.go` 与库存 PostgreSQL 集成套件。未增加 Worker 或自动重试。
