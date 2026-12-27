import { ArrowRightOutlined, ReloadOutlined } from '@ant-design/icons';
import { Link } from '@umijs/max';
import { Button, Card, Checkbox, Empty, Skeleton, Space, Typography } from 'antd';
import { useCallback, useState } from 'react';
import { ErrorAlert } from '@/components/ui';
import { usePermission } from '@/hooks/usePermission';
import { readRegionalPreferences, tr } from '@/i18n';
import { queryProductOperationDashboard } from '@/services/dashboard';
import { getReceivables } from '@/services/receivables';
import { comparePlans, formatCash } from '@/utils/cashPlan';
import { currencyMinorExponent } from '@/services/profitability';
import { getPayableRegister } from '@/services/payables';
import { listPurchaseOrders } from '@/services/procurement';
import { formatDateTime } from '@/utils/formatTime';
import { canAccessPath } from '@/utils/menuAccess';
import { PERMISSIONS } from '@/utils/permission';
import { appendSourceToUrl } from '@/utils/urlState';
import { dashboardTasks, financeTasks, groupTasks, payableTasks, priorityLabels, purchaseTasks, receivableTasks } from './operatingTasks';
import { readSummary, reportPeriod } from './reportSummary';
import { useDashboardRead } from './useDashboardRead';

const readReceivables = async () => {
  const report = await getReceivables({ mode: 'summary' });
  return { report, tasks: receivableTasks(report) };
};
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
  const [showEmpty, setShowEmpty] = useState(false);
  const [asOf, setAsOf] = useState(Date.now);
  const allowed = useCallback((path: string) => canAccessPath(path, user?.role, user?.permissions,
    user?.platformOperator, user?.tenantId, user?.isRoot), [user]);
  const readOperations = useCallback(async () => {
    const { summary } = await queryProductOperationDashboard();
    if (!summary) throw new Error('Missing dashboard summary');
    return dashboardTasks(summary, allowed);
  }, [allowed]);
  const operations = useDashboardRead(readOperations);
  const purchases = useDashboardRead(readPurchases, can(PERMISSIONS.PROCUREMENT_VIEW));
  const canReadReceipts = can(PERMISSIONS.SETTLEMENT_VIEW) && can(PERMISSIONS.RECEIVABLE_VIEW);
  const canCompare = canReadReceipts && role === 'admin' && can(PERMISSIONS.PROCUREMENT_VIEW) && can(PERMISSIONS.PAYABLE_VIEW);
  const receipts = useDashboardRead(readReceivables, canReadReceipts);
  const readPayables = useCallback(async () => {
    const report = await getPayableRegister({ mode: canCompare ? 'forecast' : 'summary' });
    return { report, tasks: payableTasks(report) };
  }, [canCompare]);
  const payables = useDashboardRead(readPayables, can(PERMISSIONS.PROCUREMENT_VIEW) && can(PERMISSIONS.PAYABLE_VIEW));
  const finance = useDashboardRead(readPending, can(PERMISSIONS.ORDER_PROFIT_VIEW));
  const sources = [
    { ...operations, label: tr('看板数据加载失败，请稍后重试') },
    { ...purchases, label: tr('采购跟单加载失败') },
    { ...payables, data: payables.data?.tasks, label: tr('应付台账加载失败') },
    { ...receipts, data: receipts.data?.tasks, label: tr('应收台账加载失败') },
    { ...finance, label: tr('经营利润加载失败') },
  ];
  const loading = sources.some((source) => source.loading);
  const failed = sources.filter((source) => source.failed);
  const tasks = sources.flatMap((source) => source.data ?? []);
  const plan = canCompare && payables.data && receipts.data
    ? comparePlans(receipts.data.report, payables.data.report, currencyMinorExponent) : undefined;
  const gaps = plan?.filter((item) => item.nextSeven.difference < 0n) ?? [];
  const groups = groupTasks(tasks, showEmpty);
  return <section className="tm-operations-queue">
    <div className="tm-report-heading">
      <Space wrap>
        <Checkbox checked={showEmpty} onChange={(event) => setShowEmpty(event.target.checked)}>{tr('显示零项')}</Checkbox>
        <Button icon={<ReloadOutlined />} loading={loading} onClick={() => {
          setAsOf(Date.now());
          for (const source of sources) source.retry();
        }}>{tr('刷新')}</Button>
      </Space>
      <Space wrap>
        {allowed('/procurement/replenishment-suggestions') && <Link to="/procurement/replenishment-suggestions">{tr('补货建议')}</Link>}
        <Typography.Text type="secondary">{formatDateTime(asOf)}</Typography.Text>
      </Space>
    </div>
    {canCompare && !loading && !receipts.failed && !payables.failed && !plan && <ErrorAlert title={tr('资金预测不可用，请核对权限和查询范围。')} />}
    {!!gaps.length && <Card size="small" title={tr('已确认收支缺口（今日及未来 7 天）')}>
      <Space wrap size="large">{gaps.map((item) => (
        <Link key={item.currency} to="/finance/receivables?view=forecast">
          {formatCash(-item.nextSeven.difference, item.currency, item.scale)}
        </Link>
      ))}</Space>
    </Card>}
    {failed.map(({ label, retry }) => <ErrorAlert key={label} title={label}
      actionHint={<Button onClick={retry}>{tr('重试')}</Button>} />)}
    {loading && <Skeleton active paragraph={{ rows: 2 }} />}
    {!groups.length && !gaps.length && (!canCompare || !!plan) && !loading && !failed.length && <Empty description={tr('当前未列出待办事项')} />}
    {!!groups.length && <div className="tm-queue-groups">
      {groups.map(({ priority, entries }) => (
        <Card size="small" key={priority} title={priorityLabels[priority]()}>
          {entries.map(({ title, count, link }) => (
            <Link className={`tm-queue-item tm-queue-item--${priority}`} key={link} to={appendSourceToUrl(link)}>
              <span>{title()}</span><strong>{count}</strong><ArrowRightOutlined />
            </Link>
          ))}
        </Card>
      ))}
    </div>}
  </section>;
}
