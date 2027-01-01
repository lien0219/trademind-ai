import { tr, trFormat } from '@/i18n';

const blockedByUnknown = 'INVENTORY_SYNC_RESULT_UNKNOWN: not sent, previous result unresolved';

export function isUnconfirmed(reason?: string) {
  return Boolean(reason?.startsWith('INVENTORY_SYNC_RESULT_UNKNOWN'));
}

export function inventorySyncError(reason?: string) {
  if (!reason) return '—';
  if (reason.startsWith(blockedByUnknown)) {
    return tr('本次未发送，请核对此前的刊登任务和平台库存');
  }
  if (reason.startsWith('INVENTORY_SYNC_RESULT_UNKNOWN: provider accepted, local persistence unconfirmed')) {
    return tr('平台已受理，本地提交未确认。请核对平台记录和库存流水');
  }
  if (isUnconfirmed(reason)) return tr('结果未知，请先核对外部系统');
  if (reason === 'inventory dispatch not confirmed') return tr('队列投递未确认，请核对任务状态');
  if (['inventory dispatch expired before worker claim', 'inventory dispatch cancelled before send',
    'inventory dispatch queue unavailable before send'].includes(reason)) return tr('任务未执行，请核对队列状态');
  if (['inventory provider configuration incomplete', 'inventory shop authorization unavailable',
    'inventory provider request not sent', 'inventory push unavailable for shop'].includes(reason)) return tr('请核对店铺授权和库存同步配置');
  if (reason.startsWith('inventory provider rejected request') || reason === 'inventory push permission denied' || reason === 'provider reported failure') {
    return tr('平台已拒绝库存同步');
  }
  if (reason.startsWith('inventory dispatch')) return tr('请先核对同步任务，部分任务可能已提交。');
  return tr('同步失败');
}

export function inventorySkipSummary(reason?: string) {
  const labels = new Set<string>();
  for (const part of (reason || '').split(';')) {
    switch (part.trim().split(':')[0]) {
      case 'missing_external_sku_id':
      case 'missing_external_product_id':
      case 'missing_product_sku_link':
        labels.add(tr('刊登缺少商品或规格绑定'));
        break;
      case 'shop_auth_error':
      case 'shop_not_eligible':
      case 'platform_inventory_sync_not_runnable':
        labels.add(tr('店铺授权或平台能力不可用'));
        break;
      case 'duplicate_pending_running_task':
        labels.add(tr('该刊登已有待处理或运行中的任务'));
        break;
      case 'alert_filter_no_match':
        labels.add(tr('未匹配所选预警条件'));
        break;
      default:
        labels.add(tr('未知'));
    }
  }
  return Array.from(labels).join(' · ');
}

const uuid = /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i;

// Legacy task bodies may contain vendor options and unfiltered response data.
// Keep the technical panel limited to verifiable IDs, counters and switches.
export function inventoryDiagnostics(input: unknown) {
  if (!input || typeof input !== 'object' || Array.isArray(input)) return {};
  return Object.fromEntries(Object.entries(input).filter(([key, value]) => {
    if (['productId', 'productSkuId', 'shopId', 'publicationId', 'publicationSkuId', 'batchId', 'previousBatchId'].includes(key)) {
      return typeof value === 'string' && uuid.test(value);
    }
    if (['onlyAlerts', 'onlyPublished', 'confirmAll', 'force'].includes(key)) return typeof value === 'boolean';
    return ['targetStock', 'appliedStock', 'previousVersion', 'productSkuIdsCount', 'publicationSkuIdsCount',
      'pending', 'running', 'success', 'failed', 'skipped'].includes(key) &&
      typeof value === 'number' && Number.isSafeInteger(value) && value >= 0;
  }));
}

// Only expose a validated committed ID and acknowledged count, never the error suffix.
export function inventoryDispatchWarning(reason: string, knownTaskId?: string) {
  const reference = reason.startsWith(blockedByUnknown + ': ')
    ? reason.slice(blockedByUnknown.length + 2) : reason.replace(/^INVENTORY_SYNC_RESULT_UNKNOWN: /, '');
  const committed = /^inventory (task|batch) ([a-f0-9-]+) (?:committed, refresh task list|dispatch (?:and status unconfirmed|not confirmed, check task status))$/.exec(reference);
  const verified = committed && uuid.test(committed[2]) ? committed : undefined;
  const id = verified?.[2] ?? knownTaskId;
  if (id && uuid.test(id)) {
    const param = verified?.[1] === 'batch' ? 'batchId' : 'id';
    return <span>{isUnconfirmed(reason) ? inventorySyncError(reason) : tr('请先核对同步任务，部分任务可能已提交。')}{' '}
      <a href={'/inventory/sync-tasks?' + param + '=' + id}>{tr('查看任务')}</a>
    </span>;
  }
  const match = /^inventory batch ([a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}) committed, dispatched ([0-9]{1,4})\/([0-9]{1,4}),/.exec(reference);
  if (!match || Number(match[2]) >= Number(match[3]) || Number(match[3]) > 5000) {
    if (isUnconfirmed(reason)) return inventorySyncError(reason);
    return tr('请先核对同步任务，部分任务可能已提交。');
  }
  return (
    <span>
      {trFormat('批次已提交，已确认调度 {value0}/{value1} 项。请先核对任务结果。', { value0: match[2], value1: match[3] })}{' '}
      {isUnconfirmed(reason) && <>{inventorySyncError(reason)}{' '}</>}
      <a href={'/inventory/sync-tasks?batchId=' + match[1]}>{tr('查看任务')}</a>
    </span>
  );
}
