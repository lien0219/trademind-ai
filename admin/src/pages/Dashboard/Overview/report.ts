import { queryProfitAnalysis } from '@/services/profitability';
import type { DashboardSummary, MetricIssues } from '@/services/dashboard';
import type { CurrencyOverview, ProfitGroup } from '@/types/profitAnalysis';
import { metricIssue } from '../ProductOperations/metricStatus';
import { validPeriodAmounts } from '../ProductOperations/reportSummary';

export type Scope = { start: string; end: string; platform?: string; shopId?: string };
export type Dimension = 'product' | 'shop';
const dayMs = 86400000;
const maxPoints = 45;
const isoDay = (time: number) => new Date(time).toISOString().slice(0, 10);

function isDay(value: string) {
  const time = Date.parse(value);
  return /^\d{4}-\d{2}-\d{2}$/.test(value) && Number.isFinite(time) && isoDay(time) === value;
}

// UTC days match the report. Preserve the inclusive microsecond boundary used by the daily report.
export function reportingWindow(days: string | undefined, now: number, first?: string, last?: string) {
  const today = isoDay(now);
  const custom = first !== undefined || last !== undefined;
  const preset = days === '30' || days === '1' ? days : '7';
  const from = custom ? first ?? '' : isoDay(now - (Number(preset) - 1) * dayMs);
  const through = custom ? last ?? '' : today;
  const valid = isDay(from) && isDay(through) && from <= through && through <= today;
  const firstMs = Date.parse(from);
  const length = valid ? (Date.parse(through) - firstMs) / dayMs + 1 : 0;
  // Bound chart density without truncating long custom ranges or materializing every calendar day.
  const step = length <= maxPoints ? 1 : Math.max(7, Math.ceil(length / maxPoints));
  const dates = Array.from({ length: Math.ceil(length / step) }, (_, i) => isoDay(firstMs + i * step * dayMs));
  return {
    valid, from, through, today, dates, step, tail: length % step, preset: custom ? undefined : preset,
    start: `${from}T00:00:00.000Z`,
    end: through === today ? new Date(now).toISOString() : `${through}T23:59:59.999999Z`,
  };
}
export type ReportingWindow = ReturnType<typeof reportingWindow>;

export function analysisLink(scope: Scope, currency: string, view: Record<string, string>) {
  const query = new URLSearchParams({ view: 'analysis', currency, ...view });
  for (const [key, value] of Object.entries(scope)) if (value) query.set(key, value);
  return `/finance/order-profits?${query}`;
}

const count = (v: number) => Number.isSafeInteger(v) && v >= 0;

const statuses = ['draftProducts', 'readyProducts', 'publishedProducts', 'archivedProducts'] as const;

export function productDistribution(summary: DashboardSummary, issues: MetricIssues) {
  const issue = metricIssue(issues, 'totalProducts', ...statuses);
  if (issue) return { issue } as const;
  const total = summary.totalProducts;
  const parts = statuses.map((key) => ({ key, value: summary[key] }));
  const known = parts.reduce((n, part) => n + part.value, 0);
  if (!count(total) || !parts.every(({ value }) => count(value)) || known > total) {
    return { issue: 'unavailable' as const };
  }
  // Some statuses, such as ai_processing, have no separate summary field.
  const remainder = known < total ? [{ key: 'other' as const, value: total - known }] : [];
  return { total, parts: [...parts, ...remainder] };
}

// Preserve blank dates as gaps. A corrupt breakdown should not invalidate the
// independently checked period total or silently replace a missing day with 0.
export function dailySeries(row: CurrencyOverview, window: ReportingWindow) {
  const { valid, dates, step, from, through } = window;
  if (!valid || !Array.isArray(row.days)) return;
  const seen = new Set<string>();
  const firstMs = Date.parse(from);
  const buckets = dates.map(() => ({ verified: 0, pending: 0, revenue: 0n, profit: 0n }));
  for (const day of row.days) {
    if (!day?.date || !isDay(day.date) || day.date < from || day.date > through || seen.has(day.date) ||
      !count(day.verifiedCount) || !count(day.pendingCount) || !(day.verifiedCount + day.pendingCount) ||
      !validPeriodAmounts(day)) return;
    seen.add(day.date);
    const bucket = buckets[Math.floor((Date.parse(day.date) - firstMs) / dayMs / step)];
    bucket.verified += day.verifiedCount;
    bucket.pending += day.pendingCount;
    if (day.verifiedRevenueMinor !== null && day.verifiedProfitMinor !== null) {
      bucket.revenue += BigInt(day.verifiedRevenueMinor);
      bucket.profit += BigInt(day.verifiedProfitMinor);
    }
  }
  if (buckets.some(({ revenue, profit }) => !Number.isSafeInteger(Number(revenue)) || !Number.isSafeInteger(Number(profit))) ||
      buckets.reduce((n, b) => n + b.verified, 0) !== row.verifiedCount ||
      buckets.reduce((n, b) => n + b.pending, 0) !== row.pendingCount ||
      buckets.reduce((n, b) => n + b.revenue, 0n) !== BigInt(row.verifiedRevenueMinor ?? 0) ||
      buckets.reduce((n, b) => n + b.profit, 0n) !== BigInt(row.verifiedProfitMinor ?? 0)) return;
  return buckets.map(({ verified, pending, revenue, profit }, index) => {
    const date = dates[index];
    const end = dates[index + 1] ? isoDay(Date.parse(dates[index + 1]) - dayMs) : through;
    return {
      date, label: end === date ? date : `${date} – ${end}`,
      day: verified + pending ? {
        verifiedCount: verified, pendingCount: pending,
        verifiedRevenueMinor: verified ? Number(revenue) : null,
        verifiedProfitMinor: verified ? Number(profit) : null,
      } : undefined,
    };
  });
}

export function rankedGroups(groups: ProfitGroup[], dimension: Dimension, currency: string) {
  if (!Array.isArray(groups)) throw new Error('Missing ranking groups');
  const seen = new Set<string>();
  const rows = groups.filter((row) => {
    if (row.currency !== currency || row.key === '') return false;
    if (!row.key || typeof row.key !== 'string' || typeof row.label !== 'string' || seen.has(row.key) || !count(row.verifiedCount) ||
      !count(row.pendingCount)) throw new Error('Invalid ranking key or count');
    seen.add(row.key);
    if (!row.verifiedCount) return false;
    if (!Number.isSafeInteger(row.verifiedProfitMinor) || !Number.isSafeInteger(row.verifiedRevenueMinor) ||
      (dimension === 'product' && (row.verifiedUnits == null || !count(row.verifiedUnits)))) {
      throw new Error('Invalid ranking metric');
    }
    return dimension === 'shop' || !!row.verifiedUnits;
  });
  return rows.sort((a, b) => (dimension === 'product' ? b.verifiedUnits! - a.verifiedUnits! : 0) ||
    b.verifiedProfitMinor! - a.verifiedProfitMinor! || a.key.localeCompare(b.key)).slice(0, 5);
}

export async function readRankings(scope: Scope, currency: string) {
  const report = await queryProfitAnalysis({ ...scope, currency });
  if (report?.formulaVersion !== 'order_profit_estimate_v6' || report.mode || report.allocationVersion) {
    throw new Error('Invalid profit analysis');
  }
  return {
    shop: rankedGroups(report.groups.shop, 'shop', currency),
    product: rankedGroups(report.groups.product, 'product', currency),
  };
}
