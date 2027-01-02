import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { test, expect } from "../fixtures/admin.fixture";
import type { Locator, Page } from "@playwright/test";
import type { WriteRecord } from "../utils/network-guard";
import {
  expectAccountInTopNavbar,
  expectHeaderContentAligned,
  expectNoRootOverflow,
  expectTableFilterBarAlignedLeft,
} from "../utils/assertions";
import { AUTH_TOKEN_KEY } from "../../src/constants/auth";
import { THEME_MODE_STORAGE_KEY } from "../../src/theme/themeMode";
import { ok } from "../mocks/envelope";
import { e2eUser } from "../mocks/auth";
import { EMPTY_SUMMARY } from "../../src/constants/dashboardDefaults";
import { e2eTenant, mockTenantReads } from "../mocks/tenants";

const adminVersion = `v${readFileSync(resolve(__dirname, "../../../deploy/IMAGE_VERSION"), "utf8").trim()}`;

async function expectEarningsLines(page: Page, series: ('revenue' | 'profit')[]) {
  const plot = page.locator('.tm-dash-earnings :is(.tm-dash-plot, .tm-dash-empty-plot)');
  await expect(plot).toBeVisible();
  await expect(plot.locator('svg path')).toHaveCount(series.length);
  for (const line of series) {
    await expect(plot.locator(`svg path.is-${line}`)).toHaveAttribute('d', /\S/);
  }
}

for (const viewport of [
  { width: 1440, height: 900 },
  { width: 1280, height: 800 },
  { width: 1024, height: 768 },
  { width: 768, height: 900 },
  { width: 375, height: 812 },
]) {
  test(`@smoke opens the dashboard and loads rankings on demand at ${viewport.width}`, async ({ admin, page }) => {
    await page.setViewportSize(viewport);
    const reports: URLSearchParams[] = [];
    page.on('request', (request) => {
      const url = new URL(request.url());
      if (url.pathname === '/api/v1/finance/profit-analysis') reports.push(url.searchParams);
    });
    await admin.goto('/overview?analysisDays=30&overviewCurrency=CNY');
    await expect(page.locator('.tm-dash-metrics')).toContainText('CNY 8.20');
    await expect(page.locator('.tm-dash-metrics')).toContainText('已核实费用 CNY 191.80');
    await expect(page.locator('.tm-dash-finance .tm-dash-plot')).toHaveCount(2);
    await expect(page.locator('.tm-dash-orders .tm-dash-column')).toHaveCount(30);
    await expectEarningsLines(page, ['revenue', 'profit']);
    await expect(page.locator('.tm-dash-earnings .tm-dash-column').last()).toHaveAttribute('aria-label', /已核实收入 CNY 200.00.*已核实利润 CNY 8.20/);
    await expect(page.locator('.tm-dash-expenses > div')).toHaveCount(6);
    await expect(page.locator('.tm-dash-expenses')).toContainText('CNY 132.00');
    await expect(page.locator('.tm-dash-gauge strong')).toHaveText(['—', '—', '—']);
    await expect(page.locator('.tm-dash-ring strong')).toHaveText('0');
    await expect(page.locator('.tm-dash-legend > div')).toHaveCount(4);
    await expect(page.getByText('当前未列出待办事项')).toBeVisible();
    await expectHeaderContentAligned(page, '.tm-dash-metrics, .tm-dash-finance, .tm-dash-main');
    await expectNoRootOverflow(page);
    expect(reports).toHaveLength(1);
    expect(reports[0].get('mode')).toBe('overview');
    await page.getByRole('button', { name: '商品件数排行' }).click();
    await expect(page.locator('.tm-dash-ranking')).toContainText('E2E 蓝牙耳机');
    await expect(page.locator('.tm-dash-ranking')).not.toContainText('E2E 待核算耳机');
    await page.getByRole('button', { name: '店铺利润排行' }).click();
    await expect(page.locator('.tm-dash-ranking')).toContainText('CNY 200.00');
    expect(reports).toHaveLength(2);
    expect(reports[1].has('mode')).toBe(false);
    expect(reports[1].get('currency')).toBe('CNY');
    for (const key of ['start', 'end']) expect(reports[1].get(key)).toBe(reports[0].get(key));
    await expectNoRootOverflow(page);
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });

  test(`@smoke reviews daily and weekly reports and current tasks at ${viewport.width}`, async ({ admin, page }) => {
    await page.setViewportSize(viewport);
    const reports: URLSearchParams[] = [];
    let boardReads = 0;
    page.on('request', (request) => {
      const url = new URL(request.url());
      if (url.pathname === '/api/v1/finance/profit-analysis') reports.push(url.searchParams);
      if (url.pathname === '/api/v1/dashboard/product-operations') boardReads++;
    });
    await admin.goto('/dashboard/product-operations?productSource=1688');
    await expect(page.getByText('商品运营概览', { exact: true })).toBeVisible();
    expect(boardReads).toBe(1);
    expect(reports).toHaveLength(0);
    await page.getByRole('button', { name: '经营日报' }).click();
    await expect(page.getByText('CNY 8.20', { exact: true })).toBeVisible();
    expect(reports).toHaveLength(1);
    expect(reports[0].get('mode')).toBe('overview');
    expect(reports[0].has('productSource')).toBe(false);
    await page.getByRole('button', { name: '对比上期' }).click();
    await expect(page.getByText('较上期 CNY 0.00', { exact: true })).toHaveCount(2);
    expect(reports).toHaveLength(2);
    await expectNoRootOverflow(page);
    await page.getByRole('button', { name: '经营周报' }).click();
    const gap = page.getByRole('link', { name: '商品成本 · 1' });
    await expect(gap).toBeVisible();
    expect(reports).toHaveLength(3);
    const target = new URL((await gap.getAttribute('href'))!, page.url());
    expect(target.searchParams.get('start')).toBe(reports[2].get('start'));
    expect(target.searchParams.get('end')).toBe(reports[2].get('end'));
    expect(target.searchParams.get('currency')).toBe('CNY');
    expect(target.searchParams.get('profitGap')).toBe('productCost');
    await expectNoRootOverflow(page);
    await page.getByRole('button', { name: '运营待办' }).click();
    await expect(page.getByRole('link', { name: /待收满 7 天/ })).toHaveAttribute('href', /minWaitingDays=7/);
    await expect(page.getByRole('link', { name: /今日待核算 · CNY/ })).toHaveAttribute('href', /profitFocus=pending/);
    expect(reports).toHaveLength(4);
    expect(reports.every((query) => query.get('mode') === 'overview' && !query.has('allocation'))).toBe(true);
    await expectNoRootOverflow(page);
    await admin.writeGuard.expectNoUnexpectedWrites();
  });

  test(`@smoke keeps the page title readable above its description at ${viewport.width}`, async ({ admin, page }) => {
    await page.setViewportSize(viewport);
    await admin.goto("/collect/browser-profiles");
    const title = page.locator(".tm-page-container .ant-page-header-heading-title");
    const description = page.locator(".tm-page-container .ant-page-header-heading-sub-title");
    await expect(title).toHaveText("\u91c7\u96c6\u6d4f\u89c8\u5668\u767b\u5f55\u72b6\u6001");
    await expect(description).toBeVisible();
    const metrics = await title.evaluate((element) => ({
      clientWidth: element.clientWidth,
      scrollWidth: element.scrollWidth,
    }));
    expect(metrics.scrollWidth, JSON.stringify(metrics)).toBeLessThanOrEqual(metrics.clientWidth + 1);
    const titleBounds = await title.boundingBox();
    const descriptionBounds = await description.boundingBox();
    expect(titleBounds).not.toBeNull();
    expect(descriptionBounds).not.toBeNull();
    expect(descriptionBounds!.y).toBeGreaterThanOrEqual(titleBounds!.y + titleBounds!.height - 1);
    await expectNoRootOverflow(page);
    await admin.writeGuard.expectNoUnexpectedWrites();
  });
}

const themeSurfaceColors = {
  light: {
    container: "rgb(255, 255, 255)",
    elevated: "rgb(255, 255, 255)",
  },
  dark: {
    container: "rgb(23, 26, 33)",
    elevated: "rgb(28, 32, 40)",
  },
} as const;

type ThemeFrame = {
  mode: string | undefined;
  switching: boolean;
  headerBackground: string | null;
  siderBackground: string | null;
  surfaceBackground: string | null;
};

type ThemeProbeWindow = Window & {
  __tmThemeFrames?: ThemeFrame[];
};

