import { test, expect } from '../fixtures/admin.fixture';
import { e2eUser } from '../mocks/auth';
import { ok } from '../mocks/envelope';
import {
  E2E_PRODUCT_SKU_ID,
  E2E_GOODS_RECEIPT_ITEM_ID,
  E2E_PURCHASE_ORDER_ID,
  E2E_PURCHASE_ORDER_ITEM_ID,
  E2E_PURCHASE_RETURN_ID,
  E2E_REPLENISHMENT_DRAFT_ID,
  E2E_SUPPLIER_ID,
  E2E_SUPPLIER_SKU_ID,
  E2E_WAREHOUSE_ID,
  e2ePayableRegister,
  e2eConfirmedPayable,
  e2ePayable,
  e2eProductSkuHit,
  e2ePurchaseOrder,
  e2ePurchaseReturn,
  e2eReplenishmentDraft,
  e2eReceivedPurchaseOrder,
  e2eReturnableReceiptItem,
  e2eSupplier,
  e2eSupplierSKU,
} from '../mocks/procurement';
import {
  expectDrawerWithinViewport,
  expectHeaderContentAligned,
  expectModalWithinViewport,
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

test.describe('@smoke procurement workspace', () => {
  for (const viewport of viewports) {
    test(`renders procurement workspace at ${viewport.width}x${viewport.height} without writes`, async ({ admin, page }) => {
      await page.setViewportSize(viewport);
      for (const route of [
        { path: '/procurement/warehouses', text: 'E2E 华东主仓' },
        { path: '/procurement/suppliers', text: 'E2E 核心供应商' },
        { path: '/procurement/purchase-orders', text: 'PO-E2E-0001' },
        { path: '/procurement/purchase-returns', text: 'PR-E2E-0001' },
        { path: '/procurement/replenishment-suggestions', text: 'E2E 补货耳机', requiresWarehouse: true, checksDraftModal: true },
        { path: `/procurement/purchase-returns/${E2E_PURCHASE_RETURN_ID}`, text: '到货质量异常' },
      ]) {
        await admin.goto(route.path);
        if (route.requiresWarehouse) {
          await page.getByRole('combobox', { name: '目标仓库' }).click();
          await page.getByText('MAIN · E2E 华东主仓', { exact: true }).click();
        }
        await expect(page.getByText(route.text).first()).toBeVisible({ timeout: 30_000 });
        await expectNoRootOverflow(page);
        await expectHeaderContentAligned(page);
        if (['/procurement/warehouses', '/procurement/suppliers', '/procurement/purchase-orders', '/procurement/purchase-returns'].includes(route.path)) {
          await expectTableFilterBarAlignedLeft(page);
        }
        if (route.path === '/procurement/suppliers') {
          await page.getByRole('button', { name: '供应商表现', exact: true }).click();
          const drawer = page.getByRole('dialog', { name: '供应商表现' });
          await expect(drawer).toContainText('CNY 249.95');
          await expect(drawer).toContainText('USD 30.00');
          await expect(drawer).toContainText('20.00%');
          await expect(drawer.getByRole('link', { name: 'PO-E2E-0001' })).toHaveAttribute('href', `/procurement/purchase-orders/${E2E_PURCHASE_ORDER_ID}`);
          await expect(drawer.getByRole('link', { name: '查看采购单' })).toHaveAttribute('href', `/procurement/purchase-orders?supplierId=${E2E_SUPPLIER_ID}`);
          await expectDrawerWithinViewport(page);
          await expectNoRootOverflow(page);
        }
        if (route.checksDraftModal) {
          await page.getByRole('button', { name: '交期内有缺口' }).click();
          const analysis = page.getByRole('dialog', { name: '库存周转分析' });
          await expect(analysis).toContainText('交期参考量');
          await expect(analysis.getByText('16', { exact: true })).toBeVisible();
          await analysis.getByText('补货试算', { exact: true }).click();
          await analysis.getByLabel('缓冲天数').fill('3');
          await analysis.getByLabel('缓冲天数').blur();
          await expect(analysis.getByText('20', { exact: true })).toHaveCount(2);
          await expectDrawerWithinViewport(page);
          await expectNoRootOverflow(page);
          await analysis.getByText('补货试算', { exact: true }).click();
          await expect(analysis.getByText('16', { exact: true })).toBeVisible();
          await expect(analysis.getByRole('link', { name: '库存中心' })).toHaveAttribute('href', `/inventory/overview?productSkuId=${E2E_PRODUCT_SKU_ID}&warehouseId=${E2E_WAREHOUSE_ID}`);
          await expectDrawerWithinViewport(page);
          await expectNoRootOverflow(page);
          await page.keyboard.press('Escape');
          await expect(analysis).toBeHidden();
          await page.getByRole('checkbox', { name: '选择 BLUE-01' }).check();
          await page.getByRole('button', { name: '创建采购草稿（1）' }).click();
          await expectModalWithinViewport(page);
          await expect(page.getByLabel('采购数量 1')).toHaveValue('8');
          await page.getByRole('dialog', { name: '从补货建议创建采购草稿' }).getByRole('button', { name: /取\s*消/ }).click();
        }
      }
      await admin.writeGuard.expectRequestCount('unexpected', 0);
    });
  }

  for (const viewport of viewports) {
    test(`joins visible profit and warehouse advice without writes at ${viewport.width}x${viewport.height}`, async ({ admin, page }) => {
      await page.setViewportSize(viewport);
      const reports: URLSearchParams[] = [];
      page.on('request', (req) => {
        const url = new URL(req.url());
        if (url.pathname === '/api/v1/finance/profit-analysis') reports.push(url.searchParams);
      });
      await admin.goto(`/procurement/replenishment-suggestions?warehouseId=${E2E_WAREHOUSE_ID}`);
      const entry = page.getByRole('button', { name: '经营建议', exact: true });
      await expect(entry).toBeEnabled();
      expect(reports).toHaveLength(0);
      await entry.click();
      const drawer = page.getByRole('dialog', { name: '本页经营建议' });
      await expect(drawer).toContainText('CNY 30.10');
      await expect(drawer).toContainText('比较按时到货与未到货的补货量。');
      expect(reports).toHaveLength(1);
      expect(Object.fromEntries(reports[0])).toEqual({ warehouseId: E2E_WAREHOUSE_ID,
        start: '2026-11-24T00:00:00.000000Z', end: '2026-12-23T23:59:59.999999Z' });
      await drawer.getByRole('button', { name: '对比上期' }).click();
      await expect(drawer).toContainText('件数持平');
      expect(reports).toHaveLength(2);
      expect(reports[1].get('end')).toBe('2026-11-23T23:59:59.999999Z');
      await expectDrawerWithinViewport(page);
      await expectNoRootOverflow(page);
      await drawer.getByRole('button', { name: '库存周转分析' }).click();
      const stock = page.getByRole('dialog', { name: '库存周转分析' });
      await stock.getByText('补货试算').click();
      await expect(stock).toContainText('试算安全库存');
      await page.keyboard.press('Escape');
      await expect(drawer).toBeVisible();
      await expect(drawer).toContainText('件数持平');
      expect(reports).toHaveLength(2);
      await drawer.getByRole('link', { name: '经营利润分析' }).click();
      await expect(page).toHaveURL((url) => url.searchParams.get('productSkuId') === E2E_PRODUCT_SKU_ID &&
        url.searchParams.get('currency') === 'CNY' && url.searchParams.get('warehouseId') === E2E_WAREHOUSE_ID);
      await page.getByRole('button', { name: '定价试算' }).click();
      const pricing = page.getByRole('dialog', { name: '定价试算' });
      await expect(pricing).toContainText('BLUE-01');
      await expect(pricing).not.toContainText('RED-01');
      await expectNoRootOverflow(page);
      await admin.writeGuard.expectRequestCount('unexpected', 0);
    });
  }

  test('keeps profit requests out of inventory-only sessions', async ({ admin, page }) => {
    await page.route('**/api/v1/auth/profile', (route) => route.fulfill({ json: ok({ ...e2eUser, role: 'readonly',
      permissions: ['warehouse.view', 'procurement.view', 'inventory.view'] }) }));
    const requests: string[] = [];
    page.on('request', (req) => { if (req.url().includes('/finance/profit-analysis')) requests.push(req.url()); });
    await admin.goto(`/procurement/replenishment-suggestions?warehouseId=${E2E_WAREHOUSE_ID}`);
    await expect(page.getByText('BLUE-01', { exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: '经营建议' })).toHaveCount(0);
    expect(requests).toHaveLength(0);
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });

  test('does not turn missing or failed report data into clearance or purchase advice', async ({ admin, page }) => {
    let requests = 0;
    await page.route('**/api/v1/finance/profit-analysis*', (route) => {
      requests++;
      return route.fulfill({ json: ok({ orders: [], groups: { sku: [] },
        formulaVersion: requests === 1 ? 'unknown' : 'order_profit_estimate_v6' }) });
    });
    await admin.goto(`/procurement/replenishment-suggestions?warehouseId=${E2E_WAREHOUSE_ID}`);
    await page.getByRole('button', { name: '经营建议', exact: true }).click();
    const drawer = page.getByRole('dialog', { name: '本页经营建议' });
    await expect(drawer).toContainText('经营利润加载失败');
    await expect(drawer).not.toContainText('滞销积压');
    await drawer.getByRole('button', { name: /重\s*试/ }).click();
    await expect(drawer).toContainText('待核对');
    await expect(drawer.getByRole('link', { name: '经营利润分析' })).toHaveCount(0);
    expect(requests).toBe(2);
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });

  for (const viewport of viewports) {
    test(`reviews payable planning and spending at ${viewport.width} without posting entries`, async ({ admin, page }) => {
      const requests: string[] = [];
      page.on('request', (request) => {
        if (new URL(request.url()).pathname === '/api/v1/procurement/payables') requests.push(request.method());
      });
      await page.setViewportSize(viewport);
      await admin.goto('/finance/payables');
      const workspace = page.locator('.tm-ap-workspace');
      await expect(workspace.getByText('CNY 187.92', { exact: true })).toBeVisible();
      await expect(workspace).toContainText('未计入：待确认 1 单');
      await expectHeaderContentAligned(page);
      await expectNoRootOverflow(page);
      await page.getByRole('tab', { name: '付款计划' }).click();
      await page.getByRole('button', { name: /未来 7 天/ }).click();
      await expect(page.getByRole('link', { name: 'PO-NEXT' })).toBeVisible();
      await expect(page.getByRole('link', { name: 'PO-TODAY' })).toHaveCount(0);
      await expectNoRootOverflow(page);
      await page.getByRole('tab', { name: '账龄分析' }).click();
      await page.getByRole('button', { name: /61–90 天/ }).click();
      await expect(page.getByRole('link', { name: 'PO-TODAY' })).toBeVisible();
      await expectNoRootOverflow(page);
      await page.getByRole('tab', { name: '采购支出' }).click();
      await expect(workspace).toContainText('CNY 10.00');
      await expect(workspace).toContainText('USD 5.00');
      await workspace.getByText('登记月份', { exact: true }).first().click();
      await page.getByText('商品', { exact: true }).last().click();
      await expect(workspace.getByText('未归属', { exact: true })).toBeVisible();
      await workspace.getByRole('button', { name: '查订单' }).first().click();
      await expect(page.getByRole('link', { name: 'PO-NEXT' })).toBeVisible();
      await expectNoRootOverflow(page);
      expect(requests).toEqual(['GET']);
      await admin.writeGuard.expectNoUnexpectedWrites();
    });

    test(`reviews supplier balances and cancels a payment at ${viewport.width}`, async ({ admin, page }) => {
      await page.setViewportSize(viewport);
      await page.route(`**/api/v1/purchase-orders/${E2E_PURCHASE_ORDER_ID}`, (route) => route.fulfill({ json: ok(e2eReceivedPurchaseOrder) }));
      await admin.goto('/procurement/suppliers');
      await page.getByRole('button', { name: '供应商对账单', exact: true }).click();
      const statement = page.getByRole('dialog', { name: '供应商对账单' });
      await expect(statement).toContainText('CNY 93.96');
      await statement.getByRole('checkbox', { name: '仅看今日到期及逾期' }).check();
      await expectDrawerWithinViewport(page);
      await expectNoRootOverflow(page);
      await statement.getByRole('link', { name: 'PO-E2E-0001' }).click();
      const ledger = page.getByRole('dialog', { name: '采购应付', exact: true });
      await expect(ledger).toContainText('CNY 93.96');
      await expect(ledger).toContainText('BOOK-001');
      await expect(ledger.getByRole('link', { name: /PR-E2E-0001/ })).toHaveAttribute('href', `/procurement/purchase-returns/${E2E_PURCHASE_RETURN_ID}`);
      await expectDrawerWithinViewport(page);
      await expectNoRootOverflow(page);
      await ledger.getByRole('button', { name: '登记采购付款' }).click();
      const payment = page.getByRole('dialog', { name: '登记采购付款' });
      await payment.getByLabel('本次已付金额').fill('93.97');
      await payment.getByLabel('凭据编号').fill('PAY-01');
      await payment.getByRole('checkbox').check();
      await expect(payment.getByRole('button', { name: '确认登记' })).toBeDisabled();
      await expectModalWithinViewport(page);
      await expectNoRootOverflow(page);
      await payment.getByRole('button', { name: /取\s*消/ }).click();
      await admin.writeGuard.expectNoUnexpectedWrites();
    });
  }

  test('opens the exact overdue order from the operations queue and never requests a payment', async ({ admin, page }) => {
    const modes: (string | null)[] = [];
    page.on('request', (req) => {
      const url = new URL(req.url());
      if (url.pathname === '/api/v1/procurement/payables') modes.push(url.searchParams.get('mode'));
    });
    await page.route(`**/api/v1/purchase-orders/${E2E_PURCHASE_ORDER_ID}`, (route) => route.fulfill({ json: ok(e2eReceivedPurchaseOrder) }));
    await admin.goto('/dashboard/product-operations?view=todos');
    await page.getByRole('link', { name: /采购付款逾期/ }).click();
    await expect(page).toHaveURL(/payables\?status=overdue/);
    await page.getByRole('link', { name: 'PO-E2E-0001' }).click();
    await expect(page.getByRole('dialog', { name: '采购应付', exact: true })).toContainText('BOOK-001');
    expect(modes).toEqual(['forecast', null]);
    await admin.writeGuard.expectNoUnexpectedWrites();
  });

  test('rejects an inconsistent payable scope and distinguishes a valid empty result', async ({ admin, page }) => {
    let broken = true;
    await page.route('**/api/v1/procurement/payables*', (route) => route.fulfill({ json: ok(broken ? e2ePayableRegister : {
      total: 0, orders: [], asOf: e2ePayableRegister.asOf, counts: { overdue: 0, dueToday: 0, nextSeven: 0, unconfirmed: 0, blocked: 0, credit: 0 },
    }) }));
    await admin.goto('/finance/payables?warehouseId=other');
    await expect(page.getByText('应付台账加载失败')).toBeVisible();
    await expect(page.getByText('CNY 187.92')).toHaveCount(0);
    broken = false;
    await page.locator('.tm-ap-workspace').getByRole('button', { name: /刷\s*新/ }).click();
    await expect(page.getByText('暂无符合条件的采购单')).toBeVisible();
    await admin.writeGuard.expectNoUnexpectedWrites();
  });

  test('records an explicitly verified opening once without treating history as unpaid', async ({ admin, page }) => {
    let saved = false;
    await page.route(`**/api/v1/purchase-orders/${E2E_PURCHASE_ORDER_ID}`, (route) => route.fulfill({ json: ok(e2eReceivedPurchaseOrder) }));
    await page.route(`**/api/v1/purchase-orders/${E2E_PURCHASE_ORDER_ID}/payable`, (route) => route.fulfill({ json: ok(saved ? e2eConfirmedPayable : e2ePayable) }));
    admin.writeGuard.allow({ operation: 'confirm-payable', method: 'POST', path: /\/purchase-orders\/[^/]+\/payable-entries$/,
      response: () => { saved = true; return ok(e2eConfirmedPayable.entries[0]); } });
    await admin.goto(`/procurement/purchase-orders/${E2E_PURCHASE_ORDER_ID}`);
    await page.getByRole('button', { name: '采购应付', exact: true }).click();
    const drawer = page.getByRole('dialog', { name: '采购应付', exact: true });
    await expect(drawer).toContainText('期初已付金额待确认，不计入欠款。');
    await expect(drawer).not.toContainText('CNY 0.00');
    await drawer.getByRole('button', { name: '确认采购应付' }).click();
    const dialog = page.getByRole('dialog', { name: '确认采购应付' });
    await dialog.getByLabel('期初已付金额').fill('10');
    await dialog.getByLabel('约定到期日（UTC）').fill('2026-08-31');
    await dialog.getByLabel('凭据编号').fill('book-001');
    const submit = dialog.getByRole('button', { name: '确认登记' });
    await expect(submit).toBeDisabled();
    await dialog.getByRole('checkbox').check();
    await submit.evaluate((button) => { (button as HTMLButtonElement).click(); (button as HTMLButtonElement).click(); });
    await expect(drawer).toContainText('CNY 93.96');
    await admin.writeGuard.expectRequestCount('confirm-payable', 1);
    expect(admin.writeGuard.calls('confirm-payable')[0].postDataJSON).toEqual({ kind: 'confirm', currency: 'CNY',
      reference: 'BOOK-001', amountMinor: '1000', dueDate: '2026-08-31', expectedVersion: e2ePayable.version,
      idempotencyKey: expect.stringMatching(/^admin-payable-/) });
  });

  test('requires the actual payment date without pre-filling, rejects future dates and preserves evidence', async ({ admin, page }) => {
    await page.setViewportSize({ width: 375, height: 812 });
    await page.route(`**/api/v1/purchase-orders/${E2E_PURCHASE_ORDER_ID}`, (route) => route.fulfill({ json: ok(e2eReceivedPurchaseOrder) }));
    admin.writeGuard.allow({ operation: 'record-payment', method: 'POST', path: /\/purchase-orders\/[^/]+\/payable-entries$/,
      response: ok({ id: 'paid', kind: 'payment', currency: 'CNY', reference: 'PAID-01', amountMinor: '100', occurredOn: '2026-08-23', purchaseOrderId: E2E_PURCHASE_ORDER_ID }) });
    await admin.goto(`/procurement/purchase-orders/${E2E_PURCHASE_ORDER_ID}?drawer=payable&id=${E2E_PURCHASE_ORDER_ID}`);
    await page.getByRole('button', { name: '登记采购付款' }).click();
    const modal = page.getByRole('dialog', { name: '登记采购付款' });
    const date = modal.getByLabel('实际发生日（UTC）');
    const submit = modal.getByRole('button', { name: '确认登记' });
    await expect(date).toHaveValue('');
    await modal.getByLabel('本次已付金额').fill('1');
    await modal.getByLabel('凭据编号').fill('paid-01');
    await date.fill('2999-01-01');
    await modal.getByRole('checkbox').check();
    await expect(submit).toBeDisabled();
    await date.fill('2026-08-23');
    await expect(submit).toBeDisabled();
    await expectNoRootOverflow(page);
    await modal.getByRole('checkbox').check();
    await submit.click();
    await expect(modal).toBeHidden();
    await admin.writeGuard.expectRequestCount('record-payment', 1);
    expect(admin.writeGuard.calls('record-payment')[0].postDataJSON).toMatchObject({ kind: 'payment', amountMinor: '100', occurredOn: '2026-08-23', expectedVersion: e2eConfirmedPayable.version });
  });

  test('ignores payable deep links for users without the dedicated permission', async ({ admin, page }) => {
    await page.route('**/api/v1/auth/profile', (route) => route.fulfill({ json: ok({ ...e2eUser, role: 'readonly',
      permissions: ['supplier.view', 'procurement.view', 'warehouse.view'] }) }));
    await page.route(`**/api/v1/purchase-orders/${E2E_PURCHASE_ORDER_ID}`, (route) => route.fulfill({ json: ok(e2eReceivedPurchaseOrder) }));
    const reads: string[] = [];
    page.on('request', (req) => {
      const path = new URL(req.url()).pathname;
      if (path.endsWith('/payable') || path.endsWith('/supplier-statement') || path === '/api/v1/procurement/payables') reads.push(path);
    });
    await admin.goto(`/procurement/purchase-orders/${E2E_PURCHASE_ORDER_ID}?drawer=payable&id=${E2E_PURCHASE_ORDER_ID}`);
    await expect(page.getByText('采购单信息', { exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: '采购应付' })).toHaveCount(0);
    await admin.goto(`/procurement/suppliers?drawer=supplier-statement&id=${E2E_SUPPLIER_ID}`);
    await expect(page.getByRole('button', { name: '供应商表现' })).toBeVisible();
    await expect(page.getByRole('button', { name: '供应商对账单' })).toHaveCount(0);
    await admin.goto('/finance/payables');
    await expect(page.getByText('无权限', { exact: true })).toBeVisible();
    expect(reads).toEqual([]);
    await admin.writeGuard.expectNoUnexpectedWrites();
  });

  test('creates a warehouse only after explicit confirmation', async ({ admin, page }) => {
    admin.writeGuard.allow({
      operation: 'create-warehouse',
      method: 'POST',
      path: /^\/api\/v1\/warehouses$/,
      response: ok({ id: 'e2e-warehouse-west', code: 'WEST', name: 'E2E 西部仓', status: 'active', isDefault: false }),
    });

    await admin.goto('/procurement/warehouses');
    await page.getByRole('button', { name: '新建仓库' }).click();
    let dialog = page.getByRole('dialog', { name: '新建仓库' });
    await expectModalWithinViewport(page);
    await dialog.getByRole('button', { name: /取\s*消/ }).click();
    await admin.writeGuard.expectRequestCount('create-warehouse', 0);

    await page.getByRole('button', { name: '新建仓库' }).click();
    dialog = page.getByRole('dialog', { name: '新建仓库' });
    await dialog.getByLabel('仓库编码').fill('west');
    await dialog.getByLabel('仓库名称').fill('E2E 西部仓');
    await dialog.getByRole('button', { name: '创建仓库' }).click();

    await admin.writeGuard.expectRequestCount('create-warehouse', 1);
    expect(admin.writeGuard.calls('create-warehouse')[0]?.postDataJSON).toEqual({
      code: 'WEST',
      name: 'E2E 西部仓',
      isDefault: false,
    });
  });

  test('creates a purchase-order draft with an idempotency key and exact minor-unit amount', async ({ admin, page }) => {
    admin.writeGuard.allow({
      operation: 'create-purchase-order',
      method: 'POST',
      path: /^\/api\/v1\/purchase-orders$/,
      response: ok({ ...e2ePurchaseOrder, id: 'e2e-purchase-order-new', status: 'draft', revision: 1 }),
    });
    await page.route('**/api/v1/purchase-orders/e2e-purchase-order-new', async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(ok({ ...e2ePurchaseOrder, id: 'e2e-purchase-order-new', status: 'draft', revision: 1 })),
      });
    });
    await page.route('**/api/v1/product-skus/search**', async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(ok({ list: [e2eProductSkuHit] })),
      });
    });

    await admin.goto('/procurement/purchase-orders');
    await page.getByRole('button', { name: '新建采购单' }).click();
    const dialog = page.getByRole('dialog', { name: '新建采购单' });
    await expectModalWithinViewport(page);
    await dialog.getByRole('combobox', { name: '商品规格 1' }).press('ArrowDown');
    await page.locator('.ant-select-dropdown:visible').getByText('E2E 蓝牙耳机 · 蓝色', { exact: true }).click();
    await dialog.getByLabel('采购单价').fill('25.99');
    await dialog.getByRole('button', { name: '创建采购单草稿' }).click();

    await admin.writeGuard.expectRequestCount('create-purchase-order', 1);
    const payload = admin.writeGuard.calls('create-purchase-order')[0]?.postDataJSON as Record<string, unknown>;
    expect(payload).toMatchObject({
      supplierId: E2E_SUPPLIER_ID,
      warehouseId: E2E_WAREHOUSE_ID,
      currency: 'CNY',
      items: [{
        productSkuId: E2E_PRODUCT_SKU_ID,
        supplierSkuId: E2E_SUPPLIER_SKU_ID,
        quantity: 2,
        unitCostMinor: 2599,
      }],
    });
    expect(String(payload.idempotencyKey)).toMatch(/^admin-purchase-order-/);
  });

  test('ignores a late supplier binding response after switching suppliers', async ({ admin, page }) => {
    const otherSupplier = { ...e2eSupplier, id: 'e2e-supplier-secondary', code: 'SUP-002', name: 'E2E 次选供应商' };
    await page.route((url) => url.pathname === '/api/v1/suppliers', async (route) => {
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(ok({ list: [e2eSupplier, otherSupplier] })) });
    });
    let releasePrimary: (() => void) | undefined;
    const primaryStarted = new Promise<void>((resolve) => {
      void page.route((url) => url.pathname === `/api/v1/suppliers/${E2E_SUPPLIER_ID}/skus`, async (route) => {
        resolve();
        await new Promise<void>((done) => { releasePrimary = done; });
        await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(ok({ list: [e2eSupplierSKU] })) });
      });
    });
    await page.route('**/api/v1/suppliers/e2e-supplier-secondary/skus', async (route) => {
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(ok({ list: [] })) });
    });

    try {
      await admin.goto('/procurement/purchase-orders');
      await page.getByRole('button', { name: '新建采购单' }).click();
      await primaryStarted;
      const dialog = page.getByRole('dialog', { name: '新建采购单' });
      // The selected value overlays rc-select's search input; keyboard focus avoids a blocked pointer click.
      await dialog.getByRole('combobox', { name: '供应商' }).press('ArrowDown');
      await page.getByText('SUP-002 · E2E 次选供应商', { exact: true }).click();
      await expect(dialog.getByRole('button', { name: '创建采购单草稿' })).toBeEnabled();
      releasePrimary?.();
      // Ant Design also renders an aria-live announcement with the selected label.
      // Assert the actual selected option, not both matching text nodes.
      await expect(dialog.locator('.ant-select-selection-item[title="SUP-002 · E2E 次选供应商"]')).toHaveText('SUP-002 · E2E 次选供应商');
      await admin.writeGuard.expectRequestCount('unexpected', 0);
    } finally {
      releasePrimary?.();
    }
  });

  test('distinguishes a warehouse with incomplete history from verified zero slow stock', async ({ admin, page }) => {
    await admin.goto(`/procurement/replenishment-suggestions?warehouseId=${E2E_WAREHOUSE_ID}&analysisDays=90`);
    await page.getByRole('button', { name: '库存健康', exact: true }).click();
    await expect(page.getByText('库存健康 · 1 个规格')).toBeVisible();
    await expect(page.getByText('滞销及高覆盖库存 0 件')).toHaveCount(0);
    await page.getByRole('button', { name: /历史不足.*1/ }).click();
    await expect(page).toHaveURL(/risk=short_history/);
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });

  test('requires a target warehouse and keeps replenishment suggestions read-only before confirmation', async ({ admin, page }) => {
    await admin.goto('/procurement/replenishment-suggestions');
    await expect(page.getByText('必须选择目标仓库后才会加载建议。')).toBeVisible();
    await expect(page.getByText('E2E 补货耳机')).toHaveCount(0);
    await page.getByRole('combobox', { name: '目标仓库' }).click();
    await page.getByText('MAIN · E2E 华东主仓', { exact: true }).click();
    await expect(page.getByText('E2E 补货耳机')).toBeVisible();
    await expect(page.getByText('可人工采购')).toBeVisible();
    await expect(page.getByRole('button', { name: '导出筛选结果' })).toBeEnabled();
    await page.route('**/api/v1/procurement/replenishment-suggestions*format=csv*', async (route) => {
      await route.fulfill({ status: 200, contentType: 'text/csv; charset=utf-8', body: '仓库,商品,规格编码\nMAIN,E2E 补货耳机,BLUE-01\n' });
    });
    const downloadPromise = page.waitForEvent('download');
    await page.getByRole('button', { name: '导出筛选结果' }).click();
    const download = await downloadPromise;
    expect(download.suggestedFilename()).toBe('replenishment-suggestions.csv');
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });

  test('restores the stock window, clears stale selections and returns to basic suggestions', async ({ admin, page }) => {
    await admin.goto(`/procurement/replenishment-suggestions?warehouseId=${E2E_WAREHOUSE_ID}&analysisDays=90&risk=short_history`);
    await page.getByRole('button', { name: '历史不足' }).click();
    const drawer = page.getByRole('dialog', { name: '库存周转分析' });
    await expect(drawer).toContainText('缺少完整期初记录，可缩短分析周期。');
    await expect(drawer.getByText('订单出库')).toHaveCount(0);
    await expect(drawer.getByText('补货试算')).toHaveCount(0);
    await page.keyboard.press('Escape');
    await expect(drawer).toBeHidden();
    await page.getByRole('checkbox', { name: '选择 BLUE-01' }).check();
    await page.getByRole('combobox', { name: '分析周期' }).press('ArrowDown');
    const nextRequest = page.waitForRequest((req) => req.method() === 'GET'
      && new URL(req.url()).pathname === '/api/v1/procurement/replenishment-suggestions'
      && !new URL(req.url()).searchParams.has('analysisDays'));
    await page.locator('.ant-select-dropdown:visible').getByText('仅补货建议', { exact: true }).click();
    const params = new URL((await nextRequest).url()).searchParams;
    expect(params.get('warehouseId')).toBe(E2E_WAREHOUSE_ID);
    expect(params.has('risk')).toBe(false);
    await expect(page.getByText('E2E 补货耳机')).toBeVisible();
    await expect(page.getByRole('button', { name: /创建采购草稿/ })).toBeDisabled();
    await expect(page.getByRole('columnheader', { name: '可用库存覆盖' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: '历史不足' })).toHaveCount(0);
    await expectNoRootOverflow(page);
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });

  test('does not broaden an invalid stock risk link into an unfiltered export', async ({ admin, page }) => {
    await admin.goto(`/procurement/replenishment-suggestions?warehouseId=${E2E_WAREHOUSE_ID}&analysisDays=7&risk=slow_moving`);
    await expect(page.getByText('分析周期或库存风险无效，请重置筛选。')).toBeVisible();
    await expect(page.getByRole('button', { name: '导出筛选结果' })).toBeDisabled();
    await expect(page.getByText('E2E 补货耳机')).toHaveCount(0);
    await page.getByRole('button', { name: /重\s*置/ }).first().click();
    await expect(page.getByRole('button', { name: '交期内有缺口' })).toBeVisible();
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });

  test('clears selected replenishment rows when changing the target warehouse', async ({ admin, page }) => {
    const secondaryWarehouse = { id: 'e2e-warehouse-secondary', code: 'SECOND', name: 'E2E 备用仓', status: 'active', isDefault: false };
    await page.route((url) => url.pathname === '/api/v1/warehouses', async (route) => {
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(ok({ list: [
        { id: E2E_WAREHOUSE_ID, code: 'MAIN', name: 'E2E 华东主仓', status: 'active', isDefault: true },
        secondaryWarehouse,
      ] })) });
    });
    await page.route((url) => url.pathname === '/api/v1/procurement/replenishment-suggestions'
      && url.searchParams.get('warehouseId') === secondaryWarehouse.id, async (route) => {
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(ok({
        warehouseId: secondaryWarehouse.id, list: [], page: 1, pageSize: 20, total: 0, totalPages: 0,
      })) });
    });

    await admin.goto('/procurement/replenishment-suggestions');
    await page.getByRole('combobox', { name: '目标仓库' }).click();
    await page.getByText('MAIN · E2E 华东主仓', { exact: true }).click();
    await expect(page.getByText('E2E 补货耳机')).toBeVisible();
    await page.getByRole('checkbox', { name: '选择 BLUE-01' }).check();
    await expect(page.getByRole('button', { name: '创建采购草稿（1）' })).toBeEnabled();

    await page.getByRole('combobox', { name: '目标仓库' }).press('ArrowDown');
    await page.locator('.ant-select-dropdown:visible').getByText('SECOND · E2E 备用仓', { exact: true }).click();
    // The Ant Design icon contributes a "plus " prefix to the accessible name.
    // Match the actual button while checking its label has no stale selection count.
    const createDraftButton = page.getByRole('button', { name: /创建采购草稿/ });
    await expect(createDraftButton).toHaveAccessibleName(/创建采购草稿$/);
    await expect(createDraftButton).toBeDisabled();
    await expect(page.getByText('E2E 补货耳机')).toHaveCount(0);
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });

  test('creates one replenishment purchase draft only after explicit confirmation', async ({ admin, page }) => {
    admin.writeGuard.allow({
      operation: 'create-replenishment-draft',
      method: 'POST',
      path: /^\/api\/v1\/purchase-orders\/from-replenishment$/,
      response: ok(e2eReplenishmentDraft),
    });

    await admin.goto('/procurement/replenishment-suggestions');
    await page.getByRole('combobox', { name: '目标仓库' }).click();
    await page.getByText('MAIN · E2E 华东主仓', { exact: true }).click();
    await expect(page.getByText('E2E 补货耳机')).toBeVisible();
    await page.getByRole('checkbox', { name: '选择 BLUE-01' }).check();
    await page.getByRole('button', { name: '创建采购草稿（1）' }).click();
    let dialog = page.getByRole('dialog', { name: '从补货建议创建采购草稿' });
    await expectModalWithinViewport(page);
    await dialog.getByRole('button', { name: /取\s*消/ }).click();
    await admin.writeGuard.expectRequestCount('create-replenishment-draft', 0);

    await page.getByRole('button', { name: '创建采购草稿（1）' }).click();
    dialog = page.getByRole('dialog', { name: '从补货建议创建采购草稿' });
    await dialog.getByRole('combobox', { name: '采购供应商' }).click();
    await page.locator('.ant-select-dropdown:visible').getByText('E2E 核心供应商', { exact: true }).click();
    await expect(dialog).toContainText('交期参考量 16');
    await expect(dialog.getByRole('spinbutton', { name: '采购数量 1' })).toHaveValue('8');
    await dialog.getByRole('button', { name: '确认创建采购草稿' }).click();

    await admin.writeGuard.expectRequestCount('create-replenishment-draft', 1);
    const payload = admin.writeGuard.calls('create-replenishment-draft')[0]?.postDataJSON as Record<string, unknown>;
    expect(payload).toMatchObject({
      warehouseId: E2E_WAREHOUSE_ID,
      supplierId: E2E_SUPPLIER_ID,
      remark: '补货建议人工确认',
      items: [{
        productSkuId: E2E_PRODUCT_SKU_ID,
        supplierSkuId: E2E_SUPPLIER_SKU_ID,
        quantity: 8,
        suggestionHash: 'a'.repeat(64),
      }],
    });
    expect(String(payload.idempotencyKey)).toMatch(/^admin-replenishment-draft-/);
    await expect(page).toHaveURL(new RegExp(`/procurement/purchase-orders/${E2E_REPLENISHMENT_DRAFT_ID}$`));
    await expect(page.getByText('PO-E2E-REPLENISHMENT').first()).toBeVisible();
  });

  test('distinguishes replenishment empty and API error states', async ({ admin, page }) => {
    await page.route('**/api/v1/warehouses', async (route) => {
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(ok({ list: [] })) });
    });
    await admin.goto('/procurement/replenishment-suggestions');
    await expect(page.getByText('暂无启用仓库，维护仓库后才能查看补货建议。')).toBeVisible();
    await expect(page.getByRole('combobox', { name: '目标仓库' })).toBeDisabled();

    await page.unroute('**/api/v1/warehouses');
    await page.route('**/api/v1/procurement/replenishment-suggestions*', async (route) => {
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ code: 50301, message: 'E2E 补货建议接口不可用', data: null }) });
    });
    await admin.goto('/procurement/replenishment-suggestions');
    await page.getByRole('combobox', { name: '目标仓库' }).click();
    await page.getByText('MAIN · E2E 华东主仓', { exact: true }).click();
    await expect(page.getByText('E2E 补货建议接口不可用')).toBeVisible();
    await expect(page.getByText('补货建议暂不可用')).toBeVisible();
  });

  test('preserves masked supplier contact fields when an operator updates other data', async ({ admin, page }) => {
    await page.route('**/api/v1/auth/profile', async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(ok({
          ...e2eUser,
          role: 'operator',
          permissions: ['supplier.view', 'supplier.manage'],
        })),
      });
    });
    admin.writeGuard.allow({
      operation: 'update-supplier',
      method: 'PUT',
      path: new RegExp(`^/api/v1/suppliers/${E2E_SUPPLIER_ID}$`),
      response: ok({ ...e2eSupplier, name: 'E2E 核心供应商（更新）' }),
    });

    await admin.goto('/procurement/suppliers');
    await expect(page.getByRole('button', { name: '编辑' })).toBeVisible();
    await expect(page.getByRole('button', { name: '供应商表现' })).toHaveCount(0);
    await page.getByRole('button', { name: '编辑' }).click();
    const dialog = page.getByRole('dialog', { name: /编辑供应商/ });
    await expect(dialog.getByLabel('联系电话')).toHaveValue('');
    await expect(dialog.getByLabel('联系邮箱')).toHaveValue('');
    await expect(dialog.getByText(/留空将保留原值/)).toHaveCount(2);
    await dialog.getByLabel('供应商名称').fill('E2E 核心供应商（更新）');
    await dialog.getByRole('button', { name: '保存供应商' }).click();

    await admin.writeGuard.expectRequestCount('update-supplier', 1);
    expect(admin.writeGuard.calls('update-supplier')[0]?.postDataJSON).toEqual({
      name: 'E2E 核心供应商（更新）',
      status: 'active',
      contactName: '测试联系人',
    });
  });

  test('cancels a purchase-order transition without writing and submits once with the current revision', async ({ admin, page }) => {
    admin.writeGuard.allow({
      operation: 'cancel-purchase-order',
      method: 'POST',
      path: new RegExp(`^/api/v1/purchase-orders/${E2E_REPLENISHMENT_DRAFT_ID}/cancel$`),
      response: ok({ ...e2eReplenishmentDraft, status: 'cancelled', revision: 2 }),
    });

    await admin.goto(`/procurement/purchase-orders/${E2E_REPLENISHMENT_DRAFT_ID}`);
    await page.getByRole('button', { name: '取消采购单' }).click();
    let dialog = page.getByRole('dialog', { name: '取消采购单' });
    // Ant Design may render the cancel button as “取 消” (with spacing).
    // Match only the cancel action, not the separate “取消采购单” confirm button.
    await dialog.getByRole('button', { name: /^取\s*消$/ }).click();
    await admin.writeGuard.expectRequestCount('cancel-purchase-order', 0);

    await page.getByRole('button', { name: '取消采购单' }).click();
    dialog = page.getByRole('dialog', { name: '取消采购单' });
    await dialog.getByLabel('操作说明').fill('人工确认取消');
    await dialog.getByRole('button', { name: '取消采购单' }).click();
    await admin.writeGuard.expectRequestCount('cancel-purchase-order', 1);
    expect(admin.writeGuard.calls('cancel-purchase-order')[0]?.postDataJSON).toEqual({
      expectedRevision: 1,
      reason: '人工确认取消',
    });
  });

  test('cancels receipt without a write and submits one revision-checked receipt', async ({ admin, page }) => {
    admin.writeGuard.allow({
      operation: 'receive-purchase-order',
      method: 'POST',
      path: new RegExp(`^/api/v1/purchase-orders/${E2E_PURCHASE_ORDER_ID}/receipts$`),
      response: ok({
        purchaseOrder: {
          ...e2ePurchaseOrder,
          status: 'partially_received',
          revision: 4,
          items: [{ ...e2ePurchaseOrder.items[0], receivedQuantity: 2 }],
        },
        receipt: { id: 'e2e-receipt-1', receiptNo: 'GR-E2E-0001', purchaseOrderId: E2E_PURCHASE_ORDER_ID },
      }),
    });

    await admin.goto(`/procurement/purchase-orders/${E2E_PURCHASE_ORDER_ID}`);
    await page.getByRole('button', { name: '确认收货' }).click();
    let dialog = page.getByRole('dialog', { name: '确认收货' });
    await dialog.getByRole('button', { name: /取\s*消/ }).click();
    await admin.writeGuard.expectRequestCount('receive-purchase-order', 0);

    await page.getByRole('button', { name: '确认收货' }).click();
    dialog = page.getByRole('dialog', { name: '确认收货' });
    await dialog.getByLabel('本次收货').fill('2');
    await dialog.getByRole('button', { name: '确认本次收货' }).click();

    await admin.writeGuard.expectRequestCount('receive-purchase-order', 1);
    const payload = admin.writeGuard.calls('receive-purchase-order')[0]?.postDataJSON as Record<string, unknown>;
    expect(payload).toMatchObject({
      expectedRevision: 3,
      items: [{ purchaseOrderItemId: E2E_PURCHASE_ORDER_ITEM_ID, quantity: 2 }],
    });
    expect(String(payload.idempotencyKey)).toMatch(/^admin-goods-receipt-/);
  });

  test('creates a purchase-return draft from an original receipt with one write', async ({ admin, page }) => {
    let returnableRequestCount = 0;
    let releaseStaleResponse = () => {};
    let markStaleResponseComplete = () => {};
    const staleResponseGate = new Promise<void>((resolve) => { releaseStaleResponse = resolve; });
    const staleResponseComplete = new Promise<void>((resolve) => { markStaleResponseComplete = resolve; });
    await page.route(`**/api/v1/purchase-orders/${E2E_PURCHASE_ORDER_ID}`, async (route) => {
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(ok(e2eReceivedPurchaseOrder)) });
    });
    await page.route(`**/api/v1/purchase-orders/${E2E_PURCHASE_ORDER_ID}/returnable-receipt-items`, async (route) => {
      returnableRequestCount += 1;
      if (returnableRequestCount === 1) {
        await staleResponseGate;
        await route.fulfill({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify(ok({ list: [{ ...e2eReturnableReceiptItem, productTitle: '过期可退商品', remainingQuantity: 1 }] })),
        });
        markStaleResponseComplete();
        return;
      }
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(ok({ list: [{ ...e2eReturnableReceiptItem, productTitle: '最新可退商品' }] })),
      });
    });
    admin.writeGuard.allow({
      operation: 'create-purchase-return',
      method: 'POST',
      path: /^\/api\/v1\/purchase-returns$/,
      response: ok({ ...e2ePurchaseReturn, status: 'draft', revision: 1 }),
    });

    await admin.goto(`/procurement/purchase-orders/${E2E_PURCHASE_ORDER_ID}`);
    await page.getByRole('button', { name: '发起退货' }).click();
    let dialog = page.getByRole('dialog', { name: '发起采购退货' });
    await expectModalWithinViewport(page);
    await dialog.getByRole('button', { name: /取\s*消/ }).click();
    await expect(dialog).toBeHidden();
    await admin.writeGuard.expectRequestCount('create-purchase-return', 0);

    await page.getByRole('button', { name: '发起退货' }).click();
    dialog = page.getByRole('dialog', { name: '发起采购退货' });
    await expect(dialog.getByText('最新可退商品')).toBeVisible();
    releaseStaleResponse();
    await staleResponseComplete;
    await page.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
    await expect(dialog.getByText('过期可退商品')).toHaveCount(0);
    await expect(dialog.getByText('最新可退商品')).toBeVisible();
    await dialog.getByPlaceholder('例如：到货质量异常').fill('到货质量异常');
    await dialog.getByLabel('备注').fill('退回供应商复检');
    await dialog.getByLabel('本次退货').fill('2');
    await dialog.getByRole('button', { name: '创建退货单草稿' }).click();

    await admin.writeGuard.expectRequestCount('create-purchase-return', 1);
    const payload = admin.writeGuard.calls('create-purchase-return')[0]?.postDataJSON as Record<string, unknown>;
    expect(payload).toMatchObject({
      purchaseOrderId: E2E_PURCHASE_ORDER_ID,
      reason: '到货质量异常',
      remark: '退回供应商复检',
      items: [{ goodsReceiptItemId: E2E_GOODS_RECEIPT_ITEM_ID, quantity: 2 }],
    });
    expect(String(payload.idempotencyKey)).toMatch(/^admin-purchase-return-create-/);
  });

  test('cancels execution confirmation and completes a return exactly once', async ({ admin, page }) => {
    admin.writeGuard.allow({
      operation: 'complete-purchase-return',
      method: 'POST',
      path: new RegExp(`^/api/v1/purchase-returns/${E2E_PURCHASE_RETURN_ID}/complete$`),
      response: ok({ ...e2ePurchaseReturn, status: 'completed', revision: 4, completedAt: '2026-08-22T03:00:00Z' }),
    });

    await admin.goto(`/procurement/purchase-returns/${E2E_PURCHASE_RETURN_ID}`);
    await page.getByRole('button', { name: '执行退货' }).click();
    let dialog = page.getByRole('dialog', { name: '执行退货' });
    await dialog.getByRole('button', { name: /取\s*消/ }).click();
    await expect(dialog).toBeHidden();
    await admin.writeGuard.expectRequestCount('complete-purchase-return', 0);

    await page.getByRole('button', { name: '执行退货' }).click();
    dialog = page.getByRole('dialog', { name: '执行退货' });
    await dialog.getByLabel('操作说明').fill('退回供应商');
    await dialog.getByRole('button', { name: '执行退货' }).click();

    await admin.writeGuard.expectRequestCount('complete-purchase-return', 1);
    const payload = admin.writeGuard.calls('complete-purchase-return')[0]?.postDataJSON as Record<string, unknown>;
    expect(payload).toMatchObject({ expectedRevision: 3, reason: '退回供应商' });
    expect(String(payload.idempotencyKey)).toMatch(/^admin-purchase-return-complete-/);
  });

  test('distinguishes empty, error, and readonly states', async ({ admin, page }) => {
    await page.route('**/api/v1/auth/profile', async (route) => {
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(ok({ ...e2eUser, role: 'readonly', permissions: ['warehouse.view', 'supplier.view', 'procurement.view'] })) });
    });
    await page.route('**/api/v1/warehouses', async (route) => {
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(ok({ list: [] })) });
    });
    await page.route('**/api/v1/suppliers', async (route) => {
      await route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ code: 50000, message: 'supplier unavailable', data: null }) });
    });
    // List requests include page/pageSize query parameters; match the pathname,
    // while leaving the purchase-return detail failure mock independent.
    let purchaseReturnListRequests = 0;
    await page.route((url) => url.pathname === '/api/v1/purchase-returns', async (route) => {
      purchaseReturnListRequests += 1;
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(ok({ list: [], page: 1, pageSize: 20, total: 0, totalPages: 0 })) });
    });
    await page.route(`**/api/v1/purchase-returns/${E2E_PURCHASE_RETURN_ID}`, async (route) => {
      await route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ code: 50000, message: 'purchase return unavailable', data: null }) });
    });
    admin.consoleGuard.allowError(/Failed to load resource: the server responded with a status of 503/);

    await admin.goto('/procurement/warehouses');
    await expect(page.getByText('暂无仓库，请先新建仓库。')).toBeVisible();
    await expect(page.getByRole('button', { name: '新建仓库' })).toBeDisabled();
    await expect(page.getByText(/只读模式/)).toBeVisible();

    await admin.goto('/procurement/suppliers');
    await expect(page.getByText('供应商列表加载失败，请稍后重试。')).toBeVisible();
    await expect(page.getByRole('button', { name: '新建供应商' })).toBeDisabled();

    await admin.goto('/procurement/purchase-returns');
    await expect(page.getByText('暂无采购退货记录。')).toBeVisible();
    // ProTable renders the empty placeholder before its async list request settles.
    // Wait until the intended API route has actually been intercepted.
    await expect.poll(() => purchaseReturnListRequests).toBeGreaterThan(0);
    await expect(page.getByRole('button', { name: '选择采购单' })).toBeDisabled();
    await expect(page.getByText(/只读模式/)).toBeVisible();

    await admin.goto(`/procurement/purchase-returns/${E2E_PURCHASE_RETURN_ID}`);
    await expect(page.getByText('采购退货详情加载失败，请稍后重试。')).toBeVisible();
    await expect(page.getByText(/只读模式/)).toBeVisible();
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });
});


