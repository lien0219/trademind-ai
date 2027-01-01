import { test, expect } from '../fixtures/admin.fixture';
import { ok } from '../mocks/envelope';
import { e2eUser } from '../mocks/auth';
import { cashResponse } from '../mocks/settlement';
import { expectNoRootOverflow } from '../utils/assertions';

const path = '/finance/cash-flow';
const api = '**/api/v1/finance/cash-flow?*';
const profile = '**/api/v1/auth/profile';
const adminUser = { ...e2eUser, tenantId: 101 };

test.describe('@contract operating cash flow', () => {
  test.beforeEach(async ({ page }) => {
    await page.route(profile, (route) => route.fulfill({ json: ok(adminUser) }));
  });
  for (const width of [1920, 1440, 1280, 1024, 768, 375]) {
    test(`cash overview and drilldown at ${width}`, async ({ admin, page }) => {
      await page.setViewportSize({ width, height: width === 375 ? 812 : 900 });
      await admin.goto(`${path}?start=2026-12-01&end=2026-12-20`);
      await expect(page.getByRole('button', { name: /净现金流 CNY 700.00/ }).first()).toBeVisible();
      await expectNoRootOverflow(page);
      await page.getByRole('button', { name: /^销售回款.*1500/ }).first().click();
      await expect(page).toHaveURL(/direction=in/);
      await expect(page.getByRole('cell', { name: /RX-CASH-001/ })).toBeVisible();
      await expect(page.getByRole('link', { name: /SO-99/ })).toHaveAttribute('href', /drawer=receivable/);
      await expectNoRootOverflow(page);
      await page.reload();
      await expect(page.getByRole('cell', { name: /RX-CASH-001/ })).toBeVisible();
      await page.goBack();
      await expect(page.getByRole('tab', { name: '收支概览' })).toHaveAttribute('aria-selected', 'true');
      await admin.writeGuard.expectNoUnexpectedWrites();
    });
  }
  test('does not fetch cash for an unprivileged profile', async ({ admin, page }) => {
    await page.route(profile, (route) => route.fulfill({ json: ok({ ...adminUser, role: 'readonly', permissions: [] }) }));
    let reads = 0;
    page.on('request', (r) => { if (r.url().includes('/api/v1/finance/cash-flow')) reads++; });
    await admin.goto(path);
    await expect(page.getByText(/无权限|无权访问|没有权限/).first()).toBeVisible();
    expect(reads).toBe(0);
  });
  test('suppresses invalid scope, then clears data on empty refresh', async ({ admin, page }) => {
    let invalid = true;
    await page.route(api, (route) => {
      const result = cashResponse(new URL(route.request().url()).searchParams);
      return route.fulfill({ json: ok(invalid ? { ...result, enterprise: false } : { ...result, currencies: [], rows: [], groups: [], total: 0 }) });
    });
    await admin.goto(path);
    await expect(page.getByText('收支查询失败')).toBeVisible();
    invalid = false;
    await page.getByRole('button', { name: /刷\s*新/ }).last().click();
    await expect(page.getByText('收支查询失败')).toHaveCount(0);
    await expect(page.getByText('CNY 700.00')).toHaveCount(0);
  });
  test('shows authorized receipts only and never offers snapshot writes to a limited user', async ({ admin, page }) => {
    await page.route(profile, (route) => route.fulfill({ json: ok({ ...adminUser, role: 'r_0123456789abcdef01234567',
      permissions: ['settlement.view', 'settlement.receivable_view'] }) }));
    await admin.goto(`${path}?direction=in`);
    await expect(page.getByText('单侧范围，不计算净额。')).toBeVisible();
    await expect(page.getByRole('tab', { name: '预测与实际' })).toHaveCount(0);
    await expect(page.getByRole('tab', { name: '供应商付款分析' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: '保存资金预测' })).toHaveCount(0);
    await admin.writeGuard.expectNoUnexpectedWrites();
  });
  test('paginates the same filter across long evidence rows', async ({ admin, page }) => {
    await page.route(api, (route) => {
      const q = new URL(route.request().url()).searchParams;
      const data = cashResponse(q);
      const next = q.get('page') === '2';
      const rows = Array.from({ length: next ? 1 : 20 }, (_, i) => ({ ...data.rows[0], entryId: `row-${i}`, reference: `REF-${next ? 21 : i + 1}` }));
      return route.fulfill({ json: ok({ ...data, rows, total: 21 }) });
    });
    await admin.goto(`${path}?tab=details&direction=in&currency=CNY`);
    await expect(page.getByRole('cell', { name: /REF-20/ })).toBeVisible();
    await page.getByText('2', { exact: true }).last().click();
    await expect(page.getByRole('cell', { name: /REF-21/ })).toBeVisible();
    await expect(page).toHaveURL(/direction=in.*page=2/);
    await expectNoRootOverflow(page);
  });
  test('keeps large currency amounts separate, reports gaps and hides stale results on failure', async ({ admin, page }) => {
    await page.setViewportSize({ width: 375, height: 812 });
    await page.emulateMedia({ colorScheme: 'dark' });
    let fail = false;
    await page.route(api, (route) => {
      if (fail) return route.fulfill({ json: { code: 50301, data: null, message: 'unavailable' } });
      const data = cashResponse(new URL(route.request().url()).searchParams);
      const s = data.currencies[0];
      const big = '123456789012345678901';
      // One undated receipt makes the previous zero unknown. Only dated
      // installments enter the current period and its two trend buckets.
      const second = {
        ...s, currency: 'KWD', scale: 3,
        incoming: { ...s.incoming, missing: 1, period: big, paid: (BigInt(big) + 1n).toString(),
          confirmed: (BigInt(big) + 80001n).toString() },
        current: { in: big, out: '80000' }, previous: { out: '0' },
        trend: [
          { date: data.start, in: (BigInt(big) - 1n).toString(), out: '80000' },
          { date: data.end, in: '1' },
        ],
      };
      return route.fulfill({ json: ok({ ...data, currencies: [s, second] }) });
    });
    await admin.goto(path);
    await expect(page.getByText('KWD 123456789012345678.901', { exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: /缺少实际发生日/ })).toBeVisible();
    await expect(page.getByRole('button', { name: /净现金流 KWD/ })).toHaveCount(0);
    const bars = page.locator('.cash-bars').getByRole('button', { name: /销售回款 KWD/ });
    await expect(bars.locator('strong')).toHaveText(['—', '—']);
    await expectNoRootOverflow(page);
    fail = true;
    await page.getByRole('button', { name: /刷\s*新/ }).last().click();
    await expect(page.getByText('收支查询失败')).toBeVisible();
    await expect(page.getByText('KWD 123456789012345678.901', { exact: true })).toHaveCount(0);
  });
  test('a snapshot requires explicit confirmation and carries no amounts', async ({ admin, page }) => {
    admin.writeGuard.allow({ operation: 'save', method: 'POST', path: /^\/api\/v1\/finance\/cash-flow\/snapshots$/, response: ok({ id: 'saved', currency: 'CNY' }) });
    await page.route('**/api/v1/finance/cash-flow/snapshots/saved*', (route) => route.fulfill({ json: ok({
      id: 'saved', rule: 'enterprise_due_v1', status: 'ongoing', createdAt: '2026-12-01T00:00:00Z', currency: 'CNY',
      expected: { in: '100', out: '50', net: '50' }, gap: '0', blocked: 0, review: 0, unconfirmed: 0, sources: [], total: 0,
    }) }));
    await admin.goto(`${path}?tab=forecast`);
    await expect(page.getByText('暂无历史预测')).toBeVisible();
    const open = page.getByRole('button', { name: '保存资金预测' });
    await open.click();
    const dialog = page.getByRole('dialog');
    await dialog.getByRole('button', { name: /取\s*消/ }).click();
    await admin.writeGuard.expectRequestCount('save', 0);
    await open.click();
    await dialog.getByLabel('币种').fill('CNY');
    await dialog.getByRole('button', { name: /确\s*定/ }).click();
    await expect(page.getByText('进行中', { exact: true })).toBeVisible();
    await admin.writeGuard.expectRequestCount('save', 1);
    expect(admin.writeGuard.calls('save')[0].postDataJSON).toEqual({ currency: 'CNY', days: 7, idempotencyKey: expect.any(String) });
  });
});
