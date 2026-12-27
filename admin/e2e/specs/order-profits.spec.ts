import { test, expect } from '../fixtures/admin.fixture';
import { layoutTokens } from '../../src/constants/layoutTokens';
import { e2eUser } from '../mocks/auth';
import { ok } from '../mocks/envelope';
import { E2E_ORDER_PROFIT_ORDER_ID, e2eOrderProfitDetail } from '../mocks/order-profits';
import {
  expectDrawerWithinViewport,
  expectHeaderContentAligned,
  expectNoRootOverflow,
  expectTableFilterBarAlignedLeft,
} from '../utils/assertions';

const viewports = [
  { width: 1440, height: 900 },
  { width: 1280, height: 800 },
  { width: 1024, height: 768 },
  { width: 768, height: 900 },
  { width: 375, height: 812 },
];

test.describe('@smoke order profit estimates', () => {
  for (const viewport of viewports) {
    test(`reviews business metrics and fee evidence at ${viewport.width}x${viewport.height}`, async ({ admin, page }) => {
      await page.setViewportSize(viewport);
      const projections: string[] = [];
      page.on('request', (request) => {
        const url = new URL(request.url());
        if (url.pathname === '/api/v1/finance/profit-analysis' && url.searchParams.has('allocation')) {
          projections.push(url.searchParams.get('allocation')!);
        }
      });
      await admin.goto('/finance/order-profits?view=analysis');
      await page.getByRole('button', { name: /核算异常.*1/ }).click();
      await expect(page.getByText('SO-PENDING', { exact: true })).toBeVisible();
      await expect(page.getByText('复核履约快照与供应商报价')).toBeVisible();
      await page.getByRole('button', { name: /AI 经营诊断/ }).click();
      await expect(page.getByText('样本不足', { exact: true })).toBeVisible();
      await page.getByRole('button', { name: '经营看板' }).click();
      await expect(page.getByText('66.66%', { exact: true })).toBeVisible();
      await expect(page.getByText('2026-09-05', { exact: true })).toBeVisible();
      await expectNoRootOverflow(page);
      await page.getByRole('button', { name: '返回明细' }).click();
      const split = page.getByRole('button', { name: '费用分摊', exact: true });
      await split.click();
      await page.locator('.ant-popconfirm:visible .ant-btn-default').click();
      expect(projections).toHaveLength(0);
      await split.click();
      await page.locator('.ant-popconfirm:visible .ant-btn-primary').click();
      await expect(page.getByText('仅试算', { exact: true })).toBeVisible();
      await page.locator('.ant-table-row-expand-icon').first().click();
      await expect(page.getByText('CNY 15.05', { exact: true })).toHaveCount(2);
      await expectNoRootOverflow(page);
      expect(projections).toEqual(['sales_units_v1']);
      await admin.writeGuard.expectRequestCount('unexpected', 0);
    });

    test(`analyzes verified profit and traces costs at ${viewport.width}x${viewport.height}`, async ({ admin, page }) => {
      await page.setViewportSize(viewport);
      await admin.goto('/finance/order-profits');
      const analysisTab = page.getByRole('tab', { name: '经营利润分析' });
      await analysisTab.click();
      await expect(page).toHaveURL((url) => url.searchParams.get('view') === 'analysis');
      await expect(analysisTab).toHaveAttribute('aria-selected', 'true');
      await expect(page.getByRole('cell', { name: 'CNY 8.20' })).toBeVisible();
      await expectNoRootOverflow(page);
      const sku = page.getByRole('radio', { name: 'SKU', exact: true });
      await page.locator('label').filter({ has: sku }).click();
      await expect(sku).toBeChecked();
      await expect(page.getByText('BLUE-01', { exact: true })).toBeVisible();
      await page.getByRole('button', { name: /待核算.*1/ }).click();
      const pending = page.getByRole('row').filter({ hasText: 'SO-PENDING' });
      await expect(pending).toBeVisible();
      await expect(pending).not.toContainText('CNY 0.00');
      await expect(pending).toContainText('—');
      await page.getByRole('button', { name: /低毛利订单.*1/ }).click();
      await expect(page.getByText('SO-LOSS', { exact: true })).toBeVisible();
      await expect(page.getByText('SO-PENDING', { exact: true })).toHaveCount(0);
      await page.getByLabel('毛利率低于').fill('2');
      await page.getByLabel('毛利率低于').blur();
      await expect(page.getByText('SO-LOSS', { exact: true })).toHaveCount(0);
      await page.getByRole('button', { name: /亏损商品.*1/ }).click();
      await expect(page.getByText('E2E 亏损耳机', { exact: true })).toBeVisible();
      await page.getByRole('button', { name: '查订单' }).click();
      await expect(page.getByRole('cell', { name: 'CNY -21.90' })).toBeVisible();
      await page.getByRole('button', { name: '查来源' }).click();
      const drawer = page.getByRole('dialog');
      await expect(drawer).toContainText('SO-LOSS');
      await expect(drawer).toContainText('承运商运费实账');
      await expect(drawer).toContainText('e2e-cost-snapshot-1');
      await expect(drawer.getByRole('button', { name: '平台结算' })).toBeVisible();
      await expectDrawerWithinViewport(page);
      await expectNoRootOverflow(page);
      await admin.writeGuard.expectRequestCount('unexpected', 0);
    });

    test(`simulates SKU prices without applying them at ${viewport.width}x${viewport.height}`, async ({ admin, page }) => {
      await page.setViewportSize(viewport);
      const allocations: string[] = [];
      page.on('request', (req) => {
        const url = new URL(req.url());
        if (url.pathname.endsWith('/profit-analysis') && url.searchParams.has('allocation')) allocations.push(req.url());
      });
      await admin.goto('/finance/order-profits?view=analysis&profitDimension=sku&profitFocus=allocation');
      await page.getByRole('button', { name: '定价试算' }).click();
      const drawer = page.getByRole('dialog', { name: '定价试算' });
      await expect(drawer).toContainText('CNY 60.95');
      await expect(drawer).toContainText('CNY 76.19');
      await expect(drawer).toContainText('核对明细后再试算');
      await drawer.getByLabel('目标利润率').fill('50');
      await drawer.getByLabel('目标利润率').blur();
      await expect(drawer.getByText('CNY 121.90', { exact: true }).first()).toBeVisible();
      await expectDrawerWithinViewport(page);
      await expectNoRootOverflow(page);
      expect(allocations).toEqual([]);
      await admin.writeGuard.expectRequestCount('unexpected', 0);
    });

    test(`renders profit facts at ${viewport.width}x${viewport.height}`, async ({
      admin,
      page,
    }) => {
      await page.setViewportSize(viewport);
      await admin.goto('/finance/order-profits');
      await expect(page.getByText('订单预估利润', { exact: true }).first()).toBeVisible();
      await expect(page.getByText('SO-E2E-PROFIT-0001', { exact: true })).toBeVisible();
      await expect(page.getByText('本页为动态预估，不是会计利润')).toBeVisible();
      const contributionAndProfitCells = page.getByRole('cell', { name: 'CNY 30.10', exact: true });
      await expect(contributionAndProfitCells).toHaveCount(2);
      await expect(contributionAndProfitCells.first()).toBeVisible();
      await expect(contributionAndProfitCells.last()).toBeVisible();
      await expectNoRootOverflow(page);
      await expectHeaderContentAligned(page);
      await expectTableFilterBarAlignedLeft(page);
      const filters = page.locator('.tm-table-filter-bar');
      for (const [selector, width] of [
        ['.ant-input-search', layoutTokens.searchWidth],
        ['.ant-select', layoutTokens.filterWidth],
        ['.ant-picker-range', layoutTokens.rangeWidth],
      ] as const) {
        const control = filters.locator(selector).first();
        await expect(control).toHaveCSS('height', `${layoutTokens.controlHeight}px`);
        if (viewport.width >= 768) await expect(control).toHaveCSS('width', `${width}px`);
      }
      const rightGap = await filters.getByRole('button', { name: /^重\s*置$/ }).evaluate((reset) => {
        const bar = reset.closest('.tm-table-filter-bar');
        if (!bar) throw new Error('Reset must remain in the filter bar');
        return bar.getBoundingClientRect().right - reset.getBoundingClientRect().right;
      });
      expect(Math.abs(rightGap)).toBeLessThanOrEqual(1);

      await page.getByRole('button', { name: '查看' }).first().click();
      const drawer = page.getByRole('dialog');
      await expect(drawer).toContainText('SO-E2E-PROFIT-0001');
      await expect(drawer).toContainText('平台结算账单');
      await expect(drawer).toContainText('履约成本快照');
      await expect(drawer).toContainText('广告费用账');
      await expect(drawer.getByRole('button', { name: '广告费用归属' })).toBeVisible();
      await expect(drawer).toContainText('E2E 蓝牙耳机');
      await expect(page.locator('.ant-drawer-content-wrapper:visible').first()).toHaveCSS(
        'transform',
        'none',
      );
      await expectDrawerWithinViewport(page);
      await admin.writeGuard.expectRequestCount('unexpected', 0);
    });
  }

  test('drills into a currency gap and restores its review after opening the relevant ledger', async ({ admin, page }) => {
    await admin.goto('/finance/order-profits?view=analysis&profitFocus=overview');
    await page.getByRole('button', { name: '商品成本 · 1' }).click();
    await expect(page).toHaveURL((url) => url.searchParams.get('profitGap') === 'productCost' && url.searchParams.get('currency') === 'CNY');
    await page.getByRole('button', { name: '复核履约快照与供应商报价' }).click();
    await expect(page.getByRole('dialog')).toContainText('SO-PENDING');
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog')).toBeHidden();
    await page.route('**/api/v1/finance/profit-analysis*', (route) => route.fulfill({ json: ok({
      orders: [{ orderId: E2E_ORDER_PROFIT_ORDER_ID, orderNo: 'SO-A+B', currency: 'CNY',
        gaps: ['freight', 'warehouseFee', 'refund'], verifiedProfitMinor: null, verifiedRevenueMinor: null }],
      groups: { shop: [], platform: [], sku: [], product: [] }, calculatedAt: '2026-12-24T00:00:00Z',
    }) }));
    await admin.goto('/finance/order-profits?view=analysis&profitFocus=exceptions&profitGap=freight&currency=CNY');
    for (const [label, path, key, value] of [
      ['复核包裹覆盖与承运商账单', '/api/v1/freight-fees', 'orderNo', 'SO-A+B'],
      ['复核仓库费率与调整记录', '/api/v1/warehouse-operation-fees/candidates', 'orderNo', 'SO-A+B'],
      ['核对售后明细与退款执行', '/api/v1/refund-executions', 'orderId', E2E_ORDER_PROFIT_ORDER_ID],
    ]) {
      const request = page.waitForRequest((req) => req.method() === 'GET' && new URL(req.url()).pathname === path);
      await page.getByRole('link', { name: label }).click();
      expect(new URL((await request).url()).searchParams.get(key)).toBe(value);
      await page.goBack();
      await expect(page).toHaveURL((url) => url.searchParams.get('profitGap') === 'freight' && url.searchParams.get('currency') === 'CNY');
      await expect(page.getByText('SO-A+B', { exact: true })).toBeVisible();
    }
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });

  test('preserves missing, partial and zero values in estimates', async ({ admin, page }) => {
    const row = e2eOrderProfitDetail;
    await page.route('**/api/v1/order-profits?*', (route) => route.fulfill({ json: ok({
      list: [{ ...row, status: 'pending', estimatedProfitMinor: null, estimatedMarginBps: null,
        components: {
          ...row.components,
          productCost: { ...row.components.productCost, status: 'missing', amountMinor: null, knownAmountMinor: 0 },
          freight: { ...row.components.freight, amountMinor: 0, knownAmountMinor: 0 },
          refund: { ...row.components.refund, status: 'pending', amountMinor: null, knownAmountMinor: 500 },
        },
      }], page: 1, pageSize: 20, total: 1,
    }) }));
    await admin.goto('/finance/order-profits');
    await expect(page.getByRole('cell', { name: 'CNY 0.00', exact: true })).toHaveCount(1);
    await expect(page.getByText('已知 CNY 5.00', { exact: true })).toBeVisible();
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });

  test('filters missing cost evidence without calculating a profit from partial amounts', async ({ admin, page }) => {
    await page.route(`**/api/v1/order-profits/${E2E_ORDER_PROFIT_ORDER_ID}`, async (route) => {
      const detail = {
        ...e2eOrderProfitDetail,
        status: 'pending', estimatedProfitMinor: null, estimatedMarginBps: null,
        components: {
          ...e2eOrderProfitDetail.components,
          freight: { status: 'missing', amountMinor: null, knownAmountMinor: 0, currency: 'CNY', source: '', reason: 'E2E 缺失运费' },
        },
        issues: [{ code: 'missing', component: 'freight', message: 'E2E 缺失运费' }],
      };
      await route.fulfill({ json: ok(detail) });
    });
    await admin.goto(`/finance/order-profits?drawer=order-profit&id=${E2E_ORDER_PROFIT_ORDER_ID}`);
    const drawer = page.getByRole('dialog');
    await expect(drawer).toContainText('E2E 蓝牙耳机');
    await drawer.getByRole('checkbox', { name: '仅看费用缺口' }).check();
    await expect(drawer).not.toContainText('E2E 蓝牙耳机');
    await expect(drawer.getByRole('cell', { name: 'E2E 缺失运费' })).toBeVisible();
    await drawer.getByRole('checkbox', { name: '仅看费用缺口' }).uncheck();
    await expect(drawer).toContainText('E2E 蓝牙耳机');
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });

  test('keeps CSV unavailable to readonly viewers', async ({ admin, page }) => {
    await page.route('**/api/v1/auth/profile', async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(
          ok({ ...e2eUser, role: 'readonly', permissions: ['order_profit.view'] }),
        ),
      });
    });
    await admin.goto('/finance/order-profits');
    await expect(page.getByRole('button', { name: '导出明细' })).toBeDisabled();
    await expect(page.getByText('SO-E2E-PROFIT-0001', { exact: true })).toBeVisible();
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });

  test('keeps service errors distinct from an empty result', async ({ admin, page }) => {
    await page.route('**/api/v1/order-profits?*', async (route) => {
      await route.fulfill({
        status: 503,
        contentType: 'application/json',
        body: JSON.stringify({ code: 50301, message: '预估利润服务暂不可用', data: null }),
      });
    });
    admin.consoleGuard.allowError(/Failed to load resource: the server responded with a status of 503/);
    await admin.goto('/finance/order-profits');
    await expect(page.getByRole('alert').filter({ hasText: '预估利润服务暂不可用' })).toBeVisible();
    await expect(page.getByText('预估利润数据暂不可用')).toBeVisible();
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });

  test('supports a direct detail link without writes', async ({ admin, page }) => {
    await admin.goto(
      `/finance/order-profits?drawer=order-profit&id=${E2E_ORDER_PROFIT_ORDER_ID}`,
    );
    await expect(page.getByRole('dialog')).toContainText('SO-E2E-PROFIT-0001');
    await expect(page).toHaveURL(/drawer=order-profit/);
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });
});