test('@smoke follows an approval-age filter with warehouse and supplier preserved', async ({ admin, page }) => {
  await admin.goto(`/procurement/purchase-orders?supplierId=${E2E_SUPPLIER_ID}&warehouseId=${E2E_WAREHOUSE_ID}`);
  await expect(page.getByText('PO-E2E-0001').first()).toBeVisible();
  const requested = page.waitForRequest((request) => {
    const url = new URL(request.url());
    return request.method() === 'GET' && url.pathname === '/api/v1/purchase-orders' &&
      url.searchParams.get('supplierId') === E2E_SUPPLIER_ID && url.searchParams.get('warehouseId') === E2E_WAREHOUSE_ID &&
      url.searchParams.get('minWaitingDays') === '7' && url.searchParams.get('page') === '1';
  });
  await page.getByRole('button', { name: /待收满 7 天/ }).click();
  await requested;
  await page.reload();
  await expect(page).toHaveURL(/minWaitingDays=7/);
  await expect(page.getByText('8 天', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: '重置筛选' }).click();
  await expect(page).not.toHaveURL(/supplierId|warehouseId|minWaitingDays/);
  await admin.writeGuard.expectNoUnexpectedWrites();
});

test('@smoke supplier performance excludes inconsistent orders and preserves the source link', async ({ admin, page }) => {
  await page.route('**/api/v1/procurement/supplier-performance?*', async (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    await route.fulfill({ json: ok({ supplierId: E2E_SUPPLIER_ID, sampleSize: 1, hasMore: false,
      excluded: [{ id: E2E_PURCHASE_ORDER_ID, purchaseOrderNo: 'PO-E2E-0001', reason: 'receipt_mismatch' }],
      currencies: [], priceChanges: [] }) });
  });
  await admin.goto(`/procurement/suppliers?drawer=supplier-performance&id=${E2E_SUPPLIER_ID}`);
  const drawer = page.getByRole('dialog', { name: '供应商表现' });
  await expect(drawer).toContainText('收货记录不一致');
  await expect(drawer).not.toContainText('0.00%');
  await expect(drawer.getByRole('link', { name: 'PO-E2E-0001' })).toHaveAttribute('href', `/procurement/purchase-orders/${E2E_PURCHASE_ORDER_ID}`);
  await admin.writeGuard.expectNoUnexpectedWrites();
});


