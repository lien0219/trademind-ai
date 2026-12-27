import { describe, expect, it } from 'vitest';
import type { CurrencyOverview, ProfitAnalysis } from '@/types/profitAnalysis';
import { checkedOverview, periodDelta, reportPeriod } from './reportSummary';

const now = Date.parse('2026-12-24T03:04:05.123Z');

describe('operating calendar', () => {
  it('uses inclusive, nonoverlapping endpoints for weeks crossing the year', () => {
    const result = reportPeriod('week', '2026-01-01', 'Asia/Shanghai', now)!;
    expect(result.first).toBe('2025-12-29');
    expect(result.last).toBe('2026-01-04');
    expect(result.current).toEqual({ start: '2025-12-28T16:00:00.000Z', end: '2026-01-04T15:59:59.999999Z' });
    expect(result.previous.end).toBe('2025-12-28T15:59:59.999999Z');
  });

  it('uses the previous local cutoff for a partial day or week', () => {
    const day = reportPeriod('day', undefined, 'America/New_York', now)!;
    expect(day.today).toBe('2026-12-23');
    expect(day.current).toEqual({ start: '2026-12-23T05:00:00.000Z', end: '2026-12-24T03:04:05.123Z' });
    expect(day.previous.end).toBe('2026-12-23T03:04:05.123Z');
    const week = reportPeriod('week', '2026-12-21', 'Asia/Shanghai', now)!;
    expect(week.partial).toBe(true);
    expect(week.last).toBe('2026-12-24');
    expect(week.previous).toEqual({ start: '2026-12-13T16:00:00.000Z', end: '2026-12-17T03:04:05.123Z' });
  });

  it('honors 23 and 25 hour calendar days instead of subtracting fixed hours', () => {
    const zone = 'America/New_York';
    expect(reportPeriod('day', '2026-03-08', zone, now)?.current).toEqual({
      start: '2026-03-08T05:00:00.000Z', end: '2026-03-09T03:59:59.999999Z',
    });
    expect(reportPeriod('day', '2026-11-01', zone, now)?.current).toEqual({
      start: '2026-11-01T04:00:00.000Z', end: '2026-11-02T04:59:59.999999Z',
    });
    for (const date of ['2026-02-30', '2025-13-01', 'yesterday', '2026-12-25']) {
      expect(reportPeriod('day', date, zone, now)).toBeUndefined();
    }
  });
});

const sample: CurrencyOverview = {
  currency: 'CNY', verifiedCount: 1, pendingCount: 1, knownPendingRevenueMinor: 0, unknownRevenueCount: 0,
  verifiedRevenueMinor: 100, verifiedProfitMinor: 0, completeBps: 5000, marginBps: 0, grossMarginBps: 1000,
  fees: { productCost: 90, warehouseFee: 5, platformFee: -5, advertisingFee: 0, refund: 0, freight: 10 },
  days: [], gapCounts: { freight: 1, productCost: 1 },
};
function overview(rows: CurrencyOverview[]): ProfitAnalysis {
  return { mode: 'overview', formulaVersion: 'order_profit_estimate_v6', overview: rows, calculatedAt: new Date(now).toISOString(),
    orders: [], groups: { shop: [], platform: [], sku: [], product: [] } };
}

describe('dashboard finance evidence', () => {
  it('distinguishes missing, zero, empty and invalid results', () => {
    const pending = { ...sample, currency: 'JPY', verifiedCount: 0, completeBps: 0, fees: undefined, marginBps: null,
      verifiedRevenueMinor: null, verifiedProfitMinor: null, grossMarginBps: null, knownPendingRevenueMinor: null, unknownRevenueCount: 1 };
    expect(checkedOverview(overview([sample, pending]))).toEqual([sample, pending]);
    expect(checkedOverview(overview([]))).toEqual([]);
    expect(checkedOverview(overview([sample, sample]))).toBeUndefined();
    expect(checkedOverview(overview([{ ...pending, verifiedProfitMinor: 0 }]))).toBeUndefined();
    expect(checkedOverview(overview([{ ...sample, fees: undefined }]))).toBeUndefined();
    expect(checkedOverview(overview([{ ...sample, verifiedProfitMinor: 10, marginBps: 1000 }]))).toBeUndefined();
    expect(checkedOverview(overview([{ ...sample, pendingCount: -1 }]))).toBeUndefined();
    expect(checkedOverview({ ...overview([]), formulaVersion: 'unrecognized' })).toBeUndefined();
  });

  it('reports a real zero delta but never makes one from a missing or overflowing amount', () => {
    expect(periodDelta(0, 0)).toBe(0);
    expect(periodDelta(0, -8)).toBe(8);
    expect(periodDelta(0, null)).toBeUndefined();
    expect(periodDelta(Number.MAX_SAFE_INTEGER, -1)).toBeUndefined();
  });
});
