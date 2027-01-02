import type { Page } from '@playwright/test';
import { test, expect } from '../fixtures/admin.fixture';
import { E2E_TENANT_B_TOKEN, e2eSecondTenant, e2eShop, e2eTenant, mcpFixture, mockTenantReads, mockTenantSwitchReads } from '../mocks/tenants';
import { fail, ok } from '../mocks/envelope';
import { AUTH_SESSION_MODE_KEY, AUTH_TOKEN_KEY } from '../../src/constants/auth';
import { AdminPage } from '../pages/admin.page';
import type { WriteRecord } from '../utils/network-guard';
import { e2eUser } from '../mocks/auth';
import { expectHeaderContentAligned, expectNoRootOverflow } from '../utils/assertions';
import { layoutTokens } from '../../src/constants/layoutTokens';

const INVITE_SESSION_KEY = 'trademind_invitation_pending';
const tenantViewports = [
  { width: 1440, height: 900 },
  { width: 1280, height: 800 },
  { width: 1024, height: 768 },
  { width: 768, height: 900 },
  { width: 375, height: 812 },
];
const generalSettingsPath = '/api/v1/tenant/settings/general';

async function mockGeneralBusinessSettings(page: Page) {
  await mockTenantReads(page, { platformOperator: true });
  const state = {
    snapshot: {
      module: 'general' as const,
      version: 2,
      inherited: false,
      values: { language: 'zh-CN', timezone: 'Asia/Tokyo', currency: 'JPY' },
    },
  };
  await page.route('**/api/v1/auth/profile', (route) => route.fulfill({
    json: ok({ ...e2eUser, tenantId: e2eTenant.id, tenantName: e2eTenant.name, platformOperator: true }),
  }));
  await page.route('**/api/v1/tenant/preferences', (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    return route.fulfill({ json: ok({
      values: { language: 'zh-CN', theme: 'light', dateFormat: 'YYYY-MM-DD' },
      version: 1,
      inherited: false,
    }) });
  });
  await page.route(`**${generalSettingsPath}`, (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    return route.fulfill({ json: ok(state.snapshot) });
  });
  return state;
}

test('@smoke switches an authorized system administrator back to tenant zero', async ({ admin, page }) => {
  await mockTenantReads(page);
  const systemToken = 'e2e-system-context-token';
  await page.route('**/api/v1/auth/profile', (route) => {
    const system = route.request().headers().authorization === `Bearer ${systemToken}`;
    return route.fulfill({ json: ok({ ...e2eUser, tenantId: system ? 0 : e2eTenant.id, tenantName: system ? '系统控制台' : e2eTenant.name, platformOperator: true }) });
  });
  await page.route('**/api/v1/auth/tenants', (route) => route.fulfill({ json: ok({
    currentTenantId: route.request().headers().authorization === `Bearer ${systemToken}` ? 0 : e2eTenant.id,
    items: [{ ...e2eTenant, role: 'admin' }, { id: 0, code: 'system', name: '系统控制台', role: 'admin', status: 'active' }],
  }) }));
  admin.writeGuard.allow({
    operation: 'switch-system-context', method: 'POST', path: /^\/api\/v1\/auth\/tenants\/switch$/,
    response: (record: WriteRecord) => {
      expect(record.postDataJSON).toEqual({ tenantId: 0 });
      return ok({ token: systemToken });
    },
  });
  await admin.goto('/tenant/members');
  await page.getByRole('button', { name: `当前企业 ${e2eTenant.name}`, exact: true }).click();
  await page.getByRole('option', { name: /系统控制台/ }).click();
  await admin.writeGuard.expectRequestCount('switch-system-context', 1);
  await expect(page.getByRole('button', { name: '当前工作空间 系统控制台', exact: true })).toBeVisible();
  await expect(page).toHaveURL(/\/platform\/tenants$/);
  await expect.poll(() => page.evaluate((key) => localStorage.getItem(key), AUTH_TOKEN_KEY)).toBe(systemToken);
});

test('@smoke enters an authorized enterprise from the platform-only workspace', async ({ admin, page }) => {
  await mockTenantReads(page, { platformOperator: true });
  const enterpriseToken = 'e2e-enterprise-switch-token';
  await page.route('**/api/v1/auth/profile', (route) => {
    const business = route.request().headers().authorization === `Bearer ${enterpriseToken}`;
    return route.fulfill({ json: ok({
      ...e2eUser,
      platformOperator: true,
      tenantId: business ? e2eTenant.id : 0,
      tenantName: business ? e2eTenant.name : '系统控制台',
    }) });
  });
  await page.route('**/api/v1/auth/tenants', (route) => route.fulfill({ json: ok({
    currentTenantId: route.request().headers().authorization === `Bearer ${enterpriseToken}` ? e2eTenant.id : 0,
    items: [
      { id: 0, code: 'system', name: '系统控制台', role: 'admin', status: 'active' },
      { ...e2eTenant, role: 'admin' },
    ],
  }) }));
  admin.writeGuard.allow({
    operation: 'enter-enterprise', method: 'POST', path: /^\/api\/v1\/auth\/tenants\/switch$/,
    response: (record: WriteRecord) => {
      expect(record.postDataJSON).toEqual({ tenantId: e2eTenant.id });
      return ok({ token: enterpriseToken });
    },
  });
  await admin.goto('/platform/tenants');
  await expect(page.getByRole('button', { name: '当前工作空间 系统控制台', exact: true })).toBeVisible();
  await page.getByRole('button', { name: '进入企业工作台' }).click();
  await expect(page).toHaveURL(/\/dashboard\/product-operations$/);
  await expect(page.getByRole('button', { name: `当前企业 ${e2eTenant.name}`, exact: true })).toBeVisible();
  await admin.writeGuard.expectRequestCount('enter-enterprise', 1);
  expect(await page.evaluate((key) => localStorage.getItem(key), AUTH_TOKEN_KEY)).toBe(enterpriseToken);
});

