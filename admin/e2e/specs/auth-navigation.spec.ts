import { test, expect } from '../fixtures/admin.fixture';
import { e2eUser, E2E_TOKEN } from '../mocks/auth';
import { fail, ok } from '../mocks/envelope';
import { AUTH_SESSION_MODE_KEY, AUTH_TOKEN_KEY } from '../../src/constants/auth';
import { PERMISSIONS } from '../../src/utils/permission';
import { THEME_MODE_STORAGE_KEY } from '../../src/theme';
import { expectHeaderContentAligned, expectNoRootOverflow } from '../utils/assertions';

const loginUser = {
  id: e2eUser.id,
  username: e2eUser.username,
  email: e2eUser.email,
  displayName: e2eUser.displayName,
};

// playwright.config.ts serves the production preview in CI. Internal inventory
// routes deliberately exist only in the development server.
const isProductionPreview = Boolean(process.env.CI);

test('@smoke disables global key rotation when the profile lacks its grant', async ({ admin, page }) => {
  await page.route('**/api/v1/auth/profile', (route) => route.fulfill({ json: ok({
    ...e2eUser, tenantId: 101, isRoot: true, platformOperator: true, permissions: e2eUser.permissions.filter((permission) => permission !== PERMISSIONS.SECURITY_KEY_ROTATE),
  }) }));
  const keyReads: string[] = [];
  page.on('request', (request) => {
    if (request.url().includes('/api/v1/security/keys/')) keyReads.push(request.url());
  });
  await admin.goto('/settings/security');
  await page.getByRole('tab', { name: '安全管理' }).click();
  await expect(page.getByText('仅全局系统管理员可管理密钥轮换')).toBeVisible();
  await expect(page.getByRole('button', { name: '预检（Dry Run）' })).toBeDisabled();
  await expect(page.getByRole('button', { name: '启动轮换', exact: true })).toBeDisabled();
  expect(keyReads).toEqual([]);
  await admin.writeGuard.expectNoUnexpectedWrites();
});

const securityProfile = { ...e2eUser, tenantId: 101, isRoot: true, platformOperator: true };
const securityOverview = {
  authSessionMode: 'legacy_local_storage', activeSessionCount: 0,
  accessTokenTTLMinutes: 15, refreshTokenTTLDays: 7, secureCookie: false,
  loginMaxAttempts: 5, passwordMinLength: 12, jwtActiveKeyId: '0', appMasterActiveKeyId: 'default',
  productionDebugSurface: false,
};

