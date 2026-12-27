import type { AnalysisDays, ReplenishmentSuggestion } from '@/services/procurement';
import type { ProfitAnalysis, ProfitGroup } from '@/services/profitability';
import { productPerformance, volumeRank } from '@/utils/profitPerformance';
import { verifiedSkuBasis } from '@/utils/skuEvidence';
import { stockScenario } from './stockScenario';

export type AdviceSnapshot = {
  warehouseId: string;
  days: AnalysisDays;
  asOf: string;
  rows: ReplenishmentSuggestion[];
};

// Stock uses [start,end), whereas profit filters include both endpoints.
// Preserve Postgres microseconds, including the last one of the previous day.
export function profitWindow({ warehouseId, days, asOf }: Omit<AdviceSnapshot, 'rows'>, previous = false) {
  const match = /^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2})(?:\.(\d{1,9}))?Z$/.exec(asOf);
  if (!warehouseId || ![7, 30, 90].includes(days) || !match) return;
  const epoch = Date.parse(`${match[1]}Z`);
  if (!Number.isFinite(epoch) || new Date(epoch).toISOString().slice(0, 19) !== match[1]) return;
  const micros = Number((match[2] ?? '').padEnd(6, '0').slice(0, 6));
  const stamp = (offset: number, inclusiveEnd = false) => {
    const fraction = micros - Number(inclusiveEnd);
    const seconds = epoch - offset * days * 86400000 - (fraction < 0 ? 1000 : 0);
    return `${new Date(seconds).toISOString().slice(0, 19)}.${String(fraction < 0 ? 999999 : fraction).padStart(6, '0')}Z`;
  };
  return { warehouseId, start: stamp(previous ? 2 : 1), end: stamp(previous ? 1 : 0, true) };
}

export const priorities = ['hotLoss', 'loss', 'shortage', 'gap', 'inbound', 'slow', 'excess', 'potential', 'hot', 'review', 'regular'] as const;
export type AdviceKind = typeof priorities[number];

type Evidence = { group: ProfitGroup; verified: boolean };
export function indexProfit(report: ProfitAnalysis) {
  if (report?.mode || report?.allocationVersion || report?.formulaVersion !== 'order_profit_estimate_v6' ||
      !Array.isArray(report.groups?.sku) || !Array.isArray(report.orders)) return;
  const orders = new Map(report.orders.map((order) => [order.orderId, order]));
  if (orders.size !== report.orders.length) return;
  const bySku = new Map<string, Map<string, Evidence>>();
  const eligible: ProfitGroup[] = [];
  const attributed = new Set<string>();
  for (const group of report.groups.sku) {
    if (!group.key) continue;
    const currency = /^[A-Z]{3}$/.test(group.currency) ? group.currency : '';
    const currencies = bySku.get(group.key) ?? new Map<string, Evidence>();
    if (currencies.has(currency)) return;
    const { verifiedProfitMinor, verifiedRevenueMinor, marginBps } = group;
    const verified = !!currency && verifiedProfitMinor != null && verifiedRevenueMinor != null && marginBps != null &&
      Number.isSafeInteger(marginBps) && !!verifiedSkuBasis(group, orders) &&
      BigInt(verifiedProfitMinor) * 10000n / BigInt(verifiedRevenueMinor) === BigInt(marginBps);
    if (verified) {
      for (const orderId of group.orderIds) {
        if (attributed.has(orderId)) return;
        attributed.add(orderId);
      }
      eligible.push(group);
    }
    currencies.set(currency, { group, verified });
    bySku.set(group.key, currencies);
  }
  const rank = volumeRank(eligible);
  return { bySku, rank, classify: productPerformance(eligible, rank) };
}

export type ProfitIndex = NonNullable<ReturnType<typeof indexProfit>>;

function recommendation(row: ReplenishmentSuggestion, evidence: Evidence | undefined, report: ProfitIndex, mixed: boolean): AdviceKind {
  const a = row.analysis;
  if (!a || !['actionable', 'not_needed', 'blocked_supplier_missing', 'blocked_supplier_selection'].includes(row.status) ||
      a.risk === 'ledger_gap' || a.risk === 'short_history' || a.outbound == null || !Number.isSafeInteger(a.outbound) || a.outbound < 0) return 'review';
  const stage = evidence?.verified ? report.classify(evidence.group) : undefined;
  if (stage === 'loss' && evidence) return report.rank(evidence.group).leader ? 'hotLoss' : 'loss';
  if (a.risk === 'slow_moving' && a.days === 90 && a.outbound === 0 && row.availableStock > 0) return 'slow';
  if (!stage) return 'review';
  // Stock is warehouse-wide. Do not prescribe a purchase based on one of several currencies.
  if (a.risk === 'high_cover') return 'excess';
  if (mixed || !a.outbound || !stockScenario(row, undefined, 0, 0)) return 'review';
  if (a.risk === 'inbound_dependent' || (a.risk === 'out_of_stock' && a.leadGap === 0)) return 'inbound';
  if (a.risk === 'lead_shortfall' || a.risk === 'out_of_stock') {
    if (a.leadGap == null || a.leadGap <= 0) return 'review';
    return stage === 'hot' ? 'shortage' : 'gap';
  }
  return stage === 'potential' || stage === 'hot' ? stage : 'regular';
}

export function operatingAdvice(snapshot: AdviceSnapshot, current: ProfitIndex, previous?: ProfitIndex) {
  const rows = snapshot.rows.flatMap((row) => {
    const aligned = row.warehouseId === snapshot.warehouseId && row.analysis?.days === snapshot.days;
    const currencies = aligned ? current.bySku.get(row.productSkuId) : undefined;
    const entries = currencies ? [...currencies.entries()] : [[undefined, undefined] as const];
    return entries.map(([currency, evidence]) => {
      const group = evidence?.verified ? evidence.group : undefined;
      const prior = currency && group ? previous?.bySku.get(row.productSkuId)?.get(currency) : undefined;
      const kind = aligned ? recommendation(row, evidence, current, entries.length > 1) : 'review';
      const rank = group && current.rank(group);
      const priorUnits = prior?.verified ? prior.group.verifiedUnits : undefined;
      const change = group?.verifiedUnits != null && priorUnits != null ? group.verifiedUnits - priorUnits : undefined;
      return { row, currency, kind, group, threshold: rank?.leader ? rank.threshold : undefined, priorUnits, change };
    });
  });
  return rows.sort((a, b) => priorities.indexOf(a.kind) - priorities.indexOf(b.kind));
}
