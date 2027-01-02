import type { Amounts, CashParams, CashReport, Detail, Side, Stats, Summary } from '@/services/cashFlow';
import { queryCashFlow } from '@/services/cashFlow';
import { currencyMinorExponent } from '@/services/profitability';
import { formatCash } from '@/utils/cashPlan';

export const utcDate = (time = Date.now()) => new Date(time).toISOString().slice(0, 10);
export const shift = (date: string, n: number) => utcDate(Date.parse(date) + n * 86400000);
export const lengthOf = (start: string, end: string) => (Date.parse(end) - Date.parse(start)) / 86400000 + 1;
export function range(key: string, today = utcDate()) {
  const end = key === 'yesterday' ? shift(today, -1) : today;
  if (key === 'month') return { start: `${end.slice(0, 7)}-01`, end };
  const back = key === 'week' ? (new Date(today).getUTCDay() + 6) % 7 : ({ '7': 6, '30': 29, '90': 89 }[key] ?? 0);
  return { start: shift(end, -back), end };
}
export const amount = (value: string | undefined, code: string) => value == null ? '—' : formatCash(BigInt(value), code, Math.max(2, currencyMinorExponent(code)));
export function divided(n: bigint, d: bigint) {
  if (d <= 0n) return;
  const abs = n < 0n ? -n : n;
  const result = (abs + d / 2n) / d;
  return n < 0n ? -result : result;
}
export function ratio(n: string | number, d: string | number, percent = false) {
  const v = divided(BigInt(n) * (percent ? 10000n : 100n), BigInt(d));
  if (v == null) return '—';
  const digits = (v < 0n ? -v : v).toString().padStart(3, '0');
  return `${v < 0n ? '-' : ''}${digits.slice(0, -2)}.${digits.slice(-2)}${percent ? '%' : ''}`;
}
export function delta(current: string | undefined, previous: string | undefined, currency: string) {
  if (current == null || previous == null) return '—';
  const a = BigInt(current), b = BigInt(previous);
  const change = `${a > b ? '+' : ''}${amount((a - b).toString(), currency)}`;
  return b > 0n && a >= 0n ? `${change} (${ratio((a - b).toString(), previous, true)})` : change;
}
export function ledgerLink(row: Detail) {
  const id = encodeURIComponent(row.id);
  return row.direction === 'in' ? `/finance/receivables?drawer=receivable&id=${id}` : `/procurement/purchase-orders/${id}?drawer=payable&id=${id}`;
}
const integer = (n: unknown) => typeof n === 'string' && n !== '-0' && /^-?(0|[1-9]\d{0,34})$/.test(n);
function validStats(s?: Stats) {
  if (!s) return true;
  return [s.count, s.blocked, s.review, s.unconfirmed, s.missing, s.lateCount, s.dueCount, s.settled, s.partial, s.unpaid].every((n) => Number.isSafeInteger(n) && n >= 0) &&
    Array.isArray(s.aging) && s.aging.length === 7 && [s.open, s.confirmed, s.excess, s.paid, s.dueAmount, s.overdue, s.period, s.prior, s.weight, s.weightedDays, s.today, s.seven, s.thirty, ...s.aging].every(integer) &&
    [s.open, s.confirmed, s.excess, s.paid, s.dueAmount, s.weight, s.period, s.prior, ...s.aging].every((v) => BigInt(v) >= 0n) &&
    BigInt(s.confirmed) - BigInt(s.paid) === BigInt(s.open) - BigInt(s.excess) && s.aging.reduce((n, v) => n + BigInt(v), 0n) === BigInt(s.open);
}
export function excludedForecastCount(s?: Stats) {
  return s ? s.blocked + s.review + s.unconfirmed : 0;
}

// Match the cash-flow service's per-currency suppression rules. A missing
// side, or an unverified zero, must never turn into a computed net amount.
function validPairs(s: Summary, basis: string) {
  const complete = !!s.incoming && !!s.outgoing && !excludedForecastCount(s.incoming) && !excludedForecastCount(s.outgoing);
  const actual = basis === 'registered' || (!s.incoming?.missing && !s.outgoing?.missing);
  const fields = { today: 'today', seven: 'seven', thirty: 'thirty', current: 'period', previous: 'prior' } as const;
  return (Object.keys(fields) as (keyof typeof fields)[]).every((key) => {
    const period = key === 'current' || key === 'previous';
    const expected = (stats?: Stats) => {
      if (!stats) return undefined;
      const value = stats[fields[key]];
      if (excludedForecastCount(stats) && (!stats.count || value === '0')) return undefined;
      if (period && basis === 'actual' && stats.missing && value === '0') return undefined;
      return value;
    };
    const pair = s[key];
    return pair.in === expected(s.incoming) && pair.out === expected(s.outgoing) &&
      (pair.net !== undefined) === (complete && (!period || actual));
  }) && s.trend.every((point) => (point.net !== undefined) === (complete && actual) &&
    (s.incoming || point.in === undefined) && (s.outgoing || point.out === undefined) &&
    (point.in !== '0' || (actual && !excludedForecastCount(s.incoming))) &&
    (point.out !== '0' || (actual && !excludedForecastCount(s.outgoing))));
}

