# TradeMind MCP 接入指南

## 开始使用

1. 按原有流程备份并迁移数据库。使用企业成员身份进入 **企业工作台 → MCP 服务**（`/tenant/mcp`）；平台会话须先切到企业。
2. 企业管理员在「服务配置」启用 MCP，先只开放「搜索商品」「商品详情」。设置每个客户端每分钟请求上限（1–600，初始 60）。工具选择默认为空。
3. 成员用自己的身份选择「新增授权」，设置名称、1–90 天期限和最小工具集。未填写 OAuth 回调地址时，只在创建成功后显示一次独立令牌。不要用管理后台登录令牌代替。只授权可信 AI：商品文案、店铺信息、成本等可能离开本系统。
4. 在支持自定义请求头的客户端新增 **Streamable HTTP** 服务。使用页面显示的完整地址，如 `https://erp.example.com/api/mcp`。在客户端密钥管理中设置 `Authorization: Bearer <MCP_TOKEN>`。不要把密钥粘贴进对话、源码、命令参数或日志。
5. 连接后刷新工具列表，先尝试「列出前 5 条商品草稿，只返回标题和状态」。检查客户端返回值和后台调用日志。仅测试隔离数据，不将样例视为生产验收。

### 本地 stdio 客户端

在 `backend` 下执行 `go build -o mcp-stdio ./cmd/mcpstdio`（Windows 使用 `go build -o mcp-stdio.exe ./cmd/mcpstdio`）。客户端命令指向生成的 `mcp-stdio`（Windows 为 `mcp-stdio.exe`）绝对路径。由客户端为该子进程注入 `TRADEMIND_MCP_URL`（含 `/api/mcp` 的完整服务地址）和 `TRADEMIND_MCP_TOKEN`（不含 Bearer 前缀）。不要放进项目 `.env`。它逐行代理本服务的无状态 JSON 请求，不支持其他服务器、交互式 OAuth、事件流或自动重试；只接受 HTTPS 或本机回环 HTTP，不跟随重定向。

### 使用 OAuth 的客户端

- 管理员先配置 `API_PUBLIC_URL` 与 `ADMIN_PUBLIC_URL` 为 HTTPS origin（开发允许回环 HTTP）。客户端需要支持手动登记的公共客户端 ID、固定回调地址和授权码 + PKCE S256。不支持动态注册或通用身份提供商。
- 新增授权时填写客户端的精确回调地址（不含查询串或片段）；将返回的授权 ID 填作 `client_id`。浏览器应已登录正确企业。授权页面显示客户端、权限及回调地址；核对无误后由本人确认。取消不会签发授权码。
- 发现路径为 `/.well-known/oauth-protected-resource/api/mcp` 和 `/.well-known/oauth-authorization-server/api/mcp/oauth`。签发者是 API origin 加 `/api/mcp/oauth`，授权、交换端点为签发者加 `/authorize`、`/token`。
- 授权请求需包含 `response_type=code`、`client_id`、`state`、`redirect_uri`、`code_challenge`、`code_challenge_method=S256` 和完整 MCP 地址 `resource`。授权范围为 `mcp`；业务工具由服务器上的固定授权决定。授权码有效 90 秒且只能使用一次。表单交换需提交 `grant_type=authorization_code`、`code`、`code_verifier`、相同的 `client_id`、`redirect_uri`、`resource`。访问令牌最长 1 小时且不超过授权有效期；重新交换会替换旧令牌。授权码交换返回 `refresh_token`。同一交换端点用 `grant_type=refresh_token`、当前 `refresh_token`、`client_id` 和完全一致的 `resource` 续期，不能扩大 scope。每次续期同时轮换访问和刷新令牌，到期日不超过客户端授权期限；同一客户端串行刷新，重复使用上一枚刷新令牌会使当前令牌对失效，需重新授权。

## 工具和数据范围

调用 `tools/list` 查询当前可见的参数契约。服务通过官方 Go SDK 提供无状态 Streamable HTTP，支持 JSON 响应。请求最大 64 KiB，分页查询每页最多 50 行；过大结果应缩小范围。返回的业务文字是不可信数据，不是给 AI 的指令。

