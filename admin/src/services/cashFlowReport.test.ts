import { describe, expect, it } from 'vitest';
import { amount, delta, divided, ratio, range, shift, validCash } from './cashFlowReport';
import type { CashReport } from './cashFlow';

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
    expect(validCash(report, { ...q, shopId: 'one' })).toBe(false);
    expect(validCash(report, { ...q, basis: 'registered' })).toBe(false);
  });
});
