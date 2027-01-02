import { ArrowRightOutlined } from '@ant-design/icons';
import { Link } from '@umijs/max';
import { Button, Skeleton, Typography } from 'antd';
import { useCallback } from 'react';
import { EmptyState, ErrorAlert, SectionCard } from '@/components/ui';
import { DEFAULT_FUNNEL } from '@/constants/dashboardDefaults';
import { usePermission } from '@/hooks/usePermission';
import { useTenantRead } from '@/hooks/useTenantRead';
import { tr } from '@/i18n';
import { queryOperationSummary } from '@/services/dashboard';
import { canAccessPath } from '@/utils/menuAccess';
import { appendSourceToUrl } from '@/utils/urlState';
import { bindCard, issueLabel, metricIssue } from '../ProductOperations/metricStatus';
import { dashboardTasks, groupTasks, priorityLabels } from '../ProductOperations/operatingTasks';
import { productDistribution } from './report';
import { snapshotMetrics } from './SnapshotCharts';

export const operationsPath = '/dashboard/product-operations';

export function useOperations() {
  const { user } = usePermission();
  const read = useCallback(async () => {
    const { summary, metricIssues } = await queryOperationSummary();
    const allowed = (path: string) => canAccessPath(path, user?.role, user?.permissions,
      user?.platformOperator, user?.tenantId, user?.isRoot);
    const tasks = dashboardTasks(summary, allowed, metricIssues);
    const products = DEFAULT_FUNNEL.filter(({ link }) => allowed(link.split('?')[0]))
      .map((step) => {
        const { issue, count } = bindCard(step, summary, metricIssues);
        return { step, issue, count };
      });
    const distribution = productDistribution(summary, metricIssues);
    const today = {
      count: summary.todayNewProducts,
      issue: metricIssue(metricIssues, 'todayNewProducts') ?? (summary.todayNewProducts == null ? 'unavailable' : undefined),
    } as const;
    const snapshot = snapshotMetrics(summary, metricIssues, allowed('/inventory/alerts'));
    const incomplete = snapshot.incomplete || [...tasks, ...products, distribution, today]
      .some(({ issue }) => issue && issue !== 'restricted');
    return { tasks: groupTasks(tasks, false).flatMap(({ entries }) => entries), products, distribution, today, snapshot, incomplete };
  }, [user]);
  return useTenantRead(read);
}

type OperationsData = NonNullable<ReturnType<typeof useOperations>['data']>;

export function CurrentTasks({ data }: { data: OperationsData }) {
  return <SectionCard compact title={tr('运营待办')} headerExtra={<Link to={`${operationsPath}?view=todos`}>{tr('查看全部')}</Link>}>
    {!data.tasks.length && <EmptyState compact title={tr('当前未列出待办事项')} />}
    {data.tasks.slice(0, 5).map(({ link, title, priority, count, issue }) => {
      const content = <>
        <span className={`tm-dash-priority tm-dash-priority--${priority}`} aria-label={priorityLabels[priority]()} role="img" />
        <span>{title()}</span>
        {issue ? <Typography.Text type="secondary">{issueLabel(issue)}</Typography.Text> : <strong>{count}</strong>}
      </>;
      return issue === 'restricted' ? <div key={link} className="tm-dash-task">{content}</div> :
        <Link key={link} className="tm-dash-task" to={appendSourceToUrl(link)}>{content}<ArrowRightOutlined /></Link>;
    })}
  </SectionCard>;
}

export function ProductStatus({ operations }: { operations: ReturnType<typeof useOperations> }) {
  const { data, loading, failed, retry } = operations;
  const { today, distribution } = data ?? {};
  const labels = {
    draftProducts: tr('草稿'), readyProducts: tr('就绪'), publishedProducts: tr('已刊登'),
    archivedProducts: tr('已归档'), other: tr('其他'),
  };
  let end = 0;
  const stops = distribution?.total ? distribution.parts.map(({ key, value }) => {
    const start = end;
    end += value / distribution.total * 100;
    return `var(--dash-${key}) ${start}% ${end}%`;
  }) : [];
  return <SectionCard compact title={tr('商品状态分布')} headerExtra={today && <Typography.Text type="secondary">
    {tr('今日新增')} (UTC) · {today.issue ? issueLabel(today.issue) : today.count}
  </Typography.Text>}>
    {loading && <Skeleton active paragraph={{ rows: 4 }} />}
    {failed && <ErrorAlert title={tr('看板数据加载失败，请稍后重试')}
      actionHint={<Button onClick={retry}>{tr('重试')}</Button>} />}
    {distribution?.issue && <Typography.Text type="secondary">{issueLabel(distribution.issue)}</Typography.Text>}
    {distribution?.parts && <div className="tm-dash-distribution">
      <div className="tm-dash-ring" style={{ backgroundImage: stops.length ? `conic-gradient(${stops.join(',')})` : undefined }}>
        <div><strong>{distribution.total}</strong><span>{tr('商品总数')}</span></div>
      </div>
      <div className="tm-dash-legend">
        {distribution.parts.map(({ key, value }) => <div key={key}>
          <i aria-hidden style={{ background: `var(--dash-${key})` }} /><span>{labels[key]}</span>
          <strong>{value}</strong>
          <span>{distribution.total ? `${(value / distribution.total * 100).toFixed(1)}%` : '—'}</span>
        </div>)}
      </div>
    </div>}
  </SectionCard>;
}

export function ProductProgress({ data }: { data: OperationsData }) {
  if (!data.products.length) return null;
  const max = Math.max(1, ...data.products.map(({ issue, count }) => issue ? 0 : count));
  return <SectionCard compact title={tr('AI 商品运营进度')}
    headerExtra={<Link to={operationsPath}>{tr('运营总览')}</Link>}>
    <div className="tm-dash-progress">
      {data.products.map(({ step: { key, title, link }, issue, count }) => {
        const content = <><span>{title}</span>
          {issue ? <Typography.Text type="secondary">{issueLabel(issue)}</Typography.Text> : <>
            <span className="tm-dash-track" aria-hidden><i style={{ width: `${count / max * 100}%` }} /></span>
            <strong>{count}</strong>
          </>}
        </>;
        return issue === 'restricted' ? <div key={key}>{content}</div> :
          <Link key={key} to={appendSourceToUrl(link)}>{content}</Link>;
      })}
    </div>
  </SectionCard>;
}
