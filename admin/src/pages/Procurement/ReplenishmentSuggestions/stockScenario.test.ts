import { describe, expect, it } from 'vitest';
import { stockScenario } from './stockScenario';

const row: Parameters<typeof stockScenario>[0] = {
  status: 'actionable', availableStock: 2, inTransitTransfer: 1, pendingPurchase: 2, safetyStock: 4,
  analysis: { days: 7, outbound: 14, risk: 'lead_shortfall', leadTimeDays: 7, leadDemand: 14, leadGap: 13, referenceQuantity: 16 },
  supplierOptions: [{ supplierId: 'a', supplierSkuId: 'sku', supplierName: 'A', currency: 'USD', unitCostMinor: 15,
    minOrderQty: 4, leadTimeDays: 7 }],
};
const asOf = '2026-12-24T00:00:00Z';

describe('warehouse demand scenarios', () => {
  it('uses the snapshot clock, a safety floor and independent arrival cases, without changing the suggestion', () => {
    expect(stockScenario(row, asOf, 0, 0)).toEqual({ safety: 4, withArrivals: 16, withoutArrivals: 16,
      depletion: Date.parse('2026-12-25T00:00:00Z') });
    expect(stockScenario(row, asOf, 50, 3)).toEqual({ safety: 9, withArrivals: 28, withoutArrivals: 28,
      depletion: Date.parse('2026-12-24T16:00:00Z') });
    expect(stockScenario(row, undefined, 0, 4)).toEqual({ safety: 8, withArrivals: 20, withoutArrivals: 20, depletion: undefined });
    expect(stockScenario(row, asOf, 0, 3)).toMatchObject({ withArrivals: 16, withoutArrivals: 20 });
    expect(row.analysis?.referenceQuantity).toBe(16);
  });

  it('does not guess missing history, mismatched ledgers, suppliers, rounded values or excessive quantities', () => {
    const calc = (patch: Partial<typeof row>) => stockScenario({ ...row, ...patch }, asOf, 0, 0);
    expect(calc({ analysis: { days: 30, risk: 'short_history' } })).toBeUndefined();
    expect(calc({ analysis: { ...row.analysis!, outbound: 0 } })).toBeUndefined();
    expect(calc({ analysis: { ...row.analysis!, leadGap: 14 } })).toBeUndefined();
    expect(calc({ analysis: { ...row.analysis!, referenceQuantity: 15 } })).toBeUndefined();
    expect(calc({ status: 'blocked_inventory_mismatch' })).toBeUndefined();
    expect(calc({ supplierOptions: [...row.supplierOptions, ...row.supplierOptions] })).toBeUndefined();
    expect(calc({ availableStock: -1 })).toBeUndefined();
    expect(stockScenario(row, asOf, 201, 0)).toBeUndefined();
    expect(stockScenario(row, asOf, 0, null)).toBeUndefined();
    expect(stockScenario({ ...row, analysis: { ...row.analysis!, outbound: 500000, leadDemand: 500000,
      leadGap: 499999, referenceQuantity: 500000 } }, asOf, 200, 0)).toBeUndefined();
  });
});
