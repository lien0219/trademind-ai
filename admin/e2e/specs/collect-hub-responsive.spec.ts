import type { Page } from '@playwright/test';
import { layoutTokens } from '../../src/constants/layoutTokens';
import { expect, test } from '../fixtures/admin.fixture';
import { ok } from '../mocks/envelope';
import { expectNoRootOverflow } from '../utils/assertions';

const viewports = [
  { width: 1440, height: 900 },
  { width: 1280, height: 800 },
  { width: 1024, height: 768 },
  { width: 768, height: 900 },
  { width: 375, height: 812 },
];

const longToken = 'long-unbroken-value-'.repeat(32);
const longSourceUrl = `https://detail.1688.com/offer/${longToken}.html?trace=${longToken}`;
const longProviderName = `超长采集来源-${longToken}`;
const longProfileDomain = `${longToken}.example.test`;
const collectTaskId = 'e2e-collect-task-long-url';

async function routeLongCollectContent(
  page: Page,
  taskOverride?: {
    status?: string;
    failedTotal?: number;
    resultQuality?: { status: 'complete' | 'partial' | 'unknown'; missingFields?: string[]; warningCount?: number };
  },
) {
  await page.route('**/api/v1/collect/**', async (route) => {
    if (route.request().method() !== 'GET') {
      await route.fallback();
      return;
    }
    const url = new URL(route.request().url());
    const pagination = { page: 1, pageSize: 20, total: 1, totalPages: 1 };

    if (url.pathname === '/api/v1/collect/providers') {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(
          ok([
            {
              source: '1688',
              name: '\u0031\u0036\u0038\u0038\u91c7\u96c6\u5668',
              description: '1688 product collection',
              status: 'available',
              batchSupported: true,
              urlPatterns: ['https://detail.1688.com/offer/*.html'],
              features: ['title', 'mainImages'],
              notes: '',
            },
            {
              source: 'pinduoduo',
              name: '拼多多采集器',
              description: '采集拼多多批发商品详情。',
              status: 'available',
              batchSupported: true,
              urlPatterns: ['https://pifa.pinduoduo.com/goods/detail/?gid=*'],
              features: ['title', 'price', 'mainImages', 'descriptionImages', 'attributes', 'skus'],
              notes: '',
            },
            {
              source: 'custom',
              name: longProviderName,
              description: '自定义采集来源',
              status: 'available',
              batchSupported: false,
              urlPatterns: [longSourceUrl],
              features: ['title', 'price', 'mainImages'],
              notes: '',
            },
            {
              source: 'shein_temu',
              name: '\u0053\u0048\u0045\u0049\u004e/\u0054\u0065\u006d\u0075\u91c7\u96c6\u5668',
              description: 'public parser candidate',
              status: 'planned',
              batchSupported: false,
              urlPatterns: [],
              features: [],
              notes: '',
            },
          ]),
        ),
      });
      return;
    }

    if (url.pathname === '/api/v1/collect/browser-profiles') {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(
          ok({
            list: [
              {
                id: 'e2e-browser-profile-long-content',
                name: longProviderName,
                domain: longProfileDomain,
                profileKey: 'e2e-browser-profile',
                provider: 'custom',
                status: 'active',
                lastCheckStatus: 'login_required',
                createdAt: '2026-08-11T08:00:00Z',
                updatedAt: '2026-08-11T08:00:00Z',
              },
            ],
            pagination,
          }),
        ),
      });
      return;
    }

    if (url.pathname === '/api/v1/collect/tasks') {
      const failedOnly = url.searchParams.get('status') === 'failed';
      const failedTotal = taskOverride?.failedTotal ?? 0;
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(
          ok({
            list: failedOnly && failedTotal === 0
              ? []
              : [
                  {
                    id: collectTaskId,
                    source: '1688',
                    sourceUrl: longSourceUrl,
                    status: failedOnly ? 'failed' : taskOverride?.status ?? 'pending',
                    resultQuality: taskOverride?.resultQuality,
                    resultProductId: taskOverride?.status === 'success' ? 'e2e-product-draft' : undefined,
                    createdAt: '2026-08-11T08:00:00Z',
                    updatedAt: '2026-08-11T08:00:00Z',
                  },
                ],
            pagination: failedOnly ? { ...pagination, total: failedTotal } : pagination,
          }),
        ),
      });
      return;
    }

    if (url.pathname === `/api/v1/collect/tasks/${collectTaskId}/events`) {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(
          ok({
            list: [
              {
                id: 'e2e-collect-task-event-created',
                taskId: collectTaskId,
                eventType: 'task.created',
                fromStatus: null,
                toStatus: 'pending',
                message: 'collect task persisted',
                retryCount: 0,
                maxRetries: 3,
                createdAt: '2026-08-11T08:00:00Z',
              },
            ],
            pagination,
          }),
        ),
      });
      return;
    }

    if (url.pathname === `/api/v1/collect/tasks/${collectTaskId}`) {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(
          ok({
            id: collectTaskId,
            source: '1688',
            sourceUrl: longSourceUrl,
            status: 'pending',
            retryCount: 0,
            maxRetries: 3,
            createdAt: '2026-08-11T08:00:00Z',
            updatedAt: '2026-08-11T08:00:00Z',
          }),
        ),
      });
      return;
    }

    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(ok({ list: [], pagination: { ...pagination, total: 0 } })),
    });
  });
}

