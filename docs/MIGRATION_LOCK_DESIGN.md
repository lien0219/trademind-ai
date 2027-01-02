# PostgreSQL 版本化 SQL 迁移与启动锁

## 开发时怎样新增迁移

1. 在 [backend/migrations](../backend/migrations/) 的顶层新增一份 `NNNN_description.sql`。从 `0001` 起按四位数字连续递增，描述使用小写蛇形命名。合并前核对最新序号。首个实例见 [0001_inventory_sync_provider_mode.sql](../backend/migrations/0001_inventory_sync_provider_mode.sql)。
2. 每个文件只做一项向前变更，使用 UTF-8 无 BOM。建表、改列、索引、约束、触发器和小规模数据回填都写在 SQL 中。已应用的文件保留原名和原文，包括注释。修复时追加下一份文件。不要在同一文件写回退 SQL。
3. 同步更新业务模型与读写逻辑。新表无需登记到旧 `AutoMigrate` 列表。在仍参与首次建库的模型上，新增字段可用 `gorm:"-:migration"` 保留读写映射，索引和约束由 SQL 创建。修改旧字段时要兼容首次建库和历史库两条路径，防止初始化阶段提前改变列或重复执行 DDL。
4. 重新构建并启动后端。Go 用 `go:embed` 将文件编入二进制，无需维护清单、挂载目录或增加环境变量。发布前在隔离 PostgreSQL 验证空库、上一版本升级及重复启动，核对关键数据、约束和索引。集成回归沿用 `backend/internal/testing/integration/database_migration_test.go`。

例如，给现有表增加可空字段时，在新文件中写入以下 SQL，替换示例表名和列名。

```sql
ALTER TABLE example_items ADD COLUMN IF NOT EXISTS source_code text;
```

运行器按文件开启事务。PostgreSQL 在 `DO` 块中整体执行文件，保留函数体和多条语句的分号。不要手写 `BEGIN`、`COMMIT`、`ROLLBACK`、psql 元命令或使用内部定界符 `$tm_run$`、`$tm_file$`。当前不支持 `_notx.sql` 和 `CREATE INDEX CONCURRENTLY`。大型数据回填、长时间锁表与非事务操作需在发布前单独评估。

## 首次接入与增量升级

- 后端在初始化业务默认值、Worker 和 HTTP 服务前进入迁移。PostgreSQL 首先检查文件名与内容格式，初始化 [schema_migrations](../backend/migrations/bootstrap/schema_migrations.sql)，核对所有已执行记录。表中保存序号、文件名、按 LF 换行计算的 SHA-256 和执行时间。
- 新库和未登记的旧库先走原有建表、旧对象改名、冲突检查、租户数据回填与生产能力初始化。保留旧流程原有的事务边界。首份 SQL 接管原库存同步读取模式约束，提交成功后即完成接入。旧流程或首份 SQL 失败时，修复原因后下次启动会重新进入兼容流程。
- 已接入库跳过旧初始化链，按序执行未登记文件。每个文件与其记录在同一个事务提交，单文件限时 10 分钟。失败时仅回滚当前文件，停止启动，先前成功的文件仍保留。首次兼容流程不属于文件事务。
- 旧库若因活跃批次幂等键重复而推迟建立唯一索引，启动时仍会检查该索引。人工处理重复项后，下一次启动自动补建，详见[批量刊登迁移](PUBLISH_BATCH_MIGRATION.md)。
- 序号不连续、文件改名、已应用内容变化或镜像缺少数据库已登记的版本都会阻止启动。检查日志中的文件名、镜像和历史记录。恢复原文件并追加修复，禁止删除或修改历史记录来绕开校验。
- 回滚应用前核对 [数据库回滚边界](DATABASE_ROLLBACK_BOUNDARY.md)。使用此运行器的旧镜像如果缺少已经登记的文件，会拒绝启动。需要保留完整迁移历史构建兼容版本。不会自动降级数据库。

只读查询当前状态

```sql
SELECT version, filename, checksum, applied_at FROM schema_migrations ORDER BY version;
```

## 实现位置

- [启动入口](../backend/cmd/server/main.go)、[迁移锁](../backend/internal/database/migration_lock.go)、[旧库初始化入口](../backend/internal/database/migrate_production_schema.go)、[文件执行器](../backend/migrations/migrations.go)

```go
database.RunMigrateWithLock(ctx, db, timeout, database.AutoMigrateProductionSchema)
```

## Advisory Lock 键

使用 **两个 int32** 作为 `pg_advisory_lock` 键（会话级锁）：

| 键 | 值 | 说明 |
| --- | --- | --- |
| `migrationLockKey1` | `8837291` | 项目固定盐值 |
| `migrationLockKey2` | `20260710` | P2 可靠性阶段标识（2026-07-10） |

```sql
SELECT pg_try_advisory_lock(8837291, 20260710);  -- 非阻塞尝试
-- 迁移完成后
SELECT pg_advisory_unlock(8837291, 20260710);
```

`pg_try_advisory_lock` 失败时不阻塞连接，应用层循环重试。

## 执行流程

```text
启动 → staging/production 或 MIGRATION_RUN_ON_STARTUP=true？
  ├─ 是 → RunMigrateWithLock
  │         ├─ PostgreSQL 固定会话 → 获取锁 → 迁移 → 同会话释放锁
  │         └─ 锁被占用时每 500ms 重试，直到等待超时
  └─ 否 → 本地直接调用 AutoMigrateProductionSchema
```

### 超时

- `MIGRATION_LOCK_TIMEOUT_SECONDS`（默认 **120**）。
- 等待连接和获取锁共用该超时。迁移使用调用方数据库上下文，并复用持锁会话。
- 迁移失败时仍尝试释放锁。解锁失败会使启动失败。

### 非 PostgreSQL

`db.Dialector.Name() != "postgres"` 时 **直接** `run(db)`，不加锁。

MySQL 保留原有迁移逻辑，按单窗口迁移或 CI 专用迁移 Job 部署。其他驱动不会执行 `backend/migrations/` 中的 PostgreSQL 文件。

## 环境变量

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `MIGRATION_RUN_ON_STARTUP` | `true` | 启动时使用迁移锁。`staging` 和 `production` 的 PostgreSQL 始终使用锁。 |
| `MIGRATION_LOCK_TIMEOUT_SECONDS` | `120` | 等待锁最长时间 |

`MIGRATION_RUN_ON_STARTUP=false` 仅影响本地锁策略。服务启动仍会执行 schema 检查及迁移。安排大型数据库变更时，先在隔离环境验证上一版本、候选版本与数据库的兼容性，再在发布工单指定迁移窗口。

## 旧库初始化中的可靠性迁移

`migrateReliabilitySchema` 在 `AutoMigrate` 链中：

- 表：`idempotency_records`、`webhook_events`
- 索引：客服 `client_message_id`、webhook 唯一、幂等状态/租约索引

与 Phase 10.2 订单唯一索引、刊登批次索引 **独立**，均在 AutoMigrate 序列内顺序执行。

## 运维

滚动发布可并行启动；holder 崩溃会话结束自动释锁。监控 `database_migrate_failed` 与 lock timeout。