test('@smoke @contract separates sign-in policy, legacy sessions and security checks', async ({ admin, page }) => {
  const runtimeLimits = {
    auth_access_token_ttl_minutes: { default: 15, active: 15, min: 1, max: 15, restart: true },
    auth_refresh_token_ttl_days: { default: 7, active: 7, min: 1, max: 7, restart: true },
    auth_login_max_attempts: { default: 5, active: 5, min: 2, max: 5, restart: true },
    auth_login_window_minutes: { default: 15, active: 15, min: 15, max: 1440, restart: true },
    auth_account_lock_minutes: { default: 30, active: 30, min: 30, max: 1440, restart: true },
    upload_max_mb: { default: 10, active: 10, min: 1, max: 100, restart: true },
  };
  const override = {
    tenantId: 0, groupKey: 'runtime_limits', itemKey: 'auth_login_max_attempts',
    itemValue: '4', valueType: 'number', isEncrypted: false, remark: '',
  };
  await page.route('**/api/v1/auth/profile', route => route.fulfill({ json: ok(securityProfile) }));
  await page.route('**/api/v1/security/overview', route => route.fulfill({ json: ok(securityOverview) }));
  await page.route('**/api/v1/auth/sessions', route => route.fulfill({ json: ok({ items: [] }) }));
  await page.route('**/api/v1/settings', route => route.request().method() === 'GET'
    ? route.fulfill({ json: ok({ runtimeLimits, items: [] }) }) : route.fallback());
  await page.route('**/api/v1/settings/config-status', route => route.fulfill({ json: ok({ items: [
    { key: 'p4.tenant_context', title: 'Tenant Context', status: 'manual_required' },
    { key: 'storage_public_access', title: '存储服务', status: '已配置' },
  ] }) }));
  admin.writeGuard.allow({
    operation: 'policy', method: 'PUT', path: /^\/api\/v1\/settings$/,
    response: ok({ runtimeLimits, items: [override] }),
  });
  await admin.goto('/settings/security?tab=invalid');
  await expect(page.getByRole('tab', { name: '登录策略' })).toHaveAttribute('aria-selected', 'true');
  const save = page.getByRole('button', { name: '保存登录策略' });
  await expect(save).toBeDisabled();
  await expect(page.locator('#limits_upload_max_mb')).toHaveCount(0);
  await expect(page.getByText('Tenant Context')).toHaveCount(0);
  for (const [width, height] of [[2560, 1307], [1920, 1080], [1440, 900], [1280, 800], [1024, 768], [768, 900], [375, 812]]) {
    await page.setViewportSize({ width, height });
    await expectNoRootOverflow(page);
    await expectHeaderContentAligned(page, '.tm-system-settings__limits > .tm-section-card');
  }
  const attempts = page.getByLabel('连续失败次数上限', { exact: true });
  await attempts.fill('4');
  await page.getByRole('tab', { name: '登录设备' }).click();
  await expect(page.getByText(/当前登录仅保存在此浏览器/)).toBeVisible();
  await expect(page.getByRole('button', { name: '全部登出' })).toHaveCount(0);
  await expect(page.getByText(/0 个活跃会话/)).toHaveCount(0);
  await page.getByRole('tab', { name: '登录策略' }).click();
  await expect(attempts).toHaveValue('4');
  await admin.writeGuard.expectRequestCount('policy', 0);
  await save.click();
  await expect(page.getByText('待重启，当前值 5', { exact: true })).toBeVisible();
  await admin.writeGuard.expectRequestCount('policy', 1);
  expect(admin.writeGuard.calls('policy')[0].postDataJSON).toEqual({ items: [override] });
  await page.getByRole('button', { name: '安全检查' }).click();
  await expect(page.getByRole('tab', { name: '安全检查' })).toHaveAttribute('aria-selected', 'true');
  await expect(page.getByText('待人工验证')).toBeVisible();
  await expect(page.getByText('存储服务', { exact: true })).toHaveCount(0);
  await expectNoRootOverflow(page);
});

test('@smoke handles device lookup errors and confirms revocation for one other device', async ({ admin, page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await page.route('**/api/v1/auth/profile', route => route.fulfill({ json: ok(securityProfile) }));
  await page.route('**/api/v1/security/overview', route => route.fulfill({ json: ok({
    ...securityOverview, authSessionMode: 'secure_session', secureCookie: true, activeSessionCount: 2,
  }) }));
  const current = {
    id: 'current-device', status: 'active', isCurrent: true, deviceSummary: 'Windows', browserSummary: 'Edge',
    createdAt: '2026-01-01T00:00:00Z', lastActivityAt: '2026-01-02T00:00:00Z',
  };
  let failed = true;
  await page.route('**/api/v1/auth/sessions', route => route.fulfill({ json: failed ? fail('read failed') : ok({
    items: [current, { ...current, id: 'second-device', isCurrent: false, deviceSummary: 'MacBook' }],
  }) }));
  admin.writeGuard.allow({ operation: 'revoke', method: 'DELETE', path: /^\/api\/v1\/auth\/sessions\/second-device$/, response: ok({ ok: true }) });
  await admin.goto('/settings/security?tab=devices');
  await expect(page.getByText('会话列表加载失败')).toBeVisible();
  await expect(page.getByText('暂无登录设备记录')).toHaveCount(0);
  failed = false;
  await page.getByRole('tabpanel', { name: '登录设备' }).getByRole('button', { name: '刷新' }).click();
  const revoke = page.getByRole('button', { name: '撤销', exact: true });
  await expect(revoke).toHaveCount(1);
  await expectNoRootOverflow(page);
  await revoke.click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByText('MacBook')).toBeVisible();
  await dialog.getByRole('button', { name: /取\s*消/ }).click();
  await expect(dialog).toBeHidden();
  await admin.writeGuard.expectRequestCount('revoke', 0);
  await revoke.click();
  await dialog.getByRole('button', { name: '撤销此会话' }).click();
  await expect(dialog).toBeHidden();
  await admin.writeGuard.expectRequestCount('revoke', 1);
});

