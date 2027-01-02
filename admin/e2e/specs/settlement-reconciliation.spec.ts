import { test, expect } from '../fixtures/admin.fixture';
import { e2eUser } from '../mocks/auth';
import { ok } from '../mocks/envelope';
import { cashResponse, E2E_SETTLEMENT_ID, e2eReceivable, e2eReceivableReport } from '../mocks/settlement';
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

const csv = [
  'external_transaction_id,order_no,currency,order_gross_minor,platform_fee_minor,settlement_amount_minor,settled_at',
  'SETTLEMENT-E2E-0001,SO-E2E-PROFIT-0001,CNY,10000,1000,9000,2026-09-05T05:00:00Z',
].join('\n');

test.describe('@smoke settlement reconciliation', () => {
  for (const viewport of viewports) {
    test(`renders matched settlement facts at ${viewport.width}x${viewport.height}`, async ({ admin, page }) => {
      await page.setViewportSize(viewport);
      await admin.goto('/finance/settlement-reconciliation');
      await expect(page.getByText('平台结算对账', { exact: true }).first()).toBeVisible();
      await expect(page.getByText('SO-E2E-PROFIT-0001', { exact: true })).toBeVisible();
      await expect(page.getByText('CNY 10.00', { exact: true })).toBeVisible();
      await expectNoRootOverflow(page);
      await expectHeaderContentAligned(page);
      await expectTableFilterBarAlignedLeft(page);

      await page.getByRole('button', { name: '查看' }).first().click();
      const drawer = page.getByRole('dialog');
      await expect(drawer).toContainText('SETTLEMENT-E2E-0001');
      await expect(drawer).toContainText('CNY 90.00');
      await expect(page.locator('.ant-drawer-content-wrapper:visible').first()).toHaveCSS(
        'transform',
        'none',
      );
      await expectDrawerWithinViewport(page);
      await admin.writeGuard.expectRequestCount('unexpected', 0);
    });
  }

  test('cancels import without any POST request', async ({ admin, page }) => {
    await admin.goto('/finance/settlement-reconciliation');
    await page.getByRole('button', { name: '导入账单' }).click();
    await page.getByRole('dialog').getByRole('button', { name: /取\s*消/ }).click();
    await admin.writeGuard.expectRequestCount('settlement-preview', 0);
    await admin.writeGuard.expectRequestCount('settlement-confirm', 0);
  });

  test('previews before one guarded confirmation request', async ({ admin, page }) => {
    admin.writeGuard.allow({
      operation: 'settlement-preview',
      method: 'POST',
      path: /^\/api\/v1\/settlement-imports\/preview$/,
      response: ok({
        fileName: 'bill.csv',
        fileHash: 'a'.repeat(64),
        shopId: 'e2e-shop-douyin',
        shopName: 'E2E 抖店旗舰店',
        platform: 'douyin_shop',
        valid: true,
        sourceRows: 1,
        newRows: 1,
        duplicateRows: 0,
        issues: [],
        rows: [{
          line: 2,
          externalTransactionId: 'SETTLEMENT-E2E-0001',
          orderNo: 'SO-E2E-PROFIT-0001',
          currency: 'CNY',
          orderGrossMinor: 10000,
          platformFeeMinor: 1000,
          settlementAmountMinor: 9000,
          settledAt: '2026-09-05T05:00:00Z',
          disposition: 'new',
        }],
      }),
    });
    admin.writeGuard.allow({
      operation: 'settlement-confirm',
      method: 'POST',
      path: /^\/api\/v1\/settlement-imports$/,
      response: ok({ import: { id: 'e2e-import', importedRows: 1, duplicateRows: 0 }, replayed: false }),
    });
    await admin.goto('/finance/settlement-reconciliation');
    await page.getByRole('button', { name: '导入账单' }).click();
    await page.getByRole('combobox', { name: '账单店铺' }).click();
    await page
      .locator('.ant-select-dropdown:visible')
      .getByText('E2E 抖店测试店铺 · 抖店', { exact: true })
      .click();
    await page.locator('input[type="file"]').setInputFiles({ name: 'bill.csv', mimeType: 'text/csv', buffer: Buffer.from(csv) });
    await page.getByRole('button', { name: '校验预览' }).click();
    await expect(page.getByText('账单校验通过')).toBeVisible();
    const confirm = page.getByRole('button', { name: '确认导入' });
    await confirm.evaluate((element) => { (element as HTMLButtonElement).click(); (element as HTMLButtonElement).click(); });
    await expect(page.getByText('已导入 1 条结算交易')).toBeVisible();
    await admin.writeGuard.expectRequestCount('settlement-preview', 1);
    await admin.writeGuard.expectRequestCount('settlement-confirm', 1);
  });

  test('refuses to confirm a settlement preview for a different shop', async ({ admin, page }) => {
    admin.writeGuard.allow({
      operation: 'settlement-preview',
      method: 'POST',
      path: /^\/api\/v1\/settlement-imports\/preview$/,
      response: ok({
        fileName: 'bill.csv', fileHash: 'a'.repeat(64),
        shopId: 'e2e-other-shop', shopName: 'Other shop', platform: 'douyin_shop',
        valid: true, sourceRows: 1, newRows: 1, duplicateRows: 0, issues: [], rows: [],
      }),
    });

    await admin.goto('/finance/settlement-reconciliation');
    await page.getByRole('button', { name: '导入账单' }).click();
    const dialog = page.getByRole('dialog');
    await dialog.getByRole('combobox', { name: '账单店铺' }).click();
    await page.locator('.ant-select-dropdown:visible').getByText('E2E 抖店测试店铺 · 抖店', { exact: true }).click();
    await dialog.locator('input[type="file"]').setInputFiles({ name: 'bill.csv', mimeType: 'text/csv', buffer: Buffer.from(csv) });
    await dialog.getByRole('button', { name: '校验预览' }).click();

    await expect(page.getByText('账单校验失败')).toBeVisible();
    await expect(dialog.getByRole('button', { name: '确认导入' })).toHaveCount(0);
    await admin.writeGuard.expectRequestCount('settlement-preview', 1);
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });

  test('keeps import and export unavailable to readonly viewers', async ({ admin, page }) => {
    await page.route('**/api/v1/auth/profile', async (route) => {
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(ok({ ...e2eUser, role: 'readonly', permissions: ['settlement.view'] })) });
    });
    await admin.goto('/finance/settlement-reconciliation');
    await expect(page.getByRole('button', { name: '导入账单' })).toBeDisabled();
    await expect(page.getByRole('button', { name: '导出明细' })).toBeDisabled();
    await expect(page.getByText('SO-E2E-PROFIT-0001', { exact: true })).toBeVisible();
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });

  test('restores a direct detail link without writes', async ({ admin, page }) => {
    await admin.goto(`/finance/settlement-reconciliation?drawer=settlement-reconciliation&id=${E2E_SETTLEMENT_ID}`);
    await expect(page.getByRole('dialog')).toContainText('SETTLEMENT-E2E-0001');
    await expect(page).toHaveURL(/drawer=settlement-reconciliation/);
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });
});