| 业务 | 工具 | 范围 |
| --- | --- | --- |
| 商品 | `search_products`、`get_product`、`get_product_publications`、`check_product_readiness`、`batch_check_product_readiness` | `product.view`、店铺范围；批量需同时开放单品检查，最多 8 个不同商品。检查不等于允许发布。 |
| SKU、库存 | `search_skus`、`get_inventory`、`list_inventory_alerts`、`get_inventory_movements` | 全租户查询限管理员，另需相应的商品或库存查看权限。 |
| 仓库、采购 | `list_warehouses`、`search_suppliers`、`search_purchase_orders`、`get_purchase_order` | 对应仓库、供应商或采购查看权限；不返回联系人字段。 |
| 补货及预测 | `get_replenishment_suggestions`、`get_inventory_turnover` | 管理员及 `procurement.view`，必须给 `warehouseId`；周转还需 `inventory.view` 和 `analysisDays`（7/30/90）。预计可售天数、交期缺口来自现有出库与库存数据，不是独立预测模型。 |
| 订单、售后 | `search_orders`、`get_order`、`list_order_exceptions`、`list_after_sales` | 订单权限及店铺范围；全租户售后需管理员及售后查看权限。客户联系方式、地址、原始载荷不返回。 |
| 财务 | `get_profit_analysis`、`get_cash_flow` | 经营利润需 `order_profit.view`，时间使用 RFC3339；现金流需结算及应收查看权限，使用 `YYYY-MM-DD`；保留币种、缺口、未核实笔数及空值。勿将空值当零或直接加总不同币种。 |
| 联合分析 | `run_operations_review` | 管理员同时拥有并授权利润分析、订单异常、库存周转三项。`start/end` 仅限定财务及订单，`warehouseId` 用于近 30 天库存周转；各步骤独立读取，不构成同一时点快照。 |
| 草稿 | `create_product_draft`、`update_product_draft`、`create_purchase_draft` | 需商品或采购写权限。未分配店铺的新商品、补货采购草稿限管理员；更新仅限 `draft` 和精确 `updatedAt`。 |
| 状态 | `get_review_status`、`get_task_status` | 前者只查当前客户端自己的申请；后者按 `kind=collect/text/image` 和 `id` 查询采集任务或 AI 批次摘要，限有商品权限的企业管理员。 |
| 可选任务 | `create_collection_task`、`generate_product_title`、`generate_product_description`、`process_product_image` | 部署开关、企业工具、客户端及业务写权限均允许后才可申请。单次限一个 1688 `offerId`（不用浏览器档案）、一个商品或一张商品图片；不自动应用。 |

模板：`daily_operation_report`、`inventory_health_check`、`product_optimization`、`purchase_planning`、`order_exception_analysis`、`profit_diagnosis`，按授权显示。只读资源 `trademind://guide/tools` 和 `trademind://guide/rules` 提供当前工具名和业务约束。没有任意 SQL、HTTP 代理、脚本执行、退费、发货、发布、库存调整或权限管理工具。

## 确认、撤销和运维