test('@smoke blocks ungranted enterprise entry even for a platform operator', async ({ admin, page }) => {
  await mockTenantReads(page, { platformOperator: true });
  await page.route('**/api/v1/auth/profile', (route) => route.fulfill({ json: ok({
    ...e2eUser, platformOperator: true, tenantId: 0, tenantName: '系统控制台',
  }) }));
  await page.route('**/api/v1/auth/tenants', (route) => route.fulfill({ json: ok({
    currentTenantId: 0,
    items: [{ id: 0, code: 'system', name: '系统控制台', role: 'admin', status: 'active' }],
  }) }));
  await admin.goto('/platform/tenants');
  await expect(page.getByText('需企业成员授权')).toBeVisible();
  await expect(page.getByRole('button', { name: '进入企业工作台' })).toHaveCount(0);
  await page.getByRole('button', { name: '当前工作空间 系统控制台', exact: true }).click();
  await expect(page.getByText('尚未加入企业，企业管理员可以邀请你加入。')).toBeVisible();
  await admin.writeGuard.expectNoUnexpectedWrites();
});

async function expectTenantPaginationRight(page: Page, total: number) {
  const pager = page.getByRole('list').filter({ has: page.getByText(`共 ${total} 家企业`, { exact: true }) });
  await expect(pager).toBeVisible();
  // A full-width list can still place all its controls on the left.
  const gap = await pager.evaluate((list) => {
    const container = list.parentElement!;
    const right = container.getBoundingClientRect().right - parseFloat(getComputedStyle(container).paddingRight);
    const controls = Array.from(list.children).filter((item) => !item.textContent?.includes('家企业'))
      .map((item) => item.getBoundingClientRect()).filter((rect) => rect.width > 0);
    return right - Math.max(...controls.map((rect) => rect.right));
  });
  expect(Math.abs(gap), `tenant pagination right gap: ${gap}px`).toBeLessThanOrEqual(1);
  return pager;
}

test('@smoke @responsive empty tenant pagination stays against the card edge on wide screens', async ({ admin, page }) => {
  await page.setViewportSize({ width: 2560, height: 1307 });
  await mockTenantReads(page, { platformOperator: true });
  await page.route('**/api/v1/platform/tenants?**', (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    return route.fulfill({ json: ok({ items: [], total: 0 }) });
  });
  await admin.goto('/platform/tenants');
  await expect(page.getByText('暂无企业', { exact: true })).toBeVisible();
  await expectTenantPaginationRight(page, 0);
  await expectNoRootOverflow(page);
});

