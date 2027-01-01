import { hasPermission, isReadonly, PERMISSIONS } from '@/utils/permission';
// UI preflight only: backend checks tenant membership and store grants.
export function canAdministerShops(user?: API.CurrentUser): boolean {
  return Boolean(user && (user.tenantId ?? 0) > 0 && user.role?.trim().toLowerCase() === 'admin');
}
export function canOperateShop(user: API.CurrentUser | undefined, shopId: string): boolean {
  if (!user || (user.tenantId ?? 0) <= 0 || isReadonly(user.role) || !hasPermission(user.role, PERMISSIONS.STORE_OPERATE, user.permissions)) return false;
  if (user.role?.trim().toLowerCase() === 'admin') return true;
  return (user.storePermissions ?? []).some((g) => g.storeId === shopId && ['operate', 'manage'].includes(g.permissionScope.trim().toLowerCase()));
}

// Permission changes can occur without changing either account identifier.
export function permissionScopeKey(user?: API.CurrentUser): string {
  return JSON.stringify([user?.tenantId, user?.id, user?.role, user?.permissions, user?.storePermissions, user?.isRoot, user?.platformOperator]);
}

// The caller checks its own business permission (orders, inventory or tasks).
export function hasShopWriteScope(user: API.CurrentUser | undefined, shopId?: string): boolean {
  if (!user || (user.tenantId ?? 0) <= 0 || isReadonly(user.role)) return false;
  if (canAdministerShops(user)) return true;
  const grant = shopId && user.storePermissions?.find((item) => item.storeId === shopId);
  return Boolean(grant && ['operate', 'manage'].includes(grant.permissionScope.trim().toLowerCase()));
}