test.describe('@smoke @collect-hub-responsive 采集中心长文本', () => {
  for (const viewport of viewports) {
    test(`keeps long dynamic content contained at ${viewport.width}x${viewport.height}`, async ({
      admin,
      page,
    }) => {
      await page.setViewportSize(viewport);
      await routeLongCollectContent(page, { failedTotal: 3 });
      await admin.goto('/collect/hub');

      const recentUrl = page.locator('.tm-collect-hub-task-list__url');
      await expect(recentUrl).toHaveText(longSourceUrl);
      const recentTasks = page.locator('.tm-section-card').filter({
        has: page.getByText('最近采集任务', { exact: true }),
      });
      const failedTasks = recentTasks.getByRole('link', { name: '失败任务 · 3', exact: true });
      await expect(failedTasks).toBeVisible();
      await expect(failedTasks).toHaveAttribute('href', '/collect/tasks?status=failed');
      await expect(page.getByText('失败恢复', { exact: true })).toHaveCount(0);
      await expect(page.getByText(longProfileDomain, { exact: true })).toBeVisible();
      const sourceCard = page.locator('.tm-section-card').filter({
        has: page.getByText('采集来源', { exact: true }),
      });
      const browserProfilesCard = page.locator('.tm-section-card').filter({
        has: page.getByText('\u6d4f\u89c8\u5668\u767b\u5f55\u72b6\u6001', { exact: true }),
      });
      await expect(sourceCard.locator(':scope > .ant-pro-card-body')).toHaveCSS(
        'padding',
        `${layoutTokens.cardPadding}px`,
      );
      await expect(browserProfilesCard.locator(':scope > .ant-pro-card-body')).toHaveCSS(
        'padding',
        `${layoutTokens.cardPaddingCompact}px`,
      );
      await expectNoRootOverflow(page);
      await admin.writeGuard.expectRequestCount('unexpected', 0);
    });
  }
});

