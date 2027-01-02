import dayjs from 'dayjs';
import utc from 'dayjs/plugin/utc';
import timezone from 'dayjs/plugin/timezone';
import type { CurrencyOverview, ProfitAnalysis, ProfitPeriod } from '@/types/profitAnalysis';
import { queryProfitAnalysis, type OrderProfitListParams } from '@/services/profitability';
import { feeKeys } from '@/utils/skuEvidence';

dayjs.extend(utc);
dayjs.extend(timezone);

export type Period = 'day' | 'week';
const calendarFormat = 'YYYY-MM-DD';

// Add calendar dates before resolving midnight in the reporting zone. A local
// day can have 23 or 25 hours. The profit API has an inclusive end timestamp.
export function reportPeriod(period: Period, date: string | undefined, zone: string, now: number) {
  const localNow = dayjs(now).tz(zone);
  const today = localNow.format(calendarFormat);
  const selected = date ?? today;
  if (!/^\d{4}-\d{2}-\d{2}$/.test(selected) || selected > today) return;
  const anchor = dayjs.utc(selected);
  if (!anchor.isValid() || anchor.format(calendarFormat) !== selected) return;
  const length = period === 'day' ? 1 : 7;
  const first = anchor.subtract(period === 'week' ? (anchor.day() + 6) % 7 : 0, 'day');
  const midnight = (offset: number) => dayjs.tz(first.add(offset, 'day').format(calendarFormat), zone);
  const start = midnight(0);
  const next = midnight(length);
  if (start.format(calendarFormat) !== first.format(calendarFormat) || !next.isAfter(start)) return;
  const partial = now < next.valueOf();
  const last = partial ? today : first.add(length - 1, 'day').format(calendarFormat);
  const inclusive = (d: dayjs.Dayjs) => d.subtract(1, 'millisecond').toISOString().replace('Z', '999Z');
  const previousEnd = partial
    ? dayjs.tz(`${dayjs.utc(today).subtract(length, 'day').format(calendarFormat)} ${localNow.format('HH:mm:ss.SSS')}`, zone).toISOString()
    : inclusive(start);
  return {
    date: selected, today, first: first.format(calendarFormat), last, partial,
    back: first.subtract(length, 'day').format(calendarFormat), forward: first.add(length, 'day').format(calendarFormat),
    current: { start: start.toISOString(), end: partial ? new Date(now).toISOString() : inclusive(next) },
    previous: { start: midnight(-length).toISOString(), end: previousEnd },
  };
}

const count = (v: number) => Number.isSafeInteger(v) && v >= 0;
function validSummary(row: CurrencyOverview) {
  if (!row) return false;
  const { verifiedCount, pendingCount, unknownRevenueCount, knownPendingRevenueMinor, completeBps } = row;
  const total = verifiedCount + pendingCount;
  if (!/^[A-Z]{3}$/.test(row.currency) || ![verifiedCount, pendingCount, unknownRevenueCount, total].every(count) ||
      total === 0 || total > 30000 || unknownRevenueCount > pendingCount || completeBps !== Math.trunc(verifiedCount * 10000 / total) ||
      (pendingCount > unknownRevenueCount ? !Number.isSafeInteger(knownPendingRevenueMinor) : knownPendingRevenueMinor !== null) ||
      !row.gapCounts || Array.isArray(row.gapCounts) || typeof row.gapCounts !== 'object' ||
      Object.values(row.gapCounts).some((v) => !count(v) || v > total)) return false;
  return validPeriodAmounts(row);
}

export function validPeriodAmounts(row: ProfitPeriod) {
  const { verifiedCount, verifiedRevenueMinor, verifiedProfitMinor, fees, marginBps } = row;
  if (!verifiedCount) return verifiedRevenueMinor === null && verifiedProfitMinor === null && marginBps === null && !fees;
  if (!fees || verifiedRevenueMinor == null || verifiedProfitMinor == null ||
      !Number.isSafeInteger(verifiedRevenueMinor) || !Number.isSafeInteger(verifiedProfitMinor) ||
      !feeKeys.every((key) => Number.isSafeInteger(fees[key]))) return false;
  const profit = BigInt(verifiedProfitMinor);
  const revenue = BigInt(verifiedRevenueMinor);
  const margin = revenue > 0n ? Number(profit * 10000n / revenue) : null;
  return (Number.isSafeInteger(margin) ? margin : null) === marginBps &&
    feeKeys.reduce((amount, key) => amount - BigInt(fees[key]), revenue) === profit;
}

export function checkedOverview(report: ProfitAnalysis) {
  const list = report?.overview;
  if (report?.mode !== 'overview' || report.formulaVersion !== 'order_profit_estimate_v6' || report.allocationVersion ||
      !Array.isArray(list) || !list.every(validSummary) ||
      list.reduce((sum, row) => sum + row.verifiedCount + row.pendingCount, 0) > 30000 ||
      new Set(list.map((row) => row.currency)).size !== list.length) return;
  return list;
}

export function periodDelta(current?: number | null, previous?: number | null) {
  if (current == null || previous == null || !Number.isSafeInteger(current) || !Number.isSafeInteger(previous)) return;
  const delta = current - previous;
  return Number.isSafeInteger(delta) ? delta : undefined;
}

export async function readSummary(scope: { start: string; end: string } & Pick<OrderProfitListParams, 'platform' | 'shopId'>) {
  const result = checkedOverview(await queryProfitAnalysis({ ...scope, mode: 'overview' }));
  if (!result) throw new Error('Invalid profit overview');
  return result;
}
