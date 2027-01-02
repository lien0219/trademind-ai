import { describe, expect, it } from 'vitest';
import { canAccessPath, filterMenuByPermission } from '../menuAccess';
import { setLanguage } from '@/i18n';
import routes from '../../../config/routes';

const opsMenu = [{
  path: '/ops',
  name: '运维',
  component: 'OpsGroupLayout',
  children: [
    { path: '/ops/workers/monitor', name: '后台任务监控' },
    { path: '/ops/observability', name: '可观测性中心' },
  ],
}];

describe('permission filtered menus', () => {
  it('exposes dashboard and operations as separate top-level pages to tenant product viewers', () => {
    const role = 'r_0123456789abcdef01234567';
    expect(routes.find(({ path }) => path === '/overview')).toMatchObject({ name: '仪表盘', component: './Dashboard/Overview' });
    expect(routes.find(({ path }) => path === '/dashboard/product-operations')).toMatchObject({
      name: '运营总览', component: './Dashboard/ProductOperations',
    });
    expect(routes.find(({ path }) => path === '/dashboard')).toMatchObject({
      hideInMenu: true, redirect: '/dashboard/product-operations', keepQuery: true,
    });
    for (const path of ['/overview', '/dashboard/product-operations']) {
      expect(canAccessPath(path, role, ['product.view'], false, 1)).toBe(true);
      expect(canAccessPath(path, role, ['order_profit.view'], false, 1)).toBe(false);
      expect(canAccessPath(path, role, ['product.view'], true, 0)).toBe(false);
    }
  });

  it('requires original cash permissions and keeps tenant zero and limited purchases out', () => {
    const path = '/finance/cash-flow';
    const role = 'r_0123456789abcdef01234567';
    const grants = ['settlement.view', 'settlement.receivable_view'];
    expect(canAccessPath(path, role, grants, false, 1)).toBe(true);
    expect(canAccessPath(path, role, grants, false, 0)).toBe(false);
    expect(canAccessPath(path, role, ['procurement.view', 'procurement.payable_view'], false, 1)).toBe(false);
    for (const grant of grants) expect(canAccessPath(path, role, [grant], false, 1)).toBe(false);
  });

  it('keeps receivable access separate from settlement imports, payables and tenant zero', () => {
    const path = '/finance/receivables';
    const role = 'r_0123456789abcdef01234567';
    const grants = ['settlement.view', 'settlement.receivable_view'];
    expect(canAccessPath(path, role, grants)).toBe(true);
    expect(canAccessPath(path, role, grants, true, 0)).toBe(false);
    for (const grant of grants) expect(canAccessPath(path, role, [grant])).toBe(false);
    expect(canAccessPath(path, role, ['settlement.view', 'settlement.import', 'procurement.payable_view'])).toBe(false);
  });

  it('requires both procurement and payable access, without granting unrelated finance views', () => {
    const path = '/finance/payables';
    const role = 'r_0123456789abcdef01234567';
    const grants = ['procurement.payable_view', 'procurement.view'];
    expect(canAccessPath('/finance', role, grants)).toBe(true);
    expect(canAccessPath(path, role, grants)).toBe(true);
    expect(canAccessPath(path, role, grants, true, 0)).toBe(false);
    expect(canAccessPath('/finance/order-profits', role, grants)).toBe(false);
    for (const grant of grants) expect(canAccessPath(path, role, [grant])).toBe(false);
  });

  it('translates hidden detail breadcrumbs while preserving their route metadata', () => {
    const detail = { path: '/customer/conversations/:id', name: 'AI 客服工作台', hideInMenu: true };
    try {
      setLanguage('en-US');
      expect(filterMenuByPermission([detail], 'admin', [])).toEqual([
        { ...detail, name: 'AI Support Workbench' },
      ]);
      expect(detail.name).toBe('AI 客服工作台');
    } finally {
      setLanguage('zh-CN');
    }
  });

  it('keeps custom role links that its profile explicitly grants', () => {
    const role = 'r_0123456789abcdef01234567';
    expect(canAccessPath('/ops/observability', role, ['observability.read'])).toBe(true);
    expect(filterMenuByPermission(opsMenu, role, ['observability.read'])).toEqual([{
      ...opsMenu[0],
      children: [{ path: '/ops/observability', name: '可观测性中心' }],
    }]);
  });

  it('removes a group when every visible child is forbidden', () => {
    expect(filterMenuByPermission(opsMenu, 'admin', [])).toEqual([]);
  });

  it('does not expose protected children for an unknown role with forged grants', () => {
    expect(filterMenuByPermission(opsMenu, 'unknown', ['task.retry', 'observability.read'])).toEqual([]);
  });

  it('does not retain an empty navigation group because it has an unnamed index redirect', () => {
    const menus = [{
      path: '/shops', name: '店铺', component: 'ShopsGroupLayout',
      children: [
        { path: '/shops', redirect: '/shops/manage' },
        { path: '/shops/manage', name: '店铺管理' },
        { path: '/shops/manage/:id', name: '店铺详情', hideInMenu: true },
      ],
    }];
    expect(filterMenuByPermission(menus, 'readonly', [])).toEqual([]);
  });

  it('requires explicit inventory-sync permissions for hidden operations routes', () => {
    const role = 'r_0123456789abcdef01234567';
    expect(canAccessPath('/ops/inventory-sync/runs/run-1', role, [])).toBe(false);
    expect(canAccessPath('/ops/inventory-sync/runs/run-1', role, ['inventory_sync.read'])).toBe(true);
    expect(canAccessPath('/ops/inventory-sync/calibration', role, ['inventory_sync.read'])).toBe(false);
    expect(canAccessPath('/ops/inventory-sync/calibration', role, ['sku_binding.read'])).toBe(true);
  });
});

