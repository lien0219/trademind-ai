import { tr } from '@/i18n';
import type { MenuDataItem } from '@umijs/route-utils';

/** Presentation only: group the authorized leaves, never create replacement routes. */
export function groupSettingsMenu(items: MenuDataItem[]): MenuDataItem[] {
  const remaining = new Set(items);
  const take = (...paths: string[]) => paths.flatMap((path) => {
    const item = items.find((entry) => entry.path === path && !entry.hideInMenu && entry.name);
    return item && remaining.delete(item) ? [item] : [];
  });
  const group = (key: string, name: string, ...paths: string[]): MenuDataItem[] => {
    const children = take(...paths);
    // Restricted sessions should not need a second click for a single destination.
    return children.length > 1 ? [{ key, name, children }] : children;
  };

  return [
    ...take('/settings/config-status'),
    ...group('settings-system', tr('系统与安全'),
      '/settings/system', '/settings/security', '/settings/users', '/settings/storage'),
    ...group('settings-notifications', tr('邮件与告警'), '/settings/email', '/settings/alert-notify'),
    ...group('settings-ai', tr('AI 与采集'), '/settings/ai', '/settings/image', '/settings/collector'),
    ...group('settings-business', tr('业务规则'), '/settings/inventory', '/settings/pricing'),
    ...group('settings-platforms', tr('平台与集成'),
      '/settings/platforms', '/settings/platform-publish', '/settings/integrations'),
    ...remaining,
  ];
}
