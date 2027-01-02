import type { ConfigProviderProps } from 'antd';

export const ADMIN_DRAWER_WIDTH = 'var(--tm-app-drawer-width)';

/** Shared by standalone Pagination and the pagers rendered by Table, ProTable and List. */
export function createAdminPaginationConfig(
  paginationConfig?: ConfigProviderProps['pagination'],
): NonNullable<ConfigProviderProps['pagination']> {
  return {
    ...paginationConfig,
    className: ['tm-pagination', paginationConfig?.className].filter(Boolean).join(' '),
    style: {
      ...paginationConfig?.style,
      width: '100%',
      minWidth: 0,
      justifyContent: 'flex-end',
      flexWrap: 'wrap',
    },
  };
}

/** ConfigProvider wrapper styles are applied after each Drawer's width prop. */
export function createAdminDrawerConfig(
  drawerConfig?: ConfigProviderProps['drawer'],
): NonNullable<ConfigProviderProps['drawer']> {
  return {
    ...drawerConfig,
    styles: {
      ...drawerConfig?.styles,
      wrapper: {
        ...drawerConfig?.styles?.wrapper,
        width: ADMIN_DRAWER_WIDTH,
      },
    },
  };
}
