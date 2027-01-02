import { ArrowRightOutlined, ReloadOutlined } from '@ant-design/icons';
import { Link } from '@umijs/max';
import { Button, Card, Checkbox, Empty, Select, Skeleton, Space, Typography } from 'antd';
import { useCallback } from 'react';
import { ErrorAlert } from '@/components/ui';
import { usePermission } from '@/hooks/usePermission';
import { readRegionalPreferences, tr } from '@/i18n';
import { queryOperationSummary } from '@/services/dashboard';
import { getReceivables } from '@/services/receivables';
import { amount, excludedForecastCount, readCashSummary } from '@/services/cashFlowReport';
import { getPayableRegister } from '@/services/payables';
import { listPurchaseOrders } from '@/services/procurement';
import { formatDateTime } from '@/utils/formatTime';
import { canAccessPath } from '@/utils/menuAccess';
import { PERMISSIONS } from '@/utils/permission';
import { appendSourceToUrl } from '@/utils/urlState';
import { useUrlQueryState } from '@/hooks/useUrlState';
import { issueLabel } from './metricStatus';
import MetricWarning from './MetricWarning';
import {
  dashboardTasks, domainLabels, financeTasks, groupTasks, payableTasks, priorityLabels, purchaseTasks,
  receivableTasks, taskDomain, type Domain, type Priority,
} from './operatingTasks';
import { readSummary, reportPeriod } from './reportSummary';
import { useDashboardRead } from './useDashboardRead';

const queueKeys = ['queueDomain', 'queuePriority', 'queueZero'] as const;
const readReceivables = async () => receivableTasks(await getReceivables({ mode: 'summary' }));
const readPayables = async () => payableTasks(await getPayableRegister({ mode: 'summary' }));
const readPurchases = async () => {
  const { followUp } = await listPurchaseOrders({ page: 1, pageSize: 1 });
  if (!followUp) throw new Error('Missing purchase follow-up');
  return purchaseTasks(followUp);
};
const readPending = async () => {
  const zone = readRegionalPreferences().timeZone || Intl.DateTimeFormat().resolvedOptions().timeZone;
  const period = reportPeriod('day', undefined, zone, Date.now());
  if (!period) throw new Error('Invalid day');
  return financeTasks(await readSummary(period.current), period.current);
};

