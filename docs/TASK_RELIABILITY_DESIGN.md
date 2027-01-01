# 任务可靠性设计（P2 / P2.2）

> 异步任务（采集、图片、订单同步、客服同步、刊登、库存同步）统一采用 **DB 租约 + 心跳续期 + 重试策略 + 死信** 模式。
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
- 后台 goroutine 每 **TTL/3**（最小 5s）刷新 `locked_until`。
- Worker 进程通过 `worker.Registry` 写 `worker_instances.last_heartbeat_at`（`WORKER_HEARTBEAT_ENABLED`）。

## Reaper（过期回收）

`WORKER_REAPER_ENABLED` 定时扫描：

- `locked_until < now` 且仍 `running` → 标失败/重试或 `lease_expired` 事件。
- `WORKER_LEGACY_RUNNING_TIMEOUT_SECONDS` 清理无租约元数据的历史卡住行。

配置状态中心 **任务租约** 项标记为 ready。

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

PostgreSQL 对可直接映射的租约任务按状态、平台和标记分组。复杂分类、关键词、恢复状态、AI 和客服使用原分类器，每次最多读取 128 行。完整汇总需要扫描全部匹配候选，内存按来源窗口和页面控制。普通分页按更新时间、ID 降序再按来源类型排序，纯失败深页在 SQL 中先取联合键。游标保留原来源优先级，只推进已消费的位置。请求间发生更新时需刷新第一页重新核对。

看板按未处理且未忽略的 `normalizedStatus=failed` 计数。AI 运营工作台的有界待办只展示候选，完整统计以失败任务中心为准。人工核对多来源同刻、超过 500 条、标记后恢复、空授权和快速切换抽屉。CI 入口为 `taskcenter/summary_scope_test.go`、`merge_test.go` 与库存 PostgreSQL 集成套件。未增加 Worker 或自动重试。
