import { TASK_ALERT_CATEGORY_TOGGLES } from '@/constants/systemSettings';
import type { SettingPutItem, SettingsListData } from '@/services/settings';
import { pickGroup } from '@/utils/settingsForm';

export const recoveryKey = 'alert_recovery_enabled';
export type GeneralValues = Record<string, string | boolean | number | null | undefined>;

export function generalValues(data: SettingsListData): GeneralValues {
  const system = pickGroup(data.items, 'system');
  const task = pickGroup(data.items, 'taskcenter');
  const values: GeneralValues = {
    site_name: system.site_name,
    timezone: system.timezone,
    alert_min_severity: task.alert_min_severity || undefined,
  };
  // A false default is supported. An absent default identifies an older backend.
  if (typeof data.alertRecoveryDefault === 'boolean') {
    values[recoveryKey] = system[recoveryKey] ?? '';
  }
  for (const key of [
    'enable_task_alerts', 'alert_on_repeated_failures', 'enable_alert_scan_worker',
    ...TASK_ALERT_CATEGORY_TOGGLES.map(({ name }) => name),
  ]) {
    values[key] = ['1', 'true', 'yes', 'on'].includes(task[key]?.trim().toLowerCase());
  }
  for (const key of ['repeated_failure_threshold', 'repeated_failure_window_minutes', 'alert_scan_interval_seconds']) {
    values[key] = Number.parseInt(task[key], 10) || undefined;
  }
  return values;
}

// Only persist edited fields. Saving an alert preference must not materialize
// unrelated defaults or overwrite concurrent edits to the task scanner.
export function generalChanges(initial: GeneralValues, values: GeneralValues): SettingPutItem[] {
  return Object.keys(initial)
    .filter(key => Object.hasOwn(values, key) && (values[key] ?? '') !== (initial[key] ?? ''))
    .map(itemKey => ({
      tenantId: 0,
      groupKey: ['site_name', 'timezone', recoveryKey].includes(itemKey) ? 'system' : 'taskcenter',
      itemKey,
      itemValue: String(values[itemKey] ?? ''),
      valueType: itemKey === recoveryKey ? 'boolean' : 'string',
      isEncrypted: false,
      remark: '',
    }));
}
