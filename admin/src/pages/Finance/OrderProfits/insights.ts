import type { AnalysisOrder, ProfitFees, ProfitGroup } from '@/services/profitability';
import { isLossProduct } from '@/services/profitability';

export const feeKeys = ['productCost', 'freight', 'refund', 'platformFee', 'advertisingFee', 'warehouseFee'] as const;
export type FeeKey = keyof ProfitFees;
export type Signal = { fee: FeeKey; share: number; median: number; sample: number };

export function shareBps(amount: number, revenue: number): number | null {
  if (!Number.isSafeInteger(amount) || !Number.isSafeInteger(revenue) || revenue <= 0) return null;
  const result = Number(BigInt(amount) * BigInt(10000) / BigInt(revenue));
  return Number.isSafeInteger(result) ? result : null;
}

// Local univariate k-NN (k=5). A sorted sliding neighborhood avoids an N²
// distance matrix. Never mix currencies, missing amounts or zero denominators.
export function expenseSignals(orders: AnalysisOrder[]) {
  const peers = new Map<string, { id: string; fees: ProfitFees; revenue: number }[]>();
  for (const row of orders) {
    if (row.verifiedProfitMinor == null || !row.fees || row.verifiedRevenueMinor == null || row.verifiedRevenueMinor <= 0) continue;
    const sample = peers.get(row.currency) ?? [];
    sample.push({ id: row.orderId, revenue: row.verifiedRevenueMinor, fees: row.fees });
    peers.set(row.currency, sample);
  }
  const signals = new Map<string, Signal[]>();
  let eligible = 0;
  for (const sample of peers.values()) {
    if (sample.length < 12) continue;
    eligible += sample.length;
    for (const fee of feeKeys) {
      const points = sample.flatMap((row) => {
        const value = shareBps(row.fees[fee], row.revenue);
        return value == null ? [] : [{ id: row.id, value }];
      }).sort((a, b) => a.value - b.value);
      if (points.length < 12) continue;
      const median = points[Math.floor(points.length / 2)].value;
      const distances = points.map(({ value }, index) => points.slice(Math.max(0, index - 5), index + 6)
        .map((p) => Math.abs(p.value - value)).sort((a, b) => a - b)[5]);
      const typical = [...distances].sort((a, b) => a - b)[Math.floor(points.length / 2)];
      points.forEach(({ id, value }, index) => {
        if (value - median < 500 || distances[index] < Math.max(500, typical * 3)) return;
        const hits = signals.get(id) ?? [];
        hits.push({ fee, share: value, median, sample: points.length });
        signals.set(id, hits);
      });
    }
  }
  return { signals, eligible };
}

export type Performance = 'hot' | 'potential' | 'loss' | 'pending' | 'regular';
export function productPerformance(rows: ProfitGroup[]) {
  const samples = new Map<string, number[]>();
  for (const row of rows) {
    if (row.pendingCount || row.verifiedProfitMinor == null || !row.verifiedUnits) continue;
    const sample = samples.get(row.currency) ?? [];
    sample.push(row.verifiedUnits);
    samples.set(row.currency, sample);
  }
  const thresholds = new Map<string, number>();
  for (const [currency, units] of samples) {
    units.sort((a, b) => b - a);
    if (units.length >= 5) thresholds.set(currency, units[Math.ceil(units.length / 5) - 1]);
  }
  return (row: ProfitGroup): Performance => {
    if (row.pendingCount || row.verifiedProfitMinor == null) return 'pending';
    if (isLossProduct(row)) return 'loss';
    const threshold = thresholds.get(row.currency);
    if (row.verifiedProfitMinor > 0 && threshold != null && (row.verifiedUnits ?? 0) >= threshold && row.verifiedCount >= 3) return 'hot';
    if (row.verifiedCount >= 2 && row.marginBps != null && row.marginBps >= 2000) return 'potential';
    return 'regular';
  };
}

export function dailyChange(date: string | undefined, previous: string | undefined, amount: number | null, prior: number | null) {
  if (!date || !previous || Date.parse(date) - Date.parse(previous) !== 86400000 || amount == null || prior == null) return null;
  const delta = amount - prior;
  return Number.isSafeInteger(delta) ? delta : null;
}
