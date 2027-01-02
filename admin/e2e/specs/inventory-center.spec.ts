import { test, expect } from '../fixtures/admin.fixture';
import { e2eUser } from '../mocks/auth';
import { ok } from '../mocks/envelope';
import { e2eTenant } from '../mocks/tenants';
import { expectHeaderContentAligned, expectNoRootOverflow } from '../utils/assertions';

const viewports = [
  { width: 1920, height: 1080 },
  { width: 1440, height: 900 },
  { width: 1280, height: 800 },
  { width: 1024, height: 768 },
  { width: 768, height: 900 },
  { width: 375, height: 812 },
];

test.describe('@smoke warehouse-aware inventory center', () => {
  for (const viewport of viewports) {
    test(`renders warehouse facts at ${viewport.width}x${viewport.height}`, async ({ admin, page }) => {
      await page.setViewportSize(viewport);
      await admin.goto('/inventory/overview');
      const main = page.getByRole('main');
      await expect(main.getByText('库存中心', { exact: true }).first()).toBeVisible({ timeout: 30_000 });
      await expect(main.getByText('E2E 库存中心商品')).toBeVisible();
      await expect(main.getByText('投影一致')).toBeVisible();
      await expect(main.getByText('兼容投影只用于迁移期对账')).toBeVisible();
      await expectNoRootOverflow(page);
      await expectHeaderContentAligned(page);
      await admin.writeGuard.expectRequestCount('unexpected', 0);
    });
  }

  test('passes the selected warehouse to the inventory query', async ({ admin, page }) => {
    let selectedWarehouse = '';
    await page.route('**/api/v1/inventory**', async (route) => {
      const url = new URL(route.request().url());
      if (url.pathname !== '/api/v1/inventory') {
        await route.fallback();
        return;
      }
      selectedWarehouse = url.searchParams.get('warehouseId') ?? '';
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(ok({
          list: [{
            productId: 'e2e-product-1', productTitle: 'E2E 分仓库存商品',
            productSkuId: 'e2e-product-sku-blue', skuCode: 'BLUE-01', skuName: '蓝色',
            stock: 8, projectionStock: 8, inventoryScope: selectedWarehouse ? 'warehouse' : 'global',
            warehouseId: selectedWarehouse || undefined,
            warehouseCode: selectedWarehouse ? 'MAIN' : undefined,
            warehouseName: selectedWarehouse ? 'E2E 华东主仓' : undefined,
            onHandStock: 10, reservedStock: 1, inTransitStock: 3, damagedStock: 2,
            sellableStock: 8, availableStock: 7, warehouseBalanceCount: 1,
            reconciliationStatus: 'matched', warningStock: 5, safetyStock: 2,
            stockStatus: 'normal', alertTypes: [], publicationCount: 0, platformStocks: [],
            skuBindStatus: 'none', platformSyncStatus: 'none', exceptionCount: 0,
          }],
          pagination: { page: 1, pageSize: 20, total: 1, totalPages: 1 },
        })),
      });
    });

    await admin.goto('/inventory/overview');
    await page.getByLabel('仓库范围').click();
    await page.getByText('E2E 华东主仓（MAIN） · 默认').click();
    await page.getByRole('button', { name: /查\s*询/ }).click();
    await expect.poll(() => selectedWarehouse).toBe('e2e-warehouse-main');
    await expect(page.getByText('E2E 华东主仓（MAIN）').first()).toBeVisible();
    await expect(page).toHaveURL(/warehouseId=e2e-warehouse-main/);
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });

  test('shows a warehouse-filter error separately from inventory rows', async ({ admin, page }) => {
    await page.route('**/api/v1/warehouses', async (route) => {
      await route.fulfill({
        status: 503,
        contentType: 'application/json',
        body: JSON.stringify({ code: 50301, message: '仓库服务暂不可用', data: null }),
      });
    });
    admin.consoleGuard.allowError(/Failed to load resource: the server responded with a status of 503/);

    await admin.goto('/inventory/overview');
    const alert = page.getByRole('alert').filter({ hasText: '仓库筛选暂不可用' });
    await expect(alert).toContainText('仓库服务暂不可用');
    await expect(page.getByText('E2E 库存中心商品')).toBeVisible();
    await expectNoRootOverflow(page);
  });
});