async function expectMobileDrawerOpaque(
  page: Page,
  mode: keyof typeof themeSurfaceColors,
) {
  const drawer = page.locator(".ant-drawer-content:visible").first();
  await expect(drawer).toBeVisible();
  await expect
    .poll(() =>
      drawer.evaluate((content) => content.getBoundingClientRect().left),
    )
    .toBeGreaterThanOrEqual(-1);

  const state = await drawer.evaluate((content) => {
    const body = content.querySelector<HTMLElement>(".ant-drawer-body");
    const sider = content.querySelector<HTMLElement>(".ant-pro-sider");
    const rect = content.getBoundingClientRect();
    const probeX = Math.max(
      1,
      Math.min(window.innerWidth - 1, rect.left + Math.max(24, rect.width / 2)),
    );
    const probeY = Math.min(
      rect.bottom - 24,
      Math.max(rect.top + 24, window.innerHeight / 2),
    );
    const topElement = document.elementFromPoint(probeX, probeY);

    return {
      contentBackground: window.getComputedStyle(content).backgroundColor,
      bodyBackground: body
        ? window.getComputedStyle(body).backgroundColor
        : null,
      siderBackground: sider
        ? window.getComputedStyle(sider).backgroundColor
        : null,
      topElementWithinDrawer: Boolean(
        topElement && content.contains(topElement),
      ),
      topElementClassName:
        topElement instanceof HTMLElement ? String(topElement.className) : null,
      viewportWidth: window.innerWidth,
      drawerRect: {
        left: rect.left,
        right: rect.right,
        width: rect.width,
      },
      siderRect: sider
        ? (() => {
            const siderRect = sider.getBoundingClientRect();
            return {
              left: siderRect.left,
              right: siderRect.right,
              width: siderRect.width,
            };
          })()
        : null,
    };
  });

  expect(
    [themeSurfaceColors[mode].container, themeSurfaceColors[mode].elevated],
    `${mode} drawer content surface ${JSON.stringify(state)}`,
  ).toContain(state.contentBackground);
  expect(
    state.bodyBackground,
    `${mode} drawer body ${JSON.stringify(state)}`,
  ).toBe(themeSurfaceColors[mode].container);
  expect(
    state.siderBackground,
    `${mode} drawer sider ${JSON.stringify(state)}`,
  ).toBe(themeSurfaceColors[mode].container);
  expect(
    state.topElementWithinDrawer,
    `drawer stacking ${JSON.stringify(state)}`,
  ).toBe(true);
  expect(
    state.drawerRect.width,
    `mobile drawer width ${JSON.stringify(state)}`,
  ).toBeGreaterThanOrEqual(state.viewportWidth * 0.45);
  expect(
    state.drawerRect.width,
    `mobile drawer width ${JSON.stringify(state)}`,
  ).toBeLessThanOrEqual(state.viewportWidth * 0.55);
  expect(
    state.siderRect?.width ?? 0,
    `mobile sider width ${JSON.stringify(state)}`,
  ).toBeGreaterThanOrEqual(state.viewportWidth * 0.45);
  expect(
    state.siderRect?.width ?? 0,
    `mobile sider width ${JSON.stringify(state)}`,
  ).toBeLessThanOrEqual(state.viewportWidth * 0.55);
}

async function expectAccountMenuSurface(
  page: Page,
  mode: keyof typeof themeSurfaceColors,
) {
  const accountTrigger = page.getByRole("button", { name: /^当前用户 / });
  await accountTrigger.click();
  const menu = page
    .locator(".tm-app-account-dropdown .ant-dropdown-menu:visible")
    .first();
  await expect(menu).toBeVisible();
  await expect(menu).toHaveCSS(
    "background-color",
    themeSurfaceColors[mode].elevated,
  );
  await page.keyboard.press("Escape");
  await expect(menu).toBeHidden();
}

async function readThemeStyles(locator: Locator) {
  return locator.evaluate((element) => {
    const styles = window.getComputedStyle(element);
    return {
      backgroundColor: styles.backgroundColor,
      backgroundImage: styles.backgroundImage,
      borderColor: styles.borderColor,
      color: styles.color,
    };
  });
}

async function startThemeFrameProbe(page: Page, surfaceSelector: string) {
  await page.evaluate((selector) => {
    const probeWindow = window as ThemeProbeWindow;
    probeWindow.__tmThemeFrames = [];
    let frameCount = 0;

    const capture = () => {
      const header = document.querySelector<HTMLElement>(".tm-app-top-nav");
      const sider = document.querySelector<HTMLElement>(".ant-pro-sider");
      const surface = document.querySelector<HTMLElement>(selector);
      const background = (element: HTMLElement | null) =>
        element ? window.getComputedStyle(element).backgroundColor : null;
      const paintedBackground = (element: HTMLElement | null) => {
        let current = element;

        while (current) {
          const color = background(current);
          if (
            color &&
            color !== "transparent" &&
            color !== "rgba(0, 0, 0, 0)"
          ) {
            return color;
          }
          current = current.parentElement;
        }

        return null;
      };

      probeWindow.__tmThemeFrames?.push({
        mode: document.documentElement.dataset.theme,
        switching:
          document.documentElement.classList.contains("tm-theme-switching"),
        headerBackground: paintedBackground(header),
        siderBackground: background(sider),
        surfaceBackground: background(surface),
      });

      frameCount += 1;
      if (frameCount < 12) window.requestAnimationFrame(capture);
    };

    window.requestAnimationFrame(capture);
  }, surfaceSelector);
}

async function readThemeFrames(page: Page) {
  await page.waitForFunction(
    () => ((window as ThemeProbeWindow).__tmThemeFrames?.length ?? 0) >= 12,
  );
  return page.evaluate(
    () => (window as ThemeProbeWindow).__tmThemeFrames ?? [],
  );
}

function expectThemeFramesConsistent(
  frames: ThemeFrame[],
  mode: keyof typeof themeSurfaceColors,
) {
  const themedFrames = frames.filter((frame) => frame.mode === mode);
  expect(themedFrames.length, `${mode} frame count`).toBeGreaterThan(0);
  const settledFrame = themedFrames.at(-1);

  expect(settledFrame, `${mode} settled frame`).toBeDefined();
  expect(
    settledFrame?.headerBackground,
    `${mode} visible header ${JSON.stringify(settledFrame)}`,
  ).not.toBeNull();
  expect(settledFrame?.siderBackground).toBe(
    themeSurfaceColors[mode].container,
  );
  expect(settledFrame?.surfaceBackground).toBe(
    themeSurfaceColors[mode].container,
  );

  for (const frame of themedFrames) {
    expect(frame, `${mode} mixed frame ${JSON.stringify(frame)}`).toMatchObject(
      {
        headerBackground: settledFrame?.headerBackground,
        siderBackground: settledFrame?.siderBackground,
        surfaceBackground: settledFrame?.surfaceBackground,
      },
    );
  }
}

const smokeRoutes = [
  { path: "/dashboard/product-operations", name: /运营总览/ },
  { path: "/collect/hub", name: /采集中心/ },
  { path: "/ai/operation-workbench", name: /商品运营工作台/ },
  { path: "/product/drafts", name: /商品草稿|E2E 商品草稿/ },
  { path: "/inventory/overview", name: /库存中心/ },
  { path: "/procurement/purchase-orders", name: /采购单/ },
  { path: "/procurement/replenishment-suggestions", name: /补货建议/ },
  { path: "/orders/sales-returns", name: /退货退款/ },
  { path: "/orders/fulfillment-reconciliation", name: /履约库存对账/ },
  { path: "/orders/logistics-channels", name: /物流渠道与运费模板/ },
  { path: "/orders/sales-return-reconciliation", name: /平台售后对账/ },
  { path: "/orders/refund-executions", name: /退款执行/ },
  { path: "/ops/task-center/alerts", name: /告警中心/ },
  { path: "/ops/task-center/operation-tasks", name: /运营任务中心/ },
  { path: "/ops/observability", name: /可观测性中心/ },
  { path: "/settings/alert-notify", name: /告警通知配置/ },
  { path: "/files", name: /文件管理/ },
];