test('@smoke @collect-hub-failure-entry opens the failed filter only when there are failed tasks', async ({ admin, page }) => {
  await page.setViewportSize({ width: 2048, height: 1046 });
  await page.addInitScript(() => localStorage.setItem('trademind_admin_language', 'en-US'));
  await routeLongCollectContent(page);
  await admin.goto('/collect/hub');

  const recentTitle = page.getByText('Recent collection tasks', { exact: true });
  const recentTasks = page.locator('.tm-section-card').filter({ has: recentTitle });
  await expect(recentTasks.locator('.tm-collect-hub-task-list__url')).toHaveText(longSourceUrl);
  await expect(recentTasks.getByRole('link', { name: /Failed tasks/ })).toHaveCount(0);
  await expect(page.getByText('Failure recovery', { exact: true })).toHaveCount(0);

  await routeLongCollectContent(page, { failedTotal: 3 });
  await page.reload();
  const failedTasks = recentTasks.getByRole('link', { name: 'Failed tasks · 3', exact: true });
  await expect(failedTasks).toBeVisible();
  const [titleBox, actionBox] = await Promise.all([recentTitle.boundingBox(), failedTasks.boundingBox()]);
  if (!titleBox || !actionBox) throw new Error('Expected a visible recent tasks header and failed tasks link');
  const rowOffset = Math.abs((titleBox.y + titleBox.height / 2) - (actionBox.y + actionBox.height / 2));
  expect(rowOffset).toBeLessThanOrEqual(2);
  await expectNoRootOverflow(page);
  await Promise.all([
    page.waitForRequest((request) => {
      const url = new URL(request.url());
      return request.method() === 'GET' && url.pathname === '/api/v1/collect/tasks' && url.searchParams.get('status') === 'failed';
    }),
    failedTasks.press('Enter'),
  ]);
  await expect(page).toHaveURL(/\/collect\/tasks\?status=failed$/);
  await admin.writeGuard.expectRequestCount('unexpected', 0);
});

test('@smoke @collect-hub-capability-copy hides lifecycle labels and localizes field chips', async ({ admin, page }) => {
  await routeLongCollectContent(page);
  await page.addInitScript(() => localStorage.setItem('trademind_admin_language', 'en-US'));
  await admin.goto('/collect/hub');

  const cards = page.locator('.tm-collect-source-card');
  await expect(cards.filter({ hasText: '1688' })).toHaveCount(1);
  await expect(cards.filter({ hasText: '\u62fc\u591a\u591a\u91c7\u96c6\u5668' })).toHaveCount(1);
  await expect(page.getByText('\u0053\u0048\u0045\u0049\u004e/\u0054\u0065\u006d\u0075\u91c7\u96c6\u5668', { exact: true })).toHaveCount(0);

  const wholesaleCard = cards.filter({ hasText: '\u62fc\u591a\u591a\u91c7\u96c6\u5668' });
  await expect(wholesaleCard.getByText('Collected fields')).toBeVisible();
  await expect(wholesaleCard.getByText('Title', { exact: true })).toBeVisible();
  await expect(wholesaleCard.getByText('Price', { exact: true })).toBeVisible();
  await expect(wholesaleCard.getByText('Main images', { exact: true })).toBeVisible();
  await expect(cards.getByText(/\b(implemented|testing|planned|beta)\b/i)).toHaveCount(0);
  await expectNoRootOverflow(page);
  await admin.writeGuard.expectRequestCount('unexpected', 0);
});

test.describe('@smoke @collect-catalog-offline', () => {
  for (const viewport of viewports) {
    test(`keeps offline sources read-only at ${viewport.width}x${viewport.height}`, async ({ admin, page }) => {
      await page.setViewportSize(viewport);
      await routeLongCollectContent(page, { status: 'success' });
      await page.route('**/api/v1/collect/providers', (route) => route.request().method() !== 'GET' ? route.fallback() : route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(ok([{
          catalogOrigin: 'fallback', source: '1688', name: '1688', description: '',
          status: 'disabled', batchSupported: false, urlPatterns: [], features: [], notes: '',
        }])),
      }));
      await admin.goto('/collect/hub');
      await expect(page.getByText('采集来源加载失败', { exact: true })).toBeVisible();
      await expect(page.locator('.tm-collect-source-card')).toHaveCount(0);
      await expectNoRootOverflow(page);

      await admin.goto('/collect/tasks?source=1688');
      await expect(page.getByText('采集来源加载失败', { exact: true })).toBeVisible();
      const singleForm = page.locator('.tm-collect-task-form');
      await expect(singleForm.getByRole('button', { name: /^提\s*交$/ })).toBeDisabled();
      await expect(page.getByText('执行成功', { exact: true })).toBeVisible();
      await expectNoRootOverflow(page);

      await admin.goto('/collect/batches?source=1688');
      await expect(page.getByText('采集来源加载失败', { exact: true })).toBeVisible();
      await expect(page.getByRole('button', { name: '提交批量采集', exact: true })).toBeDisabled();
      await expectNoRootOverflow(page);
      await admin.writeGuard.expectRequestCount('unexpected', 0);
    });
  }
});

