<h1 align="center">TradeMind</h1>

<p align="center">
  <strong>Open-source AI Platform for Cross-border Commerce Growth</strong>
</p>

<p align="center">
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-Apache--2.0-blue.svg"></a>
  <img alt="Go" src="https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white">
  <img alt="React" src="https://img.shields.io/badge/React-18+-61DAFB?logo=react&logoColor=111">
  <img alt="TypeScript" src="https://img.shields.io/badge/TypeScript-5+-3178C6?logo=typescript&logoColor=white">
  <img alt="Docker" src="https://img.shields.io/badge/Docker-ready-2496ED?logo=docker&logoColor=white">
  <img alt="Self-hosted" src="https://img.shields.io/badge/Self--hosted-supported-2EA043">
</p>

<p align="center">
  <a href="README.md">简体中文</a> | English
</p>

<p align="center">
  <a href="#quick-start">Quick Start</a> ·
  <a href="#screenshots">Screenshots</a> ·
  <a href="#core-capabilities">Core Capabilities</a> ·
  <a href="#architecture-and-stack">Architecture & Stack</a> ·
  <a href="docs/README.md">Docs</a>
</p>

<p align="center">
  <img src="docs/assets/img/readme-hero-en.png" alt="TradeMind Product Preview" width="100%" />
</p>

TradeMind is an open-source AI operations platform for cross-border sellers, brand teams, and developers. It turns product collection, enrichment, content generation, image processing, draft collaboration, platform listing, order sync, and inventory coordination into one observable workflow, with an auditable, self-hosted foundation that can evolve around each team’s operating model.

## Why TradeMind

| Area | What TradeMind focuses on |
| --- | --- |
| AI Product Growth | Product collection, draft management, AI titles and descriptions, image processing, and publish-readiness checks in one workspace. |
| Multi-platform Operations | Store authorization, order sync, SKU matching, inventory mirrors, and product publishing around a unified product asset. |
| Open and Controlled | Provider-based architecture for AI, storage, image, platform, and collector integrations, with permissions, audit trails, and human confirmation for critical actions. |
| Multi-tenant Teams | A shared identity can join multiple business tenants with separate roles, store grants, and request context. Tenant provisioning, invitations, session switching, and lifecycle controls use a separate platform control plane. |

## Screenshots

The screenshots below show TradeMind's core workflow: **collection → draft → AI content optimization**. Every step from product discovery to publish-ready content stays visible and traceable.

<table>
  <tr>
    <td width="50%" align="center">
      <img src="docs/assets/img/2.png" alt="Collection Center" width="100%" />
      <br />
      <sub><strong>Collection Center</strong>: collector entry points and batch collection</sub>
    </td>
    <td width="50%" align="center">
      <img src="docs/assets/img/3.png" alt="Collection Tasks" width="100%" />
      <br />
      <sub><strong>Collection Tasks</strong>: URL submission, task tracking, and linked drafts</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="docs/assets/img/4.png" alt="Collection Monitor" width="100%" />
      <br />
      <sub><strong>Collection Monitor</strong>: worker, task, and batch status visibility</sub>
    </td>
    <td width="50%" align="center">
      <img src="docs/assets/img/1.png" alt="AI Description Generation" width="100%" />
      <br />
      <sub><strong>AI Description Generation</strong>: generate highlights, specs, and descriptions for drafts</sub>
    </td>
  </tr>
</table>

## Core Capabilities

### AI Product Operations

- Product collection from 1688, Pinduoduo, Taobao / Tmall, and custom rules.
- Product draft management for products, SKUs, images, inventory thresholds, collection warnings, and readiness checks.
- AI title optimization and description generation with prompt templates, task records, compare/apply flows, and safe rollback.
- AI image workflows through remove.bg, OpenAI Image, ComfyUI, and async task queues.

### Multi-platform Operations