test('@responsive tenant totals leave room for the page buttons on mobile', async ({ admin, page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await mockTenantReads(page, { platformOperator: true });
  await page.route('**/api/v1/platform/tenants?**', (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    const items = Array.from({ length: 20 }, (_, i) => ({ ...e2eTenant, id: 101 + i, code: `e2e-tenant-${i}` }));
    return route.fulfill({ json: ok({ items, total: 366 }) });
  });
  await admin.goto('/platform/tenants');
  const pager = await expectTenantPaginationRight(page, 366);
  const previous = await pager.getByTitle('上一页').boundingBox();
  const next = await pager.getByTitle('下一页').boundingBox();
  expect(previous).not.toBeNull();
  expect(next?.y).toBe(previous?.y);
  await expectNoRootOverflow(page);
});

for (const viewport of tenantViewports) {
  for (const entry of [
    { path: '/platform/tenants', title: '租户管理' },
    { path: '/platform/tenants/101', title: e2eTenant.name },
    { path: '/tenant/members', title: '企业成员与邀请' },
    { path: '/tenant/settings', title: '企业信息与设置' },
  ]) {
    test(`@responsive tenant page ${entry.path} at ${viewport.width}`, async ({ admin, page }) => {
      await page.setViewportSize(viewport);
      await mockTenantReads(page, { platformOperator: true });
      await admin.goto(entry.path);
      await expect(page.locator('.tm-page-container').getByText(entry.title, { exact: true }).first()).toBeVisible();
      if (entry.path === '/platform/tenants') await expectTenantPaginationRight(page, 1);
      await expect(page.locator('.ant-spin-spinning')).toHaveCount(0);
      await expectHeaderContentAligned(page);
      await expectNoRootOverflow(page);
    });
  }
}

for (const viewport of [...tenantViewports, { width: 1920, height: 1080 }, { width: 2560, height: 1307 }]) {
  test(`@smoke @responsive enterprise business settings keep readable form spacing at ${viewport.width}`, async ({ admin, page }) => {
    await page.setViewportSize(viewport);
    await mockGeneralBusinessSettings(page);
    await admin.goto('/tenant/business-settings');

    const form = page.locator('.tm-tenant-business-settings__form');
    await expect(form.getByLabel('默认界面语言', { exact: true })).toBeVisible();
    await expect(form.getByText('日元 JPY', { exact: true })).toBeVisible();
    const layout = await page.locator('.tm-tenant-business-settings__layout').evaluate((element) => {
      const content = element.closest('.tm-page-container__content')!;
      const style = getComputedStyle(content);
      const bounds = element.getBoundingClientRect();
      const contentBounds = content.getBoundingClientRect();
      return {
        width: bounds.width,
        availableWidth: content.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight),
        leftDelta: bounds.left - contentBounds.left - parseFloat(style.paddingLeft),
        controls: Array.from(element.querySelectorAll('.ant-select')).map(control => control.getBoundingClientRect().width),
      };
    });
    expect(Math.abs(layout.width - layout.availableWidth), 'settings must fill the shared header and content rail').toBeLessThanOrEqual(2);
    expect(Math.abs(layout.leftDelta), 'settings left edge must align with the page title').toBeLessThanOrEqual(2);
    expect(layout.controls.every(width => width >= 180), 'settings controls must remain readable').toBe(true);
    const headerSpacing = await page.locator('.tm-tenant-business-settings__editor .ant-pro-card-header').evaluate((header) => {
      const bounds = header.getBoundingClientRect();
      const content = header.querySelector('.tm-section-card__head')!.getBoundingClientRect();
      const tag = header.querySelector('.ant-tag')!.getBoundingClientRect();
      const history = header.querySelector('button')!.getBoundingClientRect();
      return {
        topGap: content.top - bounds.top,
        bottomGap: bounds.bottom - content.bottom,
        actionCenterDelta: Math.abs(tag.top + tag.height / 2 - history.top - history.height / 2),
      };
    });
    expect(headerSpacing.topGap, 'card title and actions must have top clearance').toBeGreaterThanOrEqual(layoutTokens.fieldGroupGap);
    expect(headerSpacing.bottomGap, 'history action must clear the card divider').toBeGreaterThanOrEqual(layoutTokens.fieldGroupGap);
    expect(headerSpacing.actionCenterDelta, 'version status and history action must be vertically centered').toBeLessThanOrEqual(1);
    if (viewport.width <= 575) {
      const navigation = page.getByRole('navigation', { name: '企业业务配置', exact: true });
      await expect(navigation).toHaveCSS('overflow-x', 'auto');
      const navigationHeight = await navigation.evaluate(element => element.getBoundingClientRect().height);
      expect(navigationHeight, 'mobile categories must stay in one compact row').toBeLessThanOrEqual(layoutTokens.controlHeight + layoutTokens.labelControlGap);
    }
    // Keep short preferences in one desktop row and stack them as space narrows.
    await expect(form).toHaveCSS('display', 'grid');
    const dimensions = await form.evaluate((element) => {
      const bounds = element.getBoundingClientRect();
      const parent = element.parentElement!;
      const style = getComputedStyle(parent);
      const grid = getComputedStyle(element).gridTemplateColumns;
      return {
        width: bounds.width,
        availableWidth: parent.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight),
        columns: grid.trim().split(/\s+/).filter(Boolean).length,
      };
    });
    expect(dimensions.width, `form width at ${viewport.width}`).toBeGreaterThan(0);
    expect(
      Math.abs(dimensions.width - dimensions.availableWidth),
      `form should fill its card without overflow at ${viewport.width}: ${JSON.stringify(dimensions)}`,
    ).toBeLessThanOrEqual(1);
    expect(dimensions.columns, `form columns at ${viewport.width}`).toBe(viewport.width <= 760 ? 1 : viewport.width >= 1200 ? 3 : 2);

    const actions = form.locator('.tm-action-bar');
    await expect(actions.getByRole('button', { name: /保存企业配置$/ })).toBeVisible();
    await expect(actions.getByRole('button', { name: '放弃更改', exact: true })).toBeVisible();
    const [lastFieldBounds, actionBounds] = await Promise.all([
      form.locator('.ant-form-item').last().boundingBox(),
      actions.boundingBox(),
    ]);
    expect(lastFieldBounds, 'last preference field bounds').not.toBeNull();
    expect(actionBounds, 'business preferences action bounds').not.toBeNull();
    const discardBounds = await actions.getByRole('button', { name: '放弃更改', exact: true }).boundingBox();
    expect(discardBounds).not.toBeNull();
    expect(Math.abs(actionBounds!.x + actionBounds!.width - discardBounds!.x - discardBounds!.width)).toBeLessThanOrEqual(1);
    expect(
      actionBounds!.y - (lastFieldBounds!.y + lastFieldBounds!.height),
      `last field to actions gap at ${viewport.width}`,
    ).toBeGreaterThanOrEqual(0);
    await expectHeaderContentAligned(page);
    await expectNoRootOverflow(page);
    await admin.writeGuard.expectNoUnexpectedWrites();
  });
}

