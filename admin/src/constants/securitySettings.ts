import { AUTH_SESSION_LEGACY, AUTH_SESSION_SECURE } from '@/constants/auth';
import { tr } from '@/i18n';

export const SECURITY_PATH = '/settings/security';
export const SECURITY_DEVICES_PATH = SECURITY_PATH + '?tab=devices';
export const SECURITY_MANAGEMENT_PATH = SECURITY_PATH + '?tab=management';
export const SECURITY_CHECKS_PATH = '/settings/config-status?view=security';

export function sessionModeLabel(mode: string) {
  if (mode === AUTH_SESSION_LEGACY) return tr('浏览器本地登录');
  if (mode === AUTH_SESSION_SECURE) return tr('安全会话');
  return tr('未知');
}

export const SECURITY_SESSION_TIMEOUT_PRESETS = [
  { get label() { return tr("30 分钟"); }, value: 30 },
  { get label() { return tr("60 分钟"); }, value: 60 },
  { get label() { return tr("120 分钟"); }, value: 120 },
  { get label() { return tr("480 分钟（8 小时）"); }, value: 480 },
] as const;
