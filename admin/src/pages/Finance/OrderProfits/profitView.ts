import type { ProfitGap } from '@/services/profitability';
import { gapLabels, performanceLabels } from './insightLabels';
import type { Performance } from './insights';

export const profitViewKeys = [
  'overviewCurrency', 'productSkuId',
  'profitDimension', 'profitFocus', 'profitGap', 'profitSort', 'profitPerformance', 'grossThreshold',
] as const;
export type ProfitViewQuery = Partial<Record<typeof profitViewKeys[number], string>>;
const focuses = ['all', 'loss', 'low', 'pending', 'exceptions', 'diagnosis', 'overview', 'allocation'] as const;
export type Focus = typeof focuses[number];

// A link can restore a view but cannot grant consent to run a fee allocation.
export function readProfitView(query: ProfitViewQuery, confirmed: boolean) {
  const mode = focuses.find((value) => value === query.profitFocus);
  const focus = !mode || (mode === 'allocation' && !confirmed) ? 'all' : mode;
  const threshold = Number(query.grossThreshold);
  const dimension = (['shop', 'platform', 'product', 'sku'] as const).find((key) => key === query.profitDimension);
  return {
    focus,
    overview: focus === 'overview',
    dimension: focus === 'loss' ? 'product' as const : dimension ?? 'shop',
    sort: query.profitSort === 'units' || query.profitSort === 'profit' ? query.profitSort : 'loss',
    gap: focus === 'exceptions' && query.profitGap && Object.hasOwn(gapLabels, query.profitGap)
      ? query.profitGap as ProfitGap : undefined,
    performance: query.profitPerformance && Object.hasOwn(performanceLabels, query.profitPerformance)
      ? query.profitPerformance as Performance : undefined,
    threshold: Number.isInteger(threshold) && threshold >= 1 && threshold <= 100 ? threshold : 10,
  };
}
