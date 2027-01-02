# P10 Manual Acceptance Checklist

Status: **Feature Manual Acceptance Confirmed / Deployment Acceptance Pending**

Sections A-G validate repository-side P10 development without contacting Douyin or promoting runtime beyond L0. Section H is a separate, externally authorized L3 acceptance for the only supported real mutation: saving one reviewed product as a Douyin platform draft. Record the operator, date, environment, source HEAD, tenant, allowlisted shop, observed result and redacted evidence in the PR or release work order. Do not commit a completed checklist, report, screenshot or log artifact to the repository. Do not record credential values, OAuth state values, Authorization/Cookie headers, database/Redis URLs or raw Provider responses.

Automated regression is owned by GitHub Actions and does not complete this manual checklist, real PostgreSQL/runtime acceptance, performance acceptance or real-platform verification. The maintainer confirmed feature-level manual acceptance on 2026-08-21; the repository checklist below still tracks deployment, external infrastructure, credential and real-platform evidence, which must not be inferred from that feature sign-off.

## A. Credential

- [ ] Create a development-only offline credential for an authorized fixture shop; confirm the response contains metadata only.
- [ ] List credentials as the same tenant and verify credential ID, platform, shop, status, expiry, algorithm and revision.
- [ ] Attempt cross-tenant lookup/use and confirm denial without existence leakage.
- [ ] Rotate with the current revision; confirm a new active encrypted version and retired prior version.
- [ ] Retry rotation with a stale revision and confirm conflict.
- [ ] Revoke locally; confirm `status=revoked` and all later decrypt/use attempts are denied.
- [ ] Advance/use an expired fixture credential and confirm `status=expired` or credential-use denial.
- [ ] Inspect Admin, API, logs and audit evidence for absence of Token, ciphertext and secrets.

## B. Offline OAuth Foundation

- [ ] Start authorization using an exact allowlisted redirect and confirm `networkRequestExecuted=false`.
- [ ] Confirm the persisted state is random, hashed, expiring and bound to tenant, user, platform, shop and redirect.
- [ ] Complete the fixture callback once and confirm safe credential metadata creation.
- [ ] Replay the same state and confirm rejection.
- [ ] Use an expired state and confirm rejection.
- [ ] Use the state from another tenant/user and confirm rejection.
- [ ] Use a redirect not in the exact allowlist and confirm rejection.
- [ ] Confirm `oauth_authorization_started`, `oauth_callback_received` and credential lifecycle audit events contain no secrets.

## C. Provider

- [ ] Confirm `DouyinReadOnlyInventoryProvider` conforms to the exported P9 `InventoryProvider` interface.
- [ ] Confirm local publication pagination uses only the repository-confirmed `product.detail` operation.
- [ ] At L0, confirm no real Provider read/write route can reach Douyin. Separately review that L3 exposes only the operation-task platform-draft path.
- [ ] Review bounded connection/request/header timeouts, connection pool, page limit, <=100 SKU limit and response-size limit.
- [ ] Exercise offline/fake mappings for unauthorized, expired, rate-limited, unavailable, invalid-request and protocol errors.
- [ ] Confirm 429 exposes safe rate-limit state and `Retry-After` metadata without automatic business retry.
- [ ] Confirm internal and Provider request IDs correlate safe status/snapshot/audit evidence.

## D. Inventory Sync

- [ ] From an authorized tenant/shop fixture, manually trigger one read-only run with a unique `Idempotency-Key`.
- [ ] Confirm immutable snapshots, normalization and <=100 total SKU enforcement.
- [ ] Confirm existing P9 SKU binding calibration and manual-binding fallback are reused.
- [ ] Confirm run history, snapshot counts, calibration counts, manual backlog and audit correlation.
- [ ] Repeat the same idempotency key/payload and confirm the original result is returned.
- [ ] Repeat the key with a different payload and confirm conflict.
- [ ] Manually rerun only a failed/cancelled tenant-scoped source revision; confirm no automatic retry.

## E. Security

- [ ] Confirm tenant/store authorization on credential, control and read-run routes.
- [ ] Confirm strict JSON rejects unknown fields, multiple values and oversized bodies.
- [ ] Confirm Provider base URL is trusted config, official HTTPS host only, with no userinfo/query/fragment or non-443 port.
- [ ] Confirm OAuth replay, redirect allowlist and state binding fail closed.
- [ ] Confirm redaction covers Authorization, Cookie, access/refresh token, app/client secret, database URL and Redis URL keys.
- [ ] Confirm revoked/expired credentials cannot decrypt or invoke a Provider.
- [ ] Confirm kill switches override feature flags and all real calls remain denied at L0.
- [ ] Confirm no P10 inventory write or automatic business retry exists. At L0, production Worker/outbox dispatch remains disabled.

