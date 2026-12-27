import { queryShops } from '@/services/shops';

export { useTenantRead as useDashboardRead } from '@/hooks/useTenantRead';
export const readShops = () => queryShops({ page: 1, pageSize: 200 });
