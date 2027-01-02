import { tr } from '@/i18n';
import type { SettingPutItem, SettingsListData } from '@/services/settings';
import { pickGroup } from '@/utils/settingsForm';

export type RuntimeValues = Record<string, number | null | undefined>;

export const runtimeSections = [
  {
    get title() { return tr('批量上限'); },
    fields: {
      collect_batch_max_urls: '采集链接数',
      publish_batch_max_products: '刊登商品数',
      publish_batch_max_targets: '刊登目标数',
      publish_batch_max_tasks: '刊登任务总数',
    },
  },
  {
    get title() { return tr('任务并发数'); },
    fields: {
      collect_worker_concurrency: '采集任务',
      image_worker_concurrency: '图片任务',
      order_sync_worker_concurrency: '订单同步',
      customer_message_sync_worker_concurrency: '客服消息同步',
      customer_auto_reply_worker_concurrency: '客服自动回复',
      product_publish_worker_concurrency: '商品刊登',
      inventory_sync_worker_concurrency: '库存同步',
    },
  },
  {
    get title() { return tr('任务超时（秒）'); },
    fields: {
      collector_timeout_seconds: '采集服务请求',
      collect_task_timeout_seconds: '采集任务租约',
      image_task_timeout_seconds: '图片任务',
      order_sync_task_timeout_seconds: '订单同步',
      customer_message_sync_task_timeout_seconds: '客服消息同步',
      product_publish_task_timeout_seconds: '商品刊登',
      inventory_sync_task_timeout_seconds: '库存同步',
      task_alert_scan_lock_ttl_seconds: '任务告警扫描',
    },
  },
  {
    get title() { return tr('任务心跳与回收（秒）'); },
    fields: {
      worker_heartbeat_interval_seconds: '心跳间隔',
      worker_stale_after_seconds: '失联判定时长',
      worker_reaper_interval_seconds: '回收检查间隔',
      worker_legacy_running_timeout_seconds: '旧任务回收超时',
    },
  },
  {
    get title() { return tr('自动重试'); },
    fields: {
      collect_max_retries: '采集重试次数',
      collect_retry_base_delay_seconds: '采集初始间隔（秒）',
      collect_retry_max_delay_seconds: '采集最大间隔（秒）',
      image_max_retries: '图片重试次数',
      image_retry_base_delay_seconds: '图片初始间隔（秒）',
      image_retry_max_delay_seconds: '图片最大间隔（秒）',
    },
  },
  {
    get title() { return tr('抖店库存读取与离线授权'); },
    fields: {
      platform_provider_request_timeout_seconds: '请求超时（秒）',
      platform_provider_connect_timeout_seconds: '连接超时（秒）',
      platform_provider_response_header_timeout_seconds: '响应头超时（秒）',
      platform_provider_max_response_bytes: '响应大小上限（字节）',
      platform_provider_concurrency: '每台主机连接数上限',
      platform_sku_page_size: '每页刊登商品数',
      platform_pagination_limit: '单次读取页数上限',
      platform_oauth_state_ttl_seconds: '离线 OAuth 状态有效期（秒）',
    },
  },
  {
    get title() { return tr('会话有效期'); },
    fields: {
      auth_access_token_ttl_minutes: '访问令牌（分钟）',
      auth_refresh_token_ttl_days: '安全会话刷新令牌（天）',
    },
  },
  {
    get title() { return tr('登录锁定保护'); },
    fields: {
      auth_login_max_attempts: '连续失败次数上限',
      auth_login_window_minutes: '失败计数重置间隔（分钟）',
      auth_account_lock_minutes: '账号锁定时长（分钟）',
    },
  },
  {
    get title() { return tr('文件与通知'); },
    fields: {
      upload_max_mb: '单文件上限（MB）',
      alert_default_cooldown_seconds: '告警冷却时间（秒）',
      webhook_worker_interval_seconds: 'Webhook 轮询间隔（秒）',
      webhook_max_body_kb: 'Webhook 请求体上限（KiB）',
    },
  },
] as const;

const knownKeys = runtimeSections.flatMap(({ fields }) => Object.keys(fields));

export function runtimeValues(data: SettingsListData): RuntimeValues {
  const stored = pickGroup(data.items, 'runtime_limits');
  const result: RuntimeValues = {};
  for (const key of knownKeys) {
    if (data.runtimeLimits?.[key]) result[key] = stored[key] ? Number(stored[key]) : null;
  }
  return result;
}

// Submit explicitly edited overrides only. Blank means resume inheritance.
export function runtimeChanges(data: SettingsListData, values: RuntimeValues): SettingPutItem[] {
  const initial = runtimeValues(data);
  return Object.keys(initial)
    .filter(key => Object.hasOwn(values, key) && values[key] !== undefined && values[key] !== initial[key])
    .map(itemKey => ({
      tenantId: 0, groupKey: 'runtime_limits', itemKey,
      itemValue: values[itemKey] == null ? '' : String(values[itemKey]),
      valueType: 'number', isEncrypted: false, remark: '',
    }));
}