for (const scene of ['login'] as const) {
  test(`@smoke loads profile before opening the admin menus after ${scene}`, async ({ admin, page }) => {
    await page.addInitScript((key) => localStorage.removeItem(key), AUTH_TOKEN_KEY);
    admin.writeGuard.allow({
      operation: scene, method: 'POST', path: new RegExp(`^/api/v1/auth/${scene}$`),
      response: ok({ token: E2E_TOKEN, expiresAt: 4_000_000_000, user: loginUser, sessionMode: 'secure_session' }),
    });
    let release: (() => void) | undefined;
    const pending = new Promise<void>((resolve) => { release = resolve; });
    await page.route('**/api/v1/auth/profile', async (route) => {
      await pending;
      await route.fulfill({ json: ok(e2eUser) });
    });
    await page.goto(`/user/${scene}?redirect=%2Fops%2Fobservability`);
    if (scene === 'login') {
      await page.getByLabel('邮箱 / 手机号').fill('e2e-user@example.test');
      await page.getByLabel('密码', { exact: true }).fill('e2e-login-password');
      await page.getByRole('button', { name: '登录工作台' }).click();
    } else {
      await page.getByLabel('邮箱', { exact: true }).fill('e2e-user@example.test');
      await page.getByPlaceholder('6位验证码').fill('123456');
      await page.getByLabel('密码', { exact: true }).fill('e2e-login-password');
      await page.getByLabel('确认密码').fill('e2e-login-password');
      await page.getByRole('button', { name: /^注\s*册/ }).click();
    }
    try {
      await admin.writeGuard.expectRequestCount(scene, 1);
      await expect(page).toHaveURL(new RegExp(`/user/${scene}`));
    } finally { release?.(); }
    await expect(page).toHaveURL(/\/ops\/observability$/);
    await expect(page.getByText('总体运行状态')).toBeVisible();
    await expect(page.getByRole('menuitem', { name: /设置/ }).first()).toBeVisible();
    await page.getByRole('button', { name: /^当前用户 / }).click();
    await expect(page.getByRole('menuitem', { name: '用户与权限', exact: true }).last()).toBeVisible();
    await admin.writeGuard.expectRequestCount(scene, 1);
  });

  test(`@smoke clears the incomplete session when profile fails after ${scene}`, async ({ admin, page }) => {
    await page.addInitScript((key) => localStorage.removeItem(key), AUTH_TOKEN_KEY);
    admin.writeGuard.allow({
      operation: scene, method: 'POST', path: new RegExp(`^/api/v1/auth/${scene}$`),
      response: ok({ token: E2E_TOKEN, expiresAt: 4_000_000_000, user: loginUser, sessionMode: 'secure_session' }),
    });
    await page.route('**/api/v1/auth/profile', (route) => route.fulfill({ json: fail('权限资料暂时无法加载，请重试', 50301) }));
    await page.goto(`/user/${scene}`);
    if (scene === 'login') {
      await page.getByLabel('邮箱 / 手机号').fill('e2e-user@example.test');
      await page.getByLabel('密码', { exact: true }).fill('e2e-login-password');
      await page.getByRole('button', { name: '登录工作台' }).click();
    } else {
      await page.getByLabel('邮箱', { exact: true }).fill('e2e-user@example.test');
      await page.getByPlaceholder('6位验证码').fill('123456');
      await page.getByLabel('密码', { exact: true }).fill('e2e-login-password');
      await page.getByLabel('确认密码').fill('e2e-login-password');
      await page.getByRole('button', { name: /^注\s*册/ }).click();
    }
    await expect(page.getByText(scene === 'login' ? '登录失败' : '注册失败', { exact: true }).first()).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`/user/${scene}$`));
    expect(await page.evaluate((keys) => keys.map((key) => localStorage.getItem(key)), [AUTH_TOKEN_KEY, AUTH_SESSION_MODE_KEY])).toEqual([null, null]);
    await admin.writeGuard.expectRequestCount(scene, 1);
  });
}

