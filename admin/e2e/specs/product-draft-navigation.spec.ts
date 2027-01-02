import { test, expect } from '../fixtures/admin.fixture';
import { ProductDraftDetailPage } from '../pages/product-draft-detail.page';
import { E2E_AI_TEXT_BATCH_ID } from '../mocks/ai-product-batches';
import { E2E_PRODUCT_ID } from '../mocks/product.fixture';
import { ok } from '../mocks/envelope';
import { expectActiveTab, expectNoRootOverflow, expectSectionVisible } from '../utils/assertions';

const tabs = [
  ['basic', '基础信息'],
  ['ai', 'AI 文案'],
  ['images', '图片管理'],
  ['skus', '商品规格'],
  ['inventory', '库存'],
  ['readiness', '发布检查'],
  ['publish', '刊登'],
] as const;

test.describe('@product-draft 商品详情导航', () => {
  for (const [key, label] of tabs) {
    test(`opens ${key} tab by deep link`, async ({ page }) => {
      const detail = new ProductDraftDetailPage(page);
      await detail.goto(key);
      await expectActiveTab(page, label);
      await expect(page).toHaveURL(new RegExp(`/product/drafts/${E2E_PRODUCT_ID}.*tab=${key}`));
    });
  }

  test('falls back from invalid tab to basic', async ({ page }) => {
    await page.goto(`/product/drafts/${E2E_PRODUCT_ID}?tab=unknown-tab`);
    await expectActiveTab(page, '基础信息');
  });

  test('keeps the detail overview concise without duplicate module chrome', async ({ page }) => {
    let providerReads = 0;
    page.on('request', (request) => {
      if (new URL(request.url()).pathname === '/api/v1/image/providers') providerReads++;
    });
    const detail = new ProductDraftDetailPage(page);
    await detail.goto('basic');

    await expect(page.getByText('商品运营进度', { exact: true })).toHaveCount(1);
    await expect(page.getByText('当前模块', { exact: true })).toHaveCount(0);
    await expect(page.getByText('状态操作', { exact: true })).toHaveCount(0);
    expect(providerReads).toBe(0);
    await expect(page.getByText('危险操作', { exact: true })).toHaveCount(0);
  });

  test('uses localized controlled selectors in AI text dialogs', async ({ page }) => {
    const detail = new ProductDraftDetailPage(page);
    await detail.goto('ai');

    await page.getByRole('button', { name: '生成标题建议' }).first().click();
    const titleDialog = page.getByRole('dialog', { name: 'AI 标题优化' });
    await expect(titleDialog.getByLabel('语言').locator('..').locator('..')).toContainText('英语');
    const titlePlatform = titleDialog.getByLabel('平台');
    const titlePlatformSelector = titlePlatform.locator('..').locator('..');
    await expect(titlePlatformSelector).toContainText('TikTok Shop');
    await titlePlatformSelector.click();
    await titlePlatform.fill('抖店');
    await titlePlatform.press('Enter');
    await expect(titlePlatformSelector).toContainText('抖店');
    await titleDialog.getByRole('button', { name: 'Close' }).click();

    await page.getByRole('button', { name: '生成描述建议' }).first().click();
    const descriptionDialog = page.getByRole('dialog', { name: 'AI 描述生成' });
    await expect(descriptionDialog.getByText('英语', { exact: true })).toBeVisible();
    await expect(descriptionDialog.getByText('TikTok Shop', { exact: true })).toBeVisible();
    await expect(descriptionDialog.getByText('专业稳健', { exact: true })).toBeVisible();
  });

  test('restores readiness publish-check after refresh', async ({ page }) => {
    await page.goto(`/product/drafts/${E2E_PRODUCT_ID}?tab=readiness&section=publish-check`);
    await expectActiveTab(page, '发布检查');
    await expectSectionVisible(page, 'publish-check');
    await page.reload();
    await expectActiveTab(page, '发布检查');
    await expectSectionVisible(page, 'publish-check');
  });

  test('restores publish config and douyin sku binding deep links after refresh', async ({ page }) => {
    await page.goto(`/product/drafts/${E2E_PRODUCT_ID}?tab=publish&section=publish-config`);
    await expectActiveTab(page, '刊登');
    await expectSectionVisible(page, 'publish-config');
    await page.goto(`/product/drafts/${E2E_PRODUCT_ID}?tab=publish&section=douyin-sku-bindings`);
    await expectActiveTab(page, '刊登');
    await expectSectionVisible(page, 'douyin-sku-bindings');
    await page.reload();
    await expectActiveTab(page, '刊登');
    await expectSectionVisible(page, 'douyin-sku-bindings');
  });

  test('inventory manage binding navigates to publish sku binding section', async ({ page }) => {
    await page.goto(`/product/drafts/${E2E_PRODUCT_ID}?tab=inventory`);
    await expectActiveTab(page, '库存');
    const manage = page.getByRole('button', { name: '管理绑定' }).first();
    if (await manage.isVisible()) {
      await manage.click();
      await expectActiveTab(page, '刊登');
      await expect(page).toHaveURL(/tab=publish/);
      await expect(page).toHaveURL(/section=douyin-sku-bindings/);
    }
  });

  test('publish task tabs keep explicit URL state in both directions', async ({ page }) => {
    await page.goto('/product/publish-tasks?tab=batches');
    await expectActiveTab(page, '刊登批次');

    await page.getByRole('tab', { name: '子任务' }).click();
    await expectActiveTab(page, '子任务');
    await expect(page).toHaveURL(/tab=tasks/);

    await page.getByRole('tab', { name: '刊登批次' }).click();
    await expectActiveTab(page, '刊登批次');
    await expect(page).toHaveURL(/tab=batches/);
  });
});