## F. Gray

- [ ] Configure at most one tenant, one shop and `maxSku<=100`; confirm overflow is rejected.
- [ ] Confirm Draft, PendingApproval, Approved, Active, Paused and Stopped are represented by the model.
- [ ] Confirm Approved/Active evaluation requires both Owner and Technical Lead approval.
- [ ] Confirm Owner and Technical Lead duties are performed by two different active administrators; verify their organizational responsibilities in the release work order because the application role model only proves distinct administrator identities.
- [ ] Confirm the system exposes no API that automatically grants either human approval.
- [ ] Confirm Pause and Stop block Provider read through the kill-switch/Gray guard.
- [ ] Confirm runtime remains L0 and no real Gray begins during this checklist.

## G. Recovery and Operations

- [ ] Use `backup-preproduction.sh` and confirm restore with the dump and checksum copied to a different path. Confirm that a corrupted copy fails before any database is created.
- [ ] Review `restore-preproduction.sh` explicit isolated target identity and production-restore denial.
- [ ] Use `rollback-preproduction.sh` to roll back all three application images to one compatible previous release. Verify service readiness and confirm that the database and volumes retain their contents.
- [ ] Execute timed backup/restore/rollback and five kill-switch drills only after independent pre-production exists.
- [ ] Record measured RPO/RTO, alert fire/recovery and dedicated-host performance evidence; do not infer these from code/build checks.

## H. Controlled Douyin Platform Draft Write

Run only on an independent pre-production or explicitly approved production target with a revocable test/allowlisted shop. L3 permits `save_as_platform_draft` only. It does not permit online publication, listing, inventory mutation, automatic business retry, unreviewed execution or multi-shop rollout.

- [ ] Confirm source HEAD/image, CI checks, migration backup, isolated restore, application rollback and rollback ownership are recorded in the release work order.
- [ ] Confirm the database contains at most one enabled tenant/shop allowlist and the selected shop is an active, authorized `douyin_shop` owned by that tenant.
- [ ] Confirm one active gray policy for the same shop with `maxSku<=100`, approved by two different administrators acting as Owner and Technical Lead.
- [ ] Confirm `PLATFORM_CAPABILITY_LEVEL=L3`, real Provider/network/credential/product-draft-write/Worker flags are true, `PRODUCT_PUBLISH_QUEUE_ENABLED=true`, and `WORKER_REAPER_ENABLED=true`.
- [ ] Confirm `PLATFORM_AUTOMATIC_RETRY_ENABLED=false`, `PLATFORM_INVENTORY_MUTATION_ENABLED=false`, and no online-publish setting is enabled.
- [ ] Keep provider, tenant, shop and write kill switches active until the final go/no-go; release only the approved scope and leave the read switch independent.
- [ ] Create the task from the operation-task center for one eligible product. Confirm product/shop/SKU/mapping/request snapshots are frozen and no platform request occurs before approval.
- [ ] Approve the exact draft version and payload hash, then execute once. Confirm a duplicate request/idempotency key does not create another downstream task or platform draft.
- [ ] Confirm the Worker revalidates task/draft/approval/attempt/downstream bindings and runtime controls before obtaining the Provider client.
- [ ] Confirm platform success produces one `product_publish_task`, one publication and expected SKU rows, then converges the operation task to `draft_written` without publishing online.
- [ ] Simulate queue unavailability and process interruption in pre-production. Confirm the transactional outbox re-delivers infrastructure work without recreating a completed platform draft and the task reaper converts an expired in-flight write to `result_unknown`.
- [ ] For `result_unknown`, confirm all legacy retry controls remain disabled. Use only manual read-only `product.detail` reconciliation with `operationtask.execute` and store-operation permission; queued, running and known-failed states must return 409 without mutation. An existing draft converges to success, while no match remains non-retryable and requires human investigation.
- [ ] Activate each provider/tenant/shop/write kill switch during a controlled drill and confirm platform access is blocked before the Provider call. Record alert/health behavior and recovery steps.
- [ ] Confirm the legacy direct create endpoint returns HTTP 409 with `DOUYIN_OPERATION_TASK_REQUIRED`; traditional publish, multi-target, batch, task retry and batch retry paths produce zero Douyin writes and zero local state changes.
- [ ] Inspect logs, audit events and Admin responses for absence of credentials, frozen Provider request secrets and raw platform payloads.
- [ ] After the observation window, pause/stop gray or re-engage kill switches according to the release decision. Do not expand tenant/shop/SKU scope without a new approval cycle.