test('@smoke registration policy fails closed on malformed public response', async ({ page, admin }) => {
  await page.addInitScript((key) => localStorage.removeItem(key), AUTH_TOKEN_KEY);
  await page.route('**/api/v1/auth/registration-policy', (route) =>
    route.fulfill({ json: ok({ mode: 'unexpected' }) }));
  await page.goto('/user/register');
  await expect(page.getByText('请联系管理员创建账号，当前不开放自助注册')).toBeVisible();
  await expect(page.getByRole('button', { name: /^注\s*册/ })).toBeDisabled();
  await expect(page.getByRole('button', { name: '获取验证码' })).toBeDisabled();
  await admin.writeGuard.expectRequestCount('unexpected', 0);
});

test('@smoke open registration policy enables email enrollment controls', async ({ page }) => {
  await page.addInitScript((key) => localStorage.removeItem(key), AUTH_TOKEN_KEY);
  await page.route('**/api/v1/auth/registration-policy', (route) =>
    route.fulfill({ json: ok({ mode: 'open' }) }));
  await page.goto('/user/register');
  await expect(page.getByLabel('邮箱', { exact: true })).toBeEnabled();
  await expect(page.getByRole('button', { name: '获取验证码' })).toBeEnabled();
  await expect(page.getByRole('button', { name: /^注\s*册/ })).toBeEnabled();
});

for (const theme of ['light', 'dark'] as const) {
  test(`@smoke prevents public account provisioning in ${theme} mode`, async ({ admin, page }) => {
    await page.addInitScript(([authKey, themeKey, mode]) => {
      localStorage.removeItem(authKey);
      localStorage.setItem(themeKey, mode);
    }, [AUTH_TOKEN_KEY, THEME_MODE_STORAGE_KEY, theme]);
    await page.goto('/user/register');
    await expect(page.getByText('请联系管理员创建账号，当前不开放自助注册')).toBeVisible();
    await expect(page.getByRole('button', { name: '获取验证码' })).toBeDisabled();
    await expect(page.getByRole('button', { name: /^注\s*册/ })).toBeDisabled();
    await expect(page.getByLabel('邮箱', { exact: true })).toBeDisabled();
    expect(await page.evaluate((key) => localStorage.getItem(key), AUTH_TOKEN_KEY)).toBeNull();
    await expectNoRootOverflow(page);
    await page.getByRole('link', { name: '去登录' }).click();
    await expect(page).toHaveURL(/\/user\/login$/);
    await expect(page.getByRole('button', { name: '登录工作台' })).toBeEnabled();
    await admin.writeGuard.expectRequestCount('unexpected', 0);
  });
}

const opsProfiles = [
  { label: 'administrator', role: 'admin', permissions: Object.values(PERMISSIONS), destination: '/ops/workers/monitor' },
  { label: 'operator', role: 'operator', permissions: ['task.retry'], destination: '/ops/workers/monitor' },
  { label: 'readonly', role: 'readonly', permissions: ['alerts.read'], destination: '/ops/task-center/alerts' },
  { label: 'reviewer', role: 'reviewer', permissions: ['operationtask.audit.read'], destination: '/ops/task-center/operation-tasks' },
  { label: 'custom', role: 'r_0123456789abcdef01234567', permissions: ['observability.read'], destination: '/ops/observability' },
  { label: 'inventory-sync viewer', role: 'r_0123456789abcdef01234567', permissions: [PERMISSIONS.INVENTORY_SYNC_READ], destination: isProductionPreview ? null : '/ops/inventory-sync' },
  { label: 'unprivileged admin', role: 'admin', permissions: [], destination: null },
  { label: 'unknown', role: 'unexpected', permissions: ['task.retry'], destination: null },
];

