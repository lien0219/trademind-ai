import { tr, trFormat } from '@/i18n';

export function isUnconfirmed(reason?: string) {
  return Boolean(reason?.startsWith('INVENTORY_SYNC_RESULT_UNKNOWN'));
}

export function inventorySyncError(reason?: string) {
  return isUnconfirmed(reason) ? tr('结果未知，请先核对外部系统') : reason || '—';
}

// Only expose the committed batch ID and acknowledged count, never the error suffix.
export function inventoryDispatchWarning(reason: string) {
  if (isUnconfirmed(reason)) return inventorySyncError(reason);
  const match = /^inventory batch ([a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}) committed, dispatched ([0-9]{1,4})\/([0-9]{1,4}),/.exec(reason);
  if (!match || Number(match[2]) >= Number(match[3]) || Number(match[3]) > 5000) {
    return tr('请先核对同步任务，部分任务可能已提交。');
  }
  return (
    <span>
      {trFormat('批次已提交，已确认调度 {value0}/{value1} 项。请先核对任务结果。', { value0: match[2], value1: match[3] })}{' '}
      <a href={'/inventory/sync-tasks?batchId=' + match[1]}>{tr('查看任务')}</a>
    </span>
  );
}
