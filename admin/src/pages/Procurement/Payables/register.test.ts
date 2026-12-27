import { describe, expect, it } from 'vitest';
import type { PayableRegister, RegisterOrder } from '@/services/payables';
import { ageKeys, matches, spending, totalsByCurrency, validRegister } from './register';

const asOf = '2026-12-26T22:00:00Z';
const order: RegisterOrder = {
  supplierId: 'vendor', purchaseOrderId: 'a', purchaseOrderNo: 'order-a', warehouseId: 'east', currency: 'CNY',
  status: 'open', dueDate: '2027-01-02', ageDays: 30, overdueDays: 0, receivedMinor: '10000', returnedMinor: '0',
  paidMinor: '4000', outstandingMinor: '6000', creditMinor: '0', openingMinor: '1000',
  payments: { '2026-11': '500', '2026-12': '2500' }, productId: 'p', productTitle: 'A',
};
const report: PayableRegister = { asOf, orders: [order], total: 1,
  counts: { nextSeven: 1, overdue: 0, dueToday: 0, unconfirmed: 0, credit: 0, blocked: 0 } };

describe('purchase payables workspace', () => {
  it('verifies scope, counts, dates and payment reconciliation before displaying any totals', () => {
    expect(validRegister(report, { warehouseId: 'east' })).toBe(true);
    expect(validRegister(report, { supplierId: 'other' })).toBe(false);
    expect(validRegister({ ...report, total: 2 }, {})).toBe(false);
    expect(validRegister({ ...report, counts: { ...report.counts, nextSeven: 0 } }, {})).toBe(false);
    const invalid: Partial<RegisterOrder>[] = [{ dueDate: '2026-12-26' }, { openingMinor: null }, { payments: {} },
      { payments: { '2027-01': '3000' } }, { payments: { '2026-10': '-3000' } }, { creditMinor: '1000' }];
    for (const patch of invalid) {
      expect(validRegister({ ...report, orders: [{ ...order, ...patch }] }, {})).toBe(false);
    }
  });

  it('keeps today separate, includes the seventh and thirtieth UTC dates and partitions outstanding ages', () => {
    expect(matches(order, 'next7', asOf)).toBe(true);
    expect(matches({ ...order, status: 'due_today', dueDate: '2026-12-26' }, 'next7', asOf)).toBe(false);
    expect(matches({ ...order, dueDate: '2027-01-03' }, 'next7', asOf)).toBe(false);
    expect(matches({ ...order, dueDate: '2027-01-25' }, 'next30', asOf)).toBe(true);
    expect(matches({ ...order, dueDate: '2027-01-26' }, 'later', asOf)).toBe(true);
    expect([0, 30, 31, 60, 61, 90, 91].map((ageDays) => ageKeys.filter((key) => matches({ ...order, ageDays }, key, asOf))))
      .toEqual([['age0'], ['age0'], ['age31'], ['age31'], ['age61'], ['age61'], ['age91']]);
    expect(ageKeys.some((key) => matches({ ...order, outstandingMinor: '0' }, key, asOf))).toBe(false);
  });

  it('keeps currency and overpayment separate even for large balances', () => {
    const totals = totalsByCurrency([{ ...order, outstandingMinor: '9223372036854775807' }, order,
      { ...order, currency: 'USD' }, { ...order, status: 'credit', outstandingMinor: '0', creditMinor: '999' },
      { ...order, status: 'unconfirmed', outstandingMinor: null, creditMinor: null }]);
    expect(totals).toMatchObject([{ currency: 'CNY', outstanding: 9223372036854781807n, credit: 999n, count: 3 },
      { currency: 'USD', outstanding: 6000n }]);
  });

  it('excludes opening payments, preserves unattributed spend and traces a grouped order only once', () => {
    const mixed = { ...order, purchaseOrderId: 'b', payments: { '2026-12': '125' }, productId: undefined, productTitle: undefined };
    const rows = [order, mixed];
    expect(spending(rows, 'month').map((g) => [g.name, g.amount])).toEqual([['2026-12', 2625n], ['2026-11', 500n]]);
    expect(spending(rows, 'product').map((g) => [g.name, g.amount])).toEqual([['A', 3000n], [undefined, 125n]]);
    expect(spending(rows, 'warehouse', '2026-11')).toMatchObject([{ amount: 500n, orders: [order] }]);
    expect(spending(rows, 'supplier')).toMatchObject([{ amount: 3125n, orders: rows }]);
  });
});
