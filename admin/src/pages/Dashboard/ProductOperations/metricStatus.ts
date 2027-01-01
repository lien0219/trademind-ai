import { tr } from '@/i18n';
import type { DashboardSummary, MetricIssue, MetricIssues } from '@/services/dashboard';

export function issueLabel(issue: MetricIssue) {
  if (issue === 'restricted') return tr('无可见店铺');
  if (issue === 'partial') return tr('部分店铺数据缺失');
  return tr('数据暂不可用');
}

export function metricIssue(issues: MetricIssues, ...keys: (keyof DashboardSummary)[]) {
  const values = keys.flatMap((key) => [key, ...(dependencies[key] ?? [])]).map((key) => issues[key]);
  return values.includes('restricted') ? 'restricted' : values.includes('unavailable') ? 'unavailable' :
    values.includes('partial') ? 'partial' : undefined;
}

const cardMetrics: Record<string, keyof DashboardSummary> = {
  missing_ai_title: 'missingAiTitleCount', missing_ai_description: 'missingAiDescriptionCount',
  readiness_blocked: 'readinessBlocked', inventory_alerts: 'inventoryAlerts', ai_image_failed: 'imageTaskFailed',
  collect_failed: 'collectFailedCount', publish_failed: 'publishFailedTasks', customer_pending: 'customerPendingReplyCount',
  failed_tasks: 'failedTaskTotal', config_incomplete: 'configRiskCount', order_exceptions: 'orderExceptionTotal',
  ai_text_failed: 'aiTaskFailedCount', inventory_sync_failed: 'inventorySyncFailedCount',
  collected: 'collectedProductsCount', draft: 'draftTotal', ai_text: 'aiTextCompletedCount',
  ai_image: 'imageProcessedProducts', readiness_pass: 'readinessPassedCount', published: 'published',
};

const dependencies: Partial<Record<keyof DashboardSummary, (keyof DashboardSummary)[]>> = {
  draftTotal: ['draftProducts', 'readyProducts'], inventoryAlerts: ['lowStockSkus', 'outOfStockSkus'],
  readinessBlocked: ['readinessBlockedProducts'], published: ['publishedProducts'], readinessPassedCount: ['publishable'],
  failedTaskTotal: ['failedTasks'], orderExceptionTotal: ['orderExceptions'],
};

// Navigation defaults are localized templates. Their placeholder zero is never a fact.
export function bindCard<T extends { key: string; count: number; issue?: MetricIssue }>(
  card: T, summary: DashboardSummary, issues: MetricIssues = {},
): T {
  const key = cardMetrics[card.key];
  const count = summary[key];
  const inherited = metricIssue(issues, key);
  const statuses = [card.issue, inherited, count == null ? 'unavailable' : undefined];
  const issue = (['restricted', 'unavailable', 'partial'] as const).find((status) => statuses.includes(status));
  return { ...card, count: count ?? 0, issue };
}
