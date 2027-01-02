import { getJSON } from '@/services/request';

// 接口状态用于判断配置条件，展示文案由页面按语言转换。
export const CONFIG_STATUS = {
  notConfigured: '未配置',
  awaitingCredential: '待真实凭证',
  awaitingPublicUrl: '待公网 Storage',
  implemented: '代码已实现',
} as const;

export type ConfigStatusItem = {
  key: string;
  title: string;
  status: string;
  summary?: string;
  impactScope?: string;
  nextAction?: string;
  settingsUrl?: string;
};

export type ConfigStatusOverview = {
  generatedAt: string;
  items: ConfigStatusItem[];
};

export async function fetchConfigStatusOverview() {
  return getJSON<ConfigStatusOverview>('/api/v1/settings/config-status');
}
