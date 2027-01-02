import { Link } from '@umijs/max';
import { SectionCard } from '@/components/ui';
import { tr } from '@/i18n';
import type { DashboardSummary, MetricIssue, MetricIssues } from '@/services/dashboard';
import { issueLabel, metricIssue } from '../ProductOperations/metricStatus';

type Metric = { label: () => string; value: number; issue?: MetricIssue; color: string };

export function snapshotMetrics(summary: DashboardSummary, issues: MetricIssues, inventoryAllowed: boolean) {
  function metric(key: keyof DashboardSummary, label: Metric['label'], color: string): Metric {
    const count = summary[key];
    const issue = metricIssue(issues, key) ?? (count == null ? 'unavailable' : undefined);
    return { label, value: count ?? 0, issue, color: `var(--ant-color-${color})` };
  }
  const inventory = inventoryAllowed ? [
    metric('lowStockSkus', () => tr('低库存'), 'warning'),
    metric('outOfStockSkus', () => tr('缺货'), 'error'),
    metric('platformStockMismatchCount', () => tr('平台库存差异'), 'info'),
    metric('inventorySyncFailedCount', () => tr('库存同步失败'), 'error'),
  ] : [];
  const publish = [
    metric('publishPendingTasks', () => tr('等待处理'), 'warning'),
    metric('publishRunningTasks', () => tr('刊登中'), 'primary'),
    metric('publishFailedTasks', () => tr('刊登失败'), 'error'),
  ];
  // All three completion counters exclude archived products in product_counts.go.
  const active = summary.totalProducts - summary.archivedProducts;
  const baseIssue = metricIssue(issues, 'totalProducts', 'archivedProducts');
  const coverage = [
    metric('aiTitleCompletedCount', () => tr('AI 标题'), 'primary'),
    metric('aiDescriptionCompletedCount', () => tr('AI 描述'), 'info'),
    metric('aiTextCompletedCount', () => tr('两项均完成'), 'success'),
  ].map((item): Metric => ({
    ...item, issue: baseIssue ?? item.issue ?? (!Number.isSafeInteger(active) || item.value > active ? 'unavailable' : undefined),
  }));
  const incomplete = [...inventory, ...publish, ...coverage].some(({ issue }) => issue && issue !== 'restricted');
  return { inventory, publish, active, coverage, incomplete };
}

function CounterChart({ items }: { items: Metric[] }) {
  const max = Math.max(1, ...items.map((item) => item.issue ? 0 : item.value));
  return <div className="tm-dash-counters">
    {items.map(({ label, value, issue, color }) => <div key={label()}>
      <div className="tm-dash-meter" aria-hidden>
        {!issue && <i style={{ height: `${value / max * 100}%`, background: color }} />}
      </div>
      {issue ? <span>{issueLabel(issue)}</span> : <strong>{value}</strong>}
      <span>{label()}</span>
    </div>)}
  </div>;
}

export default function SnapshotCharts({ data }: { data: ReturnType<typeof snapshotMetrics> }) {
  const { active, coverage, inventory, publish } = data;
  return <>
    <SectionCard compact title={tr('AI 文案覆盖率')} headerExtra={tr('未归档商品')}>
      <div className="tm-dash-coverage">
        {coverage.map(({ label, value, issue, color }) => {
          const ratio = !issue && active ? value / active * 100 : undefined;
          return <div key={label()}>
            <div className="tm-dash-gauge" style={{ backgroundImage: ratio == null ? undefined :
              `conic-gradient(${color} ${ratio}%, transparent 0)` }}>
              <strong>{ratio == null ? '—' : `${ratio.toFixed(1)}%`}</strong>
            </div>
            <span>{label()}</span><span>{issue ? issueLabel(issue) : active ? `${value} / ${active}` : value}</span>
          </div>;
        })}
      </div>
    </SectionCard>
    <SectionCard compact title={tr('商品刊登任务')} headerExtra={<Link to="/product/publish-tasks">{tr('查看全部')}</Link>}>
      <CounterChart items={publish} />
    </SectionCard>
    {!!inventory.length && <SectionCard compact title={tr('库存预警')} headerExtra={<Link to="/inventory/alerts">{tr('查看全部')}</Link>}>
      <CounterChart items={inventory} />
    </SectionCard>}
  </>;
}
