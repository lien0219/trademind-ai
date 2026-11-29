# Collector All-Source Production-Candidate Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use `superpowers:executing-plans` to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Bring every registered product collector to a truthful, hardened production-candidate state, while deferring live production claims until CI and controlled per-source preproduction/manual acceptance are complete.

**Architecture:** Keep URL validation, extraction, and access classification within each existing Provider; share only demonstrably generic browser/access primitives. Preserve the existing Go task/import pipeline and normalized product/API contract. The SHEIN/Temu Provider may extract only information available from a permitted public page; if no stable public data is evidenced, it remains disabled/planned rather than pretending to be usable.

**Tech Stack:** Node.js, TypeScript, Playwright, Vitest, Go/Gin, React/TypeScript/Ant Design Pro, existing GitHub Actions CI.

**Spec:** `docs/superpowers/specs/2026-11-28-collector-production-hardening.md` (approved first-slice design; this plan executes its follow-on per-source hardening work).

## Global Constraints

- Work directly on the user-requested `dev` branch; preserve existing changes and do not create a worktree/feature branch, commit, push, merge, deploy, or release.
- Anonymous collection means only publicly visible product data from a clean session; never bypass login, CAPTCHA, anti-bot, access controls, rate limits, or platform restrictions.
- Do not invent missing title, price, inventory, SKU, image, or attribute values; classify blocked, missing, and partial results honestly.
- Never use production credentials, shop accounts, production data, or product-task writes for validation.
- Preserve response DTOs, permissions, task state machine, and import semantics. Single-collect already has an explicit `useBrowserProfile` request flag; add the same optional backward-compatible flag to batch requests so anonymous is default and profile use is opt-in. Update API docs and contract coverage. Do not change the shared product payload without a separate reviewed contract design.
- Add regressions to existing suites/CI only; do not create one-off gates, reports, screenshots, fixtures directories, or artifacts. Follow the user's prior direction not to run tests locally; tests remain for CI.
- Follow `docs/collector-1688-pitfalls.md` for all 1688 parser/in-page extraction changes.

---

### Task 1: Isolate shared page-access checks from provider-specific logic

**Files:**
- Modify: `collector/src/providers/shared/page-guard.ts`
- Review/modify: `collector/src/providers/source1688/auth-detect.ts`
- Test: existing Collector provider/access test suites; add a focused shared test only if the current suite has no suitable boundary.

- [x] Trace which Providers call the shared guard and identify any 1688-only signals leaking into other sources.
- [x] Keep generic login/challenge classification provider-agnostic; retain 1688-specific checks only in the 1688 adapter.
- [x] Ensure an access/challenge page cannot be accepted solely because it has a non-empty title or incidental price-like text.
- [x] Add existing-suite regression cases for generic login, verification, and ordinary product pages.

### Task 2: Harden 1688 field accuracy and incomplete-result behavior

**Files:**
- Review/modify: `collector/src/providers/source1688/{parser.ts,price-extract.ts,context-parse.ts,browser-extract-1688.ts,sku-helpers.ts,alibaba-1688.ts}`
- Modify: `backend/internal/modules/collect/service.go`, `backend/internal/modules/collect/batch.go` only to propagate the existing explicit profile opt-in
- Test: `collector/src/providers/source1688/__tests__/parser.test.ts`
- Update if a new known failure is fixed: `docs/collector-1688-pitfalls.md`

- [x] Audit current extraction against every applicable pitfall entry; add regressions only for concrete gaps.
- [x] Preserve price-key scoping, independent SKU dimensions, image-region separation, and explicit missing-field behavior.
- [x] Verify advertised capability metadata matches actual normalized output; do not add price/SKU claims without parser evidence.
- [x] Make a clean anonymous context the default 1688 attempt; use the isolated persistent profile only when `useBrowserProfile` is explicitly true. Surface blocked/login/verification without automatic profile fallback.
- [x] Propagate the existing single-task flag and the optional backward-compatible batch flag into the Collector options.

### Task 3: Harden Pinduoduo Pifa-only and Taobao/Tmall collection

