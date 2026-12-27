import { describe, expect, it } from 'vitest';
import type { PurchasePayable, SupplierStatement } from '@/services/payables';
import { minorUnits, validPayable, validStatement } from './evidence';

const order: PurchasePayable = {
  purchaseOrderId: 'po', purchaseOrderNo: 'PO-1', supplierId: 'supplier', status: 'unconfirmed', currency: 'CNY',
  version: 'a'.repeat(64), ageDays: 0, overdueDays: 0, receivedMinor: '2500', returnedMinor: '0',
  paidMinor: null, outstandingMinor: null, creditMinor: null,
  receipts: [{ id: 'receipt', number: 'GR-1', amountMinor: '2500', at: '2026-01-01T00:00:00Z' }],
};
const check = (row: PurchasePayable) => validPayable(row, 'po', 'supplier', 'CNY');

describe('purchase payables', () => {
  it('converts exact procurement hundredths without floating point or implicit zero', () => {
    expect(minorUnits('0')).toBe('0');
    expect(minorUnits('0.1')).toBe('10');
    expect(minorUnits('92233720368547758.07')).toBe('9223372036854775807');
    for (const value of ['', '1.001', '-1', '1e2', '92233720368547758.08']) expect(minorUnits(value)).toBeUndefined();
  });
  it('rejects unverifiable balances, wrong suppliers and mismatched source sums', () => {
    expect(check(order)).toBe(true);
    expect(check({ ...order, paidMinor: '0' })).toBe(false);
    expect(check({ ...order, supplierId: 'other' })).toBe(false);
    expect(check({ ...order, receivedMinor: '2501' })).toBe(false);
    expect(check({ ...order, returnedMinor: '1' })).toBe(false);
    expect(check({ ...order, status: 'open', dueDate: '2027-01-01', outstandingMinor: '2500', paidMinor: '0', creditMinor: '0' })).toBe(false);
  });
  it('verifies per-currency totals, never offsets excess payments or duplicates an order', () => {
    const row: PurchasePayable = { ...order, status: 'open', paidMinor: '0', creditMinor: '0', outstandingMinor: '2500', dueDate: '2027-01-01' };
    const statement: SupplierStatement = { supplierId: 'supplier', asOf: '2026-01-01T00:00:00Z', unconfirmed: 0, blocked: 0,
      orders: [row, { ...row, purchaseOrderId: 'po2', returnedMinor: '100', paidMinor: '2500', status: 'credit', outstandingMinor: '0', creditMinor: '100' }],
      currencies: [{ currency: 'CNY', count: 2, outstandingMinor: '2500', creditMinor: '100', overdueMinor: '0' }] };
    expect(validStatement(statement, 'supplier')).toBe(true);
    expect(validStatement({ ...statement, orders: [row, row] }, 'supplier')).toBe(false);
    expect(validStatement({ ...statement, currencies: [] }, 'supplier')).toBe(false);
    expect(validStatement({ ...statement, currencies: [{ ...statement.currencies[0], outstandingMinor: '2400' }] }, 'supplier')).toBe(false);
  });
});
