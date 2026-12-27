import { tr } from '@/i18n';
import type { Bucket, Group } from './register';
import type { EntryKind, PurchasePayable } from '@/services/payables';

export const actions: Record<EntryKind, () => string> = {
  confirm: () => tr('确认采购应付'), payment: () => tr('登记采购付款'), reverse: () => tr('冲正应付记录'),
};
export function payableStatus(row: PurchasePayable) {
  switch (row.status) {
    case 'unconfirmed': return tr('待确认期初');
    case 'blocked': return tr('凭据异常');
    case 'credit': return tr('多付待核对');
    case 'settled': return tr('已结清');
    case 'overdue': return tr('已逾期');
    case 'due_today': return tr('今日到期');
    case 'open': return tr('待付款');
  }
}

export const bucketLabels: Record<Bucket, () => string> = {
  outstanding: () => tr('未付余额'), overdue: () => tr('已逾期'), due_today: () => tr('今日到期'),
  next7: () => tr('未来 7 天'), next30: () => tr('未来 30 天'), later: () => tr('30 天后'),
  age0: () => tr('0–30 天'), age31: () => tr('31–60 天'), age61: () => tr('61–90 天'), age91: () => tr('91 天及以上'),
  unconfirmed: () => tr('待确认期初'), blocked: () => tr('凭据异常'), settled: () => tr('已结清'), credit: () => tr('多付待核对'),
};
export const dimensionLabels: Record<Group, () => string> = {
  month: () => tr('登记月份'), supplier: () => tr('供应商'), warehouse: () => tr('收货仓库'), product: () => tr('商品'),
};
