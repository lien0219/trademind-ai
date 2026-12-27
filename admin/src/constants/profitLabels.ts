import { tr } from '@/i18n';
import type { ProfitGap, ProfitFees } from '@/types/profitAnalysis';

export const gapLabels: Record<ProfitGap, () => string> = {
  productCost: () => tr('商品成本'), freight: () => tr('物流费用'), refund: () => tr('退款待核对'),
  platformFee: () => tr('平台费用'), advertisingFee: () => tr('广告费用'), warehouseFee: () => tr('仓库操作费'),
  currency: () => tr('币种不一致'),
  payment: () => tr('付款状态待核对'), revenue: () => tr('订单收入'), blocked: () => tr('已阻断'),
  mismatch: () => tr('数据不一致'), incomplete: () => tr('待核算'), attribution: () => tr('归属待核对'),
};
export const expenseLabel = (fee: keyof ProfitFees) => fee === 'refund' ? tr('成功退款') : gapLabels[fee]();