describe('tenant workbench navigation', () => {
  const enterprise = [{
    path: '/tenant',
    name: '企业工作台',
    children: [
      { path: '/tenant/settings', name: '企业信息与设置' },
      { path: '/tenant/members', name: '企业成员与邀请' },
    ],
  }];

  it('lets an operator view enterprise details without showing member management', () => {
    expect(canAccessPath('/tenant/settings', 'operator', ['product.view'])).toBe(true);
    expect(canAccessPath('/tenant/members', 'operator', ['product.view'])).toBe(false);
    expect(filterMenuByPermission(enterprise, 'operator', ['product.view'])).toEqual([{
      ...enterprise[0],
      children: [enterprise[0].children[0]],
    }]);
  });

  it('allows member management only when the effective role grants user.manage', () => {
    expect(canAccessPath('/tenant/members', 'admin', ['user.manage'])).toBe(true);
    expect(canAccessPath('/tenant/members', 'r_0123456789abcdef01234567', ['user.manage'])).toBe(true);
  });
});

describe('settings menu', () => {
  const children = routes.find((route) => route.path === '/settings')!.routes!
    .map(({ path, name }) => ({ path, name }));
  const menu = [{ name: '设置', path: '/settings', children }];

  it('groups the real settings leaves once without inventing a route for a section', () => {
    const sections = filterMenuByPermission(menu, 'admin', [], true, 101, true)[0].children!;
    expect(sections.map((section) => section.name)).toEqual([
      '配置状态中心', '系统与安全', '邮件与告警', 'AI 与采集', '业务规则', '平台与集成',
    ]);
    const paths = sections.flatMap((section) => section.children ?? [section]).map((item) => item.path);
    expect(paths.sort()).toEqual(children.map((item) => item.path).sort());
    expect(sections.slice(1).every((section) => !section.path && section.children!.length > 1)).toBe(true);
  });

  it('keeps single authorized destinations direct and omits empty sections', () => {
    const tenant = filterMenuByPermission(menu, 'admin', ['user.manage'], false, 101);
    expect(tenant[0].children?.map((item) => item.path)).toEqual(['/settings/users']);
    const platform = filterMenuByPermission(menu, 'admin', ['settings.manage'], true, 0);
    expect(platform[0].children?.map((item) => item.path)).toEqual(['/settings/config-status', '/settings/system']);
    expect(filterMenuByPermission(menu, 'readonly', ['product.view'], false, 101)).toEqual([]);
  });

  it('translates the groups without changing their keys', () => {
    try {
      setLanguage('en-US');
      const sections = filterMenuByPermission(menu, 'admin', [], true, 101, true)[0].children!;
      expect(sections.find((item) => item.key === 'settings-notifications')?.name).toBe('Email & alerts');
    } finally {
      setLanguage('zh-CN');
    }
  });
});

describe('platform scoped navigation', () => {
  it('blocks tenant reader and tenant admin from global runtime/settings', () => {
    expect(canAccessPath('/ops/platform-runtime', 'readonly', ['store.view'], false, 2)).toBe(false);
    expect(canAccessPath('/ops/platform-runtime', 'admin', ['store.view'], true, 2)).toBe(false);
    expect(canAccessPath('/settings/system', 'admin', ['settings.manage'], false, 2)).toBe(false);
    expect(canAccessPath('/settings/users', 'admin', ['user.manage'], false, 2)).toBe(true);
    expect(canAccessPath('/orders/list', 'readonly', ['order.view'], false, 2)).toBe(true);
    expect(canAccessPath('/ops/platform-runtime', 'admin', ['store.view'], true, 2, true)).toBe(true);
    expect(canAccessPath('/ai/prompts', 'admin', ['settings.manage'], false, 2)).toBe(false);
    expect(canAccessPath('/collect/rules', 'admin', ['settings.manage'], false, 2)).toBe(false);
    expect(canAccessPath('/ai/prompts', 'admin', ['settings.manage'], true, 2, true)).toBe(true);
    expect(canAccessPath('/collect/rules', 'admin', ['settings.manage'], true, 2, true)).toBe(true);
    expect(canAccessPath('/ai/prompts', 'admin', ['settings.manage'], true, 0)).toBe(true);
    expect(canAccessPath('/ai/tasks', 'admin', ['product.view'], true, 0)).toBe(false);
    expect(canAccessPath('/collect/rules', 'admin', ['settings.manage'], true, 0)).toBe(true);
    expect(canAccessPath('/collect/rules', 'admin', ['settings.manage'], false, 0)).toBe(false);
    expect(canAccessPath('/collect/browser-profiles', 'readonly', ['product.view'], false, 2)).toBe(true);
    expect(canAccessPath('/collect/monitor', 'readonly', ['product.view'], false, 2)).toBe(true);
  });
});