test('@smoke replenishment links to open purchases for the exact warehouse and SKU', async ({ admin, page }) => {
  await page.route('**/api/v1/procurement/replenishment-suggestions?*', async (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    await route.fulfill({ json: ok({ warehouseId: E2E_WAREHOUSE_ID, page: 1, pageSize: 20, total: 1, totalPages: 1,
      list: [{ warehouseId: E2E_WAREHOUSE_ID, productSkuId: E2E_PRODUCT_SKU_ID, skuCode: 'BLUE-01', productTitle: 'E2E 待收商品',
        availableStock: 2, inTransitTransfer: 1, pendingPurchase: 5, warningStock: 8, safetyStock: 2, deficit: 0,
        suggestedQuantity: 0, minOrderQty: 1, currency: 'CNY', supplierOptions: [], status: 'not_needed' }] }) });
  });
  await page.route('**/api/v1/purchase-orders?*', async (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    await route.fulfill({ json: ok({ page: 1, pageSize: 20, total: 1, totalPages: 1,
      followUp: { pendingApproval: 0, approved: 1, partial: 0, waitingSevenDays: 1, pendingSkuLabel: 'BLUE-01', pendingSkuQuantity: 5 },
      list: [{ ...e2ePurchaseOrder, items: undefined, progress: { ordered: 12, received: 0, outstanding: 12, waitingDays: 8, pendingSkuQuantity: 5 } }] }) });
  });
  await admin.goto('/procurement/replenishment-suggestions');
  await page.getByRole('combobox', { name: '目标仓库' }).click();
  await page.getByText('MAIN · E2E 华东主仓', { exact: true }).click();
  const requested = page.waitForRequest((request) => {
    const url = new URL(request.url());
    return request.method() === 'GET' && url.pathname === '/api/v1/purchase-orders' &&
      url.searchParams.get('warehouseId') === E2E_WAREHOUSE_ID && url.searchParams.get('pendingSkuId') === E2E_PRODUCT_SKU_ID;
  });
  await page.getByRole('link', { name: '查看 BLUE-01 待收采购' }).click();
  await requested;
  await expect(page.getByText('仅看该规格的待收采购单：BLUE-01')).toBeVisible();
  const row = page.getByRole('row').filter({ hasText: 'PO-E2E-0001' });
  await expect(row).toContainText('0 / 12');
  await expect(row.getByRole('cell', { name: '5', exact: true })).toBeVisible();
  await admin.writeGuard.expectNoUnexpectedWrites();
});

test('@smoke supplier performance recovers from an unavailable read without inventing zero statistics', async ({ admin, page }) => {
  let unavailable = true;
  await page.route('**/api/v1/procurement/supplier-performance?*', async (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    if (unavailable) {
      await route.fulfill({ json: { code: 50000, message: 'unavailable', data: null } });
      return;
    }
    await route.fulfill({ json: ok({ supplierId: E2E_SUPPLIER_ID, sampleSize: 0, hasMore: false, currencies: [], excluded: [], priceChanges: [] }) });
  });
  await admin.goto(`/procurement/suppliers?drawer=supplier-performance&id=${E2E_SUPPLIER_ID}`);
  const drawer = page.getByRole('dialog', { name: '供应商表现' });
  await expect(drawer).toContainText('供应商表现加载失败');
  await expect(drawer).not.toContainText('暂无已审批采购单');
  unavailable = false;
  await drawer.getByRole('button', { name: /重\s*试/ }).click();
  await expect(drawer).toContainText('暂无已审批采购单');
  await admin.writeGuard.expectNoUnexpectedWrites();
});
