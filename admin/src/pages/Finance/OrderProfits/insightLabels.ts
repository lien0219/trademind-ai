import { tr } from '@/i18n';
import type { FeeKey, Performance } from './insights';

export { gapLabels, expenseLabel } from '@/constants/profitLabels';
export const actions: Record<FeeKey, () => string> = {
  productCost: () => tr('复核履约快照与供应商报价'), freight: () => tr('复核包裹覆盖与承运商账单'),
  refund: () => tr('核对售后明细与退款执行'), platformFee: () => tr('核对平台扣费与结算记录'),
  advertisingFee: () => tr('核对广告归属和重复扣费'), warehouseFee: () => tr('复核仓库费率与调整记录'),
};
export const performanceLabels: Record<Performance, () => string> = {
  pending: () => tr('待核算'), hot: () => tr('畅销款'), potential: () => tr('潜力款'),
  loss: () => tr('亏损'), regular: () => tr('常规'),
};
