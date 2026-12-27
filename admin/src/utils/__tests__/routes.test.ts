import { describe, expect, it } from 'vitest';
import routes, { createInternalInventorySyncRoutes } from '../../../config/routes';

type RouteNode = {
  path?: string;
  name?: string;
  hideInMenu?: boolean;
  routes?: RouteNode[];
};

function collectVisibleMenuPaths(nodes: RouteNode[], paths: string[] = []): string[] {
  for (const node of nodes) {
    if (node.name && node.path && !node.hideInMenu) {
      paths.push(node.path);
    }
    if (node.routes) {
      collectVisibleMenuPaths(node.routes, paths);
    }
  }
  return paths;
}

function collectVisibleMenuNames(nodes: RouteNode[], names: string[] = []): string[] {
  for (const node of nodes) {
    if (node.name && !node.hideInMenu) {
      names.push(node.name);
    }
    if (node.routes) {
      collectVisibleMenuNames(node.routes, names);
    }
  }
  return names;
}

function collectRoutePaths(nodes: RouteNode[], paths: string[] = []): string[] {
  for (const node of nodes) {
    if (node.path) {
      paths.push(node.path);
    }
    if (node.routes) {
      collectRoutePaths(node.routes, paths);
    }
  }
  return paths;
}

describe('Admin route menu configuration', () => {
  it('exposes separate public home, login, and registration routes', () => {
    expect(routes).toEqual(
      expect.arrayContaining([
        expect.objectContaining({ path: '/', layout: false, component: './Index' }),
        expect.objectContaining({ path: '/user/login', layout: false, component: './User/Login' }),
        expect.objectContaining({ path: '/user/register', layout: false, component: './User/Login' }),
      ]),
    );
  });

  it('uses a unique path for every visible menu item', () => {
    const paths = collectVisibleMenuPaths(routes);
    const duplicates = paths.filter((path, index) => paths.indexOf(path) !== index);

    expect([...new Set(duplicates)]).toEqual([]);
  });

  it('keeps the legacy inventory URL outside the menu and exposes a unique overview path', () => {
    const inventory = routes.find((route) => route.path === '/inventory');
    const legacyInventoryRoute = inventory?.routes?.find(
      (route) => route.path === '/inventory',
    );

    expect(inventory?.routes).toEqual(
      expect.arrayContaining([
        expect.objectContaining({ path: '/inventory', component: './Inventory' }),
        expect.objectContaining({
          path: '/inventory/overview',
          name: '库存中心',
          component: './Inventory',
        }),
        expect.objectContaining({
          path: '/inventory/warehouse-placements',
          name: '库位与条码',
          component: './Inventory/WarehousePlacements',
        }),
      ]),
    );
    expect(legacyInventoryRoute).not.toHaveProperty('name');
  });

  it('keeps internal phase and fixture routes out of the production menu', () => {
    const paths = collectVisibleMenuPaths(routes);
    const names = collectVisibleMenuNames(routes);

    expect(paths.filter((path) => path.startsWith('/ops/inventory-sync'))).toEqual([]);
    expect(names.filter((name) => /P\d+|Batch|Gate|Fixture|夹具|人工验收/i.test(name))).toEqual([]);
  });

  it('exposes the controlled procurement workspace and keeps detail as a deep link', () => {
    const procurement = routes.find((route) => route.path === '/procurement');

    expect(procurement?.routes).toEqual(
      expect.arrayContaining([
        expect.objectContaining({ path: '/procurement/purchase-orders', name: '采购单' }),
        expect.objectContaining({ path: '/procurement/replenishment-suggestions', name: '补货建议' }),
        expect.objectContaining({ path: '/procurement/warehouses', name: '仓库管理' }),
        expect.objectContaining({ path: '/procurement/suppliers', name: '供应商管理' }),
        expect.objectContaining({ path: '/procurement/purchase-orders/:id', hideInMenu: true }),
      ]),
    );
  });

  it('exposes fulfillment allocation and sales returns under orders', () => {
    const orderRoutes = routes.find((route) => route.path === '/orders')?.routes;

    expect(orderRoutes).toEqual(
      expect.arrayContaining([
        expect.objectContaining({
          path: '/orders/warehouse-allocations',
          name: '履约分仓',
        }),
        expect.objectContaining({ path: '/orders/fulfillment-waves', name: '拣货波次' }),
        expect.objectContaining({ path: '/orders/logistics-channels', name: '物流渠道' }),
        expect.objectContaining({
          path: '/orders/fulfillment-waves/:id/documents',
          name: '履约出库单据中心',
          hideInMenu: true,
        }),
        expect.objectContaining({
          path: '/orders/fulfillment-reconciliation',
          name: '履约库存对账',
          component: './Orders/FulfillmentReconciliation',
        }),
        expect.objectContaining({ path: '/orders/sales-returns', name: '退货退款' }),
        expect.objectContaining({ path: '/orders/sales-returns/:id', hideInMenu: true }),
        expect.objectContaining({ path: '/orders/sales-return-reconciliation', name: '平台售后对账' }),
        expect.objectContaining({ path: '/orders/sales-return-reconciliation/:id', hideInMenu: true }),
      ]),
    );
  });

  it('exposes order profit estimates under a dedicated finance workspace', () => {
    const finance = routes.find((route) => route.path === '/finance');

    expect(finance?.routes).toEqual(
      expect.arrayContaining([
        expect.objectContaining({ path: '/finance/receivables', name: '销售应收', component: './Finance/Receivables' }),
        expect.objectContaining({ path: '/finance/payables', name: '采购应付', component: './Procurement/Payables' }),
        expect.objectContaining({
          path: '/finance/order-profits',
          name: '订单预估利润',
          component: './Finance/OrderProfits',
        }),
        expect.objectContaining({
          path: '/finance/settlement-reconciliation',
          name: '平台结算对账',
          component: './Finance/SettlementReconciliation',
        }),
        expect.objectContaining({
          path: '/finance/warehouse-fees',
          name: '仓库操作费',
          component: './Finance/WarehouseFees',
        }),
        expect.objectContaining({
          path: '/finance/advertising-fees',
          name: '广告费用归属',
          component: './Finance/AdvertisingFees',
        }),
      ]),
    );
  });

  it('excludes internal inventory fixture routes from production builds', () => {
    expect(createInternalInventorySyncRoutes(false)).toEqual([]);
    expect(createInternalInventorySyncRoutes(true)).toEqual(
      expect.arrayContaining([
        expect.objectContaining({ path: '/ops/inventory-sync', hideInMenu: true }),
      ]),
    );
    expect(createInternalInventorySyncRoutes(true).every((route) => route.hideInMenu)).toBe(true);
  });

  it('does not register retired application backup and restore routes', () => {
    const paths = collectRoutePaths(routes);

    expect(paths.filter((path) => path.startsWith('/ops/backups'))).toEqual([]);
    expect(paths.filter((path) => path.startsWith('/ops/restores'))).toEqual([]);
  });

  it('keeps historical AI batches outside the menu for deep-link compatibility', () => {
    const aiRoutes = routes.find((route) => route.path === '/ai')?.routes;

    expect(aiRoutes).toEqual(
      expect.arrayContaining([
        expect.objectContaining({
          path: '/ai/batches',
          name: '历史 AI 批次',
          hideInMenu: true,
        }),
      ]),
    );
  });
});