function validUTCDate(value: string) {
  return typeof value === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(value) &&
    Number.isFinite(Date.parse(value)) && utcDate(Date.parse(value)) === value;
}

// A summary intentionally omits trends. In a full report every effective
// movement belongs to exactly one UTC bucket in its original currency.
function validTrend(s: Summary, q: CashParams) {
  if (q.view === 'summary') return s.trend.length === 0;
  const firstBucket = q.interval === 'week' || q.interval === 'month' ? range(q.interval, q.start).start : q.start;
  let incoming = 0n;
  let outgoing = 0n;
  let previous = '';
  for (const point of s.trend) {
    if (!validUTCDate(point.date) || point.date <= previous || point.date < firstBucket || point.date > q.end ||
        (q.interval === 'week' && new Date(point.date).getUTCDay() !== 1) ||
        (q.interval === 'month' && !point.date.endsWith('-01'))) return false;
    previous = point.date;
    const receipt = BigInt(point.in ?? '0');
    const payment = BigInt(point.out ?? '0');
    if (receipt < 0n || payment < 0n || receipt + payment === 0n) return false;
    incoming += receipt;
    outgoing += payment;
  }
  return incoming === BigInt(s.incoming?.period ?? '0') && outgoing === BigInt(s.outgoing?.period ?? '0');
}

export function validCash(data: CashReport, q: CashParams) {
  const valid = (a: Amounts) => !!a && [a.in, a.out, a.net].every((v) => v === undefined || integer(v)) &&
    (a.net === undefined || (data.enterprise && a.in != null && a.out != null && BigInt(a.net) === BigInt(a.in) - BigInt(a.out)));
  const statsMatch = (s?: Stats) => !s || (validStats(s) && s.settled + s.partial + s.unpaid === s.count &&
    BigInt(s.today) >= 0n && BigInt(s.today) <= BigInt(s.seven) && BigInt(s.seven) <= BigInt(s.thirty) && BigInt(s.overdue) >= 0n && BigInt(s.thirty) + BigInt(s.overdue) <= BigInt(s.open));
  const visible = (row: { currency: string; direction: Side }) => data.currencies.some((s) =>
    s.currency === row.currency && (row.direction === 'in' ? !!s.incoming : row.direction === 'out' && !!s.outgoing));
  return validUTCDate(q.start) && validUTCDate(q.end) && q.start <= q.end && data?.start === q.start && data.end === q.end && data.basis === (q.basis ?? 'actual') && typeof data.enterprise === 'boolean' &&
    typeof data.asOf === 'string' && data.asOf.endsWith('Z') && Number.isFinite(Date.parse(data.asOf)) &&
    (!data.enterprise || !(q.platform || q.shopId || q.direction || q.supplierId || q.warehouseId)) &&
    Array.isArray(data.currencies) && data.currencies.every(Boolean) &&
    (data.enterprise || !data.currencies.some((s) => s.incoming) || !data.currencies.some((s) => s.outgoing)) &&
    new Set(data.currencies.map((s) => s.currency)).size === data.currencies.length && data.currencies.every((s) =>
      /^[A-Z]{3}$/.test(s.currency) && (!q.currency || q.currency === s.currency) && s.scale === Math.max(2, currencyMinorExponent(s.currency)) &&
      (s.incoming || s.outgoing) && data.enterprise === !!(s.incoming && s.outgoing) && statsMatch(s.incoming) && statsMatch(s.outgoing) &&
      (!q.direction || (q.direction === 'in' ? !!s.incoming : q.direction === 'out' && !!s.outgoing)) &&
      (!(q.platform || q.shopId) || !!s.incoming) && (!(q.supplierId || q.warehouseId) || !!s.outgoing) && Array.isArray(s.trend) &&
      [s.current, s.previous, s.today, s.seven, s.thirty, ...s.trend].every(valid) && validPairs(s, data.basis) && validTrend(s, q)) && Array.isArray(data.groups) && data.groups.every((g) => !!g && statsMatch(g) && visible(g)) &&
    Number.isSafeInteger(data.total) && data.total >= 0 && (q.view !== 'summary' || (data.total === 0 && data.groups.length === 0)) &&
    Array.isArray(data.rows) && data.rows.length === Math.min(20, Math.max(0, data.total - ((q.page ?? 1) - 1) * 20)) &&
    data.rows.every((r) => !!r && visible(r) && [r.open, r.amount, r.excess, r.confirmed, r.adjusted].every((v) => v === undefined || integer(v)));
}
export async function readCash(q: CashParams) {
  const data = await queryCashFlow(q);
  if (!validCash(data, q)) throw new Error('Invalid cash flow response');
  return data;
}

// A single repeatable-read report supplies all three windows and both ledgers.
export async function readCashSummary(direction?: Side) {
  const report = await readCash({ ...range('today'), direction, view: 'summary' });
  if (report.asOf.slice(0, 10) !== report.end || report.enterprise !== !direction || report.currencies.some((s) =>
    direction === 'in' ? !s.incoming : direction === 'out' ? !s.outgoing : !s.incoming || !s.outgoing)) {
    throw new Error('Unexpected cash scope');
  }
  return report;
}