test.describe('@smoke sales receivables', () => {
  const ledger = '/finance/receivables';
  const direct = `${ledger}?drawer=receivable&id=${E2E_SETTLEMENT_ID}`;
  const entries = new RegExp(`^/api/v1/settlement-receivables/${E2E_SETTLEMENT_ID}/entries$`);

  for (const viewport of viewports) {
    test(`keeps the ledger and evidence within ${viewport.width}x${viewport.height}`, async ({ admin, page }) => {
      await page.setViewportSize(viewport);
      await admin.goto(ledger);
      const order = page.getByRole('button', { name: e2eReceivable.orderNo });
      await expect(order).toBeVisible();
      await expectNoRootOverflow(page);
      await order.click();
      const drawer = page.getByRole('dialog', { name: '回款明细' });
      await expect(drawer).toContainText('OPEN-001');
      await expect(drawer).toContainText('CNY 80.00');
      await expectDrawerWithinViewport(page);
      await expectNoRootOverflow(page);
      await drawer.getByRole('link', { name: '结算对账详情' }).click();
      await expect(page.getByRole('dialog')).toContainText('SETTLEMENT-E2E-0001');
      await page.getByRole('button', { name: '销售应收' }).click();
      await expect(drawer).toContainText('OPEN-001');
      await expect(page).toHaveURL(/shopId=e2e-shop-douyin/);
    });
  }

  test('blocks excess, cancels locally and sends exactly one versioned receipt on double click', async ({ admin, page }) => {
    const receipt = { kind: 'receipt', occurredOn: '2025-01-02', reconciliationId: E2E_SETTLEMENT_ID, id: 'entry-2', currency: 'CNY', reference: 'RX-123', amountMinor: '2005' };
    admin.writeGuard.allow({ operation: 'receipt', method: 'POST', path: entries, response: ok(receipt) });
    await admin.goto(direct);
    const open = page.getByRole('button', { name: '登记平台回款' });
    const modal = page.getByRole('dialog', { name: '登记平台回款' });
    const submit = modal.getByRole('button', { name: '确认登记' });
    const fill = async (value: string) => {
      await open.click();
      await modal.getByLabel('本次到账金额').fill(value);
      await modal.getByLabel('凭据编号').fill('rx-123');
      await expect(submit).toBeDisabled();
      await modal.getByLabel('实际发生日（UTC）').fill('2025-01-02');
      await modal.getByRole('checkbox').check();
    };
    await fill('80.01');
    await expect(submit).toBeDisabled();
    await modal.getByRole('button', { name: /取\s*消/ }).click();
    await expect(modal).toBeHidden();
    await admin.writeGuard.expectRequestCount('receipt', 0);
    await fill('20.05');
    await expect(submit).toBeEnabled();
    await submit.evaluate((node) => { (node as HTMLButtonElement).click(); (node as HTMLButtonElement).click(); });
    await expect(modal).toBeHidden();
    await admin.writeGuard.expectRequestCount('receipt', 1);
    expect(admin.writeGuard.calls('receipt')[0].postDataJSON).toEqual({ kind: 'receipt', currency: 'CNY', amountMinor: '2005',
      shopId: e2eReceivable.shopId, occurredOn: '2025-01-02', reference: 'RX-123', expectedVersion: e2eReceivable.version, idempotencyKey: expect.stringMatching(/^receipt-/) });
  });

  test('requires an explicit refund treatment and does not repeat an ambiguous write', async ({ admin, page }) => {
    const row = { ...e2eReceivable, entries: [], state: 'unconfirmed', refundMinor: '500', dueDate: undefined, openingMinor: null,
      installmentsMinor: null, netMinor: null, receivedMinor: null, outstandingMinor: null, excessMinor: null };
    await page.route('**/api/v1/settlement-receivables*', (route) => route.request().method() !== 'GET' ? route.fallback() :
      route.fulfill({ json: ok({ ...e2eReceivableReport, rows: [row], forecast: {}, counts: { ...e2eReceivableReport.counts, unconfirmed: 1 } }) }));
    admin.writeGuard.allow({ operation: 'open', method: 'POST', path: entries, response: ok({}) });
    await admin.goto(direct);
    await page.getByRole('button', { name: '确认销售应收' }).click();
    const modal = page.getByRole('dialog', { name: '确认销售应收' });
    const submit = modal.getByRole('button', { name: '确认登记' });
    await modal.getByLabel('期初已收金额').fill('0');
    await modal.getByLabel('约定到期日（UTC）').fill('2026-09-11');
    await modal.getByLabel('凭据编号').fill('opening-1');
    await modal.getByRole('checkbox').check();
    await expect(submit).toBeDisabled();
    await modal.getByRole('combobox', { name: '退款口径' }).click();
    await page.locator('.ant-select-dropdown:visible').getByText('结算金额未扣退款', { exact: true }).click();
    await expect(modal).toContainText('CNY 85.00');
    await modal.getByRole('checkbox').check();
    await submit.click();
    await expect(modal).toContainText('登记结果未确认');
    await expect(submit).toBeDisabled();
    await admin.writeGuard.expectRequestCount('open', 1);
    expect(admin.writeGuard.calls('open')[0].postDataJSON).toMatchObject({ kind: 'confirm', refundTreatment: 'deduct', amountMinor: '0' });
  });

  test('opens the per-currency shortfall without treating overdue amounts as expected payments', async ({ admin, page }) => {
    const reads: string[] = [];
    page.on('request', (req) => {
      const url = new URL(req.url());
      if (url.pathname === '/api/v1/finance/cash-flow' || url.pathname === '/api/v1/procurement/payables' ||
          url.pathname === '/api/v1/settlement-receivables') reads.push(url.pathname + '?' + url.searchParams.get('view'));
    });
    await page.route('**/api/v1/finance/cash-flow?*', (route) => {
      const report = cashResponse(new URL(route.request().url()).searchParams);
      const cny = report.currencies[0];
      const empty = { ...cny.incoming, count: 0, partial: 0, confirmed: '0', paid: '0', open: '0', seven: '0', thirty: '0',
        period: '0', early: 0, samples: 0, days: 0, weight: '0', weightedDays: '0', maxDays: null, aging: Array(7).fill('0') };
      const zero = { in: '0', out: '0', net: '0' };
      const due = { in: '0', out: '9396', net: '-9396' };
      const usd = { ...cny, currency: 'USD', incoming: empty, outgoing: { ...empty, count: 1, unpaid: 1, confirmed: '9396',
        open: '9396', today: '9396', seven: '9396', thirty: '9396', aging: ['9396', ...Array(6).fill('0')] },
        current: zero, previous: zero, today: due, seven: due, thirty: due, trend: [] };
      const unknown = { out: '0' };
      const eur = { ...cny, currency: 'EUR', incoming: { ...empty, review: 1 }, outgoing: empty,
        current: unknown, previous: unknown, today: unknown, seven: unknown, thirty: unknown, trend: [] };
      return route.fulfill({ json: ok({ ...report, currencies: [cny, usd, eur] }) });
    });
    await admin.goto('/dashboard/product-operations?view=todos');
    await expect(page.getByRole('link', { name: '今日及未来 30 天 · CNY 13.96' })).toHaveAttribute('href', /view=due30/);
    await expect(page.getByRole('link', { name: /来源数据不完整.*EUR/ })).toHaveAttribute('href', /view=excluded/);
    reads.length = 0;
    await page.getByRole('link', { name: 'CNY 13.96', exact: true }).click();
    await expect(page).toHaveURL(/receivables\?view=forecast/);
    expect(new URL(page.url()).searchParams.get('currency')).toBe('CNY');
    await expect(page.getByText('CNY -13.96', { exact: true })).toHaveCount(2);
    await expect(page.getByText('USD -93.96', { exact: true })).toHaveCount(3);
    await expect(page.getByText(/未计入 1 笔/)).toBeVisible();
    expect(reads).toEqual(['/api/v1/finance/cash-flow?summary']);
    await expect(page.getByText('来源数据不完整', { exact: true })).toBeVisible();
    await expect(page.locator('.tm-ar-plan').last().getByText('—', { exact: true })).toHaveCount(6);
    await admin.writeGuard.expectNoUnexpectedWrites();
    await expectNoRootOverflow(page);
  });

  test('keeps evidence read-only without a grant to record or compare enterprise totals', async ({ admin, page }) => {
    await page.route('**/api/v1/auth/profile', (route) => route.fulfill({ json: ok({ ...e2eUser, role: 'readonly',
      permissions: ['settlement.view', 'settlement.receivable_view'] }) }));
    await admin.goto(direct);
    await expect(page.getByRole('dialog', { name: '回款明细' })).toContainText('OPEN-001');
    await expect(page.getByRole('button', { name: '登记平台回款' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: '复核销售应收' })).toHaveCount(0);
    await expect(page.getByRole('tab', { name: '资金预测' })).toHaveCount(0);
  });

  test('distinguishes inconsistent data, no matches and no permission', async ({ admin, page }) => {
    let reads = 0;
    let broken = true;
    await page.route('**/api/v1/settlement-receivables*', (route) => {
      if (route.request().method() !== 'GET') return route.fallback();
      reads++;
      return route.fulfill({ json: ok({ ...e2eReceivableReport, total: broken ? 1 : 0, forecast: {},
        rows: broken ? [{ ...e2eReceivable, outstandingMinor: '1' }] : [] }) });
    });
    await admin.goto(ledger);
    await expect(page.getByText('应收台账加载失败')).toBeVisible();
    broken = false;
    await admin.goto(ledger);
    await expect(page.getByText('暂无符合条件的订单')).toBeVisible();
    const before = reads;
    await page.route('**/api/v1/auth/profile', (route) => route.fulfill({ json: ok({ ...e2eUser, role: 'readonly', permissions: ['settlement.view'] }) }));
    await admin.goto(direct);
    await expect(page.getByText('无权限', { exact: true })).toBeVisible();
    expect(reads).toBe(before);
  });
});