test('@smoke @collect-result-quality separates task completion from field quality', async ({ admin, page }) => {
  await routeLongCollectContent(page, {
    status: 'success',
    resultQuality: { status: 'partial', missingFields: ['price', 'skus'], warningCount: 2 },
  });
  await page.addInitScript(() => localStorage.setItem('trademind_admin_language', 'en-US'));
  await admin.goto('/collect/tasks?source=1688');

  await expect(page.getByText('Execution succeeded', { exact: true })).toBeVisible();
  const qualityTag = page.getByText('Fields to review', { exact: true });
  await expect(qualityTag).toBeVisible();
  await qualityTag.hover();
  await expect(page.getByRole('tooltip')).toContainText('Missing fields: Price, Variants');
  await expect(page.getByRole('tooltip')).toContainText('Quality warnings: 2');
  await expectNoRootOverflow(page);
  await admin.writeGuard.expectRequestCount('unexpected', 0);
});

test.describe('@smoke @collect-pinduoduo-url-boundary', () => {
  for (const viewport of viewports) {
    test(`prevents unsupported consumer URLs from creating collection tasks at ${viewport.width}x${viewport.height}`, async ({ admin, page }) => {
      await page.setViewportSize(viewport);
      await routeLongCollectContent(page);
      admin.writeGuard.allow({
        operation: 'pinduoduo-login-check',
        method: 'POST',
        path: /^\/api\/collector\/providers\/pinduoduo\/check-login$/,
        response: ok({
          provider: 'pinduoduo',
          status: 'ok',
          loggedIn: true,
          needVerification: false,
          message: 'signed in',
          lastCheckedAt: '2026-11-29T00:00:00Z',
        }),
      });
      await admin.goto('/collect/hub');

      const providerCard = page.locator('.tm-collect-source-card').filter({ hasText: '拼多多采集器' });
      await providerCard.getByRole('button', { name: '开始采集' }).click();
      const modal = page.getByRole('dialog', { name: '拼多多采集' });
      const modalUrl = modal.getByLabel('商品链接');
      await expect(modal.getByRole('switch', { name: "使用已登录的采集浏览器（可选）" })).not.toBeChecked();
      await modalUrl.fill('https://mobile.yangkeduo.com/goods.html?goods_id=123');
      await expect(modal.getByRole('button', { name: '开始采集' })).toBeDisabled();
      await expect(modal.getByText(/当前版本暂不支持该页面/)).toBeVisible();
      await expectNoRootOverflow(page);
      await modalUrl.fill('https://pifa.pinduoduo.com/goods/detail/?gid=123');
      await expect(modal.getByRole('button', { name: '开始采集' })).toBeEnabled();

      await admin.goto('/collect/tasks?source=1688');
      const offerTaskUrl = page.locator('#url');
      await expect(page.getByRole('switch', { name: "使用已登录的采集浏览器（可选）" })).not.toBeChecked();
      await expect(offerTaskUrl).toBeVisible();
      await offerTaskUrl.fill('https://detail.1688.com/offer/not-an-id.html');
      await expect(page.locator('button[type="submit"]')).toBeDisabled();
      await offerTaskUrl.fill('https://detail.1688.com/offer/1048021652334.html');
      await expect(page.locator('button[type="submit"]')).toBeEnabled();

      await admin.goto('/collect/tasks?source=pinduoduo');
      const taskUrl = page.locator('#url');
      await expect(page.getByRole('switch', { name: "使用已登录的采集浏览器（可选）" })).not.toBeChecked();
      await expect(taskUrl).toHaveAttribute('placeholder', /pifa\.pinduoduo\.com\/goods\/detail/);
      await taskUrl.fill('https://mobile.yangkeduo.com/goods.html?goods_id=123');
      await expect(page.locator('button[type="submit"]')).toBeDisabled();
      await taskUrl.fill('https://pifa.pinduoduo.com/goods/detail/?gid=123');
      await expect(page.locator('button[type="submit"]')).toBeEnabled();
      await expectNoRootOverflow(page);
      await admin.goto('/collect/batches?source=pinduoduo');
      await expect(page.getByRole('switch', { name: "使用已登录的采集浏览器（可选）" })).not.toBeChecked();
      const batchPayloads: unknown[] = [];
      admin.writeGuard.allow({
        operation: 'create-pinduoduo-batch',
        method: 'POST',
        path: /^\/api\/v1\/collect\/batches$/,
        response: async (record) => {
          batchPayloads.push(record.postDataJSON);
          return ok({ batch: { id: 'e2e-pinduoduo-batch' }, taskCount: 1 });
        },
      });
      const batchUrls = page.locator('textarea').first();
      await batchUrls.fill('https://pifa.pinduoduo.com/goods/detail/?gid=123');
      await page.locator('button[type="submit"]').click();
      await admin.writeGuard.expectRequestCount('create-pinduoduo-batch', 1);
      expect(batchPayloads[0]).toMatchObject({
        source: 'pinduoduo',
        urls: ['https://pifa.pinduoduo.com/goods/detail/?gid=123'],
        useBrowserProfile: false,
      });

      await page.getByRole('switch', { name: "使用已登录的采集浏览器（可选）" }).check();
      await batchUrls.fill('https://pifa.pinduoduo.com/goods/detail/?gid=123');
      await page.locator('button[type="submit"]').click();
      await admin.writeGuard.expectRequestCount('create-pinduoduo-batch', 2);
      await admin.writeGuard.expectRequestCount('pinduoduo-login-check', 1);
      expect(batchPayloads[1]).toMatchObject({
        source: 'pinduoduo',
        urls: ['https://pifa.pinduoduo.com/goods/detail/?gid=123'],
        useBrowserProfile: true,
      });
      await admin.writeGuard.expectRequestCount('unexpected', 0);
    });
  }
});
test.describe('@smoke @collect-drawer-responsive 采集任务抽屉', () => {
  for (const viewport of viewports) {
    test(`uses the responsive project width at ${viewport.width}x${viewport.height}`, async ({
      admin,
      page,
    }) => {
      await page.setViewportSize(viewport);
      await routeLongCollectContent(page);
      await admin.goto(`/collect/tasks?drawer=events&id=${collectTaskId}`);

      const drawer = page.getByRole('dialog', { name: /任务事件/ });
      await expect(drawer).toBeVisible();
      const box = await drawer.boundingBox();
      const expectedWidth = viewport.width <= 768 ? viewport.width - 24 : viewport.width / 2;

      expect(box, 'task event drawer bounding box').not.toBeNull();
      expect(
        Math.abs((box?.width ?? 0) - expectedWidth),
        `drawer width at ${viewport.width}x${viewport.height}`,
      ).toBeLessThanOrEqual(1);
      await expectNoRootOverflow(page);
      await admin.writeGuard.expectRequestCount('unexpected', 0);
    });
  }
});


test('@smoke @collect-result-quality restores quality filters and links to the affected draft', async ({ admin, page }) => {
  await routeLongCollectContent(page, { status: 'success', resultQuality: { status: 'partial', missingFields: ['skus'] } });
  const requested = page.waitForRequest((request) => {
    const url = new URL(request.url());
    return request.method() === 'GET' && url.pathname === '/api/v1/collect/tasks' &&
      url.searchParams.get('quality') === 'partial' && url.searchParams.get('missingField') === 'skus' &&
      url.searchParams.get('batchId') === 'e2e-batch-a';
  });
  await admin.goto('/collect/tasks?batchId=e2e-batch-a&quality=partial&missingField=skus');
  await requested;
  await expect(page.getByRole('link', { name: '检查采集结果' })).toHaveAttribute('href', /tab=basic&section=collect-review/);
  await expectNoRootOverflow(page);
  await admin.writeGuard.expectRequestCount('unexpected', 0);
});