## I. Organization, Permissions and Localization

Status: **not signed off**. These checks do not authorize real platform writes.

- [ ] Bootstrap a new isolated database using the configured default administrator. Verify every intended system navigation and action is available before creating an organization; another administrator or platform operator must not inherit the singleton Root identity.
- [ ] Repeat with an upgraded historical database. Verify the Root binding remains unique, normal members cannot select unauthorized organizations, and old sessions are revoked after a tenant switch or suspension.
- [ ] Exercise Root, organization admin, operator and readonly identities across user/role/shop operations. Distinguish intended 403 responses from incorrect permission mappings; check cross-tenant resource IDs are rejected.
- [ ] For all six languages, check login, mandatory password change, organization business settings, personal preferences and store stock overrides. Change language, refresh, open another tab, then sign out/in; verify server preferences and local state agree.
- [ ] Change language while a settings request is pending. A stale response must not restore the previous organization's preferences; a failed preference save must preserve the current selection and allow an explicit retry.
- [ ] Verify `YYYY-MM-DD`, `DD/MM/YYYY` and `MM/DD/YYYY` using UTC and organization timezones near midnight. Thai display must not silently change Gregorian business dates to Buddhist years. Currency formatting must retain the fact's original currency and amount.
- [ ] Verify organization configuration save, concurrent version conflict, historical restore, template preview, import without automatic writes, and export without secrets. AI/collect/inventory/order defaults must affect only their documented new-task/new-record paths.
- [ ] Check login and organization configuration at 1440/1280/1024/768/375 widths in every locale; review long text, loading/error/readonly states, dialogs, console errors and root horizontal overflow.
- [ ] Complete the remaining product/order/inventory/procurement/finance/customer/operations translations, rerun the strict whole-site audit, classify candidates and independently review the translated UI. A green incremental audit is insufficient.
- [ ] Verify the exact delivery HEAD passes required CI, PostgreSQL/Redis isolation, migration compatibility, Race and relevant E2E/security checks before signing off. Skipped or cancelled checks remain outstanding.

No schema migration is introduced by the localization changes. Rolling back code restores earlier behavior; the browser regional-display key may be cleared independently. Existing tenant migration and backup/restore requirements still apply.

## J. Existing Business Workflows

Use an isolated preproduction target with its own fresh database, Redis, uploads and Collector browser-profile/storage-state volumes; also verify a representative upgraded database. Record the tested source or image revision and the results in the release work order. Never point acceptance task creation or product sample collection at the production backend or production data volumes.

- [ ] Deploy the three images from one Release to the isolated preproduction target. Confirm readiness with PostgreSQL and Redis, fail startup with Redis absent, and observe readiness failure and recovery during a Redis interruption. Verify performance test mode is disabled and no performance accounts are created. Exercise Admin and its API proxy through the preproduction HTTPS ingress, then verify the authenticated Collector probe and Chromium in the isolated network. Production deployment may receive its separately approved health/readiness smoke only; it is not a product-collection test target.
- [ ] Run two concurrent PostgreSQL startups and verify migration serialization. Restore the verified off-host backup to an isolated target and confirm application rollback compatibility and the measured recovery objectives.

### Collector runtime rehearsal

