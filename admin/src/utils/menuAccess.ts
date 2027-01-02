import { tr } from '@/i18n';
import type { MenuDataItem } from '@umijs/route-utils';
import {
  hasPermission, normalizeRole,
  PERMISSIONS,
  type PermissionKey,
} from '@/utils/permission';
import { groupSettingsMenu } from './settingsMenu';
import { SECURITY_PATH } from '@/constants/securitySettings';

/** Route path → minimum view permission (undefined = all authenticated users). */
export const ROUTE_PERMISSIONS: Record<string, PermissionKey | PermissionKey[]> = {
  '/finance': [PERMISSIONS.ORDER_PROFIT_VIEW, PERMISSIONS.SETTLEMENT_VIEW, PERMISSIONS.WAREHOUSE_FEE_VIEW, PERMISSIONS.ADVERTISING_FEE_VIEW, PERMISSIONS.FREIGHT_FEE_VIEW],
  '/finance/order-profits': PERMISSIONS.ORDER_PROFIT_VIEW,
  '/finance/cash-flow': [PERMISSIONS.RECEIVABLE_VIEW, PERMISSIONS.PAYABLE_VIEW],
  '/finance/receivables': PERMISSIONS.RECEIVABLE_VIEW,
  '/finance/payables': PERMISSIONS.PAYABLE_VIEW,
  '/finance/settlement-reconciliation': PERMISSIONS.SETTLEMENT_VIEW,
  '/finance/warehouse-fees': PERMISSIONS.WAREHOUSE_FEE_VIEW,
  '/finance/advertising-fees': PERMISSIONS.ADVERTISING_FEE_VIEW,
  '/finance/freight-fees': PERMISSIONS.FREIGHT_FEE_VIEW,
  '/procurement': [PERMISSIONS.PROCUREMENT_VIEW, PERMISSIONS.WAREHOUSE_VIEW, PERMISSIONS.SUPPLIER_VIEW],
  '/orders/sales-returns': PERMISSIONS.SALES_RETURN_VIEW,
  '/orders/sales-return-reconciliation': PERMISSIONS.SALES_RETURN_VIEW,
  '/orders/refund-executions': PERMISSIONS.SALES_RETURN_VIEW,
  '/overview': PERMISSIONS.PRODUCT_VIEW,
  '/dashboard': PERMISSIONS.PRODUCT_VIEW,
  '/system/operation-logs': PERMISSIONS.OPERATIONLOG_VIEW,
  '/ops/workers/monitor': PERMISSIONS.TASK_RETRY,
  '/ops/task-center/failures': PERMISSIONS.TASK_RETRY,
  '/ops/task-center/alerts': [PERMISSIONS.TASK_RETRY, PERMISSIONS.ALERTS_READ],
  '/ops/task-center/operation-tasks': PERMISSIONS.OPERATION_TASK_AUDIT_READ,
  '/ops/observability': PERMISSIONS.OBSERVABILITY_READ,
  '/ops/platform-runtime': PERMISSIONS.STORE_VIEW,
  '/ops/inventory-sync': PERMISSIONS.INVENTORY_SYNC_READ,
  '/ops/inventory-sync/runs': PERMISSIONS.INVENTORY_SYNC_READ,
  '/ops/inventory-sync/calibration': PERMISSIONS.SKU_BINDING_READ,
  '/ops/inventory-sync/manual-bindings': PERMISSIONS.SKU_BINDING_READ,
  '/ops/inventory-sync/bindings': PERMISSIONS.SKU_BINDING_READ,
  '/files': PERMISSIONS.PRODUCT_VIEW,
  '/ai/prompts': PERMISSIONS.SETTINGS_MANAGE,
  '/ai/tasks': PERMISSIONS.PRODUCT_VIEW,
  '/ai/image-tasks': PERMISSIONS.PRODUCT_VIEW,
  '/ai/text-batches': PERMISSIONS.PRODUCT_VIEW,
  '/ai/image-batches': PERMISSIONS.PRODUCT_VIEW,
  '/ai/batches': PERMISSIONS.PRODUCT_VIEW,
  '/ai/operation-workbench': PERMISSIONS.PRODUCT_VIEW,
  '/product/drafts': PERMISSIONS.PRODUCT_VIEW,
  '/product/publish-tasks': PERMISSIONS.PRODUCT_VIEW,
  '/collect/hub': PERMISSIONS.PRODUCT_VIEW,
  '/collect/tasks': PERMISSIONS.PRODUCT_VIEW,
  '/collect/batches': PERMISSIONS.PRODUCT_VIEW,
  '/collect/browser-profiles': PERMISSIONS.PRODUCT_VIEW,
  '/collect/rules': PERMISSIONS.SETTINGS_MANAGE,
  '/collect/monitor': PERMISSIONS.PRODUCT_VIEW,
  '/shops/manage': PERMISSIONS.STORE_VIEW,
  '/orders/list': PERMISSIONS.ORDER_VIEW,
  '/orders/warehouse-allocations': PERMISSIONS.ORDER_VIEW,
  '/orders/fulfillment-waves': PERMISSIONS.ORDER_VIEW,
  '/orders/logistics-channels': PERMISSIONS.LOGISTICS_VIEW,
  '/orders/fulfillment-reconciliation': PERMISSIONS.ORDER_VIEW,
  '/orders/sync-tasks': PERMISSIONS.ORDER_VIEW,
  '/orders/sku-matches': PERMISSIONS.ORDER_VIEW,
  '/orders/exceptions': PERMISSIONS.ORDER_VIEW,
  '/inventory': PERMISSIONS.INVENTORY_VIEW,
  '/inventory/overview': PERMISSIONS.INVENTORY_VIEW,
  '/inventory/alerts': PERMISSIONS.INVENTORY_VIEW,
  '/inventory/deductions': PERMISSIONS.INVENTORY_VIEW,
  '/inventory/sync-tasks': PERMISSIONS.INVENTORY_VIEW,
  '/inventory/sync-batches': PERMISSIONS.INVENTORY_VIEW,
  '/inventory/logs': PERMISSIONS.INVENTORY_VIEW,
  '/inventory/warehouse-ledger': PERMISSIONS.INVENTORY_VIEW,
  '/inventory/warehouse-transfers': PERMISSIONS.INVENTORY_VIEW,
  '/inventory/stocktakes': PERMISSIONS.INVENTORY_VIEW,
  '/inventory/warehouse-placements': PERMISSIONS.INVENTORY_VIEW,
  '/procurement/purchase-orders': PERMISSIONS.PROCUREMENT_VIEW,
  '/procurement/replenishment-suggestions': PERMISSIONS.PROCUREMENT_VIEW,
  '/procurement/warehouses': PERMISSIONS.WAREHOUSE_VIEW,
  '/procurement/suppliers': PERMISSIONS.SUPPLIER_VIEW,
  '/customer/hub': PERMISSIONS.CUSTOMER_VIEW,
  '/customer/conversations': PERMISSIONS.CUSTOMER_VIEW,
  '/customer/message-sync-tasks': PERMISSIONS.CUSTOMER_VIEW,
  '/customer/auto-reply-settings': PERMISSIONS.CUSTOMER_VIEW,
  '/settings/system': PERMISSIONS.SETTINGS_MANAGE,
  '/settings/security': PERMISSIONS.SETTINGS_MANAGE,
  '/settings/email': PERMISSIONS.SETTINGS_MANAGE,
  '/settings/alert-notify': PERMISSIONS.SETTINGS_MANAGE,
  '/settings/storage': PERMISSIONS.SETTINGS_MANAGE,
  '/settings/ai': PERMISSIONS.SETTINGS_MANAGE,
  '/settings/image': PERMISSIONS.SETTINGS_MANAGE,
  '/settings/collector': PERMISSIONS.SETTINGS_MANAGE,
  '/settings/inventory': PERMISSIONS.SETTINGS_MANAGE,
  '/settings/pricing': PERMISSIONS.SETTINGS_MANAGE,
  '/settings/platforms': PERMISSIONS.SETTINGS_MANAGE,
  '/settings/platform-publish': PERMISSIONS.SETTINGS_MANAGE,
  '/settings/integrations': PERMISSIONS.SETTINGS_MANAGE,
  '/settings/config-status': PERMISSIONS.SETTINGS_MANAGE,
  '/settings/users': PERMISSIONS.USER_MANAGE,
  '/tenant/business-settings': PERMISSIONS.PRODUCT_VIEW,
  // Personal preferences are available to every authenticated tenant member.
  '/tenant/preferences': [],
  '/tenant/members': PERMISSIONS.USER_MANAGE,
};