for (const profile of opsProfiles) {
  test(`@smoke opens an authorized operations page for ${profile.label}`, async ({ admin, page }) => {
    let inventoryReads = 0;
    await page.route('**/api/v1/auth/profile', (route) => route.fulfill({ json: ok({ ...e2eUser, role: profile.role, permissions: profile.permissions }) }));
    if (profile.label === 'inventory-sync viewer') {
      await page.route('**/api/v1/inventory-sync/**', (route) => {
        inventoryReads += 1;
        return route.fulfill({ json: ok({ items: [], hasMore: false, limit: 20 }) });
      });
    }
    await admin.goto('/ops');
    if (profile.destination) {
      await expect(page).toHaveURL((url) => url.pathname === profile.destination);
      await expect(page.locator('.tm-page-container')).toBeVisible();
      if (profile.label === 'administrator') {
        await expect(page.getByRole('menuitem', { name: /运维/ }).first()).toBeVisible();
        await expect(page.getByRole('menuitem', { name: '后台任务监控', exact: true }).first()).toBeVisible();
      }
      await page.reload();
      await expect(page).toHaveURL((url) => url.pathname === profile.destination);
      await expect(page.locator('.tm-page-container')).toBeVisible();
      if (profile.label === 'administrator') {
        await expect(page.getByRole('menuitem', { name: /运维/ }).first()).toBeVisible();
        await expect(page.getByRole('menuitem', { name: '后台任务监控', exact: true }).first()).toBeVisible();
      }
    } else {
      await expect(page.getByText('当前账号无权限访问此页面')).toBeVisible();
      await expect(page).toHaveURL(/\/ops$/);
      await expect(page.getByRole('menuitem', { name: /运维/ })).toHaveCount(0);
    }
    if (isProductionPreview && profile.label === 'inventory-sync viewer') {
      await admin.goto('/ops/inventory-sync');
      await expect(page.getByText('404', { exact: true })).toBeVisible();
      await expect(page.getByText('页面不存在', { exact: true })).toBeVisible();
      expect(inventoryReads).toBe(0);
    }
    await expectNoRootOverflow(page);
  });
}

for (const path of ['/ops/workers/monitor', '/ops/task-center/failures', '/ops/observability', '/ops/inventory-sync']) {
  test(`@smoke refuses an unprivileged operations deep link ${path}`, async ({ admin, page }) => {
    let sensitiveReads = 0;
    await page.route('**/api/v1/auth/profile', (route) => route.fulfill({ json: ok({ ...e2eUser, permissions: [] }) }));
    await page.route(/\/api\/v1\/(workers|task-center|observability|inventory-sync)\//, (route) => {
      sensitiveReads += 1;
      return route.fulfill({ json: ok({}) });
    });
    await admin.goto(path);
    if (isProductionPreview && path === '/ops/inventory-sync') {
      await expect(page.getByText('404', { exact: true })).toBeVisible();
      await expect(page.getByText('页面不存在', { exact: true })).toBeVisible();
    } else {
      await expect(page.getByText('当前账号无权限访问此页面')).toBeVisible();
    }
    expect(sensitiveReads).toBe(0);
  });
}

test('@smoke clears an incomplete profile during a deep-link reload', async ({ admin, page }) => {
  await page.route('**/api/v1/auth/profile', (route) => route.fulfill({ json: ok({ ...loginUser, role: 'admin' }) }));
  await admin.goto('/ops/workers/monitor');
  await expect(page).toHaveURL(/\/user\/login/);
  expect(await page.evaluate((key) => localStorage.getItem(key), AUTH_TOKEN_KEY)).toBeNull();
});

for (const theme of ['light', 'dark']) {
  for (const viewport of [
    { width: 1440, height: 900 }, { width: 1280, height: 800 },
    { width: 1024, height: 768 }, { width: 768, height: 900 }, { width: 375, height: 812 },
  ]) {
    test(`@smoke shows the operations refusal at ${viewport.width} in ${theme}`, async ({ admin, page }) => {
      await page.setViewportSize(viewport);
      await page.addInitScript((mode) => localStorage.setItem('trademind_admin_theme_mode', mode), theme);
      await page.route('**/api/v1/auth/profile', (route) => route.fulfill({ json: ok({ ...e2eUser, permissions: [] }) }));
      await admin.goto('/ops');
      await expect(page.getByText('当前账号无权限访问此页面')).toBeVisible();
      await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
      await expectNoRootOverflow(page);
    });
  }
}
