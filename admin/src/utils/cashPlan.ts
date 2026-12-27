import type { CashPlan, CashWindow } from '@/types/cashPlan';

export const windows = ['today', 'nextSeven', 'nextThirty', 'overdue'] as const;
export const moneyString = (value: unknown): value is string => typeof value === 'string' && /^(0|[1-9]\d{0,24})$/.test(value);
export function validPlan(plan?: CashPlan): plan is CashPlan {
  return !!plan && typeof plan === 'object' && !Array.isArray(plan) && Object.entries(plan).every(([currency, row]) =>
    /^[A-Z]{3}$/.test(currency) && windows.every((k) => moneyString(row?.[k])) && BigInt(row.nextSeven) <= BigInt(row.nextThirty));
}

const zero: CashWindow = { today: '0', nextSeven: '0', nextThirty: '0', overdue: '0' };
export type CashPeriod = 'today' | 'nextSeven' | 'nextThirty';
type CashSource = { asOf: string; forecast?: CashPlan; total: number; counts: Record<string, number> };

function validSummary(data: CashSource, side: 'incoming' | 'outgoing') {
  if (!validPlan(data.forecast) || !data.counts || !Number.isSafeInteger(data.total) || data.total < 0) return false;
  const { overdue, dueToday, blocked, unconfirmed, review, excess, nextSeven, credit } = data.counts;
  const counts = [overdue, dueToday, blocked, unconfirmed, ...(side === 'incoming' ? [review, excess] : [nextSeven, credit])];
  if (!counts.every((n) => Number.isSafeInteger(n) && n >= 0) || counts.reduce((a, b) => a + b, 0) > data.total) return false;
  const buckets = Object.values(data.forecast);
  return buckets.length <= data.total && (overdue > 0) === buckets.some((w) => w.overdue !== '0') &&
    (dueToday > 0) === buckets.some((w) => w.today !== '0') &&
    (side === 'incoming' || (nextSeven > 0) === buckets.some((w) => w.nextSeven !== '0'));
}

// AP uses hundredths. AR uses actual currency minor units. Increase precision,
// never convert exchange rates or truncate a fractional procurement amount.
export function comparePlans(ar: CashSource & { allStores: boolean }, ap: CashSource, exponent: (currency: string) => number) {
  if (ar.allStores !== true || !ar.asOf?.endsWith('Z') || !ap.asOf?.endsWith('Z') || !Number.isFinite(Date.parse(ar.asOf)) ||
      !Number.isFinite(Date.parse(ap.asOf)) || ar.asOf.slice(0, 10) !== ap.asOf.slice(0, 10) ||
      !ar.forecast || !ap.forecast || !validSummary(ar, 'incoming') || !validSummary(ap, 'outgoing')) return;
  const incoming = ar.forecast;
  const outgoing = ap.forecast;
  return [...new Set([...Object.keys(incoming), ...Object.keys(outgoing)])].sort().map((currency) => {
    const precision = exponent(currency);
    const scale = Math.max(2, precision);
    // The Admin production compiler lowers exponentiation to Math.pow, which
    // cannot accept BigInt. Build each decimal multiplier directly instead.
    const factor = (digits: number) => BigInt('1' + '0'.repeat(scale - digits));
    const receipts = incoming[currency] ?? zero;
    const payments = outgoing[currency] ?? zero;
    const period = (key: CashPeriod) => {
      const amount = (values: CashWindow) => BigInt(values.today) + (key === 'today' ? 0n : BigInt(values[key]));
      const received = amount(receipts) * factor(precision);
      const paid = amount(payments) * factor(2);
      return { received, paid, difference: received - paid };
    };
    return { currency, scale, today: period('today'), nextSeven: period('nextSeven'), nextThirty: period('nextThirty') };
  });
}

export function formatCash(value: bigint, currency: string, scale: number) {
  const digits = (value < 0n ? -value : value).toString().padStart(scale + 1, '0');
  return `${currency} ${value < 0n ? '-' : ''}${scale ? `${digits.slice(0, -scale)}.${digits.slice(-scale)}` : digits}`;
}
