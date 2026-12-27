import { describe, expect, it } from 'vitest';
import type { Receivable } from '@/services/receivables';
import { currencyMinorExponent } from '@/services/profitability';
import { comparePlans, formatCash } from '@/utils/cashPlan';
import { parseReceipt, validHistory, validReceivable } from './evidence';
import { summarize } from './summary';

const day = '2026-12-26';
const sample: Receivable = {
  id: 'a', orderId: 'o', shopId: 's', orderNo: 'SO-1', shopName: 'A', platform: 'manual', status: 'matched', issues: [],
  currency: 'CNY', orderAmountMinor: 10000, orderGrossMinor: 10000, platformFeeMinor: 1000, settlementAmountMinor: 9000,
  transactionCount: 1, firstSettledAt: '2026-12-05T00:00:00Z', lastSettledAt: '2026-12-05T00:00:00Z', lastImportedAt: '2026-12-05T00:00:00Z',
  state: 'overdue', refundMinor: '500', netMinor: '8500', receivedMinor: '1000', outstandingMinor: '7500', excessMinor: '0',
  ageDays: 21, overdueDays: 1, openingMinor: '1000', installmentsMinor: '0', canRecord: true, dueDate: '2026-12-25', version: 'a'.repeat(64),
  entries: [{ id: '1', sequence: 1, currency: 'CNY', kind: 'confirm', actorId: 'a', reference: 'OPEN', refundTreatment: 'deduct',
    amountMinor: '1000', netMinor: '8500', reconciliationId: 'a', dueDate: '2026-12-25', createdAt: '2026-12-05T00:00:00Z' }],
};

describe('confirmed platform receivables', () => {
  it('does not round entered amounts or assume two decimals for all currencies', () => {
    expect(parseReceipt('1.23', 'CNY')).toBe('123');
    expect(parseReceipt('1.2', 'JPY')).toBeUndefined();
    expect(parseReceipt('1.234', 'KWD')).toBe('1234');
    expect(parseReceipt('1.2345', 'CLF')).toBe('12345');
    for (const bad of ['', '-1', '0.005', '1e2', '90071992547409.92']) expect(parseReceipt(bad, 'USD')).toBeUndefined();
  });
  it('checks ledger scope, payment sums, dates and refund treatment', () => {
    expect(validReceivable(sample, day)).toBe(true);
    expect(validHistory(sample)).toBe(true);
    expect(validHistory({ ...sample, entries: [] })).toBe(false);
    expect(validHistory({ ...sample, dueDate: '2026-12-24' })).toBe(false);
    expect(validHistory({ ...sample, netMinor: '9000' })).toBe(false);
    expect(validHistory({ ...sample, entries: [{ ...sample.entries![0], refundTreatment: 'included' }] })).toBe(false);
    expect(validReceivable({ ...sample, currency: 'JPY' }, day)).toBe(false);
    expect(validHistory({ ...sample, lastReceipt: '1' })).toBe(false);
    expect(validReceivable({ ...sample, outstandingMinor: '7600' }, day)).toBe(false);
    expect(validReceivable({ ...sample, state: 'unconfirmed' }, day)).toBe(false);
    expect(validReceivable({ ...sample, receivedMinor: null }, day)).toBe(false);
    expect(validReceivable({ ...sample, overdueDays: 0 }, day)).toBe(false);
    expect(validReceivable({ ...sample, netMinor: '9000', outstandingMinor: '8000' }, day)).toBe(true);
    expect(validReceivable({ ...sample, netMinor: '8000', outstandingMinor: '7000' }, day)).toBe(false);
  });
  it('counts only the filtered upcoming balances in each cumulative UTC window', () => {
    const report = summarize(['2026-12-26', '2027-01-02', '2027-01-25', '2027-01-26'].map((dueDate) =>
      ({ ...sample, dueDate, overdueDays: 0, state: 'partial' })), day);
    expect(report.totals[0].values.slice(-3).map(([, value]) => value)).toEqual(['CNY 75.00', 'CNY 150.00', 'CNY 225.00']);
  });
  it('keeps unverified and excess amounts out of outstanding balances', () => {
    const report = summarize([sample, { ...sample, state: 'review', netMinor: null, outstandingMinor: null },
      { ...sample, state: 'excess', receivedMinor: '9000', outstandingMinor: '0', excessMinor: '500', overdueDays: 0 }], day);
    expect(report.excluded).toBe(1);
    expect(report.totals[0].values.map(([, value]) => value)).toEqual(['CNY 170.00', 'CNY 100.00', 'CNY 75.00', 'CNY 5.00', 'CNY 75.00', 'CNY 0.00', 'CNY 0.00', 'CNY 0.00']);
  });
});

describe('confirmed cash differences', () => {
  const asOf = '2026-12-26T18:00:00Z';
  const values = { overdue: '9000', today: '20', nextSeven: '10', nextThirty: '25' };
  const counts = { overdue: 2, dueToday: 2, unconfirmed: 0, blocked: 0 };
  const ar = { asOf, total: 8, counts: { ...counts, review: 0, excess: 0 }, allStores: true, forecast: { JPY: values, KWD: values } };
  const ap = { asOf, total: 8, counts: { ...counts, nextSeven: 2, credit: 0 }, forecast: { JPY: { ...values, today: '1999' }, KWD: values } };
  it('corrects the procurement scale, counts today once and excludes overdue flows', () => {
    const [yen, dinar] = comparePlans(ar, ap, currencyMinorExponent)!;
    expect(yen.today.difference).toBe(1n);
    expect(yen.nextSeven.difference).toBe(991n);
    expect(yen.nextThirty.difference).toBe(2476n);
    expect(formatCash(dinar.nextSeven.difference, 'KWD', dinar.scale)).toBe('KWD -0.270');
  });
  it('does not net across stores, dates or missing summaries', () => {
    expect(comparePlans({ ...ar, allStores: false }, ap, currencyMinorExponent)).toBeUndefined();
    expect(comparePlans(ar, { ...ap, asOf: '2026-12-27T00:00:00Z' }, currencyMinorExponent)).toBeUndefined();
    expect(comparePlans(ar, { ...ap, forecast: undefined }, currencyMinorExponent)).toBeUndefined();
    expect(comparePlans(ar, { ...ap, forecast: {} }, currencyMinorExponent)).toBeUndefined();
    expect(comparePlans(ar, { ...ap, total: 1 }, currencyMinorExponent)).toBeUndefined();
    expect(comparePlans(ar, { ...ap, forecast: { USD: { ...values, nextSeven: '26' } } }, currencyMinorExponent)).toBeUndefined();
  });
});
