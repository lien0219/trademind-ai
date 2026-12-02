# P5 Observability Architecture

```text
HTTP / Webhook / Worker
  → Context Correlation (request_id, trace_id, tenant_id, task_id)
  → Structured Logger (JSON production)
  → Metrics Registry (Prometheus, low-cardinality labels)
  → Tracer (OpenTelemetry, safe attributes)
  → Exporter /internal/metrics (internal only)
  → Dashboard + Alert Rules + Admin Observability Center
```

统一门面：`backend/internal/pkg/observability`。禁止第二套日志/指标系统。

## 采集运行观测

从现有内部 `/internal/metrics` 抓取每个 Backend 副本，跨副本按 `source`、`mode` 聚合。来源为固定注册项及 `unknown`，模式为 `single` / `batch`；不含租户、用户、任务 ID、URL、自定义域、Profile、原始错误或凭据。

- `collect_attempts_total{source,mode,result}` 与 `collect_attempt_duration_seconds{source,mode}`：只有实际调用 Collector 才记录；时长不含排队/导入。`result` 区分成功、超时、登录、验证、风控、访问拒绝、限流、服务鉴权、未知和其他失败。HTTP 成功不代表草稿已导入。
- `collect_result_quality_total{source,mode,quality}`：只在草稿事务成功后记录，`quality=complete|partial|unknown`。`collect_missing_fields_total{source,mode,field}` 仅统计受控字段且同一结果同字段去重，未提供质量证据的结果不算完整。
- `collect_worker_events_total{source,mode,event}`：派发等待超时、Redis 不可用、自动重试已排期和中断回收。计划重试数不是发出的请求数；手动重试不计入计划数。

**责任与签收：** 当班运维负责采集服务、Redis、采集权限和路由告警；平台来源维护者负责核对限流、登录、验证和字段偏差，遇到访问限制应停样核查，不自动扩大并发或更换账号。以源级 `sum by (source, mode, result) (increase(collect_attempts_total[5m]))` 对照成功与限流/错误；评估字段质量时必须同时查看 `partial` 和 `unknown`、按来源校对必需字段。实例计数不落盘，重启会重置；集中时序数据保留期、告警阈值、真实通知接收人与交接由目标环境发布工单确认，不在此启用默认告警或给出 SLO。无样本、缺数与正常零值须区分。

隔离预生产用合成 429、鉴权失败、超时、字段缺失、Worker 重启产生可控增量，确认仅相应桶变化、无敏感标签、抓取保留与计数重置符合策略。告警路由和恢复先用测试接收端核对；没有该证据不得签收线上告警。