- [ ] With two backend worker processes sharing the isolated Redis and two synthetic Collector endpoints/replicas, combine a single and a batch task for the same source. Check dispatch spacing and the concurrency cap across replicas; an alias must consume the same budget. Inject Redis loss, worker restart and connection loss; verify no new dispatch without the gate, no automatic replay of an unconfirmed attempt, and no duplicate product drafts. Distinguish a finished page timeout from an unconfirmed transport timeout. Keep any interrupted lease until its safe release or bounded expiry.
- [ ] Make the authenticated Collector registry unavailable and confirm the Admin collection forms are read-only while historical tasks remain visible and the create API refuses new tasks. Restore the registry and confirm only live available/beta/batch capabilities return. Use the [source metrics checks](OBSERVABILITY_ARCHITECTURE.md#采集运行观测) to confirm source labels, counts, retention, and routing to an approved test alert receiver.

### Collector live-sample boundary

Collector tasks persist task status, diagnostics and raw collection results inside TradeMind even when the external product page is only being read. Therefore, live product-page samples belong in isolated preproduction, never in production. The external platform must not receive business mutations from acceptance.

- [ ] Before a live sample, confirm the isolated target/release revision, approved provider and URL type, permitted platform access, a dedicated revocable test account when login is required, one controlled sample URL, business-required fields, and a reviewer. Begin with a clean anonymous browser context; test a dedicated browser Profile separately only when required. Never use production cookies, browser profiles, shops or credentials.
- [ ] Collect one URL at a time with batch collection disabled and the lowest approved concurrency. Use only the provider's documented throttle. Do not manually replay requests or trigger batch retries for live samples. If an unexpected retry or repeated navigation occurs, stop the sample and review it in the isolated environment.
- [ ] Review the product page and the Collector result side by side for title, price/currency, main/detail images, attributes and SKU/stock only where those fields are required and publicly/authorizedly exposed. Missing, ambiguous or inaccessible fields remain missing/partial; do not infer or fabricate values. Record per-source pass/partial/fail and the field-level discrepancy in the existing release work order, not a new repository artifact.
- [ ] 1688：仅使用 detail.1688.com 的正整数商品详情链接。逐项核对标题、页面可见价格、主图、详情图、参数与实际规格；价格缺失时不得从解析测试样例推断。
- [ ] 拼多多：仅使用带正整数 gid 或 goods_id 的 Pifa 批发详情链接。确认普通消费端/移动端链接在创建任务前被拒绝；价格、图片、属性、规格与库存只核对页面实际公开的字段。
- [ ] 淘宝/天猫：仅使用文档列出的商品详情链接。核对标题、价格、图片、属性与实际规格；页面未显示库存时标记未知，并区分系统兼容生成的默认规格与平台实际规格。
- [ ] 速卖通：每次只验证一个商品。不要将顶层商品价格视为保证字段；记录页面实际价格/币种证据及缺失的规格、属性或详情图。
- [ ] 自定义链接：按规则域名和页面分别验收。逐项核对标题、价格、图片、参数；字段取决于规则，不得把兼容生成的默认规格当成来源商品规格。
- [ ] SHEIN 与 Temu：采集入口未启用时不执行实时样本。后续若分别开放，须分别完成 URL、字段、匿名访问和失败恢复验收后再展示入口。
- [ ] Stop immediately on login walls, CAPTCHA, bot challenges, access denial, unexpected redirects or uncertain external request semantics. Record the access outcome as blocked/login/verification-required and the missing fields; do not bypass challenges, rotate identities, evade rate limits, or try another account to defeat a block.
- [ ] Confirm no platform-side product, listing, order, shop-setting or other business write occurred. If page behavior or outbound requests make read-only intent uncertain, stop and do not sign off that provider.
- [ ] Exercise collection through product draft and AI review/apply/undo only against isolated preproduction data, including expired test browser sessions, provider errors, partial results and on-screen recovery. Run each approved provider separately with controlled samples. SHEIN/Temu remain out of live acceptance while their status is planned; record unsupported providers as not applicable, not passed.
- [ ] Exercise registration, invitation, password reset and task notification through a controlled SMTP mailbox. Verify language, delivery, expiry, session revocation and failed delivery feedback.
- [ ] Reconcile a paid order through SKU matching, single-warehouse reservation, picking, pack verification, shipment and a return. Interrupt and manually resume fulfillment. Verify one shipment, one stock deduction, retained audit facts and rejection of SKU changes after a successful inventory event.
- [ ] Verify purchase approval, partial receipt and original-receipt return with separate roles. Reconcile warehouse balances and immutable movement quantities after duplicate submission and a stale revision.
- [ ] Import and reconcile controlled settlement, carrier, warehouse and advertising fee samples. Check refund status, historical cost gaps, ambiguous currency, confirmed exchange-rate snapshots and CSV values against source records.

## Real Platform Acceptance

Status: **blocked_by_external_infrastructure_and_credentials**

The following remain separate and must not be attempted until an independent pre-production server, managed key source, Douyin app credential, revocable allowlisted shop, approved release work order and Section H controls are available:

- [ ] Real OAuth authorization and callback.
- [ ] Real credential rotation/revocation drill.
- [ ] Real `product.detail` read, pagination, timeout and rate-limit validation.
- [ ] Real read integration, snapshot/calibration/manual rerun evidence.
- [ ] G0/G1 read-only Gray with Owner + Technical Lead approval.
- [ ] One L3 `save_as_platform_draft` write using the operation-task-only path and the full Section H recovery/kill-switch drill.
- [ ] Dedicated-host performance, soak, alerts, RPO/RTO and final Production Acceptance.

Production inventory write, online publication, automatic business retry and multi-shop rollout are not part of this checklist and remain unapproved. Until every applicable CI, manual, backup, gray, rollback, credential and release-work-order item is signed, the correct status is **code ready for controlled acceptance, not live**.