**Files:**
- Review/modify: `collector/src/providers/sourcePinduoduo/**`
- Review/modify: `collector/src/providers/sourceTaobaoTmall/**`
- Modify: `backend/internal/modules/collect/{dto.go,pinduoduo_profile.go,taobao_tmall_profile.go,service.go,batch.go}`
- Modify: `admin/src/pages/Collect/{Tasks/index.tsx,Batches/index.tsx,components/PinduoduoCollectModal.tsx,components/TaobaoTmallCollectModal.tsx}` and `admin/src/services/collectBatches.ts`
- Tests: existing source parser/access suites, focused Go profile-option tests, and existing Admin collection E2E/contract coverage
- Review affected entry points: `admin/src/pages/Collect/Hub/**`, task/batch guidance utilities, and `backend/internal/modules/collect/**`

- [x] Keep Pinduoduo strictly within implemented Pifa wholesale detail URLs; unsupported consumer URLs must be rejected before task creation.
- [x] Make anonymous context the default for Pifa and Taobao/Tmall; profile use is an explicit opt-in for both single and batch requests. Pifa host alone must not force a saved profile.
- [x] Distinguish public anonymous, valid profile, expired profile, login wall, verification wall, navigation timeout, and partial data; never silently retry anonymous failures with saved credentials.
- [x] Preserve per-row SKU price/stock mapping and visible-page price/image semantics; never turn absent data into defaults.
- [x] Align single/batch/login recovery messages with the actual supported URL and failure classification.

### Task 4: Harden AliExpress field support and custom-rule quality

**Files:**
- Review/modify: `collector/src/providers/sourceAliExpress/**`
- Review/modify: `collector/src/providers/sourceCustom/**`
- Tests: existing AliExpress and custom parser/access/quality suites
- Docs: `docs/provider.md`

- [x] Keep AliExpress beta until its advertised fields and access outcomes are supported by code and later live acceptance; do not advertise unsupported price extraction.
- [x] Make challenge, empty product, partial SKU/image/attribute data, and navigation failures distinguishable without bypassing access controls.
- [x] Ensure custom quality scores/hints reflect actual extracted evidence, not selector presence alone; preserve rule-domain and URL safety checks.

### Task 5: Replace SHEIN/Temu placeholder only with evidenced public-page extraction

**Files:**
- Review/modify: `collector/src/providers/stub/placeholders.ts`, `collector/src/providers/registry.ts`
- Create only if public-page extraction can be supported without private endpoints or challenge bypass: `collector/src/providers/sourceSheinTemu/**`
- Add existing-suite fixtures for each site independently.

- [x] Assess SHEIN and Temu separately; do not treat a combined label as proof that their URL/data contracts are the same.
- [x] Implement only publicly rendered/structured product fields using the existing browser safety boundary.
- [x] If the public page is blocked, login-gated, or lacks stable evidence, keep that source planned/disabled with an actionable explanation; do not guess or route it to a generic parser and call it production-ready.

### Task 6: Make Admin capabilities/statuses truthful and actionable

**Files:**
- Review/modify: `admin/src/pages/Collect/Hub/components/CollectSourceCard.tsx`, `admin/src/utils/collectProviderStatus.ts`, related i18n and existing Collector Hub tests
- Update API fallback only if registry metadata demonstrably changes: `backend/internal/modules/collect/providers.go` and `tests/contracts/collector-providers.json`

- [x] Distinguish implemented/beta/planned sources in user-facing labels without implying live accuracy or production acceptance.
- [x] Expose optional, default-off browser-profile switches for the sources that support profiles, including batch creation; anonymous collection remains the default.
- [x] Show supported URL scope, anonymous/profile expectations, unsupported-platform limits, and partial/login/verification next steps accurately.
- [x] Profile switches default off; choosing a profile is visible and never inferred solely from platform URL.
- [x] Keep batch buttons disabled when metadata or backend policy says unsupported; preserve permission/write safety and all responsive UI requirements.

### Task 7: Reconcile docs, CI inputs, and final readiness record

**Files:**
- Update: `docs/provider.md`, `docs/PROGRESS.md`
- Update `docs/module-map.md` only if module ownership or contracts change.
- Review: existing Collector Node CI, project-tests workflow, task checklist.

- [x] Record per-source implementation status separately from production acceptance; list any source still planned/beta and why.
- [x] Document the backward-compatible batch `useBrowserProfile` request flag and the no-implicit-profile-fallback rule.
- [x] Include controlled preproduction/manual acceptance prerequisites for anonymous/profile, expired session, challenge, partial results, and recovery.
- [x] Run related non-test static checks/builds after implementation. Record all Collector/Admin/Go automated tests as CI-deferred if not run locally.
- [ ] Do not declare the full production goal complete until exact-revision CI and per-source controlled preproduction/manual acceptance are signed off.