test('@smoke @product-draft AI warning filter clears selections hidden by the filter', async ({ admin, page }) => {
  await admin.goto(`/product/ai-text-batches/${E2E_AI_TEXT_BATCH_ID}`);
  const row = page.getByRole('row').filter({ hasText: 'E2E AI 优化标题' });
  await row.getByRole('checkbox').check();
  const apply = page.getByRole('button', { name: '批量应用已选结果' });
  await expect(apply).toBeEnabled();
  await page.getByRole('checkbox', { name: '仅看质量提醒' }).check();
  await expect(row).toHaveCount(0);
  await expect(apply).toBeDisabled();
  await page.getByRole('checkbox', { name: '仅看质量提醒' }).uncheck();
  await expect(row.getByRole('checkbox')).not.toBeChecked();
  await admin.writeGuard.expectRequestCount('unexpected', 0);
});

test('@smoke @product-draft dashboard scope and SKU filter survive a direct visit', async ({ admin, page }) => {
  const requested = page.waitForRequest((request) => {
    const url = new URL(request.url());
    return request.method() === 'GET' && url.pathname === '/api/v1/products' && url.searchParams.get('operationStep') === 'sku_review'
      && url.searchParams.get('source') === '1688' && url.searchParams.get('updatedFrom') === '2026-01-01T00:00:00Z';
  });
  await admin.goto('/product/drafts?source=dashboard&operationStep=sku_review&productSource=1688&updatedFrom=2026-01-01T00:00:00Z');
  await requested;
  await expect(page.getByText('待核对规格', { exact: true }).first()).toBeVisible();
  await admin.writeGuard.expectRequestCount('unexpected', 0);
});


test('@smoke @product-draft preserves the AI generation plan across preflight and explicit creation', async ({ admin, page }) => {
  admin.writeGuard.allow({
    operation: 'check-text-plan', method: 'POST', path: /^\/api\/v1\/products\/ai-text\/batches\/check$/,
    response: ok({
      summary: { productCount: 1, itemCount: 1, readyCount: 1, warningCount: 0, blockedCount: 0 },
      items: [{ productId: E2E_PRODUCT_ID, productTitle: 'E2E', operationType: 'title', operationLabel: '标题', status: 'ready', statusLabel: '可生成', issues: [] }],
    }),
  });
  admin.writeGuard.allow({
    operation: 'create-text-plan', method: 'POST', path: /^\/api\/v1\/products\/ai-text\/batches$/,
    response: ok({ id: E2E_AI_TEXT_BATCH_ID }),
  });
  await admin.goto(`/product/ai-text-batch?productIds=${E2E_PRODUCT_ID},${E2E_PRODUCT_ID}`);
  const next = page.getByRole('button', { name: '下一步', exact: true });
  await next.click();
  await next.click();
  await page.getByRole('button', { name: '英语 · 简洁' }).click();
  await page.getByLabel('关键词（逗号分隔）').fill('travel，compact, travel');
  await next.click();
  await admin.writeGuard.expectRequestCount('check-text-plan', 1);
  const checked = admin.writeGuard.calls('check-text-plan')[0].postDataJSON;
  expect(checked).toMatchObject({
    productIds: [E2E_PRODUCT_ID], operationTypes: ['title'],
    options: { language: 'en', tone: 'concise', maxLength: 80, keywords: ['travel', 'compact'] },
  });
  await admin.writeGuard.expectRequestCount('create-text-plan', 0);
  await expectNoRootOverflow(page);
  await page.getByRole('button', { name: '开始生成' }).click();
  await admin.writeGuard.expectRequestCount('create-text-plan', 1);
  expect(admin.writeGuard.calls('create-text-plan')[0].postDataJSON).toEqual(checked);
  await expect(page).toHaveURL(new RegExp(`/product/ai-text-batches/${E2E_AI_TEXT_BATCH_ID}`));
  await admin.writeGuard.expectNoUnexpectedWrites();
});

test('@smoke @product-draft rejects incomplete AI preflight and lets the operator edit the plan', async ({ admin, page }) => {
  admin.writeGuard.allow({
    operation: 'check-incomplete-plan', method: 'POST', path: /^\/api\/v1\/products\/ai-text\/batches\/check$/,
    response: ok({ summary: { productCount: 1, itemCount: 1, readyCount: 1, warningCount: 0, blockedCount: 0 }, items: [] }),
  });
  await admin.goto(`/product/ai-text-batch?productIds=${E2E_PRODUCT_ID}`);
  const next = page.getByRole('button', { name: '下一步', exact: true });
  await next.click();
  await next.click();
  await page.getByLabel('禁用词（逗号分隔）').fill('E2E forbidden');
  await next.click();
  await expect(page.getByText('未取得完整检查结果，请重新检查。')).toBeVisible();
  await expect(page.getByRole('button', { name: '开始生成' })).toBeDisabled();
  await page.getByRole('button', { name: '上一步' }).click();
  await expect(page.getByLabel('禁用词（逗号分隔）')).toHaveValue('E2E forbidden');
  await admin.writeGuard.expectNoUnexpectedWrites();
});