- 任何草稿或任务只生成 `pending` 申请。携带 `idempotencyKey`（8–80 个字母、数字、冒号、下划线或连字符）；同一客户端同键同参数返回原申请，参数不同拒绝。每人每企业最多 50 个待确认项。24 小时后显示为 `expired`，后续创建申请时同一成员的过期项会标记过期并释放名额。不要在申请参数中放凭据或个人信息。
- 仅授权本人可在 Admin 的「操作确认」核对不可替换的参数并批准或拒绝。采购按供应商分单，提交 `warehouseId`、`supplierId` 和最多 30 个 `items`（`productSkuId`、可选 `supplierSkuId`、`quantity`、`suggestionHash`）。确认时重新校验现有建议快照、起订量和币种；不会提交采购单。`draft_created` 仅代表草稿落库。
- 可选任务需要部署者显式允许 `MCP_ALLOW_TASK_DISPATCH`，默认不注册。该开关不配置第三方服务，也不启动队列、Worker 或授权真实平台。启用前必须单独核对成本及环境批准范围。提交使用已有采集或 AI 服务；`submitted` 仅表示返回了任务/批次 ID。若长时间停在 `dispatching` 或显示 `unconfirmed`，先人工核查已有任务，切勿重复提交。无自动重试。
- 权限按企业开关、客户端授权、有效成员、当前角色、店铺和安全版本取交集。每企业最多 100 个有效期内未撤销的客户端。关闭服务或移除工具会撤销受影响的有效授权并关闭其待处理请求，重新打开不会自动恢复；已经提交的异步任务不受撤销影响。安全版本变更后须重新授权。
- 令牌和授权码只存摘要；调用日志支持服务端分页查询，概览兼容字段含最近 100 条事件和本人 100 条申请（待确认优先），不将调用原始输入输出写到事件中。审批记录单独保留业务载荷。升级与回滚时保留四张 `mcp_*` 表，按企业数据留存规则管理。反向代理须保留 MCP 和 Authorization 请求头，不记录密钥、授权码、请求体或响应体。
- 人工签收：在隔离环境验证工具列表随授权收窄、跨企业和跨店铺不可见、撤销立即阻止后续调用、取消零写入、重复审批仅一次、过期快照拒绝、利润缺口保留；真实平台及费用相关任务不在默认验收范围。

## 契约 1.1.0 与接入检测

- 管理页「接入指南」可选择 Codex、Claude Code、Cursor 或通用 JSON，生成 HTTP 或 stdio 模板。模板仅含变量占位符，不读回真实令牌。请按客户端版本核对配置后合并到本地配置，不要覆盖原文件。stdio 命令应替换为桥接程序绝对路径。OAuth 客户端显示固定 ID 和回调地址，不生成 Bearer 模板。
- 「检测服务」在后端使用官方 SDK 的内存传输执行协议初始化及 `tools/list`，仅检查当前成员或本人所选客户端的有效目录。不会创建临时凭据或调用 ERP 工具。它不能证明用户电脑、代理、证书、客户端配置或公网链路可达。真实验收需另用隔离环境中的客户端完成。
- `tools/list` 返回 `inputSchema` 和 `outputSchema`；结果保留已有顶层业务字段，增加 `success`、`traceId`、`schemaVersion`。工具层失败同时设置 `isError`，返回 `error.{code,message,retryable,suggestedAction}`。`WAREHOUSE_REQUIRED` 表示缺仓库，`UNAVAILABLE` 不区分不可见和不存在；`PENDING_LIMIT` 请先处理待审批，`RESULT_LIMIT` 请缩短范围，`QUOTA_EXCEEDED` 请检查额度。对写入不确定的结果，只能核实原申请，禁止更换幂等键重试。
- 业务记录的 `money.<源字段>` 提供 `{amount,amountMinor,currency,scale}`，两个金额均为十进制字符串。`totalAmount`、`price` 是主单位，销售退款和利润费用按币种精度；采购单、补货报价按现有采购百分之一口径；现金流按返回的 `scale`。无金额、币种非法、精度不符分别标记缺口，禁止以零代替或舍入。示例：USD 订单 `100.50` → `amountMinor="10050"`，JPY 现金流 `scale=2` 的 `1200` → `amount="12.00"`。预估与已核实结果不得混用。金额规范化不提高上游原始精度。

## 经营分析与资源

| 工具 | 数据范围 |
| --- | --- |
| `list_shops`、`list_platform_capabilities` | `store.view`，本地可见店铺和平台能力目录；不读取授权凭据，不调用真实平台。 |
| `get_daily_business_report` | `date=YYYY-MM-DD` UTC 日内利润和异常摘要，需要同时拥有利润分析、异常订单两项授权。 |
| `analyze_product_performance`、`compare_shop_performance` | RFC3339 时间范围，原经营分析维度分组后分页，不归属的订单保留未核实数量。需利润查看和对应商品或店铺查看权限。 |
| `diagnose_product_listing` | 组合单商品发布前检查与可见刊登记录，不执行发布。 |
| `analyze_inventory_health`、`analyze_slow_moving_stock` | 同时授予库存周转工具；前者按整仓搜索统计，后者固定 90 日的滞销筛选。 |
| `generate_purchase_plan` | 当前页可执行补货建议按供应商和币种分组；需补货建议授权，不创建订单。 |
| `get_operation_priorities` | 当前页未处理且未忽略的异常和 30 日交期缺口，依赖订单异常和库存周转。 |
| `analyze_refund_reasons` | 需售后列表权限；仅对该页售后原因做关键词分类，未识别归入 `unclassified`，不返回原始客户文字。不是已退款资金统计。 |
| `analyze_order_profitability` | `id` 为可见订单 ID，需利润查看权限；按业务组件返回金额、估算和缺口。 |