function routePerm(path?: string): PermissionKey | PermissionKey[] | undefined {
  if (!path) return undefined;
  const exact = ROUTE_PERMISSIONS[path];
  if (exact) return exact;
  const sorted = Object.keys(ROUTE_PERMISSIONS).sort((a, b) => b.length - a.length);
  for (const key of sorted) {
    if (path.startsWith(key)) return ROUTE_PERMISSIONS[key];
  }
  return undefined;
}

function canAccessRoute(
  path: string | undefined,
  role?: string | null,
  profilePerms?: string[],
  platformOperator = false,
  tenantId?: number,
  isRoot = false,
): boolean {
  if (isRoot && tenantId !== 0) return true;
  // A tenant-zero session can administer the platform but cannot browse
  // tenant business data without an explicitly selected membership.
  if (tenantId === 0) {
    if (path === '/platform' || path?.startsWith('/platform/')) return platformOperator;
    if (path === '/settings') return true;
    if (path === '/ai' || path === '/collect' || path === '/ai/prompts' || path === '/collect/rules' || path?.startsWith('/ai/prompts/') || path?.startsWith('/collect/rules/')) {
      return platformOperator && hasPermission(role, PERMISSIONS.SETTINGS_MANAGE, profilePerms);
    }
    if (path === '/settings/system' || path === '/settings/config-status') {
      return hasPermission(role, PERMISSIONS.SETTINGS_MANAGE, profilePerms);
    }
    if (path === '/tenant/invitations/accept') return true;
    return false;
  }
  // Organization-level settings grants never confer platform-global access.
  if (path === '/ai/prompts' || path?.startsWith('/ai/prompts/') || path === '/collect/rules' || path?.startsWith('/collect/rules/')) return false;
  if (path === '/ops/platform-runtime' || path?.startsWith('/ops/platform-runtime/')) return false;
  if (path?.startsWith('/settings/') && path !== '/settings/users') return false;
  if (path?.startsWith('/platform')) return false;
  if (path?.startsWith('/finance/cash-flow')) {
    return (hasPermission(role, PERMISSIONS.SETTLEMENT_VIEW, profilePerms) && hasPermission(role, PERMISSIONS.RECEIVABLE_VIEW, profilePerms)) ||
      (normalizeRole(role) === 'admin' && hasPermission(role, PERMISSIONS.PROCUREMENT_VIEW, profilePerms) && hasPermission(role, PERMISSIONS.PAYABLE_VIEW, profilePerms));
  }
  if (path?.startsWith('/finance/receivables')) {
    return hasPermission(role, PERMISSIONS.SETTLEMENT_VIEW, profilePerms) && hasPermission(role, PERMISSIONS.RECEIVABLE_VIEW, profilePerms);
  }
  if (path === '/finance' || path?.startsWith('/finance/payables')) {
    const payable = hasPermission(role, PERMISSIONS.PROCUREMENT_VIEW, profilePerms) &&
      hasPermission(role, PERMISSIONS.PAYABLE_VIEW, profilePerms);
    if (path !== '/finance' || payable) return payable;
  }
  const perm = routePerm(path);
  if (!perm) return true;
  const list = Array.isArray(perm) ? perm : [perm];
  return list.some((p) => hasPermission(role, p, profilePerms));
}