test.describe('@smoke inventory submission safety', () => {
  test.beforeEach(async ({ page }) => {
    await page.route('**/api/v1/auth/profile', (route) => route.request().method() === 'GET'
      ? route.fulfill({ json: ok({ ...e2eUser, tenantId: e2eTenant.id }) })
      : route.fallback());
  });

  test('cancels without writing and rechecks a same-size selection before applying', async ({ admin, page }) => {
    let sku = 'blue';
    admin.writeGuard.allow({
      operation: 'threshold-preview', method: 'POST', path: /^\/api\/v1\/inventory\/stock-settings\/batch-preview$/,
      response: () => ok({ matchedCount: 1, page: 1, pageSize: 1, totalPages: 1,
        batchMaxSize: 1, scopeDigest: (sku === 'blue' ? 'a' : 'b').repeat(64),
        sampleSkus: [{ productId: 'e2e-product-1', productSkuId: sku }] }),
    });
    admin.writeGuard.allow({
      operation: 'threshold-write', method: 'POST', path: /^\/api\/v1\/inventory\/stock-settings\/batch-update$/,
      response: ok({ matchedCount: 1, updatedCount: 1 }),
    });
    await admin.goto('/inventory/alerts');
    await page.getByRole('button', { name: '批量设置预警线' }).click();
    const editor = page.getByRole('dialog', { name: '批量设置预警线' });
    // The loading icon can prefix the accessible name while the preview is invalidated.
    const apply = editor.getByRole('button').filter({ hasText: /^应\s*用$/ });
    const confirm = page.getByRole('dialog', { name: '确认仅修改预警线？' });
    await apply.click();
    await confirm.getByRole('button', { name: /取\s*消/ }).click();
    await expect(confirm).toBeHidden();
    await admin.writeGuard.expectRequestCount('threshold-write', 0);
    await apply.click();
    sku = 'red';
    await confirm.getByRole('button', { name: '确认应用' }).click();
    await expect(confirm).toBeHidden();
    await expect(editor).toContainText('影响数量：—');
    await expect(apply).toBeDisabled();
    await admin.writeGuard.expectRequestCount('threshold-write', 0);
    await editor.getByRole('button', { name: '刷新匹配数' }).click();
    await apply.click();
    await confirm.getByRole('button', { name: '确认应用' }).click();
    await expect(editor).toBeHidden();
    await admin.writeGuard.expectRequestCount('threshold-write', 1);
    const previews = admin.writeGuard.calls('threshold-preview');
    const body = admin.writeGuard.calls('threshold-write')[0].postDataJSON;
    expect(body).toEqual({ onlyPublished: false, includeNormal: false, warningStock: 10, safetyStock: 2,
      confirm: true, confirmLarge: false, confirmAll: false, scopeDigest: 'b'.repeat(64) });
    expect(previews.at(-1)?.postDataJSON).toEqual(previews[0].postDataJSON);
    expect(previews[0].postDataJSON).toMatchObject({ page: 1, pageSize: 1 });
    await expectNoRootOverflow(page);
  });

  test('requires explicit large approval and invalidates changed policy or unseen results', async ({ admin, page }) => {
    let limit = 50;
    let digest = 'a'.repeat(64);
    const sampleSkus = [{ productId: 'e2e-item', productSkuId: 'sku-0' }];
    admin.writeGuard.allow({
      operation: 'preview', method: 'POST', path: /^\/api\/v1\/inventory\/stock-settings\/batch-preview$/,
      response: () => ok({ matchedCount: 101, sampleSkus, page: 1, pageSize: 1, totalPages: 101,
        batchMaxSize: limit, scopeDigest: digest }),
    });
    admin.writeGuard.allow({
      operation: 'apply', method: 'POST', path: /^\/api\/v1\/inventory\/stock-settings\/batch-update$/,
      response: ok({ matchedCount: 101, updatedCount: 101 }),
    });
    await admin.goto('/inventory/alerts');
    await page.getByRole('button', { name: '批量设置预警线' }).click();
    const editor = page.getByRole('dialog', { name: '批量设置预警线' });
    const confirm = page.getByRole('dialog', { name: '确认仅修改预警线？' });
    const submit = confirm.getByRole('button', { name: '确认应用' });
    for (const change of ['limit', 'tail', 'stable']) {
      await editor.getByRole('button').filter({ hasText: /^应\s*用$/ }).click();
      await expect(submit).toBeDisabled();
      await confirm.getByRole('checkbox', { name: '超过 ' + limit + ' 个规格，确认批量修改' }).check();
      if (change === 'limit') limit = 80;
      if (change === 'tail') digest = 'b'.repeat(64);
      await submit.click();
      await expect(confirm).toBeHidden();
      if (change !== 'stable') {
        await admin.writeGuard.expectRequestCount('apply', 0);
        await expect(editor).toContainText('影响数量：—');
        await editor.getByRole('button', { name: '刷新匹配数' }).click();
      }
    }
    await expect(editor).toBeHidden();
    await admin.writeGuard.expectRequestCount('apply', 1);
    expect(admin.writeGuard.calls('apply')[0].postDataJSON).toEqual({ onlyPublished: false, includeNormal: false,
      warningStock: 10, safetyStock: 2, confirm: true, confirmAll: false, confirmLarge: true, scopeDigest: digest });
  });

  test('excludes uncertain inventory results from selected retries', async ({ admin, page }) => {
    await page.route('**/api/v1/inventory-sync/tasks**', (route) => route.request().method() === 'GET'
      ? route.fulfill({ json: ok({ list: ['failed', 'uncertain', 'blocked'].map((id) => ({
        id, productId: 'product', platform: 'mock', shopId: 'shop', status: 'failed', targetStock: 3,
        taskType: 'inventory_sync', mode: 'manual', skuCode: id, createdAt: '2026-08-22T01:00:00Z',
        errorMessage: id === 'failed' ? 'confirmed rejection' : id === 'blocked'
          ? 'INVENTORY_SYNC_RESULT_UNKNOWN: not sent, previous result unresolved' : 'INVENTORY_SYNC_RESULT_UNKNOWN: timeout',
      })), pagination: { page: 1, pageSize: 20, total: 3, totalPages: 1 } }) })
      : route.fallback());
    admin.writeGuard.allow({
      operation: 'selected-retry', method: 'POST', path: /^\/api\/v1\/inventory-sync\/batches\/retry-failed-tasks$/,
      response: ok({ id: 'next', batchNo: 'E2E-02' }),
    });
    await admin.goto('/inventory/sync-tasks');
    await expect(page.getByRole('row').filter({ hasText: '结果未知' }).getByRole('checkbox')).toBeDisabled();
    await expect(page.getByRole('row').filter({ hasText: '本次未发送' }).getByRole('checkbox')).toBeDisabled();
    await expectNoRootOverflow(page);
    await expect(page.getByText('confirmed rejection')).toHaveCount(0);
    await expect(page.getByText('INVENTORY_SYNC_RESULT_UNKNOWN: timeout')).toHaveCount(0);
    const rejected = page.getByRole('row').filter({ hasText: '同步失败' }).getByRole('checkbox');
    await expect(rejected).toBeEnabled();
    await rejected.check();
    const retry = page.getByRole('button', { name: /批量重试失败/ });
    const confirm = page.getByRole('dialog', { name: '重试失败任务', exact: true });
    await retry.click();
    await confirm.getByRole('button', { name: /取\s*消/ }).click();
    await expect(confirm).toBeHidden();
    await admin.writeGuard.expectRequestCount('selected-retry', 0);
    await retry.click();
    await confirm.getByRole('button', { name: '确认执行' }).click();
    await expect(confirm).toBeHidden();
    await admin.writeGuard.expectRequestCount('selected-retry', 1);
    expect(admin.writeGuard.calls('selected-retry')[0].postDataJSON).toEqual({ taskIds: ['failed'] });
    await expectNoRootOverflow(page);
  });

  test('links a committed single retry to its task and hides the underlying error', async ({ admin, page }) => {
    const taskId = 'b3fd9217-e5eb-405f-a429-da1bc846b0ec';
    await page.route('**/api/v1/inventory-sync/tasks**', (route) => route.request().method() === 'GET'
      ? route.fulfill({ json: ok({ list: [{ id: taskId, shopId: 'shop', platform: 'mock', status: 'failed',
        productId: 'product', targetStock: 3, taskType: 'inventory_sync', mode: 'manual', skuCode: 'test-row',
        createdAt: '2026-08-22T01:00:00Z', errorMessage: 'private provider failure' }],
      pagination: { page: 1, pageSize: 20, total: 1, totalPages: 1 } }) })
      : route.fallback());
    admin.writeGuard.allow({
      operation: 'retry-one', method: 'POST', path: /^\/api\/v1\/inventory-sync\/tasks\/b3fd9217-e5eb-405f-a429-da1bc846b0ec\/retry$/,
      response: { code: 40001, message: 'inventory task ' + taskId + ' committed, refresh task list', data: null },
    });
    await admin.goto('/inventory/sync-tasks');
    const row = page.getByRole('row').filter({ hasText: 'test-row' });
    await expect(row).toContainText('同步失败');
    await expect(row).not.toContainText('private provider failure');
    await row.getByRole('button', { name: /^重\s*试$/ }).click();
    await page.getByRole('dialog', { name: '重试失败任务', exact: true }).getByRole('button', { name: '确认执行' }).click();
    await expect(page.getByRole('link', { name: '查看任务', exact: true })).toHaveAttribute('href', '/inventory/sync-tasks?id=' + taskId);
    await admin.writeGuard.expectRequestCount('retry-one', 1);
  });

  test('restores the batch list on back navigation without reloading for drawer changes', async ({ admin, page }) => {
    const batches: string[] = [];
    const task = { id: 'original', shopId: 'store', status: 'success', platform: 'mock', targetStock: 4,
      productId: 'product', createdAt: '2026-08-22T01:00:00Z' };
    await page.route('**/api/v1/inventory-sync/tasks**', (route) => {
      if (route.request().method() !== 'GET') return route.fallback();
      const url = new URL(route.request().url());
      if (url.pathname.endsWith('/original')) return route.fulfill({ json: ok(task) });
      const batch = url.searchParams.get('batchId') ?? '';
      batches.push(batch);
      return route.fulfill({ json: ok({ list: [{ ...task, batchNo: batch }],
        pagination: { page: 1, pageSize: 20, total: 1, totalPages: 1 } }) });
    });
    await admin.goto('/inventory/sync-tasks?batchId=batch-a');
    const original = page.getByRole('row').filter({ hasText: 'batch-a' });
    await original.getByText('查看', { exact: true }).click();
    const drawer = page.getByRole('dialog', { name: '库存同步' });
    await expect(drawer).toContainText('original');
    await page.keyboard.press('Escape');
    await expect(drawer).toBeHidden();
    await page.locator('#batchId').fill('batch-b');
    // The loading icon can still prefix the accessible name after the list has rendered.
    await page.getByRole('button').filter({ hasText: /^查\s*询$/ }).click();
    await expect(page.getByRole('row').filter({ hasText: 'batch-b' })).toBeVisible();
    await page.goBack();
    await expect(page.locator('#batchId')).toHaveValue('batch-a');
    await expect(original).toBeVisible();
    expect(batches).toEqual(['batch-a', 'batch-b', 'batch-a']);
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });

  test('loads only matching listing attempts on demand without exposing vendor data', async ({ admin, page }) => {
    const task = { id: 'review', shopId: 'store', productSkuId: 'sku', publicationSkuId: 'listing', productId: 'product',
      status: 'failed', platform: 'mock', createdAt: '2026-08-22T01:00:00Z', targetStock: 4,
      errorMessage: 'INVENTORY_SYNC_RESULT_UNKNOWN: provider accepted, local persistence unconfirmed, private' };
    let historyReads = 0;
    await page.route('**/api/v1/inventory-sync/tasks**', (route) => {
      if (route.request().method() !== 'GET') return route.fallback();
      const url = new URL(route.request().url());
      if (url.pathname.endsWith('/review')) return route.fulfill({ json: ok(task) });
      const history = url.searchParams.get('shopId') === task.shopId && url.searchParams.get('productSkuId') === task.productSkuId;
      if (history) historyReads++;
      if (history && url.searchParams.get('page') === '2') {
        const earlier = { ...task, id: 'earlier', errorMessage: 'INVENTORY_SYNC_RESULT_UNKNOWN: provider response unconfirmed' };
        return route.fulfill({ json: ok({ list: [earlier], pagination: { page: 2, pageSize: 20, total: 21, totalPages: 2 } }) });
      }
      const list = history ? [task, { ...task, id: 'other-listing', publicationSkuId: 'different' }, { ...task, id: 'previous' }] : [task];
      return route.fulfill({ json: ok({ list, pagination: { page: 1, pageSize: 20, total: history ? 21 : list.length, totalPages: history ? 2 : 1 } }) });
    });
    await admin.goto('/inventory/sync-tasks?id=review');
    const drawer = page.getByRole('dialog', { name: '库存同步' });
    await expect(drawer).toContainText('本地提交未确认');
    expect(historyReads).toBe(0);
    await drawer.getByRole('button', { name: '同刊登规格的其他任务' }).click();
    await expect(drawer.getByText('previous', { exact: true })).toBeVisible();
    expect(historyReads).toBe(1);
    await expect(drawer).not.toContainText('other-listing');
    await drawer.getByRole('button', { name: '下一页' }).click();
    await expect(drawer.getByText('earlier', { exact: true })).toBeVisible();
    await expect(drawer.getByText('previous', { exact: true })).toHaveCount(0);
    await expect(drawer).toContainText('结果未知，请先核对外部系统');
    expect(historyReads).toBe(2);
    await expect(drawer).not.toContainText('private');
    await expect(drawer.getByRole('button', { name: /重\s*试/ })).toHaveCount(0);
    await expectNoRootOverflow(page);
  });

  test('cancels an original batch retry and submits only once on repeated confirmation', async ({ admin, page }) => {
    const batch = {
      id: 'original', batchNo: 'E2E-ORIGINAL', shopId: 'shop', platform: 'mock', source: 'manual',
      status: 'failed', totalCount: 1, failedCount: 1, successCount: 0, skippedCount: 0,
      pendingCount: 0, runningCount: 0, createdAt: '2026-08-22T01:00:00Z',
    };
    await page.route('**/api/v1/inventory-sync/batches**', (route) => route.request().method() === 'GET'
      ? route.fulfill({ json: ok({ items: [batch], pagination: { page: 1, pageSize: 20, total: 1, totalPages: 1 } }) })
      : route.fallback());
    admin.writeGuard.allow({
      operation: 'original-retry', method: 'POST', path: /^\/api\/v1\/inventory-sync\/batches\/original\/retry-failed$/,
      response: ok({ ...batch, status: 'running', failedCount: 0, pendingCount: 1 }),
    });
    await admin.goto('/inventory/sync-batches');
    const retry = page.getByRole('row').filter({ hasText: batch.batchNo }).getByRole('button', { name: '重试失败', exact: true });
    const question = page.getByText('对该批次内失败任务发起重试？', { exact: true });
    await retry.click();
    await expect(question).toBeVisible();
    await page.getByRole('button', { name: /^取\s*消$/ }).click();
    await expect(question).toBeHidden();
    await admin.writeGuard.expectRequestCount('original-retry', 0);
    await retry.click();
    await expect(question).toBeVisible();
    const confirm = page.getByRole('button', { name: /^确\s*定$/ });
    await expect(confirm).toBeEnabled();
    await confirm.evaluate((button) => {
      if (!(button instanceof HTMLButtonElement)) throw new Error('Expected a confirmation button');
      button.click();
      button.click();
    });
    await expect(page.getByText('已提交重试', { exact: true })).toBeVisible();
    await admin.writeGuard.expectRequestCount('original-retry', 1);
    expect(admin.writeGuard.calls('original-retry')[0].postDataJSON).toEqual({});
    await expectNoRootOverflow(page);
  });

  test('links partial dispatch to the committed batch without resubmitting', async ({ admin, page }) => {
    const batchID = 'b3fd9217-e5eb-405f-a429-da1bc846b0ed';
    await page.route('**/api/v1/inventory-sync/tasks**', (route) => route.request().method() === 'GET'
      ? route.fulfill({ json: ok({ list: ['blue', 'red'].map((id) => ({
        id, productId: 'product', platform: 'mock', shopId: 'shop', status: 'failed', targetStock: 3,
        taskType: 'inventory_sync', mode: 'manual', skuCode: id, createdAt: '2026-08-22T01:00:00Z',
        errorMessage: 'confirmed ' + id,
      })), pagination: { page: 1, pageSize: 20, total: 2, totalPages: 1 } }) })
      : route.fallback());
    admin.writeGuard.allow({
      operation: 'partial-retry', method: 'POST', path: /^\/api\/v1\/inventory-sync\/batches\/retry-failed-tasks$/,
      status: 400,
      response: { code: 40001, message: 'inventory batch ' + batchID + ' committed, dispatched 1/2, check task results before retry: transport error', data: null },
    });
    admin.consoleGuard.allowError(/Failed to load resource: the server responded with a status of 400/);
    await admin.goto('/inventory/sync-tasks');
    for (const id of ['blue', 'red']) {
      await expect(page.getByText('confirmed ' + id)).toHaveCount(0);
      await page.getByRole('row').filter({ has: page.getByText(id, { exact: true }) }).getByRole('checkbox').check();
    }
    await page.getByRole('button', { name: /批量重试失败/ }).click();
    await page.getByRole('dialog', { name: '批量重试失败任务', exact: true }).getByRole('button', { name: '确认执行' }).click();
    const warning = page.getByText(/批次已提交，已确认调度 1\/2 项/);
    await expect(warning).toBeVisible();
    await expect(warning.getByRole('link', { name: '查看任务' })).toHaveAttribute('href', '/inventory/sync-tasks?batchId=' + batchID);
    await expect(page.getByRole('button', { name: /批量重试失败/ })).toBeDisabled();
    await admin.writeGuard.expectRequestCount('partial-retry', 1);
    expect(admin.writeGuard.calls('partial-retry')[0].postDataJSON).toEqual({ taskIds: ['blue', 'red'] });
  });
});