export default function OperationsQueue() {
  const { user, can, role } = usePermission();
  const { state, setState, clearState } = useUrlQueryState<Partial<Record<typeof queueKeys[number], string>>>(queueKeys);
  const showEmpty = state.queueZero === '1';
  const domain = (Object.keys(domainLabels) as Domain[]).find((key) => key === state.queueDomain);
  const selected = (Object.keys(priorityLabels) as Priority[]).find((key) => key === state.queuePriority);
  const allowed = useCallback((path: string) => canAccessPath(path, user?.role, user?.permissions,
    user?.platformOperator, user?.tenantId, user?.isRoot), [user]);
  const readOperations = useCallback(async () => {
    const { summary, metricIssues } = await queryOperationSummary();
    return dashboardTasks(summary, allowed, metricIssues);
  }, [allowed]);
  const operations = useDashboardRead(readOperations);
  const purchases = useDashboardRead(readPurchases, can(PERMISSIONS.PROCUREMENT_VIEW));
  const canReadReceipts = can(PERMISSIONS.SETTLEMENT_VIEW) && can(PERMISSIONS.RECEIVABLE_VIEW);
  const canReadPayables = can(PERMISSIONS.PROCUREMENT_VIEW) && can(PERMISSIONS.PAYABLE_VIEW);
  const canReadPayments = role === 'admin' && canReadPayables;
  const canCompare = canReadReceipts && canReadPayments;
  const receipts = useDashboardRead(readReceivables, canReadReceipts);
  const payables = useDashboardRead(readPayables, canReadPayables);
  const readAlerts = useCallback(() => readCashSummary(canCompare ? undefined : canReadReceipts ? 'in' : 'out'), [canCompare, canReadReceipts]);
  const finance = useDashboardRead(readPending, can(PERMISSIONS.ORDER_PROFIT_VIEW));
  const sources = [
    { ...operations, label: tr('看板数据加载失败，请稍后重试') },
    { ...purchases, label: tr('采购跟单加载失败') },
    { ...payables, label: tr('应付台账加载失败') },
    { ...receipts, label: tr('应收台账加载失败') },
    { ...finance, label: tr('经营利润加载失败') },
  ];
  const cash = useDashboardRead(readAlerts, user?.tenantId !== 0 && (canReadReceipts || canReadPayments));
  const loading = cash.loading || sources.some((source) => source.loading);
  const failed = sources.filter((source) => source.failed);
  const tasks = sources.flatMap((source) => source.data ?? []);
  const visibleDomains = new Set(tasks.map((item) => taskDomain(item.link)));
  if (cash.data) visibleDomains.add('finance');
  const retryMetrics = operations.data?.some((item) => item.issue && item.issue !== 'restricted');
  const alerts = (domain && domain !== 'finance' ? [] : cash.data?.currencies)?.flatMap((s) => {
    const links = [];
    const missing = (s.incoming?.missing ?? 0) + (s.outgoing?.missing ?? 0);
    const url = `/finance/cash-flow?currency=${s.currency}&tab=details&start=${cash.data?.start}&end=${cash.data?.end}`;
    const excluded = excludedForecastCount(s.incoming) + excludedForecastCount(s.outgoing);
    if (excluded) links.push(<Link key={`excluded:${url}`} to={`${url}&view=excluded`}>{tr('来源数据不完整')} · {s.currency} ({excluded})</Link>);
    if (s.incoming && s.incoming.aging[6] !== '0') links.push(<Link key={`late:${url}`} to={`${url}&direction=in&view=long`}>{tr('逾期超过 90 天')} · {amount(s.incoming.aging[6], s.currency)}</Link>);
    if (s.seven.out && s.seven.out !== '0') links.push(<Link key={`due:${url}`} to={`${url}&direction=out&view=due7`}>{tr('采购付款')} · {tr('今日及未来 7 天')} · {amount(s.seven.out, s.currency)}</Link>);
    if (missing) links.push(<Link key={url} to={`${url}&view=missing`}>{tr('缺少实际发生日')} · {s.currency} · {missing}</Link>);
    if (canCompare && s.seven.net?.startsWith('-')) links.push(<span key={`7:${url}`}>{tr('已确认收支缺口（今日及未来 7 天）')} · <Link to={`/finance/receivables?view=forecast&currency=${s.currency}`}>{amount(s.seven.net.slice(1), s.currency)}</Link></span>);
    if (canCompare && s.thirty.net?.startsWith('-')) links.push(<Link key={`30:${url}`} to={`${url}&view=due30`}>{tr('今日及未来 30 天')} · {amount(s.thirty.net.slice(1), s.currency)}</Link>);
    return links;
  }) ?? [];
  const groups = groupTasks(tasks, showEmpty, domain, selected);
  return <section className="tm-operations-queue">
    <div className="tm-report-heading">
      <div className="tm-report-filters tm-queue-filters">
        <Select allowClear aria-label={tr('业务类型')} placeholder={tr('业务类型')} value={domain}
          options={(Object.keys(domainLabels) as Domain[]).filter((key) => visibleDomains.has(key) || key === domain)
            .map((value) => ({ value, label: domainLabels[value]() }))}
          onChange={(queueDomain) => setState({ queueDomain }, { replace: true })} />
        <Select allowClear aria-label={tr('待办优先级')} placeholder={tr('待办优先级')} value={selected}
          options={(Object.keys(priorityLabels) as Priority[]).map((value) => ({ value, label: priorityLabels[value]() }))}
          onChange={(queuePriority) => setState({ queuePriority }, { replace: true })} />
        <Checkbox checked={showEmpty} onChange={(event) => setState({ queueZero: event.target.checked ? '1' : undefined }, { replace: true })}>{tr('显示零项')}</Checkbox>
        {(domain || selected || showEmpty) && <Button type="link" onClick={() => clearState(queueKeys, { replace: true })}>{tr('重置筛选')}</Button>}
      </div>
      <Space wrap>
        {allowed('/procurement/replenishment-suggestions') && <Link to="/procurement/replenishment-suggestions">{tr('补货建议')}</Link>}
        <Button icon={<ReloadOutlined />} loading={loading} onClick={() => {
          cash.retry();
          for (const source of sources) source.retry();
        }}>{tr('刷新')}</Button>
      </Space>
    </div>
    {retryMetrics && <MetricWarning retry={operations.retry} />}
    {cash.failed && <ErrorAlert title={tr('收支查询失败')} actionHint={<Button onClick={cash.retry}>{tr('重试')}</Button>} />}
    {!!alerts.length && <Card size="small" title={tr('资金预测')} extra={cash.data && <Typography.Text type="secondary">{formatDateTime(cash.data.asOf)}</Typography.Text>}><Space wrap size="large">{alerts}</Space></Card>}
    {failed.map(({ label, retry }) => <ErrorAlert key={label} title={label}
      actionHint={<Button onClick={retry}>{tr('重试')}</Button>} />)}
    {loading && <Skeleton active paragraph={{ rows: 2 }} />}
    {!groups.length && !alerts.length && !retryMetrics && !cash.failed && !loading && !failed.length && <Empty description={tr('当前未列出待办事项')} />}
    {!!groups.length && <div className="tm-queue-groups">
      {groups.map(({ priority, entries }) => (
        <Card size="small" key={priority} title={priorityLabels[priority]()}>
          {entries.map(({ title, count, link, issue }) => issue === 'restricted' ? (
            <div className="tm-queue-item" key={link}><span>{title()}</span><Typography.Text type="secondary">{issueLabel(issue)}</Typography.Text></div>
          ) : (
            <Link className={`tm-queue-item tm-queue-item--${priority}`} key={link} to={appendSourceToUrl(link)}>
              <span>{title()}</span>
              {issue ? <Typography.Text type="warning">{issueLabel(issue)}</Typography.Text> : <strong>{count}</strong>}
              <ArrowRightOutlined />
            </Link>
          ))}
        </Card>
      ))}
    </div>}
  </section>;
}
