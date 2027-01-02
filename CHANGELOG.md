# Changelog

All notable changes to TradeMind are documented here.

## Unreleased

- Align Admin pagination with the right edge of each list, table or drawer. On phones, show totals above the page buttons for multi-page lists.
- Show the current Admin build version on its own sidebar row and let users check the latest stable GitHub release on demand.

## v0.3.9

- Apply embedded, versioned PostgreSQL migrations on startup. Preserve legacy setup on first adoption and verify migration history before applying new files. See the [migration guide](docs/MIGRATION_LOCK_DESIGN.md).

- Let Root manage system alert recovery notifications in Site and alerts. Preserve the resolved status on delivery and retry. Remove unused cache singleflight, rate limit fallback and alert scan lookback options.
- Manage 46 operational limits in system settings, including session lifetimes, login lockouts, worker heartbeats, stale detection, task recovery, alert scan timeouts, webhook request size, Douyin Shop inventory reads and offline OAuth state expiry. Existing environment values remain deployment defaults. Batch limits apply on the next request and other overrides apply after backend restart.
- Move pre-production declarations to the [deployment instructions](docs/env.md#独立预生产). Keep legacy `P10_*` names working and reject conflicting new and old values.
- Move [optional deployment examples](docs/env.md#按需部署配置) out of the root template and restrict the full Compose Collector to its required environment variables. Remove the unused password reset option. Users must still change an administrator-issued password at sign-in.

- Fence inventory writes against stale leases, credential rotation and changed listings. Keep ambiguous marketplace responses under review.
- Detect queue movements during reservation checks and verify batch details against current members. Reject inconsistent returns and out-of-range stock movements.
- Release the cash flow read transaction before report calculations. Report isolated query costs and lock contention in CI.
- Defer workspace discovery, reuse localized date formatting and invalidate stale inventory confirmations.

- Protect reserved inventory messages during recovery, verify shop and listing identity at completion, and preserve review warnings alongside partial dispatch counts.
- Show related listing attempts on demand, compact the Admin translation payload and logo, and defer image provider requests until dialogs open.
- Reuse ordered ledger rows across multi-document reports and extend isolated query plans with dense SKU selections and join statistics.

- Guard threshold updates against concurrent policy creation and operator revocation, and verify linked stock movements on order and return operations.
- Keep queued work pending during backlogs, distinguish unsent attempts from unknown provider outcomes, and verify batch completion against active tasks.
- Reuse verified ledger entries on replay and bound label lookups within a task snapshot. Pack Admin translations by language and decode them on first use.

- Return the effective inventory confirmation threshold and a full-scope digest in previews. Verify submitted digests and commit the audit entry with the threshold update.
- Serialize sync claims per listing, reconcile terminal batch counts, and block overlapping order restores and physical returns.
- Recheck scoped ledgers on receipt and payment replay and reuse failure classification windows for cursor pages.

- Guard inventory retries and worker completion by attempt. Report partial dispatch, refresh both batches when tasks move, and require review of uncertain platform writes.
- Commit order deduction claims with stock movements, protect reservations and damaged stock, and validate receipt and payment evidence on replay.
- Recheck threshold selections at confirmation, share classification windows across failure counts and pages, and index translations once on demand.

- Keep inventory sync actions within selected listings and writable shops. Check access to every task before exposing or retrying an entire batch.
- Count filtered failures across all source pages and fetch order exception details after pagination. Discard stale dashboard and drawer results when access changes.
- Verify receipt and payment evidence, reversal references and per-currency cash-flow trends. Preserve valid historical credits and incomplete amounts.
- Reduce the Admin entry bundle by keeping UTF-8 text in minified JavaScript.

- Batch inventory alert counts across authorized shops, preserve shop thresholds and scope list results to the matching publications. Dashboard summaries avoid loading detail pages.
- Align open exceptions and failed task drill-downs with dashboard counts. Preserve incomplete metric states on legacy responses and validate cash movements against the UTC ledger snapshot.

- The dashboard distinguishes incomplete store counts, unavailable metrics and missing store access. The operations queue supports filters by business area and priority and can reload one source at a time.
- Receivables forecasts and queue alerts now read both ledgers in one cash-flow transaction per request. Currencies with unresolved evidence retain a visible gap.

## v0.3.8

### Container publishing

- Publish only verified versions to GHCR. Ordinary commits no longer move `*-main`; SHA aliases are attached only after all three version tags have been verified.

### TradeMind MCP

- Added versioned tool results and exact money metadata, tenant quotas, approval previews and task reconciliation, OAuth refresh rotation, client templates, operational analytics and emergency stop. See `docs/mcp.md` before upgrading.

- Added an opt-in tenant MCP server, local stdio bridge, scoped client grants, PKCE consent, invocation history, read-only operations workflows and human-reviewed drafts and task requests. No automatic publication, inventory mutation or payments.

### Admin navigation and controls

- Grouped settings by task while keeping configuration status one click away. Existing URLs, search results and access restrictions are preserved.
- Standardized field sizes and responsive filters. Page actions, save controls and table action columns now default to right alignment.

### Operating cash flow

- Added actual dates to receipt and payment evidence without backfilling older entries. Finance can now trace period movements and review due balances, aging and collection or payment cycles by currency. Daily and weekly reports separate cash from profit.
- Added manual enterprise forecasts with an append-only local history and source-level variance review. Upgrade both ledgers and the new `cash_forecast_snapshots` table before using the new Admin. No external transfers or background jobs.

### Sales receivables and expected cash flows

- Added a store-scoped, append-only receipt ledger with explicit opening balances, refund treatment, due dates, installment reversals and review after source changes. The migration creates `settlement_receipt_entries` without confirming historical amounts.
- Added per-currency cash projections and seven-day shortfall links for administrators with access to both ledgers. Projections exclude overdue and unverified amounts and do not initiate payments or represent bank balances.

### Payables workspace

- Finance now groups outstanding balances by currency and provides due-date planning, aging, and drill-downs for effective payment entries. Opening amounts and reversed payments are excluded from spending. Mixed or inaccessible product assignments remain unallocated.
- Operations now links to overdue, due-today, upcoming, overpaid, unconfirmed and blocked orders. Both surfaces reuse existing read permissions; no new payment command or migration was added for this view.

### Purchase payables and supplier statements

- Added an append-only, tenant-scoped ledger for explicitly confirmed opening balances, externally made payments and reversals. Supplier statements separate outstanding, overdue and overpaid amounts by currency and exclude unconfirmed or inconsistent orders. The feature does not initiate payments.
- The additive `purchase_payable_entries` migration does not backfill historical orders. Both new permissions default to administrators only.

### Operations dashboard

- Added on-demand daily and weekly reports with currency-specific comparisons and links to unverified orders. A separate prioritized queue links to outstanding operational and purchasing tasks. The default product dashboard no longer labels failed collections as today's total.

### Operating decisions

- Review SKU performance and stock risk on the current warehouse page. Compare adjacent periods on demand and open the matching SKU in profit analysis; incomplete or mixed-currency evidence does not trigger purchasing.
- Open currency-specific profit gaps and follow orders into freight, warehouse and refund records. Reviewers can return to their filters without restoring fee-allocation consent.
- Compare read-only SKU break-even and target prices, and simulate warehouse replenishment with or without inbound stock. Neither simulation changes prices, inventory or purchase drafts.

### Operating profit analysis

- Added currency-specific daily dashboards, exception review, explicit line-level fee simulations, product rankings and local nearest-neighbor diagnostics. Warehouse health groups inventory risks and separates unpriced units from current supplier estimates. Larger report summaries use consistent batched reads.

- Added a read-only, store-scoped profit analysis view with currency-separated store, platform, product and SKU totals. Users can trace fee sources, filter loss-making products and adjust the low gross margin threshold. Missing costs and ambiguous attribution remain pending.

### Inventory turnover and replenishment

- Filter warehouse suggestions and CSV exports by stock risk over 7, 30 or 90 days. Review order deductions, returns, time-weighted stock and lead-time coverage without changing draft quantities.
- Distinguish missing or inconsistent ledger records from verified zero outbound units. Inventory history requires `inventory.view` in addition to `procurement.view`; basic queries and exports remain available without it.

### Purchase follow-up and supplier performance

- Follow pending replenishment quantities back to purchase orders for the same warehouse and SKU. Filter purchases by supplier, warehouse, status, number and time since approval.
- Review supplier results by currency across the latest 100 approved, non-cancelled orders. Check receipt times, completed returns and changes in SKU unit prices against the source documents.

### AI text plans, local pricing and fulfillment follow-up

- Preserve the reviewed generation options across preflight, creation and manual recovery. Show reported token usage for current results, not estimated charges.
- Show the cost basis of each pricing preview. Recheck versioned confirmations against current product and SKU data before updating local prices.
- Keep order and reconciliation filters when navigating fulfillment exceptions and link to related order and stock records.

### Product review and operational follow-up

- Separate original collection quality from editable draft completeness and platform checks. Filter by missing fields or placeholder variants and keep dashboard source and date filters during drill-down.
- Review batch check issues and AI text warnings without carrying hidden selections into an apply action. Inspect stock by warehouse, follow SKU movement history, and isolate missing cost evidence without changing financial records.

## Earlier changes through v0.3.7

### Collector runtime and recovery

- Share source concurrency and dispatch spacing between single and batch Collector tasks across workers. Preserve bounded reservations on unconfirmed requests and avoid automatically replaying those attempts after a restart.
- Disable task submission when only the static provider catalogue is available. Show rate limits separately from access challenges and record source-level latency, failures and imported-result quality through internal metrics.

### Independent pre-production deployment

- Deploy Admin, API and Collector from one immutable release. Check application paths inside the isolated stack and expose the Admin proxy on host loopback.
- Validate three-image rollback and verify relocated backup dumps before restoring to a separate database.

### Production readiness and order recovery

- Gate deployment on API readiness and compatible Backend, Admin and Collector images from the same release. Publish copy-ready digest references in Release notes.
- Require Redis before staging and production startup and serialize PostgreSQL schema changes on one locked session. Skip performance account provisioning when performance test mode is disabled.
- Restore tenant-scoped SKU matching and protect existing inventory facts. Freeze the local SKU code when a wave has no order code, and recover interrupted allocation and fulfillment requests after lease expiry.
- Keep accepted SMTP messages valid when session teardown fails.

### Admin copy cleanup

- Remove redundant page introductions, form notes, and email preview copy. Surface related settings links in page headers and keep actionable feedback close to controls.

### Backend dependency security (2026-11-14)

- Upgraded `golang.org/x/net` to `v0.62.0` and its required Go dependencies to remediate `CVE-2026-78661`, which blocked both AMD64 and ARM64 backend image vulnerability scans.

### Admin interface and layout maintenance (2026-11-02)

- Simplified page headings, secondary labels, settings panels and authentication screens while retaining actionable status and risk guidance; removed fabricated login metrics.
- Reused shared spacing and form components, bounded short configuration forms, and corrected nested card padding, narrow-screen header clipping and product metadata wrapping.
- Stopped the business settings loading indicator after a failed read and preserved retry, readonly and submission behavior. Extended existing regression coverage for responsive layouts and guarded configuration writes.
- Audited repository entry points beyond Admin and corrected stale Collector paths, environment-variable names, command descriptions, queue and E2E guidance, and misleading provider metadata without changing runtime contracts.
- Fixed homepage overflow at 1024px, balanced authentication screen spacing, and restored freight-page styles and full-width store selection. Removed the freight import dialog's scale transition to prevent incorrectly sized dropdowns during fast interactions; retained import validation and confirmation safeguards.
- Let shared page titles and necessary subtitles wrap across supported viewports, with a full title row at 768px and below. Improved the customer conversation form's labels and mobile layout while preserving internal, platform and AI message distinctions and existing reply safeguards.
- Refreshed menus, breadcrumbs and inventory run/request status options when the interface language changes without reloading authentication or discarding unsaved form values. Added route-derived locale and viewport regression coverage with initial API-read failure checks.
- Extended the shared E2E write guard to all `/api/**` namespaces, including legacy Collector endpoints, with synthetic regressions for blocked writes, explicit mocks, request counts and read fallback.
- Clarified Redis 7 requirements for native development and isolated tests to match Compose / CI and the existing OAuth `GETDEL` usage.
- Centralized unprofiled Collector pages with public HTTP/WebSocket guards and blocked Service Workers. Release provider and custom-profile contexts when setup fails while preserving the original error and successful profile behavior, with 16 added browser lifecycle regression cases.

### Six-language Admin localization and tenant branding (2026-10-28)

- Completed the strict Admin source audit with six-locale coverage, dynamic language-switch labels, localized API error guidance, and regression checks that preserve raw business identifiers and diagnostics.
- Connected tenant branding to the workspace header, including tenant-scoped refresh after save and restore, HTTPS-only custom logos, and responsive header coverage.
- Hardened the existing internationalization audit and made its CI job install pinned workspace dependencies before the strict inventory and changed-line checks.
- Local acceptance passed for 340 Admin source files with zero strict-audit candidates, Admin Vitest, TypeScript, production build, and localization browser scenarios. Umi/renderer was upgraded to `4.7.28` with exact patched dependency overrides; the production dependency audit is now 0 Critical/0 High, with 22 Moderate and 8 Low findings remaining. Full production-preview E2E and external security acceptance remain tracked in the current acceptance report.

### User and permission security maintenance (2026-10-24)

- Added a consistent 12–72 character ASCII password policy for new credentials, secure local password generation and explicit copying, including one-time reset credentials.
- Added tenant-scoped user soft deletion and deletion of empty custom roles with transactional audit, credential revocation, self/last-administrator/system-role protection and regression coverage. New PostgreSQL concurrency checks await isolated CI validation.
- Made sensitive user, role, password, shop authorization, global configuration and session-revocation audit writes transactional; added failure/denial auditing and PostgreSQL audit-chain concurrency protection.
- Bound OAuth state to the initiating tenant, user and security version, and committed credentials, provider metadata and success evidence together.
- Fenced refresh persistence for all five platform providers so late responses cannot restore revoked shop credentials; propagated persistence failures and audited successful background refreshes transactionally.
- Closed public registration that previously provisioned administrators; console users are created by authorized administrators and must change temporary passwords.
- Added tenant isolation to affected collection/runtime/file APIs and legacy browser-profile migration, plus token/session revocation and last-administrator concurrency regressions.
- Scoped AI batches, image tasks and related product/file resources, customer-message synchronization, shop summaries and operations aggregates by tenant; quarantined legacy AI batches with conflicting or incomplete ownership evidence.
- Extended audit hashes to actor/session/request metadata, made logout and its evidence atomic, and anchored partial-day integrity windows to verified predecessor records.
- Removed a warehouse row-lock upgrade that could deadlock concurrent order inventory reservations; added a deterministic PostgreSQL concurrency regression.
- Restricted global key rotation to active tenant-zero system administrators, made rotation control and audit writes atomic, serialized PostgreSQL control requests, and scoped audit-integrity checks to the authenticated tenant.
- Completed role editing, permission preview/comparison, guarded Admin mutations and authenticated operations navigation, with mocked RBAC E2E coverage. Remote CI, full independent security review and final human acceptance remain pending; see the permission checklist.

### Container publishing and release pipeline

- Unified backend, admin, and collector candidates under `ghcr.io/lien0219/trademind` with commit-scoped tags, OCI source labels, SBOM, provenance, platform checks, and Trivy gates.
- Added ordered promotion and an idempotent GitHub Release workflow that binds `deploy/IMAGE_VERSION`, the source commit, Git Tag, release notes, and three immutable service digests.
- Added a pull-only production Compose file with runtime-only secrets and persistent PostgreSQL, Redis, upload, and Collector browser data volumes.
- Kept historical GHCR Packages untouched and documented the manual migration and rollback procedure.

### Container security hardening (2026-10-21)

- Updated Admin, Backend, and Collector image dependencies and removed Collector build tooling, caches, and fixtures from the production runtime image.
- Kept blocking `CRITICAL,HIGH` vulnerability and secret scans for both `linux/amd64` and `linux/arm64`; sanitized diagnostics no longer retain secret matches or source content.
- Bound SBOM and SLSA provenance statements to each platform digest and the exact Git repository, commit, and Dockerfile context before promotion.
- Treated valid successful Trivy container image reports with omitted Results as complete clean scans while failing closed on failed scans or missing artifact identity. (2026-10-22)

## v0.3.0 - 2026-09-29

### Carrier freight invoice ledger and profit estimate V6 (2026-09-28)

- Added a strict, store-scoped carrier invoice CSV flow with a zero-write preview, exact carrier/tracking-number matching, explicit hash-bound confirmation, and immutable per-package actual freight facts.
- Added duplicate and conflicting invoice protection, append-only adjustments and one-time reversals, non-negative net enforcement, and profit coverage rules that keep incomplete or currency-mismatched freight from replacing estimates.
- Added the Finance workbench, permissions, operation logging, API contracts, and regression coverage without carrier API calls, waybill creation, FX conversion, workers, or automatic retries.

### Inventory and refund reconciliation hardening (2026-09-29)

- Prevented SKU metadata updates from overwriting a newer concurrent inventory projection; new controlled Demo SKUs now start with zero compatibility stock.
- Kept partial refunds from being classified as full inventory restoration during order reconciliation.
- Fixed a missing database migration and stabilized the carrier-freight regression workflow.

### Advertising fee attribution ledger and profit estimate V5 (2026-09-08)

- Added a strict, store-scoped local advertising-spend CSV flow with a zero-write preview, 2 MiB/1000-row limits, file and calculation hashes, shop IANA timezone boundaries, and deterministic equal allocation across paid, non-cancelled orders.
- Added immutable import, spend, and order-allocation facts, payload-bound idempotent confirmation, append-only signed adjustments, one-time reversals, non-negative net enforcement, dedicated permissions, operation logging, and tenant/store fail-closed reads and writes.
- Added a responsive Finance workbench, order-profit deep links, API contracts, backend/Admin regression tests, isolated PostgreSQL concurrency coverage, and five-viewport guarded Playwright scenarios.
- Upgraded order profit estimates to `order_profit_estimate_v5`; only confirmed advertising allocations explicitly declared outside settlement coverage enter known contribution. No advertising-platform API, authorization, automatic pull, scheduler, FX conversion, accounting posting, voucher, marketplace write, worker, or retry capability was enabled.

### Warehouse operation fee ledger and profit estimate V4 (2026-09-08)

- Added tenant- and warehouse-scoped versioned rate cards for outbound, per-item picking, and per-package packing fees, with zero-write preview and currency-consistent confirmation against completed, packing-verified fulfillment facts.
- Added immutable one-per-order fee snapshots, payload-bound idempotency, optimistic rate and wave revisions, append-only signed adjustments, one-time reversals, non-negative net enforcement, operation logging, and store-scoped read/write permissions.
- Added a responsive Finance workbench with guarded preview-before-confirm flows, stable retry keys, readonly and request-state coverage, direct links to orders and profit details, plus contract, Go, Admin unit, Playwright, migration, and isolated PostgreSQL concurrency regression coverage.
- Upgraded order profit estimates to `order_profit_estimate_v4`; only structurally valid, confirmed, currency-consistent warehouse-operation fees enter known contribution. No historical backfill, daily storage rent, WMS/provider integration, automatic posting, FX conversion, AP/AR, voucher, payment, marketplace write, worker, or retry capability was enabled.

### Fulfillment cost snapshots and profit estimate V3 (2026-09-08)

- Added one immutable, tenant-scoped cost fact per fulfilled order item, freezing quantity, currency, supplier identifiers, source timestamps, candidate evidence, and explicit resolution status in the same transaction as inventory deduction, shipment, order lifecycle, and fulfillment idempotency.
- Made missing, ambiguous, currency-mismatched, or invalid catalog costs non-blocking for shipment while keeping profitability incomplete; snapshot persistence failures roll back fulfillment, and idempotent replay cannot duplicate facts.
- Upgraded order profit estimates to `order_profit_estimate_v3`: fulfilled orders read only immutable snapshots, historical fulfilled orders without snapshots never fall back to current prices, and unfulfilled orders keep clearly labeled catalog estimates. No FIFO, weighted-average valuation, historical backfill, FX conversion, accounting COGS, marketplace/carrier/payment write, worker, or retry was enabled.

### Platform settlement reconciliation and profit estimate V2 (2026-09-07)

- Added store-scoped local CSV validation preview and explicit, hash-bound confirmation that atomically appends immutable settlement import and transaction facts with idempotent replay, duplicate suppression, and conflicting external-transaction rejection.
- Added `matched`, `pending`, `mismatch`, and `blocked` order reconciliation list/detail APIs, bounded CSV export, dedicated permissions, audit logging, and a responsive Finance workbench with preview-before-confirm and readonly write safety.
- Upgraded order profit estimates to `order_profit_estimate_v2`; only matched platform fees enter known contribution through an injected read contract, while unmatched, advertising, and warehouse fees remain unset. No marketplace, payment, banking, automatic repair, payout, accounting voucher, worker, or retry capability was enabled.

### Order profit estimate and fee-gap workbench (2026-09-06)

- Added tenant- and store-scoped read-only order profit list/detail APIs and bounded CSV export using exact currency minor-unit conversion, JavaScript-safe integers, and spreadsheet-formula neutralization.
- Added a responsive, permission-aware Finance workbench that separates known contribution from complete estimated profit and links operators to the supporting order, fulfillment wave, supplier, and refund facts.
- Uses current supplier catalog prices only as estimates and leaves missing platform, advertising, and warehouse fees unset; no historical COGS ledger, accounting settlement, automatic allocation, platform write, worker, or retry was enabled.

### Local shipping rates and manual freight confirmation (2026-08-28)

- Added tenant-scoped local shipping channels and deterministic rate templates matched by warehouse, destination and weight, using integer minor-unit fees and optimistic revisions.
- Added explicit wave-order freight quoting and an idempotent transaction that revalidates the wave, order destination and selected rate revision before preserving an immutable quote snapshot; changed weight or carrier requires re-quotation before packing.
- Added the permission-aware Admin configuration and packing-workbench flow, contracts and regression coverage without enabling carrier quotes, waybill or official-label creation, automatic channel selection, marketplace writes, workers or retries.

### Outbound packing scan verification (2026-08-27)

- Required newly created fulfillment waves to scan the frozen order number, every expected SKU/barcode quantity and the carrier label before an order can become packed, with optional positive integer gram weight capture.
- Added revision- and idempotency-protected transactional validation plus immutable verification and line-scan facts, while surfacing successful verification in the read-only fulfillment reconciliation timeline.
- Added a responsive, permission-aware Admin scanning workbench and preserved the legacy manual packing path only for pre-existing waves, without enabling carrier, printer, scale, marketplace, worker or automatic retry integrations.

### Fulfillment picking waves and packing review (2026-08-24)

- Replaced the Admin batch-fulfillment shortcut with persistent, tenant- and store-scoped waves for same-warehouse paid orders that already hold complete reservations, including immutable order/line snapshots and exclusive active assignments.
- Added revision- and idempotency-protected start, pick/shortage, per-order packing, explicit completion and cancellation transitions; shortages block packing, completion persists partial results without automatic retry, and interrupted completion can be resumed under one server-owned lease.
- Reused the existing local fulfillment transaction only after packing, blocked direct and legacy batch bypass for assigned orders, and retained reservations on wave cancellation while keeping automatic allocation, cross-warehouse splitting, logistics/marketplace writes and new workers disabled.

### Replenishment to purchase draft (2026-08-24)

- Added an explicitly confirmed Admin flow that turns selected warehouse replenishment suggestions into one local purchase-order draft for a common supplier, with quantity and supplier-SKU review before the write.
- Revalidates tenant-scoped inventory, compatibility projection, supplier bindings, currency, minimum order quantities, and a deterministic suggestion snapshot before atomically reusing the existing purchase-order create transaction; stale or conflicting batches create nothing.
- Added manage-permission and idempotency protection, audit labels, API/service contracts, backend and Admin regression coverage, while keeping submission, approval, receipt, supplier calls, marketplace writes, workers, and automatic purchasing disabled.

### Order warehouse allocation workbench (2026-08-24)

- Added tenant- and store-scoped whole-order warehouse candidates for paid, unfulfilled orders, with deterministic default-warehouse preference and explicit blocks for missing SKU bindings, partial inventory facts, insufficient single-warehouse availability, and compatibility-projection mismatches.
- Added payload-bound idempotency and candidate revisions that are revalidated inside the order inventory transaction before atomically binding one warehouse and reserving every order line; stale balance versions or any line failure roll back the full confirmation.
- Added the responsive Admin workbench, read-only mode, API and service contracts, backend transaction coverage, and five-viewport/write-safety E2E coverage without enabling automatic allocation rules, split fulfillment, workers, logistics integrations, or marketplace inventory writes.

### Warehouse-aware inventory center (2026-08-24)

- Made warehouse balances the physical-stock read authority for the inventory center, including warehouse-scoped on-hand, reserved, in-transit, damaged, sellable, and available quantities with explicit compatibility-projection reconciliation.
- Reconciled `product_skus.stock` and replenishment fail-closed checks against global sellable stock instead of raw on-hand, so damaged returns remain non-sellable without producing false ledger mismatches.
- Kept collected source stock only in raw SKU metadata while initializing new ERP SKU projections at zero, and added Admin warehouse filtering, responsive regression coverage, contracts, and documentation without enabling automatic repair, replenishment, workers, or platform inventory writes.

### ERP sales returns and refunds (2026-08-23)

- Added tenant-scoped, item-level refund-only and return-and-refund cases with cumulative over-return protection, revision checks, payload-bound action idempotency, cancellation allocation release, and immutable action facts.
- Added atomic original-warehouse receipt for sellable and damaged dispositions. Sellable stock updates warehouse availability and the compatibility projection; damaged stock increases on-hand and damaged together without increasing available stock. Every receipt writes a dedicated sales-return effect, movement, and compatibility log exactly once.
- Added separated manage/approve/receive permissions, Admin list/detail/order-entry workflows, operation-log labels, API contracts, migration coverage, five-viewport regression, and write-safety checks without enabling payment refunds, marketplace after-sales APIs, exchanges, retries, workers, purchasing, or platform inventory writes.

### ERP purchase returns (2026-08-22)

- Added tenant-scoped, receipt-bound purchase returns with cumulative over-return protection, revision-checked state transitions, action idempotency, separated approval/execution duties, and cancellation that releases receipt allocation.
- Completed returns atomically deduct warehouse available stock and update immutable movements, compatibility logs, and the `product_skus.stock` projection; insufficient stock rolls back the entire return.
- Added Admin list/detail/create workflows, permission-aware and readonly controls, audit labels, API contracts, PostgreSQL allocation-concurrency coverage, and five-viewport/write-safety regression coverage without enabling supplier settlement, real-platform inventory writes, automatic replenishment, or new workers.

### Order and inventory production hardening (2026-08-21)

- Enforced order-operation permission checks on every Admin order write endpoint, including order, line-item and shipment mutations.
- Prevented replacing order lines after a successful inventory reservation or deduction, and locked the line row during inventory application to serialize concurrent lifecycle updates.
- Stabilized warehouse-ledger regression assertions so movement verification does not depend on timestamp or UUID ordering.

### Container package consolidation (2026-08-21)

- Restricted automatic container image publication to image-related pushes on `main`, while retaining validated `v<version>` releases and manual runs that fail closed outside `main` or a version tag.
- Consolidated backend, Admin and Collector images under one `trademind` GHCR package with service-prefixed validation, version, SHA and latest tags, preserving separate multi-platform manifests and immutable deployment digests.

### ERP procurement foundation (2026-08-20)

- Added tenant-scoped warehouse and supplier master data, supplier-to-product SKU bindings, and separated view/manage permissions.
- Added revision-protected purchase-order submission, approval, cancellation and closure, plus transactional partial receipts with over-receipt rejection and payload-bound idempotency.
- Added warehouse stock balances and immutable purchase-receipt movements while preserving `product_skus.stock` as the compatibility authority until all legacy stock writers are migrated.
- Added API contracts, role-matrix regressions, procurement transaction tests, and the staged ERP architecture boundary without enabling real-platform inventory writes.
- Added the production-oriented Admin procurement workspace for warehouse and supplier maintenance, purchase-order creation and review, revision-checked state transitions, and idempotent partial receipt confirmation, with responsive and write-safety regression coverage.
- Migrated manual inventory adjustments to warehouse-selected, idempotent transactions that atomically update warehouse balances, immutable movements, compatibility logs, and the `product_skus.stock` aggregate projection.
- Added bounded historical-stock migration to the default or pending-allocation warehouse, reconciliation APIs and Admin workspace, and PostgreSQL concurrency coverage without enabling platform inventory writes, automatic replenishment, or new workers.
- Separated SKU metadata from inventory writes: create and update reject direct stock values, newly created SKUs start at zero, and all SKU mutation routes enforce product-write permission and tenant visibility.
- Migrated order inventory lifecycle to the warehouse ledger: payment/processing reserves `reserved`, shipment/fulfillment deducts `on_hand`, pre-shipment cancellation releases reservations, and post-deduction refund/cancel restores on-hand stock. Added tenant/warehouse effect binding, reserved movement snapshots, legacy-effect backfill, locked-order-line protection, platform-sync preservation, and responsive/write-safety regression coverage without enabling real platform inventory writes, automatic replenishment, or new workers.

### Database migration reliability (2026-08-15)

- Reconciled legacy and canonical PostgreSQL index names only when their definitions are otherwise identical, while keeping different definitions fail closed, so repeated `AutoMigrate` startup no longer fails on an equivalent duplicate inventory index.

### Naming consistency (2026-08-14)

- Normalized Go identifiers to standard initialisms such as `ID`, `SKU`, `URL`, `API`, `HTTP`, `JSON`, `UUID` and `OAuth` without changing JSON fields or API payloads.
- Renamed `ai_image_task_items` to `image_task_items` and removed the `p7` phase marker from nine production performance index names through transactional, fail-closed upgrades that preserve existing data.
- Replaced phase-numbered source paths with responsibility-based names across backend migrations/modules, Admin inventory sync, integration tests, pre-production scripts, and production documentation; compatibility environment variables, routes, and legacy schema inputs remain unchanged.
- Added affected quality checks for Go initialisms and lowercase, domain-oriented table, index, constraint, trigger and function names.

### Multi-architecture container publishing (2026-08-14)

- Added a single `deploy/IMAGE_VERSION` source and automated GHCR publishing for backend, Admin and Collector images.
- Published normalized branch, full-SHA and branch-version tags for validation builds; validated `v<version>` tags on `main` publish stable version tags and `latest`.
- Added Linux AMD64/ARM64 manifests, OCI metadata, SBOM, provenance and Compose selectors for local builds or prebuilt images.
- Kept image publication separate from deployment, traffic changes, database operations and real-platform activation.

### Application backup and restore retirement (2026-08-14)

- Removed application-level backup management and restore validation Admin pages, APIs, permissions, configuration, services, metrics, default alerts, dashboard and module-specific runbooks.
- Delegated automatic backups, encryption, retention, PITR, alerting and isolated restore drills to the cloud database and operations platform while retaining external disaster-recovery, database rollback and P10 pre-production release gates.
- Stopped managing legacy `backup_jobs`, `backup_verifications` and `restore_jobs` through `AutoMigrate`; existing tables and rows remain untouched pending an explicit retention or archival decision.

### Observability production hardening (2026-08-14)

- Added explicit trusted-proxy and metrics CIDR allowlists with staging/production fail-closed validation and exact Nginx protection for `/internal/metrics`.
- Replaced lifetime aggregate alert and SLO evaluation with bounded structured snapshots, window deltas, ratio sample guards, counter reset handling, histogram evaluation, and synchronized code-owned rule definitions that preserve administrator enablement choices.
- Expanded the protected overview contract and rebuilt the Admin observability center with operational statuses, retained-data refresh errors, responsive layout, and regression coverage. Backup and isolated restore metrics added during this work were subsequently removed with the application-level module retirement above.
- Removed legacy observability sub-endpoints that only returned fixed placeholder aggregates instead of live operational data.
- Kept real Prometheus/OTLP backends, external notification delivery, deployment, credentials, and production activation outside this code change and subject to target-environment human acceptance.

### Release recorder retirement (2026-08-13)

- Removed the development-only Admin page, `/api/v1/ops/releases*` endpoints, dedicated permissions and unused `RELEASE_*` configuration.
- Removed the self-reporting release state machine, unpopulated metrics, misleading default alerts, dashboard and module-specific runbooks while retaining external CI/CD, deployment scripts, release approval and application rollback procedures.
- Stopped managing legacy `release_runs`, `release_artifacts`, `release_steps` and `release_rollbacks` through `AutoMigrate`; existing rows remain untouched pending an explicit retention or archival decision.

### Disaster-recovery drill recorder retirement (2026-08-13)

- Removed the development-only Admin page, `/api/v1/ops/dr/*` endpoints, dedicated permissions, unused schedule configuration, unpopulated metrics and their misleading default alert.
- Retained application rollback and the disaster-recovery boundary. Application-level backup verification, isolated restore validation and WAL/PITR checks were subsequently delegated to the external platforms described above.
- Stopped managing the legacy `dr_drills` table through `AutoMigrate`; existing rows remain untouched pending an explicit retention or archival decision.

### Operation task center production hardening (2026-08-13)

- Added permission-aware task creation, restorable list filters and cursor history, detail Tab deep links, explicit stale/partial-error states, and responsive Admin workflows.
- Hardened draft, review, execution, retry, and cancellation actions with duplicate-submit guards, stable idempotency keys, bound revision/draft data, and retained form input after recoverable failures.
- Replaced per-row draft and attempt lookups with fixed-count batch queries and propagated related database failures instead of returning incomplete successful details.
- Added a default-off, operation-task-only Douyin platform-draft path with immutable canonical-hash snapshots, human approval, transactional execution/outbox records, pre-provider binding/runtime guards, and transactional local result persistence.
- Blocked legacy direct create, traditional publish, multi-target/batch and legacy retry bypasses before local writes; unknown platform results require manual read-only reconciliation and never trigger automatic recreation.
- Added one-tenant/one-shop database constraints, two-distinct-admin gray approval, five fail-closed kill switches, L3 startup validation for queue/reaper availability, and persistent unit, contract, backend, smoke, write-safety, and five-viewport regression coverage.
- Kept repository defaults at L0. This change does not include credentials, deployment, online publication, inventory mutation, automatic business retry, multi-shop rollout or production activation.

### AI customer service production hardening (2026-08-12)

- Fixed manual platform-message delivery to include the backend-required client message id.
- Added default-off, shop-scoped low-risk AI auto replies with tenant-scoped Redis workers, idempotent run records, rate and context guards, sensitive-commitment blocking, auditability, and no automatic business retry.
- Added Admin policy controls with explicit confirmation, readonly protection, recent run status, API contract coverage, and deployment documentation.
- Added database-backed run leases, reliable Redis reservation/ack recovery, multi-instance polling claims, final pre-send conversation checks, PostgreSQL uniqueness/index guards, and stale Admin request isolation.

### Native alert robots (2026-08-11)

- Added native Feishu custom-bot delivery with optional timestamp signing and native Enterprise WeChat group-robot delivery.
- Validate vendor response codes even on HTTP 2xx, retain masked audit targets, and keep production delivery HTTPS-only with bounded timeouts and response summaries.
- Exposed both implemented channels in the production Admin settings flow and retained encrypted webhook and signing-secret storage.

### Database schema naming (2026-08-10)

- Replaced phase-numbered `p9_*` and `p10_*` table names with stable inventory, SKU binding, platform credential, OAuth, and production-control domain names.
- Added a transactional, fail-closed PostgreSQL upgrade that renames existing tables and their indexes, constraints, triggers, and immutable-record function without copying or deleting data.
- Kept API routes, permissions, state machines, and the fail-closed P10 `L0` runtime boundary unchanged.

### Admin theme (2026-08-09)

- Added an icon-only, tooltip-labelled top-navigation light/dark theme switch with light mode as the default and local preference persistence.
- Applied Ant Design theme tokens across shared Admin chrome, login, dashboard, status surfaces, and responsive regression coverage.
- Moved the complete desktop brand and its sider toggle into the fixed top header, added permission-aware navigation search with a compact mobile entry, kept a compact mobile brand beside the menu trigger, removed the duplicate sidebar brand, and made the navigation drawer opaque above scrolled content.
- Made theme switching atomic and fully reversible for header, elevated, and portal surfaces, and safely centered mobile login and registration layouts.

### Production maintenance cleanup (2026-08-09)

- Removed historical phase gates, load-test harnesses, generated evidence, one-off acceptance scripts, and local Playwright/test outputs from the working tree.
- Removed residual P6/P7 verification commands, unreferenced backend placeholders, a one-off Admin codemod, and unused Admin/Collector symbols.
- Deduplicated the Admin brand image, aligned Collector Playwright dependencies, and added tracked documentation-path checks to CI.
- Kept GitHub Actions and their frontend, collector, backend, contract, architecture, PostgreSQL, Redis, and Admin E2E regression dependencies.
- Replaced the historical PostgreSQL phase wrapper with direct, isolated CI inventory integration commands.
- Adopted GitHub Actions for automated regression and human sign-off for product acceptance.
- Documented that a local test database is optional and is not recreated automatically; CI provisions isolated service containers.

## v0.1.0

- Initial TradeMind monorepo foundation with Go backend, React Admin, Node collector, PostgreSQL, Redis, Docker Compose, Provider abstractions, and open-source governance.