- Store authorization with Douyin Shop OAuth, encrypted secrets, and connection tests.
- Business tenants with controlled provisioning, member invitations, per-tenant roles and store grants, server-validated session switching, and suspension revocation. See the [multi-tenant architecture](docs/MULTI_TENANT_ARCHITECTURE.md) for migration and acceptance boundaries.
- Tenant business settings for language, timezone, reporting currency, collection rules, inventory thresholds, notifications, and branding, with configuration templates, history, import preview, and export.
- Registration and email administration with open, invitation-only, and closed registration modes, email verification, password reset, SMTP settings, and categorized, previewable multilingual email templates.
- Six admin UI languages: Simplified Chinese, English, Japanese, Traditional Chinese, Korean, and Thai, with tenant and personal language preferences.
- Order collaboration with sync, SKU matching, and exception handling.
- Inventory collaboration with stock mirrors, alerts, and sync tasks.
- ERP procurement and returns with warehouse and supplier master data, manually confirmed replenishment-to-draft creation, purchase-order approval, partial receipts, receipt-bound supplier returns, warehouse movements, idempotent processing, and an Admin workspace with separated approval/execution duties and revision conflict protection.
- Inventory turnover and replenishment: review order deductions, unit turnover, days of cover and lead-time gaps by warehouse and SKU over 7, 30 or 90 days. Incomplete records are flagged instead of estimated. Purchase quantities still require manual confirmation.
- Open [Dashboard](docs/DASHBOARD_OVERVIEW_DESIGN.md#仪表盘) in the sidebar to check product status, AI copy coverage, publishing tasks, stock alerts and current work. With order profit access, choose a preset or custom UTC date range and filter by platform, shop and currency to see order trends, revenue, profit, expenses and rankings.
- Open Operations Overview directly from the sidebar to filter the operations queue by business area and priority, then open the source records. Incomplete store counts stay visible and the affected source can be refreshed independently.
- Finance → Operating cash flow: review receipts and purchase payments by currency, trace reversals, and compare collection cycles with upcoming payments. Administrators can save forecasts and review actual entries after each window closes. No funds are transferred.
- Finance → Sales receivables: reconcile settlements, refunds and confirmed receipts by platform, store and currency. Track installments, aging and overdue balances. Administrators can compare upcoming receipts and purchase payables without initiating transfers.
- Finance → Purchase payable: filter by supplier, warehouse and currency, review upcoming and overdue balances, inspect aging, and trace recorded payments by month or product. Operations reminders link to the underlying orders without initiating payments.
- Purchase payables: reconcile receipts and completed returns, confirm prior payments, record installments or reversals, and review balances and overdue amounts by supplier and currency. Unconfirmed orders are not presumed unpaid. No funds are transferred.
- Purchase follow-up and supplier performance: trace incoming quantities to open orders, filter by warehouse, supplier and waiting time, and review receipt times, return rates and unit price changes by currency.
- Manual fulfillment allocation with whole-order, single-warehouse candidates and atomic reservation, followed by persistent same-warehouse picking waves, shortage recording, packing review, explicit local rate quoting with manual confirmation, and local completion with durable partial results and no automatic retry.
- Sales after-sales V1 with item-level refund-only and return-and-refund cases, cumulative quantity protection, approval/receipt duty separation, and sellable or damaged receipt into the original order warehouse. After local completion, a separate refund execution record captures externally completed money results or confirms read-only platform facts; it still does not call payment or marketplace write APIs.
- Operating profit analysis groups orders by store, platform, product and SKU in each original currency. Review loss-making products and low gross margins, then trace each order to its source records. Review daily trends, coverage and local cost anomalies. Simulated fee splits never count as verified profit. Warehouse health highlights slow-moving stock and excess coverage.
- Store-scoped local settlement and advertising-fee CSV validation uses zero-write previews, explicit confirmation, and immutable facts. Versioned warehouse rate cards cover outbound, per-item picking, and per-package packing fees; advertising spend is deterministically attributed by shop-local day to paid, non-cancelled orders, with corrections recorded only as append-only adjustments or one-time reversals. Order profit estimate V6 prefers complete same-currency carrier bills and consumes matched platform fees, valid confirmed warehouse-operation fees, and confirmed advertising allocations explicitly declared outside settlement coverage. Missing or coverage-unknown fees remain unset; these are operational estimates, not accounting COGS or booked costs.
- Product publishing via a multi-platform listing center, single-product and batch draft creation, multi-product publish workflows, AI title/description review, AI image processing, draft mapping, publish tasks, recovery paths, and manual correction.
- AI customer-service reply suggestions with manual confirmation before sending.

### Engineering and Extensibility

- Provider abstractions for AI, storage, image, platform, and collector integrations.
- Self-host-friendly setup with PostgreSQL + Redis and a full Docker Compose deployment path.
- Monorepo structure for backend, admin, collector, and docs, making team collaboration easier.
- Reliability foundation with unified idempotency on critical writes, AI apply/undo protection, Webhook fast ACK, and worker leases against stale writeback.

## Architecture and Stack

| Layer | Stack |
| --- | --- |
| Backend | Go + Gin + GORM |
| Admin | React + TypeScript + Ant Design Pro |
| Collector | Node.js + TypeScript + Playwright |
| Data | PostgreSQL + Redis |
| Deploy | pnpm workspace + Docker Compose |
| Extension Points | AI / Storage / Image / Platform / Collector Providers |

## TradeMind MCP

Use the enterprise workspace to grant scoped access to products, orders, inventory, procurement and financial summaries. Drafts and tasks require human confirmation. The service and task integrations are off by default. Use Streamable HTTP at `/api/mcp`, or build the local stdio bridge with `go build -o mcp-stdio ./cmd/mcpstdio` from `backend`. See [MCP setup and permissions](docs/mcp.md).

## Quick Start

### Local Development

```bash
pnpm install
pnpm install:collector:browsers
pnpm dev
```

Useful commands:

```bash
pnpm check:dev
pnpm dev:infra
pnpm dev:backend
pnpm dev:admin
pnpm dev:collector
pnpm build:admin
pnpm build:collector
pnpm seed:demo-data
pnpm seed:demo-permissions
```

Development uses isolated PostgreSQL and Redis 7 services; see the [local development guide](docs/development.md) for native service requirements. The complete automated regression suite runs continuously in GitHub Actions.

### Docker Deployment

Copy the template only on first install. Keep the existing `.env` during upgrades. For an empty database, set either `ADMIN_BOOTSTRAP_EMAIL` or `ADMIN_BOOTSTRAP_PHONE` and set `ADMIN_BOOTSTRAP_PASSWORD` before startup. Use **Settings → System settings → Runtime settings** to manage session lifetimes, login lockouts, batch limits, concurrency, timeouts, retries, worker heartbeats and recovery, uploads, webhook request size, alert cooldowns and Douyin Shop inventory reads. Clear a value and save to inherit the deployment default. See the [activation rules](docs/env.md#运行参数). Use **Site and alerts** for [recovery notifications](docs/env.md#系统告警恢复通知). Changes apply when the next alert resolves.

```bash
cp .env.example .env
# Set a unique random COLLECTOR_SERVICE_TOKEN (at least 32 characters) in .env
docker compose -f docker-compose.full.yml up -d --build
```

Windows PowerShell:

```powershell
Copy-Item .env.example .env
# Set a unique random COLLECTOR_SERVICE_TOKEN (at least 32 characters) in .env
docker compose -f docker-compose.full.yml up -d --build
```

GitHub Actions publishes backend, admin, and collector to the single GHCR package `ghcr.io/lien0219/trademind`. The full Compose file still supports local builds; to use prebuilt images:

```bash
# Set COLLECTOR_SERVICE_TOKEN in .env, then override the image references below
TRADEMIND_BACKEND_IMAGE=ghcr.io/lien0219/trademind:backend-main
TRADEMIND_ADMIN_IMAGE=ghcr.io/lien0219/trademind:admin-main
TRADEMIND_COLLECTOR_IMAGE=ghcr.io/lien0219/trademind:collector-main
docker compose -f docker-compose.full.yml pull backend admin collector
docker compose -f docker-compose.full.yml up -d --no-build
```

Only an unpublished `deploy/IMAGE_VERSION` on `main` can publish images. All three local OCI layouts must pass quality, platform, provenance, and security checks before the workflow writes immutable `<service>-main-v<version>` tags to GHCR. `<service>-sha-<full-commit>` and `<service>-main` are aliases of released images. Ordinary commits no longer move the `main` tags. Use the Release manifest's `image@sha256:<manifest-digest>` references for production. See [Docker deployment](docs/docker-deployment.md#正式发布).

The Admin sidebar shows the current build version at the bottom. Select **Check for updates** to see the latest stable release on GitHub. This check never installs updates.

Production uses a pull-only Compose file:

```bash
cp .env.example .env
# Set production secrets and the three image@sha256 references from the Release manifest
docker compose -f deploy/production/compose.yml pull
docker compose -f deploy/production/compose.yml up -d
```

Default URLs:

| Service | URL |
| --- | --- |
| Admin | <http://127.0.0.1:8000> |
| Backend Health | <http://127.0.0.1:8080/health> |

In the full Compose stack, Collector is reachable only by the backend over the internal network and has no host port. PostgreSQL and Redis bind to host loopback only. Platform connections default to a controlled draft workflow: non-Douyin flows create local listing drafts first, while Douyin actions pass through permission checks and an operator-reviewed task before creating a platform draft.

The Admin root URL serves the public product homepage, with direct links to sign in or register before entering the operations workspace.

Further reading:

- [docs/development.md](docs/development.md)
- [docs/docker-deployment.md](docs/docker-deployment.md)
- [docs/env.md](docs/env.md)

## Documentation

- [docs/README.md](docs/README.md): documentation hub.
- [docs/development.md](docs/development.md): local development, debugging, and commands.
- [docs/docker-deployment.md](docs/docker-deployment.md): full Docker Compose deployment and operations.
- [docs/api.md](docs/api.md): API contracts, response conventions, and auth notes.
- [docs/provider.md](docs/provider.md): provider extension model and safety constraints.
- [docs/architecture.md](docs/architecture.md): architecture, layering, and data flow.
- [docs/branching.md](docs/branching.md): branch strategy and PR workflow.

## Contributing and Community

- Read [CONTRIBUTING.md](CONTRIBUTING.md) before opening a PR.
- Review [SECURITY.md](SECURITY.md) for security reporting.
- PRs that improve screenshots, sample data, or docs are also welcome.
- Sponsorship info is available in [docs/sponsor.md](docs/sponsor.md).

## License

This project is open-sourced under the [Apache License 2.0](LICENSE).
