import { describe, expect, it } from 'vitest';
import { amount, delta, divided, ratio, range, shift, validCash } from './cashFlowReport';
import type { CashReport, Stats } from './cashFlow';

describe('operating cash reporting', () => {
  it('uses UTC Mondays across the year and real month ends', () => {
    expect(range('week', '2026-01-01')).toEqual({ start: '2025-12-29', end: '2026-01-01' });
    expect(shift('2024-03-01', -1)).toBe('2024-02-29');
  });
  it('keeps exact scaled integers and never reports an undefined rate', () => {
    expect(amount('922337203685477580701', 'CLF')).toBe('CLF 92233720368547758.0701');
    expect(amount('1', 'JPY')).toBe('JPY 0.01');
    expect(amount('1001', 'KWD')).toBe('KWD 1.001');
    expect(amount(undefined, 'CNY')).toBe('—');
    expect(delta('-200', '100', 'USD')).toBe('USD -3.00');
    expect(delta('100', '0', 'USD')).not.toContain('%');
    expect(ratio('1', '3', true)).toBe('33.33%');
    expect(divided(1n, 0n)).toBeUndefined();
  });
  it('rejects an enterprise comparison leaking into a restricted query', () => {
    const q = { start: '2026-01-01', end: '2026-01-07' };
    const report: CashReport = { ...q, enterprise: true, basis: 'actual', asOf: '2026-01-07T01:00:00Z', currencies: [], groups: [], rows: [], total: 0 };
    expect(validCash(report, q)).toBe(true);
    for (const start of ['2026-02-29', 'invalid']) {
      expect(validCash({ ...report, start }, { ...q, interval: 'week', start })).toBe(false);
    }
    expect(validCash(report, { ...q, shopId: 'one' })).toBe(false);
    expect(validCash(report, { ...q, basis: 'registered' })).toBe(false);
  });
  it('checks the three cumulative windows against ledger facts and withholds unverified net amounts', () => {
    const q = { start: '2026-01-07', end: '2026-01-07', view: 'summary' };
    const stats: Stats = {
      count: 1, unconfirmed: 0, blocked: 0, review: 0, missing: 0, settled: 0, partial: 0, unpaid: 1,
      dueCount: 0, lateCount: 0, lateDays: 0, confirmed: '700', paid: '0', open: '700', excess: '0', dueAmount: '0',
      overdue: '0', today: '0', seven: '700', thirty: '700', period: '0', prior: '0', aging: ['700', '0', '0', '0', '0', '0', '0'],
      early: 0, onTime: 0, late: 0, samples: 0, days: 0, maxDays: null, weight: '0', weightedDays: '0', closedSamples: 0, closedDays: 0, excluded: 0,
    };
    const zero = { in: '0', out: '0', net: '0' };
    const both = { in: '700', out: '700', net: '0' };
    const row = { currency: 'JPY', scale: 2, incoming: stats, outgoing: stats, trend: [], current: zero, previous: zero,
      today: zero, seven: both, thirty: both };
    const report: CashReport = { ...q, enterprise: true, basis: 'actual', asOf: '2026-01-07T01:00:00Z', currencies: [row], groups: [], total: 0, rows: [] };
    expect(validCash(report, q)).toBe(true);
    expect(validCash({ ...report, currencies: [{ ...row, seven: { in: '700', out: '800', net: '-100' } }] }, q)).toBe(false);
    expect(validCash({ ...report, currencies: [{ ...row, today: { in: '0', out: '0' } }] }, q)).toBe(false);
    expect(validCash({ ...report, currencies: [{ ...row, previous: { in: '1', out: '0', net: '1' } }] }, q)).toBe(false);
    expect(validCash({ ...report, currencies: [{ ...row, incoming: { ...stats, aging: ['701', '-1', '0', '0', '0', '0', '0'] } }] }, q)).toBe(false);
    const missing = { ...row, incoming: { ...stats, missing: 1 } };
    expect(validCash({ ...report, currencies: [missing] }, q)).toBe(false);
    const incomplete = { ...missing, current: { out: '0' }, previous: { out: '0' } };
    expect(validCash({ ...report, currencies: [incomplete] }, q)).toBe(true);
    expect(validCash({ ...report, currencies: [{ ...incomplete, trend: [{ date: q.start, ...zero }] }] }, q)).toBe(false);
    const receiptOnly = { ...row, outgoing: undefined, today: { in: '0' }, current: { in: '0' }, previous: { in: '0' },
      seven: { in: '700' }, thirty: { in: '700' } };
    const scoped = { ...report, enterprise: false, currencies: [receiptOnly] };
    expect(validCash(scoped, { ...q, direction: 'in' })).toBe(true);
    expect(validCash(scoped, { ...q, direction: 'out' })).toBe(false);
    const pending = { ...row, incoming: { ...stats, review: 1 } };
    expect(validCash({ ...report, currencies: [pending] }, q)).toBe(false);
    const verified = { in: '700', out: '700' };
    expect(validCash({ ...report, currencies: [{ ...pending, current: { out: '0' }, previous: { out: '0' },
      today: { out: '0' }, seven: verified, thirty: verified }] }, q)).toBe(true);
    expect(validCash({ ...report, currencies: [row, row] }, q)).toBe(false);
    const full = { ...q, view: 'entries' };
    const value = '9007199254740993';
    const point = { date: q.start, in: value, out: '0', net: value };
    const received = { ...row, incoming: { ...stats, period: value }, current: point, trend: [point] };
    expect(validCash({ ...report, currencies: [received] }, full)).toBe(true);
    const weekly = { ...received, trend: [{ ...point, date: '2026-01-05' }] };
    expect(validCash({ ...report, currencies: [weekly] }, { ...full, interval: 'week' })).toBe(true);
    expect(validCash({ ...report, currencies: [weekly] }, full)).toBe(false);
    const gap = { ...incomplete, incoming: { ...stats, missing: 1, period: value }, current: { in: value, out: '0' },
      trend: [{ date: q.start, in: value }] };
    expect(validCash({ ...report, currencies: [gap] }, full)).toBe(true);
    expect(validCash({ ...report, currencies: [{ ...gap, previous: { in: '0', out: '0' } }] }, full)).toBe(false);
    expect(validCash({ ...report, currencies: [{ ...received, trend: [] }] }, full)).toBe(false);
    expect(validCash({ ...report, currencies: [{ ...received, trend: [point, point] }] }, full)).toBe(false);
    expect(validCash({ ...report, currencies: [received] }, q)).toBe(false);
  });
});