test('@smoke business preferences stop loading after a failed read and allow retry', async ({ admin, page }) => {
  await mockGeneralBusinessSettings(page);
  let unavailable = true;
  await page.route(`**${generalSettingsPath}`, (route) => {
    if (route.request().method() !== 'GET' || !unavailable) return route.fallback();
    return route.fulfill({ status: 200, json: fail('E2E settings unavailable', 503, null) });
  });
  await admin.goto('/tenant/business-settings');
  const error = page.getByRole('alert').filter({ hasText: 'E2E settings unavailable' });
  await expect(error).toBeVisible();
  await expect(page.locator('.ant-spin-spinning')).toHaveCount(0);
  await expect(page.locator('.tm-tenant-business-settings__form')).toHaveCount(0);

  unavailable = false;
  await error.getByRole('button', { name: /^重\s*试$/ }).click();
  await expect(page.getByLabel('默认界面语言', { exact: true })).toBeVisible();
  await expect(error).toHaveCount(0);
  expect(admin.writeGuard.allCalls(), 'retry must only read business settings').toHaveLength(0);
});

test('@smoke business preferences discard local edits and save once on mobile', async ({ admin, page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  const state = await mockGeneralBusinessSettings(page);
  let finishSave!: () => void;
  const savePending = new Promise<void>((resolve) => { finishSave = resolve; });
  admin.writeGuard.allow({
    operation: 'save-business-preferences',
    method: 'PUT',
    path: /^\/api\/v1\/tenant\/settings\/general$/,
    response: async (record: WriteRecord) => {
      expect(record).toMatchObject({ method: 'PUT', path: generalSettingsPath, query: {} });
      expect(record.postDataJSON).toEqual({
        expectedVersion: 2,
        values: { language: 'zh-CN', timezone: 'Asia/Tokyo', currency: 'USD' },
      });
      await savePending;
      state.snapshot = {
        ...state.snapshot,
        version: 3,
        values: { ...state.snapshot.values, currency: 'USD' },
      };
      return ok(state.snapshot);
    },
  });

  try {
    await admin.goto('/tenant/business-settings');
    const form = page.locator('.tm-tenant-business-settings__form');
    const currency = form.getByLabel('报表显示货币', { exact: true });
    const chooseDollars = async () => {
      await currency.press('ArrowDown');
      await page.locator('.ant-select-dropdown:visible').getByText('美元 USD', { exact: true }).click();
      await expect(form.getByTitle('美元 USD', { exact: true })).toBeVisible();
    };
    await expect(form.getByTitle('日元 JPY', { exact: true })).toBeVisible();
    await chooseDollars();
    await Promise.all([
      page.waitForResponse((response) =>
        new URL(response.url()).pathname === generalSettingsPath && response.request().method() === 'GET',
      ),
      form.getByRole('button', { name: '放弃更改', exact: true }).click(),
    ]);
    await expect(form.getByTitle('日元 JPY', { exact: true })).toBeVisible();
    expect(admin.writeGuard.allCalls(), 'discard must not mutate business settings').toHaveLength(0);

    await chooseDollars();
    await form.getByRole('button', { name: /保存企业配置$/ }).dblclick();
    await admin.writeGuard.expectRequestCount('save-business-preferences', 1);
    await expect(currency).toBeDisabled();
    finishSave();
    await expect(currency).toBeEnabled();
    await expect(form.getByTitle('美元 USD', { exact: true })).toBeVisible();
    await expect(page.getByText('版本 3', { exact: true })).toBeVisible();
    await admin.writeGuard.expectRequestCount('save-business-preferences', 1);
    expect(admin.writeGuard.allCalls()).toHaveLength(1);
    await expectNoRootOverflow(page);
  } finally {
    finishSave();
  }
});

test('@smoke switches credentials and refreshes every tab while clearing tenant drafts', async ({ admin, page, context }) => {
  await mockTenantSwitchReads(page);
  let finishSwitch!: () => void;
  const switchPending = new Promise<void>((resolve) => { finishSwitch = resolve; });
  admin.writeGuard.allow({
    operation: 'switch-tenant', method: 'POST', path: /^\/api\/v1\/auth\/tenants\/switch$/,
    response: async () => { await switchPending; return ok({ token: E2E_TENANT_B_TOKEN }); },
  });
  await admin.goto('/tenant/members');
  const siblingPage = await context.newPage();
  const sibling = new AdminPage(siblingPage);
  try {
    await sibling.setup();
    await mockTenantSwitchReads(siblingPage);
    await sibling.goto('/tenant/members');
    await expect(siblingPage.getByRole('button', { name: `当前企业 ${e2eTenant.name}`, exact: true })).toBeVisible();
    await page.evaluate(() => {
      localStorage.setItem('trademind_tenant_cache:products', 'e2e-old-cache');
      localStorage.setItem('publish-batch-wizard:e2e-draft', 'e2e-old-draft');
    });
    await page.getByRole('button', { name: `当前企业 ${e2eTenant.name}`, exact: true }).click();
    await page.getByRole('option', { name: new RegExp(e2eSecondTenant.name) }).click();
    await admin.writeGuard.expectRequestCount('switch-tenant', 1);
    await expect(page.getByRole('status').filter({ hasText: '正在切换企业，正在刷新工作区' })).toBeVisible();
    await expect(siblingPage.getByRole('status').filter({ hasText: '正在切换企业，正在刷新工作区' })).toBeVisible();
    const profileAfterSwitch = page.waitForRequest((request) => request.url().endsWith('/api/v1/auth/profile') && request.headers().authorization === `Bearer ${E2E_TENANT_B_TOKEN}`);
    const siblingProfileAfterSwitch = siblingPage.waitForRequest((request) => request.url().endsWith('/api/v1/auth/profile') && request.headers().authorization === `Bearer ${E2E_TENANT_B_TOKEN}`);
    finishSwitch();
    await Promise.all([profileAfterSwitch, siblingProfileAfterSwitch]);
    for (const tab of [page, siblingPage]) {
      await expect(tab.getByRole('button', { name: `当前企业 ${e2eSecondTenant.name}`, exact: true })).toBeVisible();
      expect(await tab.evaluate((key) => localStorage.getItem(key), AUTH_TOKEN_KEY)).toBe(E2E_TENANT_B_TOKEN);
    }
    expect(admin.writeGuard.calls('switch-tenant')[0]?.postDataJSON).toEqual({ tenantId: e2eSecondTenant.id });
    expect(await page.evaluate(() => [localStorage.getItem('trademind_tenant_cache:products'), localStorage.getItem('publish-batch-wizard:e2e-draft')])).toEqual([null, null]);
    await sibling.writeGuard.expectNoUnexpectedWrites();
    await sibling.consoleGuard.expectNoFatalErrors();
  } finally {
    finishSwitch();
    await siblingPage.close();
  }
});

test('@smoke discards an old tenant response even when switching fails', async ({ admin, page }) => {
  await mockTenantSwitchReads(page);
  let finishMembers!: () => void;
  const membersPending = new Promise<void>((resolve) => { finishMembers = resolve; });
  let memberRequestStarted!: () => void;
  const membersStarted = new Promise<void>((resolve) => { memberRequestStarted = resolve; });
  await page.route('**/api/v1/tenant/members', async (route) => {
    memberRequestStarted();
    await membersPending;
    await route.fulfill({ json: ok({ items: [{ id: 'e2e-stale-member', userId: 'e2e-stale-user', displayName: 'E2E 已过期成员响应', role: 'operator', status: 'active', storePermissions: [] }] }) });
  });
  let finishSwitch!: () => void;
  const switchPending = new Promise<void>((resolve) => { finishSwitch = resolve; });
  admin.writeGuard.allow({
    operation: 'switch-tenant', method: 'POST', path: /^\/api\/v1\/auth\/tenants\/switch$/,
    response: async () => { await switchPending; return fail('E2E 切换失败', 40301); },
  });
  try {
    await admin.goto('/tenant/members');
    await membersStarted;
    await page.getByRole('button', { name: `当前企业 ${e2eTenant.name}`, exact: true }).click();
    await page.getByRole('option', { name: new RegExp(e2eSecondTenant.name) }).click();
    await admin.writeGuard.expectRequestCount('switch-tenant', 1);
    const oldResponse = page.waitForResponse('**/api/v1/tenant/members');
    finishMembers();
    await oldResponse;
    finishSwitch();
    await expect(page.getByText('E2E 切换失败', { exact: true })).toBeVisible();
    await expect(page.getByText('E2E 已过期成员响应', { exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: `当前企业 ${e2eTenant.name}`, exact: true })).toBeVisible();
  } finally {
    finishMembers();
    finishSwitch();
  }
});

test('@smoke retries platform tenant creation with the same idempotency key', async ({ admin, page }) => {
  await mockTenantReads(page, { platformOperator: true });
  const requests: Record<string, unknown>[] = [];
  admin.writeGuard.allow({
    operation: 'create-tenant',
    method: 'POST',
    path: /^\/api\/v1\/platform\/tenants$/,
    response: (record: WriteRecord) => {
      requests.push(record.postDataJSON as Record<string, unknown>);
      return requests.length === 1 ? fail('创建暂时失败', 50301) : ok(e2eTenant);
    },
  });

  await admin.goto('/platform/tenants');
  await expect(page.getByRole('link', { name: 'e2e-acme' })).toBeVisible();
  await page.getByRole('button', { name: /创建企业/ }).first().click();
  const dialog = page.getByRole('dialog', { name: '创建企业' });
  await dialog.getByLabel('企业标识').fill('e2e-retry');
  await dialog.getByLabel('企业名称').fill('E2E 重试企业');
  await dialog.getByLabel('企业管理员邮箱').fill('retry-owner@example.test');
  await dialog.getByRole('button', { name: '创建企业', exact: true }).click();
  await expect.poll(() => requests.length).toBe(1);
  await expect(dialog).toBeVisible();
  const retryButton = dialog.getByRole('button', { name: /创建企业/ });
  await expect(retryButton).toBeEnabled();
  await retryButton.click();
  await expect.poll(() => requests.length).toBe(2);
  expect(requests[1].idempotencyKey).toBe(requests[0].idempotencyKey);
  expect(requests[1]).toMatchObject({ code: 'e2e-retry', name: 'E2E 重试企业', ownerEmail: 'retry-owner@example.test' });
  await expect(dialog).toBeHidden();
});

test('@smoke refuses tenant member reads without user.manage', async ({ admin, page }) => {
  await mockTenantReads(page, { permissions: [] });
  let sensitiveReads = 0;
  for (const path of ['/api/v1/tenant/members', '/api/v1/tenant/invitations', '/api/v1/admin/roles', '/api/v1/shops']) {
    await page.route(`**${path}**`, async (route) => {
      sensitiveReads += 1;
      await route.fulfill({ json: ok({ items: [], list: [], pagination: { page: 1, pageSize: 20, total: 0, totalPages: 1 } }) });
    });
  }
  await admin.goto('/tenant/members');
  await expect(page.getByText('企业成员和邀请管理仅对拥有 user.manage 权限的成员开放。')).toBeVisible();
  expect(sensitiveReads).toBe(0);
});

test('@smoke maps built-in role codes to localized labels in member list and invitation form', async ({ admin, page }) => {
  await mockTenantReads(page);
  await page.route('**/api/v1/admin/roles', (route) => route.fulfill({ json: ok({ list: [
    { code: 'admin', name: 'admin', enabled: true, system: true, memberCount: 1 },
    { code: 'operator', name: 'operator', enabled: true, system: true, memberCount: 1 },
    { code: 'reviewer', name: 'reviewer', enabled: true, system: true, memberCount: 0 },
    { code: 'readonly', name: 'readonly', enabled: true, system: true, memberCount: 0 },
  ] }) }));
  await admin.goto('/tenant/members');
  await expect(page.getByRole('cell', { name: '管理员', exact: true })).toBeVisible();
  await page.getByRole('button', { name: '邀请成员' }).first().click();
  const dialog = page.getByRole('dialog', { name: '邀请成员' });
  // Ant Design's ARIA mirror is zero-width, so assert against the rendered popup.
  const roleSelect = dialog.getByLabel('企业角色');
  await roleSelect.press('ArrowDown');
  await expect(roleSelect).toHaveAttribute('aria-expanded', 'true');
  const roleDropdown = page.locator('.ant-select-dropdown:visible');
  await expect(roleDropdown).toBeVisible();
  for (const label of ['管理员', '运营', '审核', '只读']) {
    await expect(roleDropdown.getByText(label, { exact: true })).toBeVisible();
  }
});

test('@smoke submits per-store permissions and selected invitation expiry', async ({ admin, page }) => {
  await mockTenantReads(page);
  let invitePayload: Record<string, unknown> | undefined;
  admin.writeGuard.allow({
    operation: 'create-invitation',
    method: 'POST',
    path: /^\/api\/v1\/tenant\/invitations$/,
    response: (record: WriteRecord) => {
      invitePayload = record.postDataJSON as Record<string, unknown>;
      return ok({ invitation: { ...e2eTenant, id: 'e2e-invitation-2' }, token: 'e2e-one-time-token' });
    },
  });

  await admin.goto('/tenant/members');
  const inviteButton = page.getByRole('button', { name: /邀请成员/ }).first();
  await expect(inviteButton).toBeEnabled();
  await inviteButton.click();
  const dialog = page.getByRole('dialog', { name: '邀请成员' });
  await dialog.getByLabel('成员邮箱').fill('new-member@example.test');
  const expiry = dialog.getByLabel('邀请有效期');
  await expiry.press('ArrowDown');
  await page.getByText('3 天', { exact: true }).click();
  await expect(dialog.getByTitle('3 天', { exact: true })).toBeVisible();
  await dialog.getByRole('button', { name: '添加店铺权限' }).click();
  const shop = dialog.getByRole('combobox', { name: '店铺授权 1', exact: true });
  await shop.press('ArrowDown');
  await shop.press('Enter');
  const scope = dialog.getByRole('combobox', { name: '店铺权限级别 1', exact: true });
  await scope.press('ArrowDown');
  await page.locator('.ant-select-dropdown:visible').getByText('管理', { exact: true }).click();
  await dialog.getByRole('button', { name: '创建邀请', exact: true }).click();

  await expect.poll(() => invitePayload).toBeDefined();
  expect(invitePayload).toMatchObject({
    email: 'new-member@example.test',
    role: 'operator',
    expiresInHours: 72,
    storePermissions: [{ storeId: e2eShop.id, platform: e2eShop.platform, permissionScope: 'manage' }],
  });
  await expect(page.getByRole('dialog', { name: '邀请已创建' })).toBeVisible();
});

test('@smoke accepts an invitation with the one-time token and clears the session', async ({ admin, page }) => {
  await page.addInitScript(([authKey, authModeKey, inviteKey]) => {
    localStorage.setItem(authKey, 'e2e-session-token');
    localStorage.setItem(authModeKey, 'secure_session');
    sessionStorage.setItem(inviteKey, JSON.stringify({ token: 'e2e-staged-invitation-token', expiresAt: Date.now() + 60 * 60 * 1000 }));
  }, [AUTH_TOKEN_KEY, AUTH_SESSION_MODE_KEY, INVITE_SESSION_KEY]);
  admin.writeGuard.allow({
    operation: 'accept-invitation',
    method: 'POST',
    path: /^\/api\/v1\/tenant\/invitations\/accept$/,
    response: ok({ tenantId: e2eTenant.id }),
  });

  await admin.goto('/tenant/invitations/accept#token=e2e-invitation-token');
  await expect(page).toHaveURL(/\/tenant\/invitations\/accept$/);
  await expect(page.getByLabel('一次性邀请令牌')).toHaveValue('e2e-invitation-token');
  await page.getByRole('button', { name: /接受邀请/ }).click();

  await admin.writeGuard.expectRequestCount('accept-invitation', 1);
  expect(admin.writeGuard.calls('accept-invitation')[0]?.postDataJSON).toEqual({ token: 'e2e-invitation-token' });
  await expect(page.getByText('当前会话已失效，请重新登录后手动切换到受邀企业。')).toBeVisible();
  expect(await page.evaluate(([authKey, authModeKey]) => [
    localStorage.getItem(authKey),
    localStorage.getItem(authModeKey),
  ], [AUTH_TOKEN_KEY, AUTH_SESSION_MODE_KEY])).toEqual([null, null]);
  expect(await page.evaluate((inviteKey) => sessionStorage.getItem(inviteKey), INVITE_SESSION_KEY)).toBeNull();

  await page.getByRole('button', { name: '重新登录' }).click();
  await expect(page).toHaveURL(/\/user\/login$/);
});


for (const viewport of tenantViewports) {
  test(`@smoke MCP credentials stay inside the tenant workspace at ${viewport.width}`, async ({ admin, page }) => {
    await page.setViewportSize(viewport);
    await mockGeneralBusinessSettings(page);
    await page.route('**/api/v1/tenant/mcp', (route) => route.request().method() === 'GET'
      ? route.fulfill({ json: ok(mcpFixture) }) : route.fallback());
    await admin.goto('/tenant/mcp');
    await expect(page.getByText('E2E MCP', { exact: true })).toBeVisible();
    await expectNoRootOverflow(page);
    await page.getByRole('button', { name: '新增授权' }).click();
    const dialog = page.getByRole('dialog', { name: '新增授权' });
    await expect(dialog).toBeVisible();
    await expectNoRootOverflow(page);
    // The opening animation starts before keyboard focus moves off the trigger.
    await expect(dialog.and(page.locator(':focus-within'))).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog')).toHaveCount(0);
    expect(admin.writeGuard.allCalls()).toHaveLength(0);
  });
}

test('@smoke MCP revocation cancels without a write and confirms exactly once', async ({ admin, page }) => {
  await mockGeneralBusinessSettings(page);
  await page.route('**/api/v1/tenant/mcp', (route) => route.request().method() === 'GET'
    ? route.fulfill({ json: ok(mcpFixture) }) : route.fallback());
  admin.writeGuard.allow({ operation: 'mcp-revoke', method: 'POST', path: /^\/api\/v1\/tenant\/mcp\/clients\/client-1\/revoke$/,
    response: (record: WriteRecord) => { expect(record.postDataJSON).toEqual({}); return ok({ revoked: true }); } });
  await admin.goto('/tenant/mcp');
  const revoke = page.getByRole('button', { name: '撤销授权' });
  await revoke.click();
  await page.getByRole('dialog').getByRole('button', { name: /取\s*消/ }).click();
  await admin.writeGuard.expectRequestCount('mcp-revoke', 0);
  await revoke.click();
  await page.getByRole('dialog').getByRole('button', { name: '确认执行' }).click();
  await admin.writeGuard.expectRequestCount('mcp-revoke', 1);
});

test('@smoke MCP unavailable and readonly states do not expose management actions', async ({ admin, page }) => {
  await mockGeneralBusinessSettings(page);
  let unavailable = true;
  await page.route('**/api/v1/tenant/mcp', (route) => route.request().method() === 'GET'
    ? route.fulfill({ json: unavailable ? fail('unavailable') : ok({ ...mcpFixture, clients: [], canManage: false, canCreate: false }) }) : route.fallback());
  await admin.goto('/tenant/mcp');
  await expect(page.getByText('加载失败', { exact: true })).toBeVisible();
  unavailable = false;
  await page.getByRole('button', { name: /刷\s*新/ }).click();
  await expect(page.getByRole('button', { name: '新增授权' })).toBeDisabled();
  await expect(page.getByRole('tab', { name: '服务配置' })).toHaveCount(0);
  await expectNoRootOverflow(page);
  expect(admin.writeGuard.allCalls()).toHaveLength(0);
});


test('@smoke MCP read-only discovery, templates and approval preview', async ({ admin, page }) => {
  await mockGeneralBusinessSettings(page);
  const review = { id: 'approval-1', clientId: 'client-1', status: 'pending', tool: 'update_product_draft',
    createdAt: new Date().toISOString(), payload: { title: 'New draft' } };
  await page.route('**/api/v1/tenant/mcp', route => route.request().method() === 'GET'
    ? route.fulfill({ json: ok({ ...mcpFixture, reviews: [review] }) }) : route.fallback());
  await page.route('**/api/v1/tenant/mcp/reviews/approval-1/preview', route => route.request().method() === 'GET'
    ? route.fulfill({ json: ok({ stale: true, beforeTitle: 'Previous draft', title: 'New draft' }) }) : route.fallback());
  await page.route('**/api/v1/tenant/mcp/diagnostics', route => route.request().method() === 'GET'
    ? route.fulfill({ json: ok({ enabled: true, version: '1.1.0', tools: ['search_products'], jobs: false }) }) : route.fallback());
  await admin.goto('/tenant/mcp');
  await page.getByRole('tab',{name:'接入指南'}).click();
  await expect(page.getByText(/bearer_token_env_var/)).toBeVisible();
  await page.getByRole('button',{name:/检测服务/}).click();
  await expect(page.getByRole('status').filter({hasText:'服务可用'})).toBeVisible();
  await page.getByRole('tab',{name:/操作确认/}).click();
  await page.getByRole('button',{name:'查看详情'}).click();
  const dialog=page.getByRole('dialog');
  await expect(dialog.getByText('Previous draft')).toBeVisible();
  await expect(dialog.getByRole('button',{name:'确认执行'})).toBeDisabled();
  await page.keyboard.press('Escape');
  expect(admin.writeGuard.allCalls()).toHaveLength(0);
});


test('@smoke MCP connection guide switches templates without changing grants', async ({ admin, page }) => {
  await mockGeneralBusinessSettings(page);
  const redirect = `https://example.test/oauth/${'x'.repeat(90)}`;
  const client = { ...mcpFixture.clients[0], name: 'OAuth sample', redirect };
  await page.route('**/api/v1/tenant/mcp', (route) => route.request().method() === 'GET'
    ? route.fulfill({ json: ok({ ...mcpFixture, oauth: true, clients: [client] }) }) : route.fallback());
  await page.addInitScript(() => {
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { writeText: async (text: string) => { document.body.dataset.copiedConfig = text; } },
    });
  });
  await page.setViewportSize({ width: 2048, height: 1046 });
  await admin.goto('/tenant/mcp');
  await page.getByRole('tab', { name: '接入指南' }).click();
  const guide = page.locator('.tm-mcp-guide');
  const settings = guide.getByRole('region', { name: '连接设置' });
  const template = guide.getByRole('region', { name: '配置模板' });
  await expect(template.getByText('config.toml')).toBeVisible();
  const left = await settings.boundingBox();
  const right = await template.boundingBox();
  expect(right!.x).toBeGreaterThan(left!.x + left!.width);
  await guide.getByRole('button', { name: '复制配置' }).click();
  await expect(page.locator('body')).toHaveAttribute('data-copied-config',
    `[mcp_servers.trademind]\nurl = "${new URL('/api/mcp', page.url()).href}"\nbearer_token_env_var = "TRADEMIND_MCP_TOKEN"`);
  await settings.getByText('stdio', { exact: true }).click();
  await expect(template.getByText(/command = "mcp-stdio"/)).toBeVisible();
  await settings.getByRole('combobox', { name: 'AI 工具' }).press('ArrowDown');
  await page.locator('.ant-select-item-option').filter({ hasText: 'Cursor' }).click();
  await expect(template.getByText('.cursor/mcp.json')).toBeVisible();
  // The portaled popup retains its desktop coordinates during its exit animation.
  await expect(page.locator('.ant-select-dropdown:visible')).toHaveCount(0);
  await page.setViewportSize({ width: 375, height: 812 });
  await expectNoRootOverflow(page);
  await settings.getByRole('combobox', { name: '客户端授权' }).press('ArrowDown');
  await page.locator('.ant-select-item-option').filter({ hasText: client.name }).click();
  await expect(guide.getByText(redirect)).toBeVisible();
  await expect(template).toHaveCount(0);
  await expect(settings.getByRole('radio', { name: 'stdio' })).toBeDisabled();
  await expectNoRootOverflow(page);
  expect(admin.writeGuard.allCalls()).toHaveLength(0);
});