/** Filter sidebar menu tree by RBAC (F6 menu-level permission). */
export function filterMenuByPermission(
  menus: MenuDataItem[],
  role?: string | null,
  profilePerms?: string[],
  platformOperator = false,
  tenantId?: number,
  isRoot = false,
): MenuDataItem[] {
  const walk = (items: MenuDataItem[]): MenuDataItem[] =>
    items
      .map((item) => {
        if (item.hideInMenu) {
          return { ...item, name: typeof item.name === 'string' ? tr(item.name) : item.name };
        }
        const path = item.path || item.redirect;
        if (path && !canAccessRoute(path, role, profilePerms, platformOperator, tenantId, isRoot)) {
          return null;
        }
        const children = item.children ? walk(item.children) : undefined;
        if (item.children?.some((child) => child.name && !child.hideInMenu)
          && !children?.some((child) => child.name && !child.hideInMenu)) {
          return null;
        }
        return {
          ...item,
          name: typeof item.name === 'string' ? tr(item.name) : item.name,
          children: item.path === '/settings' && children ? groupSettingsMenu(children) : children,
        };
      })
      .filter(Boolean) as MenuDataItem[];

  return walk(menus);
}

export function canAccessPath(
  pathname: string,
  role?: string | null,
  profilePerms?: string[],
  platformOperator = false,
  tenantId?: number,
  isRoot = false,
): boolean {
  return canAccessRoute(pathname, role, profilePerms, platformOperator, tenantId, isRoot);
}

/** Account and platform shortcuts use the same access check as the settings route. */
export function canOpenSecuritySettings(user?: API.CurrentUser) {
  return !!user && canAccessPath(SECURITY_PATH, user.role, user.permissions,
    user.platformOperator === true, user.tenantId, user.isRoot === true);
}
