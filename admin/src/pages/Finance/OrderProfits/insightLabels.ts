import { tr } from '@/i18n';
import type { ProfitGap } from '@/services/profitability';
import type { FeeKey, Performance } from './insights';

export const gapLabels: Record<ProfitGap, () => string> = {
  productCost: () => tr('商品成本'), freight: () => tr('物流费用'), refund: () => tr('退款待核对'),
  platformFee: () => tr('平台费用'), advertisingFee: () => tr('广告费用'), warehouseFee: () => tr('仓库操作费'),
  currency: () => tr('币种不一致'),
  payment: () => tr('付款状态待核对'), revenue: () => tr('订单收入'), blocked: () => tr('已阻断'),
  mismatch: () => tr('数据不一致'), incomplete: () => tr('待核算'), attribution: () => tr('归属待核对'),
};
export const expenseLabel = (fee: FeeKey) => fee === 'refund' ? tr('成功退款') : gapLabels[fee]();
export const actions: Record<FeeKey, () => string> = {
  productCost: () => tr('复核履约快照与供应商报价'), freight: () => tr('复核包裹覆盖与承运商账单'),
  refund: () => tr('核对售后明细与退款执行'), platformFee: () => tr('核对平台扣费与结算记录'),
  advertisingFee: () => tr('核对广告归属和重复扣费'), warehouseFee: () => tr('复核仓库费率与调整记录'),
};
export const performanceLabels: Record<Performance, () => string> = {
  pending: () => tr('待核算'), hot: () => tr('畅销款'), potential: () => tr('潜力款'),
  loss: () => tr('亏损'), regular: () => tr('常规'),
};