test.describe("@smoke Admin route smoke", () => {
  for (const route of smokeRoutes) {
    test(`renders ${route.path} without login, fatal error, or writes`, async ({
      admin,
      page,
    }) => {
      if (route.path === "/settings/alert-notify") {
        await page.route("**/api/v1/auth/profile", (route) => route.fulfill({ json: ok({ ...e2eUser, tenantId: 101, isRoot: true, platformOperator: true }) }));
      }
      await admin.goto(route.path);
      await expect(page.locator("#root")).toBeVisible();
      await expect(page.getByText(route.name).first()).toBeVisible();
      await expect(page).not.toHaveURL(/\/user\/login/);
      await expectAccountInTopNavbar(page);
      await expectNoRootOverflow(page);
      if (await page.locator(".tm-table-filter-bar:visible").count()) {
        await expectTableFilterBarAlignedLeft(page);
      }
      await admin.writeGuard.expectRequestCount("unexpected", 0);
    });
  }

  test('navigates between top-level operations and dashboard and retries an unavailable report independently', async ({ admin, page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    let reports = 0;
    let summaries = 0;
    let release!: () => void;
    const waiting = new Promise<void>((resolve) => { release = resolve; });
    await page.route('**/api/v1/finance/profit-analysis*', async (route) => {
      if (route.request().method() !== 'GET') return route.fallback();
      await waiting;
      const empty = { mode: 'overview', formulaVersion: 'order_profit_estimate_v6', overview: [] };
      return route.fulfill({ json: ok(++reports === 1 ? {} : empty) });
    });
    page.on('request', (request) => {
      const url = new URL(request.url());
      if (url.pathname === '/api/v1/dashboard/product-operations' && url.searchParams.get('view') === 'summary') summaries++;
    });
    await admin.goto('/dashboard');
    await expect(page).toHaveURL('/dashboard/product-operations');
    const sidebar = page.locator('.ant-pro-sider');
    const dashboard = sidebar.getByText('仪表盘', { exact: true });
    const operations = sidebar.getByText('运营总览', { exact: true });
    await expect(operations).toBeVisible();
    await expect(sidebar.getByText('工作台', { exact: true })).toHaveCount(0);
    await expect(sidebar.locator('.ant-menu-submenu').getByText('运营总览', { exact: true })).toHaveCount(0);
    await expect(sidebar.locator('.ant-menu-item-selected')).toHaveText('运营总览');
    await expect(dashboard).toBeVisible();
    await expect(sidebar.locator('.ant-menu-submenu').getByText('仪表盘', { exact: true })).toHaveCount(0);
    await dashboard.click();
    await expect(page).toHaveURL('/overview');
    await expect(page.locator('.ant-page-header-heading-title')).toHaveText('仪表盘');
    await expect(page.locator('.ant-breadcrumb').getByText('工作台', { exact: true })).toHaveCount(0);
    await expect(sidebar.locator('.ant-menu-submenu-selected')).toHaveCount(0);
    await expect(page.getByText('当前未列出待办事项')).toBeVisible();
    await expect(page.locator('.tm-dash .ant-skeleton')).toBeVisible();
    release();
    await expect(page.getByText('经营利润加载失败')).toBeVisible();
    await page.locator('.tm-dash').getByRole('button', { name: /重\s*试/ }).click();
    await expect(page.locator('.tm-dash-empty-plot > span')).toHaveCount(7);
    await expect(page.locator('.tm-dash-earnings')).toContainText('收入与利润');
    await expect(page.locator('.tm-dash-earnings .tm-dash-key')).toHaveText(['已核实收入', '已核实利润']);
    await expectEarningsLines(page, []);
    await expect(page.locator('.tm-dash-earnings .tm-dash-column > i')).toHaveCount(0);
    await expect(page.locator('.tm-dash')).not.toContainText(/暂无符合条件的订单|日期（UTC）|全部授权店铺/);
    await expect(page.locator('.tm-dash-metrics .tm-metric-card__value')).toHaveText(['0', '—', '—', '—']);
    await expect(page.locator('.tm-dash-finance')).toHaveCount(0);
    expect(reports).toBe(2);
    expect(summaries).toBe(1);
    await operations.click();
    await expect(page).toHaveURL('/dashboard/product-operations');
    await expect(page.getByText('商品运营概览', { exact: true })).toBeVisible();
  });

  for (const width of [1440, 375]) {
    test(`filters dashboard charts by inclusive UTC dates at ${width} without refetching current operations`, async ({ admin, page }) => {
      await page.setViewportSize({ width, height: 900 });
      const reports: URLSearchParams[] = [];
      let summaries = 0;
      page.on('request', (request) => {
        const url = new URL(request.url());
        if (url.pathname === '/api/v1/finance/profit-analysis') reports.push(url.searchParams);
        if (url.pathname === '/api/v1/dashboard/product-operations') summaries++;
      });
      await admin.goto('/overview?start=2024-02-10&end=2024-02-27&platform=shopee&shopId=e2e-shop-shopee&overviewCurrency=CNY');
      const days = page.locator('.tm-dash-orders .tm-dash-column');
      await expect(days).toHaveCount(18);
      await expect(page.locator('.tm-dash-ring')).toBeVisible();
      const inputs = page.locator('.tm-dash-dates input');
      const pick = async (date: string) => {
        const popup = page.locator('.ant-picker-dropdown:visible');
        await expect(popup).toBeInViewport({ ratio: 0.99 });
        await expectNoRootOverflow(page);
        await popup.locator(`.ant-picker-cell-in-view[title="${date}"]`).click();
      };
      await inputs.first().click();
      await pick('2024-02-21');
      if (width === 375) {
        await expect(days).toHaveCount(7);
        await expect(page.locator('.ant-picker-dropdown:visible')).toHaveCount(0);
        await inputs.last().click();
      }
      await pick('2024-02-29');
      await expect(days).toHaveCount(9);
      await expect(days.last()).toHaveAttribute('aria-label', /2024-02-29.*已核实 2.*待核算 1/);
      await expect(page.locator('.tm-dash-presets [aria-pressed=true]')).toHaveCount(0);
      const query = new URL(page.url()).searchParams;
      expect(query.get('start')).toBe('2024-02-21');
      expect(query.get('end')).toBe('2024-02-29');
      const scope = {
        start: '2024-02-21T00:00:00.000Z', end: '2024-02-29T23:59:59.999999Z',
        platform: 'shopee', shopId: 'e2e-shop-shopee',
      };
      expect(Object.fromEntries(reports[reports.length - 1])).toMatchObject({ ...scope, mode: 'overview' });
      const url = new URL(await page.locator('.tm-dash-all').getAttribute('href') ?? '', page.url());
      expect(Object.fromEntries(url.searchParams)).toMatchObject({ ...scope, currency: 'CNY' });
      const profit = page.locator('.tm-dash-chart-head').getByRole('button', { name: '已核实利润' });
      await profit.click();
      await expectEarningsLines(page, ['profit']);
      await profit.click();
      await expectEarningsLines(page, ['revenue', 'profit']);
      await page.getByRole('button', { name: '近 7 天' }).click();
      await expect(days).toHaveCount(7);
      expect(Object.fromEntries(new URL(page.url()).searchParams)).toEqual({
        analysisDays: '7', platform: 'shopee', shopId: 'e2e-shop-shopee', overviewCurrency: 'CNY',
      });
      expect(summaries).toBe(1);
      await admin.writeGuard.expectNoUnexpectedWrites();
    });
  }

  test('rejects invalid dashboard dates and retains the last partial week for a long range', async ({ admin, page }) => {
    let reports = 0;
    page.on('request', (request) => {
      if (new URL(request.url()).pathname === '/api/v1/finance/profit-analysis') reports++;
    });
    await admin.goto('/overview?start=2024-02-30&end=2024-04-02');
    await expect(page.getByText('报表日期无效')).toBeVisible();
    await expect(page.locator('.tm-dash-coverage')).toBeVisible();
    expect(reports).toBe(0);
    await page.getByRole('button', { name: '重置筛选' }).click();
    const periods = page.locator('.tm-dash-orders .tm-dash-column');
    await expect(periods).toHaveCount(7);
    await admin.goto('/overview?start=2024-01-01&end=2024-04-02');
    await expect(periods).toHaveCount(14);
    await expect(periods.last()).toHaveAttribute('aria-label', /2024-04-01 – 2024-04-02.*订单数 3/);
    await admin.writeGuard.expectNoUnexpectedWrites();
  });

  test('keeps product charts available without orders and suppresses partial figures', async ({ admin, page }) => {
    let reads = 0;
    await page.route('**/api/v1/dashboard/product-operations*', (route) => {
      if (route.request().method() !== 'GET') return route.fallback();
      return route.fulfill({ json: ok({
        summary: { ...EMPTY_SUMMARY, totalProducts: 40, draftProducts: 30, publishedProducts: 9,
          draftTotal: 30, published: 9, todayNewProducts: 3,
          aiTitleCompletedCount: 30, aiDescriptionCompletedCount: 24, aiTextCompletedCount: 21 },
        metricIssues: ++reads === 1 ? { draftProducts: 'partial', aiTextCompletedCount: 'unavailable' } : {},
      }) });
    });
    await page.route('**/api/v1/finance/profit-analysis*', (route) => route.request().method() === 'GET'
      ? route.fulfill({ json: ok({ mode: 'overview', formulaVersion: 'order_profit_estimate_v6', overview: [] }) })
      : route.fallback());
    await admin.goto('/dashboard/overview?analysisDays=30&overviewCurrency=CNY');
    await expect(page).toHaveURL('/overview?analysisDays=30&overviewCurrency=CNY');
    await expect(page.locator('.tm-dash-empty-plot > span')).toHaveCount(30);
    await expect(page.locator('.tm-dash-ring')).toHaveCount(0);
    await expect(page.locator('.tm-dash-progress')).toContainText('数据暂不可用');
    await expect(page.locator('.tm-dash-progress')).not.toContainText('21');
    await expect(page.locator('.tm-dash-gauge strong')).toHaveText(['75.0%', '60.0%', '—']);
    await page.locator('.tm-dash').getByRole('button', { name: /重\s*试/ }).click();
    await expect(page.locator('.tm-dash-ring strong')).toHaveText('40');
    await expect(page.locator('.tm-dash-ring')).toHaveCSS('background-image', /conic-gradient/);
    await expect(page.locator('.tm-dash-legend')).toContainText('75.0%');
    await expect(page.locator('.tm-dash-legend')).toContainText('其他');
    await expect(page.locator('.tm-dash-progress')).toContainText('21');
    await expect(page.locator('.tm-dash-gauge strong')).toHaveText(['75.0%', '60.0%', '52.5%']);
    await expect(page.locator('.tm-dash-presets button[aria-pressed=true]')).toHaveText('近 30 天');
    await expect(page.locator('.tm-dash-finance')).toHaveCount(0);
    await admin.writeGuard.expectNoUnexpectedWrites();
  });

  test('does not request finance or procurement data for product-only viewers', async ({ admin, page }) => {
    await page.route('**/api/v1/auth/profile', (route) => route.fulfill({ json: ok({
      ...e2eUser, role: 'readonly', permissions: ['product.view'],
    }) }));
    const reads: string[] = [];
    page.on('request', (request) => {
      if (['/api/v1/finance/profit-analysis', '/api/v1/purchase-orders', '/api/v1/procurement/payables'].includes(new URL(request.url()).pathname)) reads.push(request.url());
    });
    await admin.goto('/overview');
    await expect(page.locator('.tm-dash-progress')).toBeVisible();
    await expect(page.locator('.tm-dash-coverage')).toBeVisible();
    await expect(page.locator('.tm-dash-main').getByText('库存预警', { exact: true })).toHaveCount(0);
    await expect(page.locator('.tm-dash-filters, .tm-dash-metrics, .tm-dash-earnings')).toHaveCount(0);
    await expect(page.getByRole('link', { name: '经营日报' })).toHaveCount(0);
    await admin.goto('/dashboard/product-operations?view=week');
    await expect(page.getByText('商品运营概览', { exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: '经营周报' })).toHaveCount(0);
    await page.getByRole('button', { name: '运营待办' }).click();
    await expect(page.getByText('当前未列出待办事项')).toBeVisible();
    await page.getByRole('checkbox', { name: '显示零项' }).check();
    await expect(page.getByRole('link', { name: /待补 AI 标题/ })).toBeVisible();
    await expect(page.getByRole('link', { name: /订单异常|低库存|待收满|待核算/ })).toHaveCount(0);
    expect(reads).toEqual([]);
    await admin.writeGuard.expectNoUnexpectedWrites();
  });

  test('keeps partial inventory visible, filters locally and retries only the dashboard source', async ({ admin, page }) => {
    let reads = 0;
    let purchases = 0;
    await page.route('**/api/v1/dashboard/product-operations*', (route) => {
      reads++;
      expect(new URL(route.request().url()).searchParams.get('view')).toBe('summary');
      return route.fulfill({ json: ok({
        summary: { ...EMPTY_SUMMARY, lowStockSkus: reads === 1 ? 37 : 42, orderExceptionTotal: 8, customerSendFailedCount: 2 },
        metricIssues: reads === 1 ? { lowStockSkus: 'partial', inventorySyncFailedCount: 'unavailable' } : {},
      }) });
    });
    page.on('request', (request) => { if (new URL(request.url()).pathname === '/api/v1/purchase-orders') purchases++; });
    await admin.goto('/dashboard/product-operations?view=todos&queueDomain=inventory&queuePriority=follow');
    const low = page.getByRole('link', { name: /低库存/ });
    await expect(low).toContainText('部分店铺数据缺失');
    await expect(low).not.toContainText('37');
    await expect(page.getByRole('link', { name: /库存同步失败/ })).toContainText('数据暂不可用');
    await expect(page.getByRole('link', { name: /订单异常/ })).toHaveCount(0);
    for (const [width, height] of [[1920, 900], [1440, 900], [1280, 800], [1024, 768], [768, 900], [375, 812]]) {
      await page.setViewportSize({ width, height });
      await expectNoRootOverflow(page);
    }
    await page.getByRole('button', { name: '重置筛选' }).click();
    await expect(page.getByRole('link', { name: /订单异常/ })).toContainText('8');
    await expect(page.getByRole('link', { name: /客服发送失败/ })).toHaveAttribute('href', /sendFailed=1/);
    await expect(page.getByRole('link', { name: /待收满 7 天/ })).toBeVisible();
    expect(reads).toBe(1);
    await page.getByRole('button', { name: /重\s*试/ }).click();
    await expect(low).toContainText('42');
    await expect(page.getByText('部分指标未能完整加载')).toHaveCount(0);
    await expect(page.getByRole('link', { name: /库存同步失败/ })).toHaveCount(0);
    expect(reads).toBe(2);
    expect(purchases).toBe(1);
    await admin.writeGuard.expectNoUnexpectedWrites();
  });

  test('keeps legacy counts unverified and restores the queue after a drill-down', async ({ admin, page }) => {
    await page.route('**/api/v1/dashboard/product-operations*', (route) => route.fulfill({
      json: ok({ summary: { ...EMPTY_SUMMARY, failedTaskTotal: 714 } }),
    }));
    await admin.goto('/dashboard/product-operations?view=todos&queueDomain=ops&queuePriority=urgent');
    const failures = page.getByRole('link', { name: /失败任务待处理/ });
    await expect(failures).toContainText('数据暂不可用');
    await expect(failures).not.toContainText('714');
    await expect(failures).toHaveAttribute('href', /normalizedStatus=failed/);
    await failures.click();
    await expect(page).toHaveURL(/failures\?.*normalizedStatus=failed/);
    await page.goBack();
    await expect(failures).toBeVisible();
    expect(new URL(page.url()).searchParams.get('queueDomain')).toBe('ops');
    expect(new URL(page.url()).searchParams.get('queuePriority')).toBe('urgent');
    await admin.writeGuard.expectNoUnexpectedWrites();
  });

  test('retries only a missing procurement summary and keeps the other queue links', async ({ admin, page }) => {
    let failed = true;
    let profitReads = 0;
    await page.route('**/api/v1/dashboard/product-operations*', (route) => route.fulfill({ json: ok({
      summary: { ...EMPTY_SUMMARY, orderExceptionTotal: 5, outOfStockSkus: 2 }, metricIssues: {},
    }) }));
    await page.route('**/api/v1/purchase-orders*', (route) => failed ? route.fulfill({ json: ok({ list: [] }) }) : route.fallback());
    page.on('request', (request) => { if (request.url().includes('/finance/profit-analysis')) profitReads++; });
    await admin.goto('/dashboard/product-operations?view=todos');
    await expect(page.getByText('采购跟单加载失败')).toBeVisible();
    await expect(page.getByRole('link', { name: /订单异常/ })).toHaveAttribute('href', /status=open/);
    await expect(page.getByRole('link', { name: /可用库存为零/ })).toHaveAttribute('href', /alertType=out_of_stock/);
    await expect(page.getByRole('link', { name: /今日待核算/ })).toBeVisible();
    failed = false;
    await page.getByRole('button', { name: /重\s*试/ }).click();
    await expect(page.getByRole('link', { name: /待收满 7 天/ })).toBeVisible();
    expect(profitReads).toBe(1);
    await admin.writeGuard.expectNoUnexpectedWrites();
  });

  test('does not present missing evidence as zero profit or reuse the last report after a failed read', async ({ admin, page }) => {
    const path = '/dashboard/product-operations?view=day&reportDate=2025-03-01';
    await admin.goto(path);
    await expect(page.getByText('CNY 8.20', { exact: true })).toBeVisible();
    let invalid = true;
    await page.route('**/api/v1/finance/profit-analysis*', (route) => route.fulfill({ json: ok({
      mode: 'overview', formulaVersion: 'order_profit_estimate_v6', overview: invalid ? [{ currency: 'CNY' }] : [],
    }) }));
    await page.getByRole('button', { name: '上一期', exact: true }).click();
    await expect(page.getByText('经营利润加载失败')).toBeVisible();
    await expect(page.locator('.tm-metric-card')).toHaveCount(0);
    invalid = false;
    await page.getByRole('button', { name: '重新加载' }).click();
    await expect(page.getByText('暂无符合条件的订单')).toBeVisible();
    await expect(page.locator('.tm-metric-card')).toHaveCount(0);
    await admin.writeGuard.expectNoUnexpectedWrites();
  });

  test('does not show an empty recent activity state after a partial read', async ({ admin, page }) => {
    await page.route('**/api/v1/dashboard/product-operations*', (route) => route.fulfill({ json: ok({
      summary: EMPTY_SUMMARY, metricIssues: {}, recent: {}, recentIssue: 'partial',
    }) }));
    await admin.goto('/dashboard/product-operations');
    await expect(page.getByText('部分指标未能完整加载')).toBeVisible();
    await expect(page.getByText('数据暂不可用', { exact: true })).toBeVisible();
    await expect(page.getByText('暂无最近动态', { exact: true })).toHaveCount(0);
    await expect(page.locator('.tm-metric-card').first()).toBeVisible();
    await admin.writeGuard.expectNoUnexpectedWrites();
  });

  test("distinguishes a missing operations summary from an empty dashboard on retry", async ({ admin, page }) => {
    let missingSummary = true;
    await page.route("**/api/v1/dashboard/product-operations*", async (route) => {
      if (route.request().method() !== "GET" || !missingSummary) return route.fallback();
      await route.fulfill({ json: ok({ todos: [], funnel: [], exceptions: [], recent: {} }) });
    });

    await admin.goto("/dashboard/product-operations");
    const retry = page.getByRole("button", { name: "重新加载", exact: true });
    await expect(retry).toBeVisible();
    await expect(page.getByText("看板数据加载失败，请稍后重试", { exact: true }).first()).toBeVisible();
    await expect(page.locator(".tm-metric-card")).toHaveCount(0);
    await expect(page.getByText("暂无最近动态", { exact: true })).toHaveCount(0);

    missingSummary = false;
    await retry.click();
    await expect(page.locator(".tm-metric-card").first()).toBeVisible();
    await expect(page.getByText("暂无最近动态", { exact: true })).toBeVisible();
    await expect(retry).toHaveCount(0);
    await admin.writeGuard.expectNoUnexpectedWrites();
  });

  test("opens the shared table density and column setting controls", async ({
    admin,
    page,
  }) => {
    await admin.goto("/files");

    const table = page.locator(".tm-pro-table").first();
    await table.getByRole("button", { name: "表格密度" }).click();
    await expect(page.getByRole("menuitem", { name: "宽松" })).toBeVisible();

    await page.keyboard.press("Escape");
    await table.getByRole("button", { name: "列设置" }).click();
    await expect(page.getByText("列展示", { exact: true })).toBeVisible();
    await admin.writeGuard.expectRequestCount("unexpected", 0);
  });

  test("does not render persistent instructional banners", async ({
    admin,
    page,
  }) => {
    const removedBanners = [
      {
        path: "/collect/hub",
        messages: ["店铺归属与权限提示", "不要承诺百分百采集成功"],
      },
      { path: "/collect/tasks", messages: ["店铺归属与权限提示"] },
      { path: "/orders/sync-tasks", messages: ["抖店订单同步说明"] },
      { path: "/settings/inventory", messages: ["默认值说明"] },
      { path: "/settings/security", messages: ["空闲超时说明"] },
      {
        path: "/settings/integrations",
        messages: ["贸灵不提供也不内置任何第三方密钥"],
      },
    ];

    for (const entry of removedBanners) {
      await admin.goto(entry.path);
      await expect(page.locator("#root")).toBeVisible();
      for (const message of entry.messages) {
        await expect(page.getByText(message, { exact: true })).toHaveCount(0);
      }
    }

    await admin.writeGuard.expectRequestCount("unexpected", 0);
  });

  test("@contract changes and resets only the system alert recovery preference", async ({ admin, page }) => {
    await page.setViewportSize({ width: 2560, height: 1307 });
    await page.route("**/api/v1/auth/profile", route => route.fulfill({ json: ok({
      ...e2eUser, tenantId: 101, isRoot: true, platformOperator: true,
    }) }));
    const item = {
      tenantId: 0, groupKey: "system", itemKey: "alert_recovery_enabled",
      itemValue: "true", valueType: "boolean", isEncrypted: false, remark: "",
    };
    let items: typeof item[] = [];
    const result = () => ok({ alertRecoveryDefault: false, items });
    await page.route("**/api/v1/settings", route => route.request().method() === "GET"
      ? route.fulfill({ json: result() }) : route.fallback());
    admin.writeGuard.allow({
      operation: "recovery", method: "PUT", path: /^\/api\/v1\/settings$/,
      response: (record: WriteRecord) => {
        items = (record.postDataJSON as { items: typeof item[] }).items;
        return result();
      },
    });
    await admin.goto("/settings/system");
    const select = page.getByRole("combobox", { name: "系统告警恢复通知" });
    const save = page.getByRole("button", { name: "保存设置" });
    await expect(page.getByText("沿用部署设置（关闭）", { exact: true })).toBeVisible();
    await expectHeaderContentAligned(page);
    await select.press("Enter");
    await select.press("Escape");
    await expect(save).toBeDisabled();
    await admin.writeGuard.expectRequestCount("recovery", 0);
    for (const [label, value] of [["开启通知", "true"], ["关闭通知", "false"], ["沿用部署设置（关闭）", ""]]) {
      await select.press("Enter");
      await page.getByText(label, { exact: true }).filter({ visible: true }).last().click();
      await Promise.all([
        page.waitForResponse(r => r.request().method() === "GET" && new URL(r.url()).pathname === "/api/v1/settings"),
        save.click(),
      ]);
      await expect(save).toBeDisabled();
      await expect(select).toBeEnabled();
      await expect(page.getByRole("tabpanel", { name: "站点与告警" }).getByText(label, { exact: true })).toBeVisible();
      expect(admin.writeGuard.calls("recovery").at(-1)?.postDataJSON).toEqual({
        items: [{ ...item, itemValue: value }],
      });
    }
    await admin.writeGuard.expectRequestCount("recovery", 3);
    await expectNoRootOverflow(page);
  });

  test("@contract edits only changed runtime limits and shows pending restart", async ({ admin, page }) => {
    await page.route("**/api/v1/auth/profile", route => route.fulfill({ json: ok({
      ...e2eUser, tenantId: 101, isRoot: true, platformOperator: true,
    }) }));
    const runtimeLimits = {
      collect_batch_max_urls: { default: 50, active: 50, min: 1, max: 500, restart: false },
      platform_provider_concurrency: { default: 2, active: 2, min: 1, max: 10, restart: true },
      upload_max_mb: { default: 10, active: 10, min: 1, max: 100, restart: true },
      worker_heartbeat_interval_seconds: { default: 10, active: 10, min: 1, max: 300, restart: true },
      worker_stale_after_seconds: { default: 30, active: 30, min: 10, max: 3600, restart: true },
      worker_reaper_interval_seconds: { default: 15, active: 15, min: 5, max: 3600, restart: true },
      worker_legacy_running_timeout_seconds: { default: 1800, active: 1800, min: 300, max: 86400, restart: true },
      task_alert_scan_lock_ttl_seconds: { default: 120, active: 120, min: 10, max: 3600, restart: true },
      webhook_max_body_kb: { default: 512, active: 512, min: 1, max: 4096, restart: true },
      auth_access_token_ttl_minutes: { default: 15, active: 15, min: 1, max: 15, restart: true },
      auth_refresh_token_ttl_days: { default: 7, active: 7, min: 1, max: 7, restart: true },
      auth_login_max_attempts: { default: 5, active: 5, min: 2, max: 5, restart: true },
      auth_login_window_minutes: { default: 15, active: 15, min: 15, max: 1440, restart: true },
      auth_account_lock_minutes: { default: 30, active: 30, min: 30, max: 1440, restart: true },
    };
    const item = {
      tenantId: 0, groupKey: "runtime_limits", itemKey: "upload_max_mb",
      itemValue: "18", valueType: "number", isEncrypted: false, remark: "",
    };
    const threshold = { ...item, itemKey: "worker_stale_after_seconds", itemValue: "45" };
    const attempts = { ...item, itemKey: "auth_login_max_attempts", itemValue: "4" };
    const retained = { ...item, itemKey: "auth_access_token_ttl_minutes", itemValue: "20" };
    await page.route("**/api/v1/settings", route => route.request().method() === "GET"
      ? route.fulfill({ json: ok({ runtimeLimits, items: [retained] }) }) : route.fallback());
    admin.writeGuard.allow({
      operation: "limits", method: "PUT", path: /^\/api\/v1\/settings$/,
      response: ok({ runtimeLimits, items: [retained, threshold, attempts, item] }),
    });
    await admin.goto("/settings/system");
    await page.getByRole("tab", { name: "运行参数" }).click();
    const upload = page.locator("#limits_upload_max_mb");
    const save = page.getByRole("button", { name: "保存运行参数" });
    const stale = page.getByLabel("失联判定时长", { exact: true });
    const loginLimit = page.getByLabel("连续失败次数上限", { exact: true });
    await expect(loginLimit).toHaveAttribute("placeholder", "默认 5");
    await expect(page.getByText("受部署限制，当前值 15。请清空或调整")).toBeVisible();
    await expect(stale).toHaveAttribute("placeholder", "默认 30");
    await expect(page.getByLabel("Webhook 请求体上限（KiB）", { exact: true })).toHaveAttribute("placeholder", "默认 512");
    await expect(upload).toHaveAttribute("placeholder", "默认 10");
    await expect(save).toBeDisabled();
    for (const width of [2560, 1920, 1440, 1280, 1024, 768, 375]) {
      await page.setViewportSize({ width, height: 900 });
      await expectHeaderContentAligned(page);
      await expectNoRootOverflow(page);
    }
    const connections = page.locator("#limits_platform_provider_concurrency");
    await expect(connections).toHaveAttribute("placeholder", "默认 2");
    await connections.fill("11");
    await loginLimit.fill("6");
    await stale.fill("10");
    await upload.fill("101");
    await save.click();
    await expect(page.getByText("请输入 1 到 100 的整数")).toBeVisible();
    await expect(page.getByText("请输入 2 到 5 的整数")).toBeVisible();
    await expect(page.getByText("请输入 1 到 10 的整数")).toBeVisible();
    await expect(page.getByText("失联判定时长必须大于心跳间隔")).toBeVisible();
    await expect(upload).toHaveValue("101");
    await page.getByRole("button", { name: "撤销更改" }).click();
    await expect(upload).toHaveValue("");
    await admin.writeGuard.expectRequestCount("limits", 0);
    await expect(stale).toHaveValue("");
    await stale.fill("45");
    await loginLimit.fill("4");
    await upload.fill("18");
    await save.click();
    await expect(page.getByText("待重启，当前值 10")).toBeVisible();
    await expect(page.getByText("待重启，当前值 30")).toBeVisible();
    await expect(page.getByText("待重启，当前值 5", { exact: true })).toBeVisible();
    await expect(save).toBeDisabled();
    await admin.writeGuard.expectRequestCount("limits", 1);
    expect(admin.writeGuard.calls("limits")[0].postDataJSON).toEqual({ items: [threshold, attempts, item] });
  });

  test("keeps settings deep links selected and grouped destinations searchable", async ({ admin, page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.route("**/api/v1/auth/profile", (route) => route.fulfill({ json: ok({ ...e2eUser, tenantId: 101, isRoot: true, platformOperator: true }) }));
    await admin.goto("/settings/system");
    const sider = page.locator(".ant-pro-sider");
    await expect(sider.getByText("系统与安全", { exact: true })).toBeVisible();
    await expect(sider.locator(".ant-menu-item-selected")).toHaveText("系统设置");
    await expect(sider.getByText("配置状态中心", { exact: true })).toBeVisible();
    await expect(sider.getByText("告警通知配置", { exact: true })).not.toBeVisible();
    await sider.getByText("邮件与告警", { exact: true }).click();
    await expect(sider.getByText("告警通知配置", { exact: true })).toBeVisible();
    await page.getByRole("button", { name: "搜索功能或页面" }).click();
    const dialog = page.getByRole("dialog", { name: "搜索功能" });
    await dialog.getByRole("textbox").fill("告警通知配置");
    await dialog.getByRole("button", { name: /邮件与告警/ }).click();
    await expect(page).toHaveURL(/\/settings\/alert-notify$/);
    await expect(sider.locator(".ant-menu-item-selected")).toHaveText("告警通知配置");
    await expectNoRootOverflow(page);
    await admin.writeGuard.expectRequestCount("unexpected", 0);
  });

  test("shows native Feishu and Enterprise WeChat robot channels", async ({
    admin,
    page,
  }) => {
    await page.route("**/api/v1/auth/profile", (route) => route.fulfill({ json: ok({ ...e2eUser, tenantId: 101, isRoot: true, platformOperator: true }) }));
    await admin.goto("/settings/alert-notify");

    await expect(page.getByText("飞书", { exact: true })).toBeVisible();
    await expect(page.getByText("企业微信", { exact: true })).toBeVisible();
    await expect(page.getByText(/当前保存后发送结果为 skipped/)).toHaveCount(0);
    await expectNoRootOverflow(page);
    await admin.writeGuard.expectRequestCount("unexpected", 0);
  });

  test("renders platform runtime tabs without console warnings", async ({
    admin,
    page,
  }) => {
    await page.route("**/api/v1/platform/providers", async (route) => {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(
          ok({
            list: [
              {
                platform: "shopify",
                name: "Shopify",
                status: "planned",
                authType: "oauth",
                capabilities: [],
              },
            ],
          }),
        ),
      });
    });

    await page.route("**/api/v1/auth/profile", (route) => route.fulfill({ json: ok({ ...e2eUser, tenantId: 101, isRoot: true, platformOperator: true }) }));
    await admin.goto("/ops/platform-runtime");

    await expect(page.getByText("平台运行状态").first()).toBeVisible();
    await expect(page.getByRole("tab", { name: /Shopify/ })).toBeVisible();
    await expectNoRootOverflow(page);
    await admin.writeGuard.expectRequestCount("unexpected", 0);
  });

  test("renders operational observability status without writes", async ({
    admin,
    page,
  }) => {
    await admin.goto("/ops/observability");

    await expect(page.getByText("需要处理").first()).toBeVisible();
    await expect(page.getByText("活跃系统告警")).toBeVisible();
    await expect(page.getByText("最近评估成功").first()).toBeVisible();
    await expect(page.getByText("未配置导出后端").first()).toBeVisible();
    await expectNoRootOverflow(page);
    await admin.writeGuard.expectRequestCount("unexpected", 0);
  });

  test("opens logout from the account dropdown without triggering a write", async ({
    admin,
    page,
  }) => {
    await admin.goto("/dashboard/product-operations");

    const accountTrigger = page.getByRole("button", { name: /^当前用户 / });
    await expect(accountTrigger).toHaveAttribute("aria-haspopup", "menu");
    await expect(accountTrigger).toHaveAttribute("aria-expanded", "false");

    await accountTrigger.click();
    await expect(accountTrigger).toHaveAttribute("aria-expanded", "true");
    await expect(page.getByText("用户与权限")).toBeVisible();
    await expect(page.getByRole("menuitem", { name: /API 密钥/ })).toHaveCount(
      0,
    );
    await expect(page.getByText("联系客服")).toHaveCount(0);
    await expect(
      page.getByRole("menuitem", { name: "退出登录", exact: true }),
    ).toBeVisible();
    await expect(page.getByText("返回登录页面")).toHaveCount(0);

    await page.keyboard.press("Escape");
    await expect(accountTrigger).toHaveAttribute("aria-expanded", "false");
    await admin.writeGuard.expectRequestCount("unexpected", 0);
  });

  test("keeps the brand in the sider and switches theme without mixed frames", async ({
    admin,
    page,
  }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await admin.goto("/dashboard/product-operations");

    await expect(
      page.locator(".ant-pro-sider .tm-app-brand-header"),
    ).toBeVisible();
    await expect(
      page.locator(".ant-pro-global-header .tm-app-brand-header"),
    ).toHaveCount(0);
    const collapseControl = page.getByRole("button", { name: "收起侧栏" });
    await expect(collapseControl).toBeVisible();
    await expect(page.locator(".tm-app-sider-footer")).toBeVisible();
    await expect(
      page.getByRole("button", { name: "搜索功能或页面" }),
    ).toBeVisible();
    const searchBox = await page
      .getByRole("button", { name: "搜索功能或页面" })
      .boundingBox();
    expect(searchBox).not.toBeNull();
    if (!searchBox) {
      throw new Error("desktop search control must have a layout box");
    }
    expect(searchBox.x).toBeGreaterThanOrEqual(0);
    const footerBox = await page.locator(".tm-app-sider-footer").boundingBox();
    const siderBox = await page.locator(".ant-pro-sider").boundingBox();
    expect(footerBox).not.toBeNull();
    expect(siderBox).not.toBeNull();
    if (!footerBox || !siderBox) {
      throw new Error("sider footer and sider must have layout boxes");
    }
    expect(footerBox.y + footerBox.height).toBeGreaterThanOrEqual(
      siderBox.y + siderBox.height - 24,
    );
    const brandLogoBox = await page.locator(".tm-app-brand-logo").boundingBox();
    const firstNavigationIconBox = await page
      .getByRole("menuitem", { name: /仪表盘/ })
      .first()
      .locator(".anticon")
      .first()
      .boundingBox();
    expect(brandLogoBox).not.toBeNull();
    expect(firstNavigationIconBox).not.toBeNull();
    if (!brandLogoBox || !firstNavigationIconBox) {
      throw new Error("brand and navigation icons must have layout boxes");
    }
    expect(
      Math.abs(brandLogoBox.x - firstNavigationIconBox.x),
      `brand left ${brandLogoBox.x} vs navigation icon left ${firstNavigationIconBox.x}`,
    ).toBeLessThanOrEqual(4);
    await expect(page.locator(".tm-app-brand-logo")).toHaveCount(1);

    const darkThemeAction = page.getByRole("button", {
      name: "切换到深色模式",
    });
    await expect(darkThemeAction).toHaveText("");
    await darkThemeAction.hover();
    await expect(page.getByRole("tooltip")).toHaveText("切换到深色模式");
    await page.mouse.move(720, 450);

    await expect(page.locator(".tm-metric-card").first()).toBeVisible();
    await startThemeFrameProbe(page, ".tm-metric-card");
    await darkThemeAction.click();
    expectThemeFramesConsistent(await readThemeFrames(page), "dark");
    await expect(page.locator("html")).not.toHaveClass(/tm-theme-switching/);

    await startThemeFrameProbe(page, ".tm-metric-card");
    await page.getByRole("button", { name: "切换到浅色模式" }).click();
    expectThemeFramesConsistent(await readThemeFrames(page), "light");
    await expect(page.locator("html")).not.toHaveClass(/tm-theme-switching/);

    await expectNoRootOverflow(page);
    await admin.writeGuard.expectRequestCount("unexpected", 0);
  });

  test("searches the accessible navigation and opens the selected page", async ({
    admin,
    page,
  }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await admin.goto("/dashboard/product-operations");

    await page.getByRole("button", { name: "搜索功能或页面" }).click();
    const dialog = page.getByRole("dialog", { name: "搜索功能" });
    await expect(dialog).toBeVisible();
    await dialog
      .getByRole("textbox", { name: "搜索功能或页面" })
      .fill("告警中心");
    await dialog.getByRole("button", { name: /告警中心/ }).click();

    await expect(page).toHaveURL(
      /\/ops\/task-center\/alerts\?source=business$/,
    );
    await admin.writeGuard.expectRequestCount("unexpected", 0);
  });

  test("checks the latest release from its own row without changing the current version", async ({ admin, page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    const latest = adminVersion === "v2.3.4" ? "2.3.5" : "2.3.4";
    let checks = 0;
    await page.route("**/api/v1/version/latest", (route) => {
      if (route.request().method() !== "GET") return route.fallback();
      checks++;
      return route.fulfill({ json: ok({ version: latest }) });
    });
    await admin.goto("/ops/task-center/alerts");
    const current = page.getByText(adminVersion, { exact: true });
    const check = page.getByRole("button", { name: "检查更新" });
    await expect(current).toBeVisible();
    await expect(check).toBeVisible();
    const collapse = await page.getByRole("button", { name: "收起侧栏" }).boundingBox();
    const number = await current.boundingBox();
    if (!collapse || !number) throw new Error("Expected both sidebar rows to be visible");
    expect(number.y).toBeGreaterThanOrEqual(collapse.y + collapse.height);
    expect(checks).toBe(0);
    await check.click();
    await expect(page.getByText(`最新正式版：v${latest}`, { exact: true })).toBeVisible();
    await expect(current).toBeVisible();
    expect(checks).toBe(1);
    await expectNoRootOverflow(page);
    await admin.writeGuard.expectRequestCount("unexpected", 0);
  });

  test("centers the selected navigation icon after the desktop sider collapses", async ({
    admin,
    page,
  }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await admin.goto("/ops/task-center/alerts");

    const version = page.getByText(adminVersion, { exact: true });
    await expect(version).toBeVisible();
    await page.getByRole("button", { name: "收起侧栏" }).click();
    await expect(version).toBeHidden();
    await expect(page.locator(".ant-pro-sider-collapsed")).toBeVisible();
    await expect(
      page.locator(".ant-pro-sider-collapsed .tm-app-brand-header--collapsed"),
    ).toBeVisible();
    await expect(page.getByRole("button", { name: "展开侧栏" })).toBeVisible();

    const sider = page.locator(".ant-pro-sider-collapsed");
    const selectedItem = sider.locator(
      ".ant-menu-submenu-selected > .ant-menu-submenu-title",
    );
    const selectedIcon = selectedItem.locator(".anticon").first();
    await expect(sider).toBeVisible();
    await expect(selectedItem).toBeVisible();
    await expect(selectedIcon).toBeVisible();

    const centers = await Promise.all(
      [sider, selectedItem, selectedIcon].map((locator) =>
        locator.evaluate((element) => {
          const rect = element.getBoundingClientRect();
          return rect.left + rect.width / 2;
        }),
      ),
    );
    const [siderCenter, selectedItemCenter, selectedIconCenter] = centers;

    expect(
      Math.abs(selectedItemCenter - siderCenter),
      `selected background center ${selectedItemCenter} vs sider center ${siderCenter}`,
    ).toBeLessThanOrEqual(1);
    expect(
      Math.abs(selectedIconCenter - selectedItemCenter),
      `selected icon center ${selectedIconCenter} vs background center ${selectedItemCenter}`,
    ).toBeLessThanOrEqual(1);

    await page.getByRole("button", { name: "展开侧栏" }).click();
    await expect(
      page.locator(".ant-pro-sider .tm-app-brand-header"),
    ).toBeVisible();
    await expect(page.locator(".ant-pro-sider-collapsed")).toHaveCount(0);
    await expect(version).toBeVisible();

    await expectNoRootOverflow(page);
    await admin.writeGuard.expectRequestCount("unexpected", 0);
  });

  test("keeps long header identities usable across viewport and theme changes", async ({
    admin,
    page,
  }) => {
    const headerTenant = {
      ...e2eTenant,
      name: `E2E 跨境企业 ${"国际运营与仓储履约中心".repeat(6)}`,
    };
    const headerUser = {
      ...e2eUser,
      displayName: `E2E 长名称管理员 ${"多平台商品与订单运营".repeat(6)}`,
      email: `e2e.${"long-account-name-".repeat(5)}@example.test`,
      tenantId: headerTenant.id,
      tenantName: headerTenant.name,
      platformOperator: true,
    };
    await mockTenantReads(page, { platformOperator: true });
    await page.route("**/api/v1/auth/profile", (route) => route.fulfill({
      json: ok(headerUser),
    }));
    await page.route("**/api/v1/auth/tenants", (route) => {
      if (route.request().method() !== "GET") return route.fallback();
      return route.fulfill({ json: ok({
        currentTenantId: headerTenant.id,
        items: [{ ...headerTenant, role: "admin" }],
      }) });
    });
    await page.route("**/api/v1/tenant/preferences", (route) => {
      if (route.request().method() !== "GET") return route.fallback();
      return route.fulfill({ json: ok({
        values: { language: "zh-CN", theme: "light", dateFormat: "YYYY-MM-DD" },
        version: 1,
        inherited: false,
      }) });
    });
    await page.setViewportSize({ width: 1440, height: 900 });
    await admin.goto("/dashboard/product-operations");
    await expect(page.getByRole("button", {
      name: `当前企业 ${headerTenant.name}`,
      exact: true,
    })).toBeVisible();

    const navigation = page.getByRole("navigation", { name: "内容导航栏", exact: true });
    const tenant = navigation.getByRole("button", {
      name: `当前企业 ${headerTenant.name}`,
      exact: true,
    });
    const language = navigation.getByRole("combobox", { name: "语言", exact: true });
    const theme = navigation.getByRole("button", { name: /^切换到(?:深色|浅色)模式$/ });
    const account = navigation.getByRole("button", {
      name: `当前用户 ${headerUser.displayName}`,
      exact: true,
    });
    const search = page.getByRole("button", { name: "搜索功能或页面", exact: true });
    const expectControlWithinViewport = async (
      control: Locator,
      label: string,
      path: string,
      isLanguage = false,
    ) => {
      await expect(control, `${path}: ${label} is visible`).toBeVisible();
      await expect(control, `${path}: ${label} is fully visible`).toBeInViewport({ ratio: 1 });
      const bounds = await control.evaluate((element, measureSelect) => {
        // The combobox input is narrower than the painted Select control.
        const surface = measureSelect ? element.closest(".ant-select") ?? element : element;
        const rect = surface.getBoundingClientRect();
        return {
          left: rect.left,
          right: rect.right,
          top: rect.top,
          bottom: rect.bottom,
          viewportWidth: window.innerWidth,
          viewportHeight: window.innerHeight,
        };
      }, isLanguage);
      const context = `${path}: ${label} bounds ${JSON.stringify(bounds)}`;
      expect(bounds.left, context).toBeGreaterThanOrEqual(0);
      expect(bounds.right, context).toBeLessThanOrEqual(bounds.viewportWidth);
      expect(bounds.top, context).toBeGreaterThanOrEqual(0);
      expect(bounds.bottom, context).toBeLessThanOrEqual(bounds.viewportHeight);
    };
    const expectHeaderControlsWithinViewport = async (path: string, requireTheme = false) => {
      await expect(navigation).toHaveCount(1);
      await expectAccountInTopNavbar(page);
      for (const [label, control] of [
        ["tenant", tenant],
        ["language", language],
        ["account", account],
        ["search", search],
      ] as const) {
        await expectControlWithinViewport(control, label, path, label === "language");
      }
      const hasTheme = requireTheme || (await theme.count()) > 0;
      if (hasTheme) {
        await expectControlWithinViewport(theme, "theme", path);
      }
      const controls = await page.locator(".tm-app-header-content").evaluate((element) =>
        Array.from(element.querySelectorAll(
          ".tm-app-global-search__trigger, .tm-app-top-nav__tenant, .tm-app-top-nav__language, .tm-app-top-nav__theme-toggle, .tm-app-top-nav__user",
        )).map((control) => {
          const { x, y, width, height } = control.getBoundingClientRect();
          return { left: x, right: x + width, centerY: y + height / 2, height };
        }),
      );
      expect(controls, `${path}: all header controls are measured`).toHaveLength(hasTheme ? 5 : 4);
      expect(Math.max(...controls.map(control => control.height)) - Math.min(...controls.map(control => control.height)),
        `${path}: consistent control heights`).toBeLessThanOrEqual(1);
      expect(controls.every(control => control.height >= 40), `${path}: usable control height`).toBe(true);
      expect(Math.max(...controls.map(control => control.centerY)) - Math.min(...controls.map(control => control.centerY)),
        `${path}: controls share a vertical center`).toBeLessThanOrEqual(1);
      for (let index = 1; index < controls.length; index++) {
        expect(controls[index].left - controls[index - 1].right, `${path}: controls have room between them`).toBeGreaterThanOrEqual(4);
      }
      const languageTextFits = await navigation.locator(".ant-select-selection-item").evaluate((element) => {
        const text = document.createRange();
        text.selectNodeContents(element);
        const style = getComputedStyle(element);
        const availableWidth = element.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight);
        return text.getBoundingClientRect().width <= availableWidth + 1;
      });
      expect(languageTextFits, `${path}: the selected language stays readable`).toBe(true);
      await expectNoRootOverflow(page);
    };

    const expectMobileHeaderUsable = async (path: string) => {
      await expectHeaderControlsWithinViewport(path, true);

      await tenant.click();
      await expect(tenant).toHaveAttribute("aria-expanded", "true");
      const workspaces = page.getByRole("listbox", { name: "可访问企业", exact: true });
      await expect(workspaces).toBeVisible();
      await expect(workspaces.getByRole("option", { name: new RegExp(headerTenant.name) }))
        .toHaveAttribute("aria-selected", "true");
      await page.getByRole("button", { name: "关闭工作空间菜单", exact: true }).click();
      await expect(workspaces).toBeHidden();
      await expect(tenant).toHaveAttribute("aria-expanded", "false");

      await account.click();
      await expect(account).toHaveAttribute("aria-expanded", "true");
      await expect(page.locator(".tm-app-account-dropdown__profile-name")).toBeVisible();
      await expect(page.locator(".tm-app-account-dropdown__profile-name")).toHaveText(headerUser.displayName);
      await expect(page.locator(".tm-app-account-dropdown__profile-account")).toBeVisible();
      await expect(page.locator(".tm-app-account-dropdown__profile-account")).toHaveText(headerUser.email);
      await expect(page.getByRole("menuitem", { name: "企业信息与设置", exact: true })).toBeVisible();
      await expect(page.getByRole("menuitem", { name: "退出登录", exact: true })).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(account).toHaveAttribute("aria-expanded", "false");
      await expectNoRootOverflow(page);
    };

    for (const viewport of [
      { width: 2560, height: 1307 },
      { width: 1920, height: 1080 },
      { width: 1440, height: 900 },
      { width: 1280, height: 800 },
      { width: 1024, height: 768 },
      { width: 768, height: 900 },
    ]) {
      await page.setViewportSize(viewport);
      await expectHeaderControlsWithinViewport(`${viewport.width}x${viewport.height}`);
    }
    await page.setViewportSize({ width: 1440, height: 900 });
    await expectHeaderControlsWithinViewport("desktop before mobile resize");
    await page.setViewportSize({ width: 375, height: 812 });
    await expectMobileHeaderUsable("desktop to mobile resize");
    await page.reload();
    await expectMobileHeaderUsable("mobile reload");

    await expectAccountInTopNavbar(page);
    await expect(
      page.locator(".ant-pro-global-header .tm-app-brand-logo"),
    ).toBeVisible();
    await page.locator(".ant-pro-global-header-collapsed-button").click();

    const drawer = page.locator(".ant-drawer-content:visible").first();
    await expect(drawer).toBeVisible();
    await expect(drawer.locator(".tm-app-brand-header")).toHaveCount(0);
    await expect(drawer.getByText(adminVersion, { exact: true })).toBeVisible();
    await expect(drawer.getByRole("button", { name: "检查更新" })).toBeVisible();
    await expect(page.locator(".tm-app-brand-logo")).toHaveCount(1);
    await expect(
      page.getByRole("button", { name: "搜索功能或页面" }),
    ).toBeVisible();
    await expect(drawer.getByText("运维", { exact: true })).toBeVisible();
    await expectMobileDrawerOpaque(page, "light");

    await page.keyboard.press("Escape");
    await expect(drawer).toBeHidden();
    await page.getByRole("button", { name: "切换到深色模式" }).click();
    await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
    await page.evaluate(() => {
      const scroller = document.scrollingElement as HTMLElement | null;
      if (scroller)
        scroller.scrollTop = Math.min(
          640,
          scroller.scrollHeight - scroller.clientHeight,
        );
    });
    await page.locator(".ant-pro-global-header-collapsed-button").click();

    const darkDrawer = page.locator(".ant-drawer-content:visible").first();
    await expect(darkDrawer).toBeVisible();
    await expectMobileDrawerOpaque(page, "dark");

    await page.keyboard.press("Escape");
    await expect(darkDrawer).toBeHidden();
    await expectAccountMenuSurface(page, "dark");

    await page.getByRole("button", { name: "切换到浅色模式" }).click();
    await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
    await expectAccountMenuSurface(page, "light");
    await page.locator(".ant-pro-global-header-collapsed-button").click();
    await expectMobileDrawerOpaque(page, "light");

    await expectNoRootOverflow(page);
    await admin.writeGuard.expectRequestCount("unexpected", 0);
  });

  test("keeps the public homepage responsive and opens both auth routes", async ({
    admin,
    page,
  }) => {
    await page.addInitScript((authKey) => {
      window.localStorage.removeItem(authKey);
    }, AUTH_TOKEN_KEY);
    await page.emulateMedia({ reducedMotion: "no-preference" });
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto("/");

    const hero = page.locator(".landing-hero");
    const lightHeroBackground = await hero.evaluate(
      (element) => getComputedStyle(element).backgroundColor,
    );

    await page.getByRole("button", { name: "切换到深色模式" }).click();
    await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
    await expect(
      page.getByRole("button", { name: "切换到浅色模式" }),
    ).toHaveAttribute("aria-pressed", "true");
    await expect
      .poll(() =>
        hero.evaluate((element) => getComputedStyle(element).backgroundColor),
      )
      .not.toBe(lightHeroBackground);

    await page.reload();
    await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
    await page.getByRole("button", { name: "切换到浅色模式" }).click();
    await expect(page.locator("html")).toHaveAttribute("data-theme", "light");

    await page.emulateMedia({ reducedMotion: "reduce" });
    await page.reload();
    await expect
      .poll(() =>
        page
          .locator(".landing-capability-card")
          .first()
          .evaluate((element) => getComputedStyle(element).opacity),
      )
      .toBe("1");
    await page.emulateMedia({ reducedMotion: "no-preference" });

    for (const viewport of [
      { width: 1440, height: 900 },
      { width: 1280, height: 800 },
      { width: 1024, height: 768 },
      { width: 768, height: 900 },
      { width: 375, height: 812 },
    ]) {
      await page.setViewportSize(viewport);
      await page.goto("/");
      await expect(
        page.getByRole("heading", { name: "AI 跨境电商运营平台" }),
      ).toBeVisible();
      await expectNoRootOverflow(page);
    }

    await page.locator(".landing-capability-card").first().scrollIntoViewIfNeeded();
    await expect(page.locator(".landing-capability-card").first()).toHaveClass(
      /is-visible/,
    );

    await page.getByRole("link", { name: "免费注册" }).first().click();
    await expect(page).toHaveURL(/\/user\/register/);
    await expect(page.getByRole("tab", { name: "注册" })).toHaveAttribute(
      "aria-selected",
      "true",
    );

    await page.goto("/");
    await page.getByRole("link", { name: "登录", exact: true }).click();
    await expect(page).toHaveURL(/\/user\/login/);
    await expect(page.getByRole("tab", { name: "登录" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    await admin.writeGuard.expectRequestCount("unexpected", 0);
  });

  test("centers essential login and registration without fabricated metrics", async ({
    admin,
    page,
  }) => {
    await page.setViewportSize({ width: 659, height: 1301 });
    await page.addInitScript(
      ([authKey, themeKey]) => {
        window.localStorage.removeItem(authKey);
        window.localStorage.removeItem(themeKey);
      },
      [AUTH_TOKEN_KEY, THEME_MODE_STORAGE_KEY],
    );
    await page.goto("/user/register");
    await expect(page).toHaveURL(/\/user\/register/);
    await expect(page.locator(".auth-brand")).toBeVisible();
    for (const fabricatedMetric of [
      "Today GMV",
      "¥128,430",
      "+18.6%",
      "AI 已生成 36 条商品优化建议",
    ]) {
      await expect(page.getByText(fabricatedMetric, { exact: true })).toHaveCount(0);
    }

    const expectCentered = async (tab: "登录" | "注册") => {
      await expect(page.getByRole("tab", { name: tab })).toHaveAttribute(
        "aria-selected",
        "true",
      );
      const metrics = await page
        .locator(".login-right-inner")
        .evaluate((element) => {
          const rect = element.getBoundingClientRect();
          return {
            horizontalDelta: Math.abs(
              (rect.left + rect.right) / 2 - window.innerWidth / 2,
            ),
            verticalDelta: Math.abs(
              rect.top - (window.innerHeight - rect.bottom),
            ),
            top: rect.top,
            bottom: rect.bottom,
            viewportHeight: window.innerHeight,
          };
        });

      expect(
        metrics.horizontalDelta,
        `${tab} horizontal center ${JSON.stringify(metrics)}`,
      ).toBeLessThanOrEqual(1);
      expect(
        metrics.verticalDelta,
        `${tab} safe vertical center ${JSON.stringify(metrics)}`,
      ).toBeLessThanOrEqual(10);
      expect(
        metrics.top,
        `${tab} top in viewport ${JSON.stringify(metrics)}`,
      ).toBeGreaterThanOrEqual(0);
      expect(
        metrics.bottom,
        `${tab} bottom in viewport ${JSON.stringify(metrics)}`,
      ).toBeLessThanOrEqual(metrics.viewportHeight);
    };

    await expectCentered("注册");
    await page.getByRole("tab", { name: "登录" }).click();
    await expect(page).toHaveURL(/\/user\/login/);
    await expectCentered("登录");
    await expect(page.getByLabel("邮箱 / 手机号", { exact: true })).toBeVisible();
    await expect(page.getByLabel("密码", { exact: true })).toBeVisible();
    await expect(page.getByRole("button", { name: /登录工作台/ })).toBeVisible();
    await expectNoRootOverflow(page);

    await page.setViewportSize({ width: 1440, height: 900 });
    await expect(page.locator(".auth-brand")).toBeVisible();
    await expectCentered("登录");
    await expectNoRootOverflow(page);

    await page.setViewportSize({ width: 375, height: 812 });
    await page.goto("/user/register");
    await expect(page.getByLabel("邮箱", { exact: true })).toBeInViewport();
    const brandTop = await page.locator(".auth-brand").boundingBox();
    const language = await page.getByRole("combobox", { name: "语言" }).boundingBox();
    if (!brandTop || !language) {
      throw new Error("Auth brand or language selector is not visible");
    }
    expect(brandTop.y).toBeGreaterThanOrEqual(language.y + language.height);
    const returnToLogin = page.getByRole("link", { name: "去登录", exact: true });
    await returnToLogin.scrollIntoViewIfNeeded();
    await expect(returnToLogin).toBeInViewport();
    await expect(page.getByRole("button", { name: /注册/ })).toBeDisabled();
    await expectNoRootOverflow(page);
    await admin.writeGuard.expectRequestCount("unexpected", 0);
  });

  test("repaints mounted controls and keeps the mobile avatar visible across a theme round trip", async ({
    admin,
    page,
  }) => {
    await page.setViewportSize({ width: 535, height: 1301 });
    // Preview is a read-only render exposed as POST. This test only checks
    // theme and avatar styles, so mock a subject-only preview to avoid mounting
    // a sandboxed srcDoc frame. Playwright addInitScript cannot access
    // localStorage inside that opaque-origin iframe and emits unrelated errors.
    // All other API writes remain rejected by the E2E write guard.
    admin.writeGuard.allow({
      operation: "mail-template-preview",
      method: "POST",
      path: /^\/api\/v1\/settings\/mail-templates\/preview$/,
      response: ok({
        subject: "测试邮件 - TradeMind",
        html: "",
      }),
    });
    await page.route("**/api/v1/auth/profile", (route) => route.fulfill({ json: ok({ ...e2eUser, tenantId: 101, isRoot: true, platformOperator: true }) }));
    await admin.goto("/settings/email");

    const sendTestButton = page.getByRole("button", {
      name: /发送测试邮件/,
    });
    const avatar = page.locator(".tm-app-top-nav__avatar");

    await expect(sendTestButton).toBeVisible();
    await expect(page.getByText("测试邮件 - TradeMind", { exact: true })).toBeVisible();
    await expect(page.getByText("预览使用安全沙箱，不会发送邮件。模板修改需要单独保存。", { exact: true })).toHaveCount(0);
    await expect(avatar).toBeVisible();
    await expect(avatar).toHaveText("E");

    const lightButton = await readThemeStyles(sendTestButton);
    const lightAvatar = await readThemeStyles(avatar);
    // The current avatar design uses tokenized primary text on a solid
    // primary-tint surface, not the legacy white-on-gradient treatment.
    // Verify meaningful color separation instead of the retired gradient.
    expect(lightAvatar.backgroundImage).toBe("none");
    expect(lightAvatar.backgroundColor).not.toBe("rgba(0, 0, 0, 0)");
    expect(lightAvatar.color).not.toBe(lightAvatar.backgroundColor);

    await page.getByRole("button", { name: "切换到深色模式" }).click();
    await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
    await expect
      .poll(() => readThemeStyles(sendTestButton))
      .not.toEqual(lightButton);
    await expect(avatar).toHaveText("E");
    await expect.poll(() => readThemeStyles(avatar)).not.toEqual(lightAvatar);
    const darkAvatar = await readThemeStyles(avatar);
    expect(darkAvatar.backgroundImage).toBe("none");
    expect(darkAvatar.backgroundColor).not.toBe("rgba(0, 0, 0, 0)");
    expect(darkAvatar.color).not.toBe(darkAvatar.backgroundColor);

    await page.getByRole("button", { name: "切换到浅色模式" }).click();
    await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
    await expect
      .poll(() => readThemeStyles(sendTestButton))
      .toEqual(lightButton);
    await expect.poll(() => readThemeStyles(avatar)).toEqual(lightAvatar);
    await expect(avatar).toHaveText("E");

    await expectNoRootOverflow(page);
    await admin.writeGuard.expectRequestCount("mail-template-preview", 1);
    await admin.writeGuard.expectRequestCount("unexpected", 0);
  });

  test("switches theme and restores the stored preference after reload", async ({
    admin,
    page,
  }) => {
    await admin.goto("/dashboard/product-operations");

    await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
    await page.getByRole("button", { name: "切换到深色模式" }).click();

    await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
    await expect(
      page.getByRole("button", { name: "切换到浅色模式" }),
    ).toBeVisible();
    await expect
      .poll(() =>
        page.evaluate(
          (storageKey) => ({
            storedMode: window.localStorage.getItem(storageKey),
            colorScheme: document.documentElement.style.colorScheme,
          }),
          THEME_MODE_STORAGE_KEY,
        ),
      )
      .toEqual({ storedMode: "dark", colorScheme: "dark" });

    await page.reload();
    await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
    await expect(
      page.getByRole("button", { name: "切换到浅色模式" }),
    ).toBeVisible();

    await page.getByRole("button", { name: "切换到浅色模式" }).click();
    await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
    await expect
      .poll(() =>
        page.evaluate(
          (storageKey) => ({
            storedMode: window.localStorage.getItem(storageKey),
            colorScheme: document.documentElement.style.colorScheme,
          }),
          THEME_MODE_STORAGE_KEY,
        ),
      )
      .toEqual({ storedMode: "light", colorScheme: "light" });

    await page.reload();
    await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
    await expect(
      page.getByRole("button", { name: "切换到深色模式" }),
    ).toBeVisible();
    await expectNoRootOverflow(page);
    await admin.writeGuard.expectRequestCount("unexpected", 0);
  });
});
