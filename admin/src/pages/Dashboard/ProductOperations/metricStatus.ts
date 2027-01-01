import { tr } from '@/i18n';
import type { DashboardSummary, MetricIssue, MetricIssues } from '@/services/dashboard';

export function issueLabel(issue: MetricIssue) {
  if (issue === 'restricted') return tr('无可见店铺');
  if (issue === 'partial') return tr('部分店铺数据缺失');
  return tr('数据暂不可用');
}

export function metricIssue(issues: MetricIssues, ...keys: (keyof DashboardSummary)[]) {
  const values = keys.map((key) => issues[key]);
  return values.includes('restricted') ? 'restricted' : values.includes('unavailable') ? 'unavailable' :
    values.includes('partial') ? 'partial' : undefined;
}
