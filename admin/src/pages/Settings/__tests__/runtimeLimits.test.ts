import { describe, expect, it } from 'vitest';
import { validatePublishBatchMatrix } from '@/constants/publishLimits';
import type { SettingsListData } from '@/services/settings';
import { generalChanges, generalValues, recoveryKey } from '../System/generalSettings';
import { runtimeChanges, runtimeValues } from '../System/runtimeLimits';

const field = { default: 10, active: 10, min: 1, max: 100, restart: true };
const data: SettingsListData = {
  runtimeLimits: {
    upload_max_mb: field,
    collect_batch_max_urls: { ...field, restart: false },
    unrelated: field,
  },
  items: [
    { groupKey: 'runtime_limits', itemKey: 'upload_max_mb', itemValue: '18', isEncrypted: false },
    { groupKey: 'collector', itemKey: 'collect_batch_max_urls', itemValue: '25', isEncrypted: false },
  ],
};

describe('system settings overrides', () => {
  it('distinguishes a disabled deployment default from an older server and an explicit override', () => {
    const legacy = generalValues({ items: [] });
    expect(legacy).not.toHaveProperty(recoveryKey);
    expect(generalChanges(legacy, { ...legacy, [recoveryKey]: 'true' })).toEqual([]);
    const initial = generalValues({ items: [], alertRecoveryDefault: false });
    expect(initial[recoveryKey]).toBe('');
    expect(generalChanges(initial, initial)).toEqual([]);
    const item = {
      tenantId: 0, groupKey: 'system', itemKey: 'alert_recovery_enabled',
      itemValue: 'false', valueType: 'boolean', isEncrypted: false, remark: '',
    };
    expect(generalChanges(initial, { ...initial, [recoveryKey]: 'false' })).toEqual([item]);
    const saved = generalValues({ items: [item], alertRecoveryDefault: true });
    expect(saved[recoveryKey]).toBe('false');
    expect(generalChanges(saved, { ...saved, [recoveryKey]: '' })).toEqual([{ ...item, itemValue: '' }]);
  });

  it('preserves unedited site and task alert settings on a partial save', () => {
    const initial = generalValues({ alertRecoveryDefault: true, items: [
      { groupKey: 'system', itemKey: 'timezone', itemValue: 'UTC', isEncrypted: false },
      { groupKey: 'taskcenter', itemKey: 'enable_task_alerts', itemValue: 'yes', isEncrypted: false },
      { groupKey: 'taskcenter', itemKey: 'alert_scan_interval_seconds', itemValue: '120', isEncrypted: false },
    ] });
    expect(initial).toMatchObject({ timezone: 'UTC', enable_task_alerts: true, alert_scan_interval_seconds: 120 });
    expect(generalChanges(initial, { ...initial, enable_task_alerts: false, alert_scan_interval_seconds: null })).toEqual([
      expect.objectContaining({ groupKey: 'taskcenter', itemKey: 'enable_task_alerts', itemValue: 'false' }),
      expect.objectContaining({ groupKey: 'taskcenter', itemKey: 'alert_scan_interval_seconds', itemValue: '' }),
    ]);
  });

  it('only edits fields known to both the page and server', () => {
    expect(runtimeValues(data)).toEqual({ upload_max_mb: 18, collect_batch_max_urls: null });
    expect(runtimeChanges(data, { ...runtimeValues(data), unrelated: 1, image_max_retries: 3 })).toEqual([]);
    expect(runtimeChanges({ items: [] }, { upload_max_mb: 2 })).toEqual([]);
    expect(runtimeChanges(data, { collect_batch_max_urls: 10 })).toEqual([{
      tenantId: 0, groupKey: 'runtime_limits', itemKey: 'collect_batch_max_urls',
      itemValue: '10', valueType: 'number', isEncrypted: false, remark: '',
    }]);
  });

  it('edits session limits without sending credentials, switches or unchanged overrides', () => {
    const keys = [
      'auth_access_token_ttl_minutes', 'auth_refresh_token_ttl_days',
      'auth_login_max_attempts', 'auth_login_window_minutes', 'auth_account_lock_minutes',
    ];
    const settings: SettingsListData = {
      runtimeLimits: Object.fromEntries([...keys, 'auth_secure_cookie', 'jwt_secret'].map(key => [key, field])),
      items: [{ groupKey: 'runtime_limits', itemKey: 'auth_access_token_ttl_minutes', itemValue: '120', isEncrypted: false }],
    };
    const initial = runtimeValues(settings);
    expect(Object.keys(initial)).toEqual(keys);
    expect(runtimeChanges(settings, { ...initial, auth_login_max_attempts: 4, jwt_secret: 1, auth_secure_cookie: 0 }))
      .toEqual([expect.objectContaining({ itemKey: 'auth_login_max_attempts', itemValue: '4', tenantId: 0 })]);
    expect(runtimeChanges(settings, { ...initial, auth_access_token_ttl_minutes: null }))
      .toEqual([expect.objectContaining({ itemKey: 'auth_access_token_ttl_minutes', itemValue: '' })]);
  });

  it('only submits the supported numeric platform fields', () => {
    const limits = { items: [], runtimeLimits: {
      platform_provider_concurrency: field, platform_real_network_enabled: field, platform_local_credential_key: field,
    } };
    expect(runtimeValues(limits)).toEqual({ platform_provider_concurrency: null });
    expect(runtimeChanges(limits, {
      platform_provider_concurrency: 5, platform_real_network_enabled: 1, platform_local_credential_key: 2,
    })).toEqual([expect.objectContaining({ itemKey: 'platform_provider_concurrency', itemValue: '5' })]);
  });

  it('edits worker timing, alert and webhook numbers without changing deployment switches', () => {
    const editable = [
      'worker_heartbeat_interval_seconds', 'worker_stale_after_seconds',
      'worker_reaper_interval_seconds', 'worker_legacy_running_timeout_seconds',
      'task_alert_scan_lock_ttl_seconds', 'webhook_max_body_kb',
    ];
    const settings: SettingsListData = {
      items: [{ groupKey: 'runtime_limits', itemKey: 'worker_stale_after_seconds', itemValue: '60', isEncrypted: false }],
      runtimeLimits: Object.fromEntries([...editable, 'worker_reaper_enabled', 'task_alert_scan_enabled'].map(key => [key, field])),
    };
    const initial = runtimeValues(settings);
    expect(Object.keys(initial).sort()).toEqual([...editable].sort());
    expect(initial.worker_stale_after_seconds).toBe(60);
    expect(runtimeChanges(settings, {
      ...initial, worker_stale_after_seconds: null, webhook_max_body_kb: 64, worker_reaper_enabled: 1,
    })).toEqual([
      expect.objectContaining({ itemKey: 'worker_stale_after_seconds', itemValue: '', tenantId: 0 }),
      expect.objectContaining({ itemKey: 'webhook_max_body_kb', itemValue: '64', valueType: 'number' }),
    ]);
  });

  it('distinguishes clearing an override from an omitted field', () => {
    expect(runtimeChanges(data, { upload_max_mb: undefined })).toEqual([]);
    expect(runtimeChanges(data, { upload_max_mb: null })).toEqual([
      expect.objectContaining({ itemKey: 'upload_max_mb', itemValue: '' }),
    ]);
  });

  it('applies the limits from the publish catalogue with older server defaults', () => {
    const caps = { maxProducts: 150, maxTargets: 3, maxTasks: 250 };
    expect(validatePublishBatchMatrix(125, 2, caps)).toBeNull();
    expect(validatePublishBatchMatrix(125, 2)).toBeTruthy();
    expect(validatePublishBatchMatrix(126, 2, caps)).toBeTruthy();
    expect(validatePublishBatchMatrix(1, 4, caps)).toBeTruthy();
    expect(validatePublishBatchMatrix(151, 1, caps)).toBeTruthy();
  });
});
