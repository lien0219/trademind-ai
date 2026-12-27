import { describe, expect, it } from 'vitest';
import type { AnalysisOrder, ProfitGroup } from '@/services/profitability';
import { dailyChange, expenseSignals, productPerformance, shareBps } from './insights';

const sample = (id: number, freight: number, currency = 'CNY'): AnalysisOrder => ({
  orderId: String(id), orderNo: `test-${id}`, currency, verifiedRevenueMinor: 10000,
  verifiedProfitMinor: 8000 - freight, marginBps: 8000 - freight, grossMarginBps: 8000,
  fees: { productCost: 2000, refund: 0, platformFee: 0, advertisingFee: 0, warehouseFee: 0, freight },
});

describe('read-only business insights', () => {
  it('isolates cost share outliers by currency and never mixes incomplete records or zero revenue', () => {
    const peers = Array.from({ length: 11 }, (_, id) => sample(id, 200));
    const invalid = [sample(20, 9000, 'USD'), { ...sample(21, 3000), verifiedProfitMinor: null },
      { ...sample(22, 0), verifiedRevenueMinor: 0 }, { ...sample(23, 200), fees: undefined }];
    expect(expenseSignals([...peers, ...invalid]).eligible).toBe(0);
    const result = expenseSignals([...peers, sample(12, 900), ...invalid]);
    expect(result.eligible).toBe(12);
    expect([...result.signals.entries()]).toEqual([['12', [{ fee: 'freight', share: 900, median: 200, sample: 12 }]]]);
    expect(expenseSignals([...peers, sample(12, 699)]).signals.size).toBe(0);
  });

  it('keeps incomplete or simulated profit out of performance labels', () => {
    const groups: ProfitGroup[] = [10, 8, 6, 4, 2].map((units) => ({
      key: `${units}`, label: '', verifiedUnits: units, verifiedCount: 3, pendingCount: 0,
      orderIds: [], unattributedOrderIds: [], currency: 'CNY', verifiedRevenueMinor: 100,
      verifiedProfitMinor: 23, marginBps: 2300,
    }));
    const classify = productPerformance(groups);
    expect(classify(groups[0])).toBe('hot');
    expect(classify(groups[1])).toBe('potential');
    expect(classify({ ...groups[1], currency: 'USD', marginBps: 150 })).toBe('regular');
    expect(classify({ ...groups[0], verifiedProfitMinor: -1 })).toBe('loss');
    expect(classify({ ...groups[0], pendingCount: 1, allocatedProfitMinor: 800 })).toBe('pending');
  });

  it('distinguishes a verified zero from an unknown comparison day', () => {
    expect(shareBps(1, 0)).toBeNull();
    expect(shareBps(Number.MAX_SAFE_INTEGER, Number.MAX_SAFE_INTEGER)).toBe(10000);
    expect(dailyChange('2026-12-02', '2026-12-01', 0, 0)).toBe(0);
    expect(dailyChange('2026-12-03', '2026-12-01', 500, 0)).toBeNull();
    expect(dailyChange('2026-12-02', '2026-12-01', 500, null)).toBeNull();
  });
});
