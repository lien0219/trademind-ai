import { describe, expect, it } from 'vitest';
import { EMPTY_SUMMARY } from '@/constants/dashboardDefaults';
import type { CurrencyOverview, ProfitGroup, ProfitPeriod } from '@/types/profitAnalysis';
import { analysisLink, dailySeries, productDistribution, rankedGroups, reportingWindow } from './report';

const day: ProfitPeriod = {
  date: '2026-12-31', verifiedCount: 1, pendingCount: 0, verifiedRevenueMinor: 100, verifiedProfitMinor: 0,
  marginBps: 0, grossMarginBps: 0,
  fees: { productCost: 90, freight: 10, refund: 0, platformFee: 0, warehouseFee: 0, advertisingFee: 0 },
};
const pending: ProfitPeriod = {
  date: '2027-01-02', verifiedCount: 0, pendingCount: 1, verifiedRevenueMinor: null, verifiedProfitMinor: null,
  marginBps: null, grossMarginBps: null,
};
const overview: CurrencyOverview = {
  ...day, pendingCount: 1, currency: 'CNY', days: [day, pending], completeBps: 5000,
  gapCounts: {}, knownPendingRevenueMinor: null, unknownRevenueCount: 1,
};
const group = (key: string, verifiedUnits: number, profit: number, currency = 'CNY'): ProfitGroup => ({
  key, label: key, currency, verifiedUnits, verifiedCount: 1, pendingCount: 0, verifiedProfitMinor: profit,
  verifiedRevenueMinor: 100, marginBps: profit * 100, orderIds: [key], unattributedOrderIds: [],
});

describe('dashboard', () => {
  it('plots mutually exclusive statuses and keeps other products separate from drafts', () => {
    const summary = { ...EMPTY_SUMMARY, totalProducts: 10, draftProducts: 5, readyProducts: 1, draftTotal: 6, publishedProducts: 2 };
    expect(productDistribution(summary, {}).parts?.map(({ value }) => value)).toEqual([5, 1, 2, 0, 2]);
    expect(productDistribution(EMPTY_SUMMARY, {}).parts?.map(({ value }) => value)).toEqual([0, 0, 0, 0]);
    expect(productDistribution({ ...summary, totalProducts: 7 }, {})).toEqual({ issue: 'unavailable' });
    for (const issue of ['partial', 'unavailable', 'restricted'] as const) {
      expect(productDistribution(summary, { draftProducts: issue })).toEqual({ issue });
      expect(productDistribution(summary, { totalProducts: issue })).toEqual({ issue });
    }
  });

  it('uses UTC calendar boundaries for the partial last day and preserves the financial scope on drill-down', () => {
    const now = Date.parse('2027-01-02T02:35:00Z');
    const { start, end, dates } = reportingWindow('invalid', now);
    expect(start).toBe('2026-12-27T00:00:00.000Z');
    expect(end).toBe('2027-01-02T02:35:00.000Z');
    expect(dates).toHaveLength(7);
    expect(reportingWindow('1', now).dates).toEqual(['2027-01-02']);
    expect(reportingWindow('30', now).dates).toHaveLength(30);
    const link = analysisLink({ start, end, platform: 'amazon', shopId: 'store' }, 'CNY', { profitDimension: 'product' });
    expect(Object.fromEntries(new URL(link, 'https://example.test').searchParams)).toEqual({
      view: 'analysis', profitDimension: 'product', start, end, currency: 'CNY', shopId: 'store', platform: 'amazon',
    });
  });

  it('includes the full last UTC day, caps today at now and rejects broken or future ranges', () => {
    const now = Date.parse('2027-01-02T10:00:00Z');
    const custom = (from?: string, through?: string) => reportingWindow('30', now, from, through);
    expect(custom('2024-02-29', '2024-02-29')).toMatchObject({
      valid: true, start: '2024-02-29T00:00:00.000Z', end: '2024-02-29T23:59:59.999999Z', dates: ['2024-02-29'],
    });
    expect(custom('2026-12-31', '2027-01-02').end).toBe('2027-01-02T10:00:00.000Z');
    for (const range of [custom('2026-12-31'), custom(undefined, '2026-12-31'), custom('2026-02-29', '2026-03-01'),
      custom('2026-12-31', '2026-12-30'), custom('2026-12-31', '2027-01-03')]) {
      expect(range.valid).toBe(false);
      expect(range.dates).toHaveLength(0);
    }
  });

  it('groups long spans without dropping the final partial bucket or inventing empty periods', () => {
    const period = reportingWindow(undefined, Date.parse('2027-01-03'), '2026-11-02', '2027-01-02');
    const series = dailySeries(overview, period);
    expect(period.step).toBe(7);
    expect(period.tail).toBe(6);
    expect(series?.[0].day).toBeUndefined();
    expect(series?.at(-1)?.label).toBe('2026-12-28 – 2027-01-02');
    expect(series?.at(-1)?.day).toMatchObject({ verifiedCount: 1, pendingCount: 1, verifiedProfitMinor: 0 });
    expect(reportingWindow(undefined, Date.parse('2027-01-03'), '2010-01-01', '2027-01-02').dates.length).toBeLessThanOrEqual(45);
  });

  it('keeps actual zero, missing days, and pending amounts distinct and rejects contradictory days', () => {
    const period = reportingWindow(undefined, Date.parse('2027-01-03'), '2026-12-31', '2027-01-02');
    expect(dailySeries(overview, period)?.map(({ day }) => day?.verifiedProfitMinor)).toEqual([0, undefined, null]);
    for (const days of [[day], [day, day], [day, { ...pending, date: '2027-01-03' }],
      [{ ...day, verifiedProfitMinor: 2 }, pending], [day, { ...pending, verifiedProfitMinor: 0 }]]) {
      expect(dailySeries({ ...overview, days }, period)).toBeUndefined();
    }
    expect(dailySeries({ ...overview, verifiedRevenueMinor: 220 }, period)).toBeUndefined();
  });

  it('ranks only attributable verified values of the selected currency without mutating the report', () => {
    const groups = [group('b', 4, 20), group('a', 10, -5), group('c', 15, 90, 'JPY'), group('', 99, 99)];
    expect(rankedGroups(groups, 'product', 'CNY').map((item) => item.key)).toEqual(['a', 'b']);
    expect(rankedGroups(groups, 'shop', 'CNY').map((item) => item.key)).toEqual(['b', 'a']);
    expect(groups[0].key).toBe('b');
    expect(() => rankedGroups([group('x', -1, 2)], 'product', 'CNY')).toThrow();
    expect(() => rankedGroups([groups[0], groups[0]], 'shop', 'CNY')).toThrow();
  });
});
