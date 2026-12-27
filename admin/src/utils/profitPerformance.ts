import type { ProfitGroup } from '@/types/profitAnalysis';

export type Performance = 'hot' | 'potential' | 'loss' | 'pending' | 'regular';
export function volumeRank(rows: ProfitGroup[]) {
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
  return (row: ProfitGroup) => {
    const threshold = thresholds.get(row.currency);
    const leader = threshold != null && (row.verifiedUnits ?? 0) >= threshold && row.verifiedCount >= 3;
    return { threshold, leader };
  };
}

export function productPerformance(rows: ProfitGroup[], rank = volumeRank(rows)) {
  return (row: ProfitGroup): Performance => {
    if (row.pendingCount || row.verifiedProfitMinor == null) return 'pending';
    if (row.pendingCount === 0 && row.verifiedProfitMinor < 0) return 'loss';
    if (row.verifiedProfitMinor > 0 && rank(row).leader) return 'hot';
    if (row.verifiedCount >= 2 && row.marginBps != null && row.marginBps >= 2000) return 'potential';
    return 'regular';
  };
}
