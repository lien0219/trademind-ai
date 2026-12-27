import { tr } from '@/i18n';
import type { ReceiptKind, ReceiptState } from '@/services/receivables';

export const labels: Record<ReceiptState, () => string> = {
  unconfirmed: () => tr('待确认期初'), review: () => tr('应收待复核'), blocked: () => tr('凭据异常'),
  pending: () => tr('待回款'), partial: () => tr('部分回款'), due_today: () => tr('今日到期'),
  overdue: () => tr('已逾期'), settled: () => tr('已结清'), excess: () => tr('多收待核对'),
};
export const actions: Record<ReceiptKind, () => string> = {
  confirm: () => tr('确认销售应收'), review: () => tr('复核销售应收'),
  receipt: () => tr('登记平台回款'), reverse: () => tr('冲正回款'),
};
