import { describe, expect, it } from 'vitest';
import type { ProfitAnalysis } from '@/types/profitAnalysis';
import type { ReplenishmentSuggestion } from '@/services/procurement';
import { indexProfit, operatingAdvice, profitWindow, type AdviceSnapshot } from './operatingAdvice';

const row: ReplenishmentSuggestion = {
  warehouseId: 'w', warehouseName: 'East', warehouseCode: 'E', productId: 'p', productTitle: 'A',
  productSkuId: 'blue', skuCode: 'B', skuName: 'Blue', status: 'actionable', availableStock: 2,
  safetyStock: 4, warningStock: 10, inTransitTransfer: 1, pendingPurchase: 0, minOrderQty: 4,
  unitCostMinor: 60, currency: 'USD', leadTimeDays: 7, deficit: 7, suggestedQuantity: 8, suggestionHash: 'snapshot',
  inventoryOnHandTotal: 2, inventorySellableTotal: 2, inventoryBalanceCount: 1,
  supplierOptions: [{ supplierId: 's', supplierSkuId: 'bs', supplierName: 'Supplier', minOrderQty: 4,
    unitCostMinor: 60, currency: 'USD', leadTimeDays: 7 }],
  analysis: { days: 30, risk: 'lead_shortfall', outbound: 60, leadTimeDays: 7, leadDemand: 14, leadGap: 15, referenceQuantity: 16 },
};
const snapshot: AdviceSnapshot = { warehouseId: 'w', asOf: '2026-12-24T00:00:00Z', days: 30, rows: [row] };

function report(profit = 25, units = 30, currency = 'CNY'): ProfitAnalysis {
  const data: ProfitAnalysis = { formulaVersion: 'order_profit_estimate_v6', calculatedAt: snapshot.asOf,
    orders: [], groups: { sku: [], shop: [], product: [], platform: [] } };
  for (const [i, count] of [units, 15, 10, 7, 5].entries()) {
    const key = i ? `other-${i}` : 'blue';
    const orderIds = [1, 2, 3].map((n) => `${currency}-${i}-${n}`);
    for (const orderId of orderIds) data.orders.push({ orderId, orderNo: orderId, currency, verifiedRevenueMinor: 100,
      verifiedProfitMinor: profit, marginBps: profit * 100, grossMarginBps: 5000,
      fees: { productCost: 100 - profit, freight: 0, refund: 0, platformFee: 0, warehouseFee: 0, advertisingFee: 0 } });
    data.groups.sku.push({ key, label: key, currency, orderIds, verifiedCount: 3, verifiedUnits: count,
      pendingCount: 0, verifiedRevenueMinor: 300, verifiedProfitMinor: profit * 3, marginBps: profit * 100,
      unattributedOrderIds: [] });
  }
  return data;
}

describe('warehouse operating advice', () => {
  it('aligns adjacent UTC periods with the inclusive profit API and refuses invalid scopes', () => {
    expect(profitWindow(snapshot)).toEqual({ warehouseId: 'w', start: '2026-11-24T00:00:00.000000Z', end: '2026-12-23T23:59:59.999999Z' });
    expect(profitWindow(snapshot, true)?.end).toBe('2026-11-23T23:59:59.999999Z');
    expect(profitWindow({ ...snapshot, asOf: '2026-12-24T00:00:00.12345678Z' })?.end).toBe('2026-12-24T00:00:00.123455Z');
    expect(profitWindow({ ...snapshot, asOf: '2026-02-30T00:00:00Z' })).toBeUndefined();
    expect(profitWindow({ ...snapshot, warehouseId: '' })).toBeUndefined();
  });

  it('ranks across all SKU peers, not just the current page, and prioritizes losses over shortages', () => {
    const advice = (data: ProfitAnalysis) => operatingAdvice(snapshot, indexProfit(data)!)[0];
    expect(advice(report()).kind).toBe('shortage');
    expect(advice(report(-1)).kind).toBe('hotLoss');
    expect(advice(report(-1, 15)).kind).toBe('hotLoss');
    expect(advice(report(-1, 10)).kind).toBe('loss');
    const incomplete = report();
    incomplete.groups.sku[0].pendingCount = 1;
    expect(advice(incomplete)).toMatchObject({ kind: 'review', group: undefined });
    const inconsistent = report();
    inconsistent.orders[0].fees = undefined;
    expect(advice(inconsistent).kind).toBe('review');
    const invalidCurrency = report();
    invalidCurrency.groups.sku[0].currency = '???';
    expect(advice(invalidCurrency)).toMatchObject({ kind: 'review', currency: '', group: undefined });
    const duplicate = report();
    duplicate.groups.sku[1].orderIds = duplicate.groups.sku[0].orderIds;
    expect(indexProfit(duplicate)).toBeUndefined();
    const sparse = report();
    sparse.groups.sku.pop();
    expect(advice(sparse).kind).toBe('gap');
  });

  it('does not infer demand from missing sales or merge different currency samples', () => {
    const data = report();
    const other = report(-1, 30, 'USD');
    data.orders.push(...other.orders);
    data.groups.sku.push(...other.groups.sku);
    const entries = operatingAdvice(snapshot, indexProfit(data)!, indexProfit(report(10, 12))!);
    expect(entries.map(({ currency, kind, priorUnits }) => [currency, kind, priorUnits])).toEqual([
      ['USD', 'hotLoss', undefined], ['CNY', 'review', 12],
    ]);
    expect(entries[0].change).toBeUndefined();
    expect(entries[1].change).toBe(18);
    expect(indexProfit({ ...data, allocationVersion: 'sales_units_v1' })).toBeUndefined();
    expect(indexProfit({ ...data, orders: [...data.orders, data.orders[0]] })).toBeUndefined();
    const none = indexProfit({ ...data, orders: [], groups: { ...data.groups, sku: [] } })!;
    expect(operatingAdvice(snapshot, none)[0].kind).toBe('review');
    const slow: ReplenishmentSuggestion = { ...row, analysis: { days: 90, risk: 'slow_moving', outbound: 0 } };
    expect(operatingAdvice({ ...snapshot, days: 90, rows: [slow] }, none)[0].kind).toBe('slow');
    expect(operatingAdvice({ ...snapshot, rows: [slow] }, none)[0].kind).toBe('review');
  });

  it('requires verified availability and supplier evidence for expansion recommendations', () => {
    const covered: ReplenishmentSuggestion = { ...row, availableStock: 30, status: 'not_needed',
      analysis: { ...row.analysis!, risk: 'covered', leadGap: 0, referenceQuantity: 0 } };
    const current = indexProfit(report(25, 10))!;
    const suggest = (patch: Partial<ReplenishmentSuggestion>) =>
      operatingAdvice({ ...snapshot, rows: [{ ...covered, ...patch }] }, current)[0].kind;
    expect(suggest({})).toBe('potential');
    expect(suggest({ warehouseId: 'other' })).toBe('review');
    expect(suggest({ supplierOptions: [] })).toBe('review');
    expect(suggest({ analysis: { risk: 'short_history', days: 30 } })).toBe('review');
    expect(suggest({ status: 'blocked_inventory_mismatch' })).toBe('review');
  });
});
