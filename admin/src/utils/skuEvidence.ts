import type { AnalysisOrder, ProfitFees, ProfitGroup } from '@/types/profitAnalysis';

export const feeKeys = ['productCost', 'freight', 'refund', 'platformFee', 'advertisingFee', 'warehouseFee'] as const;
const safe = (value: unknown): value is number => Number.isSafeInteger(value);

// SKU only. Reconcile every direct member against the same report before
// using its historical expenses. Never substitute an allocation or a quote.
export function verifiedSkuBasis(group: ProfitGroup, orders: ReadonlyMap<string, AnalysisOrder>) {
  const { verifiedUnits, verifiedProfitMinor, verifiedRevenueMinor, orderIds } = group;
  if (!group.key || !group.currency || group.pendingCount !== 0 || group.unattributedOrderIds?.length !== 0 ||
      !safe(verifiedUnits) || verifiedUnits <= 0 || !safe(verifiedProfitMinor) || !safe(verifiedRevenueMinor) ||
      !orderIds?.length || orderIds.length !== group.verifiedCount || new Set(orderIds).size !== orderIds.length) return;
  const totals = { productCost: 0n, freight: 0n, refund: 0n, platformFee: 0n, advertisingFee: 0n, warehouseFee: 0n };
  let revenue = 0n;
  let expenses = 0n;
  for (const id of orderIds) {
    const row = orders.get(id);
    if (!id || !row?.fees || row.orderId !== id || row.currency !== group.currency || row.pendingReason || row.gaps?.length ||
        !safe(row.verifiedRevenueMinor) || row.verifiedRevenueMinor <= 0 || !safe(row.verifiedProfitMinor)) return;
    let cost = 0n;
    for (const key of feeKeys) {
      const amount = row.fees[key];
      if (!safe(amount) || (amount < 0 && key !== 'platformFee')) return;
      cost += BigInt(amount);
      totals[key] += BigInt(amount);
    }
    if (BigInt(row.verifiedRevenueMinor) - cost !== BigInt(row.verifiedProfitMinor)) return;
    revenue += BigInt(row.verifiedRevenueMinor);
    expenses += cost;
  }
  if (revenue !== BigInt(verifiedRevenueMinor) || revenue - expenses !== BigInt(verifiedProfitMinor) ||
      expenses < 0n || !safe(Number(expenses)) || feeKeys.some((key) => !safe(Number(totals[key])))) return;
  const units = BigInt(verifiedUnits);
  const fees = Object.fromEntries(feeKeys.map((key) => [key, Number(totals[key])])) as ProfitFees;
  return { units, expenses, fees, average: Number((revenue + units / 2n) / units), breakEven: Number((expenses + units - 1n) / units) };
}
