import type { CollectProviderRow, CollectProviderStatus } from '@/services/collectProviders';

/** Keep provider implementation stages internal; only executable sources get collection entry points. */
export function isCollectProviderVisible(status: CollectProviderStatus): boolean {
  return status === 'available' || status === 'beta';
}

/** Offline rows are display-only even if an inconsistent gateway reports an executable status. */
export function hasFallbackCollectCatalog(rows: readonly CollectProviderRow[]): boolean {
  return rows.some((row) => row.catalogOrigin === 'fallback');
}

/** Short field labels keep capability chips scannable across the six supported locales. */
const collectFeatureLabelEntries = [
  ['title', '标题'],
  ['price', '价格'],
  ['mainImages', '主图'],
  ['descriptionImages', '详情图'],
  ['attributes', '属性'],
  ['skus', '规格'],
  ['stock', '库存（尽力识别）'],
] as const;

export const COLLECT_FEATURE_LABEL = Object.fromEntries(collectFeatureLabelEntries) as Record<string, string>;

export const CUSTOM_COLLECT_DISPLAY_FEATURES = [
  'title',
  'price',
  'mainImages',
  'descriptionImages',
  'attributes',
] as const;

export const NO_COLLECT_RULE_MESSAGE = '请先创建采集规则，或使用 AI 帮你生成规则。';