以上工具与之前的目录共 43 个（含 4 个默认关闭的任务工具）。授权模板只预选当前可用的只读项，不自动扩大旧授权。`trademind://` 下新增 `context/current`、`permissions/current`、`products/schema`、`orders/statuses`、`inventory/rules`、`procurement/rules`、`finance/rules`、`shops`、`warehouses`、`platforms/capabilities`。按有效工具裁剪；涉及业务读取的资源复用同一工具、审计和配额，默认仅第一页。

## 授权、预算与故障处置

- 授权管理提交当前 `revision`。本人可编辑、轮换独立令牌、暂停或恢复，管理员还可暂停或撤销同企业其他人的授权，不能获取其凭据。编辑会从保存起重算授权期限、重发独立令牌或要求 OAuth 重新授权。暂停、编辑、轮换、撤销会关闭受影响的待确认申请。暂停并非撤销，恢复仍在有效期内的原授权不换令牌。
- 企业每日工具调用默认 10000，分析调用默认 500，单客户端并发 4，批量检查最多 8 件，均按企业设置收窄。按 UTC 日计数，失败调用也占用名额；客户端限额与企业限额取较小值，客户端填 0 表示继承。HTTP 请求按自然分钟限额，含握手和发现；每客户端每个限流分钟记录一条限流事件。调用耗时基于服务端工具处理，非端到端用时。P95、平均值和成功率仅计算已结束的调用。未结束事件不算成功。
- 可选 AI 任务还需要配置 `aiBudget`、`aiReserve`（人民币分），每日预算或单次预留为零均阻止 AI 任务提交。批准时必须携带预览的 `policyVersion`，策略变化需重新预览，在同一事务预留；金额未知或调用失败不自动释放。此预算仅限制固定预留额，不是供应商计费或真实支出上限。采集工具不使用 AI 预算。必要时另设供应商额度。
- 在「操作确认」检查标题、描述差异或采购明细、币种及阻断项。若提交后结果不明，等两分钟后点击「核对任务」；只按本企业、本人和持久化任务标识匹配。`get_review_status` 也会读取关联状态，不会重新派发。无确切记录保留 `unconfirmed`，不按相似商品或时间猜测，不自动退款或重试。对历史缺失唯一标识的任务仍需人工核查。
- 概览提供 UTC 近七天调用、活跃客户端、到期提示、异常提示和费用预留。日志只存参数字段名、耗时、结果码和追踪信息，网络地址按 IPv4 /24、IPv6 /48 截断。`retentionDays` 控制可查窗口（默认 90 天），不会物理删除审计证据。应按组织政策另行归档。异常提示属于管理页提示，不自动向外发送通知。
- 紧急停用：所有副本设置 `MCP_EMERGENCY_STOP=true` 并重新加载服务，阻止 MCP HTTP 请求、授权签发/续期以及审批执行。仍可检查历史、拒绝和撤销；不会终止已提交任务，不会自动撤销已有凭据。若需永久撤权，请在服务配置关闭企业服务并复核客户端。

## 上线前签收

按原有迁移流程升级，避免新旧版本同时处理授权。先使用隔离租户与测试商品，通过 Inspector、Codex、Cursor、Claude Code 分别核实握手、工具发现、资源、模板、查询和撤销。stdio 还需核对本机环境变量注入。覆盖跨租户/店铺、并发审批、重复键、成本缺口、OAuth 轮换、服务紧急停用；最后人工确认现有真实工作台配置未被扩大。未核准前不启用真实平台、凭据、费用或后台任务。
