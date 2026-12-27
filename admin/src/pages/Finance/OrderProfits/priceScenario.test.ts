import { describe, expect, it } from 'vitest';
import type { AnalysisOrder, ProfitGroup } from '@/services/profitability';
import { priceBasis, priceTarget } from './priceScenario';
import { readProfitView } from './profitView';

const row: AnalysisOrder = {
  orderId: '1', orderNo: 'SO-A', currency: 'JPY', verifiedRevenueMinor: 100, verifiedProfitMinor: -1,
  fees: { productCost: 90, platformFee: -4, warehouseFee: 0, advertisingFee: 5, freight: 9, refund: 1 },
  marginBps: -100, grossMarginBps: 909,
};
const group: ProfitGroup = {
  key: 'sku', label: 'Red', currency: 'JPY', verifiedUnits: 3, orderIds: ['1'], unattributedOrderIds: [],
  verifiedCount: 1, pendingCount: 0, verifiedProfitMinor: -1, verifiedRevenueMinor: 100, marginBps: -100,
};
const basis = (patch: Partial<ProfitGroup> = {}, order = row) => priceBasis({ ...group, ...patch }, new Map([['1', order]]));

describe('SKU price scenarios', () => {
  it('uses signed expenses and rounds up once, independent of allocation totals', () => {
    const sample = basis({ allocatedProfitMinor: 800 })!;
    expect(sample).toMatchObject({ average: 33, breakEven: 34, fees: { platformFee: -4 } });
    expect(priceTarget(sample, 20)).toEqual({ price: 43, profit: 28 });
    expect(priceTarget(sample, 0)).toEqual({ price: 34, profit: 1 });
    for (const bad of [null, -1, 1.5, 100, NaN]) expect(priceTarget(sample, bad)).toBeUndefined();
    expect(priceTarget({ ...sample, expenses: BigInt(Number.MAX_SAFE_INTEGER) }, 99)).toBeUndefined();
  });

  it('rejects missing, mixed, duplicated, simulated or inconsistent evidence', () => {
    expect(basis({ verifiedUnits: 0 })).toBeUndefined();
    expect(basis({ currency: 'USD' })).toBeUndefined();
    expect(basis({ unattributedOrderIds: ['1'] })).toBeUndefined();
    expect(basis({ orderIds: ['1', '1'], verifiedCount: 2 })).toBeUndefined();
    expect(basis({ verifiedProfitMinor: 0 })).toBeUndefined();
    expect(basis({ pendingCount: 1, allocatedProfitMinor: 500 })).toBeUndefined();
    expect(basis({}, { ...row, fees: undefined })).toBeUndefined();
    expect(basis({}, { ...row, fees: { ...row.fees!, freight: 0 } })).toBeUndefined();
  });
});

describe('profit analysis links', () => {
  it('restores filters without granting allocation consent or accepting arbitrary keys', () => {
    expect(readProfitView({ profitDimension: 'sku', profitFocus: 'exceptions', profitGap: 'freight' }, false))
      .toMatchObject({ dimension: 'sku', focus: 'exceptions', gap: 'freight' });
    expect(readProfitView({ profitFocus: 'allocation' }, false).focus).toBe('all');
    expect(readProfitView({ profitFocus: 'allocation' }, true).focus).toBe('allocation');
    expect(readProfitView({ profitFocus: 'exceptions', profitGap: 'constructor', grossThreshold: '0',
      profitPerformance: '__proto__', profitDimension: 'other' }, false))
      .toMatchObject({ dimension: 'shop', gap: undefined, performance: undefined, threshold: 10 });
  });
});
