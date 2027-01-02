import { FundOutlined, PercentageOutlined, ReloadOutlined, ShoppingCartOutlined, WalletOutlined } from '@ant-design/icons';
import { history, Link } from '@umijs/max';
import { Button, Result, Select, Skeleton, Typography } from 'antd';
import { useCallback, useMemo, useState, type CSSProperties } from 'react';
import { ErrorAlert, MetricCard, TmPageContainer, TmPageHeaderExtra } from '@/components/ui';
import { PLATFORM_OPTIONS } from '@/constants/userFriendly';
import { layoutTokens } from '@/constants/layoutTokens';
import { usePermission } from '@/hooks/usePermission';
import { useTenantRead } from '@/hooks/useTenantRead';
import { useUrlQueryState } from '@/hooks/useUrlState';
import { tr } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { formatMarginBps, formatProfitAmount } from '@/services/profitability';
import type { CurrencyOverview } from '@/types/profitAnalysis';
import { PERMISSIONS } from '@/utils/permission';
import { permissionScopeKey } from '@/utils/shopActionAccess';
import { periodDelta, readSummary } from '../ProductOperations/reportSummary';
import { readShops } from '../ProductOperations/useDashboardRead';
import MetricWarning from '../ProductOperations/MetricWarning';
import { CurrentTasks, operationsPath, ProductProgress, ProductStatus, useOperations } from './Operations';
import { EmptyEarnings } from './Charts';
import DateRange from './DateRange';
import Performance from './Performance';
import SnapshotCharts from './SnapshotCharts';
import { analysisLink, reportingWindow, type Scope } from './report';
import './index.less';

const keys = ['analysisDays', 'start', 'end', 'overviewCurrency', 'platform', 'shopId'] as const;

function Indicators({ row, scope }: { row?: CurrencyOverview; scope: Scope }) {
  const { verifiedCount = 0, pendingCount = 0, verifiedRevenueMinor, verifiedProfitMinor, currency = '' } = row ?? {};
  const expenses = periodDelta(verifiedRevenueMinor, verifiedProfitMinor);
  const open = row ? () => history.push(analysisLink(scope, currency, { profitFocus: 'overview', overviewCurrency: currency })) : undefined;
  return <div className="tm-dash-metrics">
    <MetricCard title={tr('订单数量')} value={verifiedCount + pendingCount} icon={<ShoppingCartOutlined />} intent="primary"
      description={row && `${tr('待核算')} ${pendingCount}`} onClick={open} />
    <MetricCard title={tr('已核实收入')} value={formatProfitAmount(verifiedRevenueMinor, currency)} icon={<WalletOutlined />}
      description={row && `${tr('已核实')} ${verifiedCount} / ${verifiedCount + pendingCount}`} onClick={open} />
    <MetricCard title={tr('已核实利润')} value={formatProfitAmount(verifiedProfitMinor, currency)} icon={<FundOutlined />}
      description={row && `${tr('已核实费用')} ${formatProfitAmount(expenses, currency)}`}
      intent={verifiedProfitMinor == null ? 'default' : verifiedProfitMinor < 0 ? 'danger' : 'success'} onClick={open} />
    <MetricCard title={tr('利润率')} value={formatMarginBps(row?.marginBps)} icon={<PercentageOutlined />}
      description={row && `${tr('核算完整率')} ${formatMarginBps(row.completeBps)}`} onClick={open} />
  </div>;
}

function Workspace() {
  const { can } = usePermission();
  const finance = can(PERMISSIONS.ORDER_PROFIT_VIEW);
  const canSeeStores = finance && can(PERMISSIONS.STORE_VIEW);
  const { state, setState } = useUrlQueryState<Partial<Record<typeof keys[number], string>>>(keys);
  const { platform, analysisDays, overviewCurrency } = state;
  const shopId = canSeeStores ? state.shopId : undefined;
  const [asOf, setAsOf] = useState(Date.now);
  const period = reportingWindow(analysisDays, asOf, state.start, state.end);
  const { start, end } = period;
  const scope = useMemo(() => ({ start, end, platform, shopId }), [start, end, platform, shopId]);
  const report = useTenantRead(useCallback(() => readSummary(scope), [scope]), finance && period.valid);
  const shops = useTenantRead(readShops, canSeeStores);
  const operations = useOperations();
  const row = overviewCurrency ? report.data?.find((entry) => entry.currency === overviewCurrency) : report.data?.[0];
  const refresh = () => {
    setAsOf(Date.now());
    if (period.through !== period.today) report.retry();
    operations.retry();
  };
  const filter = (changes: Partial<Record<typeof keys[number], string>>) => {
    setAsOf(Date.now());
    setState(changes, { replace: true });
  };
  return <TmPageContainer title={tr('仪表盘')} extra={<TmPageHeaderExtra>
    {finance && <>
      <Link to={`${operationsPath}?view=day`}>{tr('经营日报')}</Link>
      <Link to={`${operationsPath}?view=week`}>{tr('经营周报')}</Link>
    </>}
    <Button icon={<ReloadOutlined />} loading={report.loading || operations.loading} onClick={refresh}>{tr('刷新')}</Button>
  </TmPageHeaderExtra>}>
    <div className="tm-dash" style={{ '--dash-gap': `${layoutTokens.cardGap}px` } as CSSProperties}>
      {finance && <>
        <div className="tm-dash-filters">
          <DateRange period={period} change={filter} />
          <Select allowClear aria-label={tr('平台')} placeholder={tr('全部平台')} value={platform} options={PLATFORM_OPTIONS}
            onChange={(value) => filter({ platform: value, shopId: undefined, overviewCurrency: undefined })} />
          {canSeeStores && <Select className="tm-dash-shop" allowClear showSearch optionFilterProp="label" aria-label={tr('店铺')}
            placeholder={tr('全部店铺')} value={shopId} loading={shops.loading}
            options={shops.data?.list?.filter((shop) => !platform || shop.platform === platform)
              .map((shop) => ({ value: shop.id, label: shop.shopName || shop.id }))}
            onChange={(value) => filter({ shopId: value, overviewCurrency: undefined })} />}
          {!!report.data?.length && <Select className="tm-dash-currency" aria-label={tr('报表币种')} value={overviewCurrency || row?.currency}
            options={report.data.map(({ currency }) => ({ value: currency, label: currency }))}
            onChange={(value) => setState({ overviewCurrency: value }, { replace: true })} />}
        </div>
        {shops.failed && <ErrorAlert title={tr('店铺列表加载失败')} actionHint={<Button onClick={shops.retry}>{tr('重试')}</Button>} />}
        {!period.valid ? <ErrorAlert title={tr('报表日期无效')} actionHint={<Button onClick={() =>
          filter({ analysisDays: '7', start: undefined, end: undefined })}>{tr('重置筛选')}</Button>} /> :
          report.loading ? <Skeleton active paragraph={{ rows: 3 }} /> :
          report.failed ? <ErrorAlert title={tr('经营利润加载失败')} actionHint={<>
            {tr('看板最多汇总 30000 单，按 UTC 日期分组。')} <Button onClick={report.retry}>{tr('重试')}</Button>
          </>} /> :
          row ? <>
            <Indicators row={row} scope={scope} />
            <Performance row={row} scope={scope} period={period} />
          </> : report.data?.length ?
            <Typography.Text type="secondary">{tr('该币种暂无订单，请切换币种。')}</Typography.Text> :
            <>
              <Indicators scope={scope} />
              <EmptyEarnings period={period} />
            </>}
        <strong className="tm-dash-snapshot-title">{tr('当前运营')}</strong>
      </>}
      {operations.data?.incomplete && <MetricWarning retry={operations.retry} />}
      <div className="tm-dash-main">
        <ProductStatus operations={operations} />
        {operations.data && <>
          <ProductProgress data={operations.data} />
          <SnapshotCharts data={operations.data.snapshot} />
          <CurrentTasks data={operations.data} />
        </>}
      </div>
    </div>
  </TmPageContainer>;
}

export default function DashboardOverview() {
  useLanguage();
  const { user, can } = usePermission();
  if (!user || user.tenantId === 0 || !can(PERMISSIONS.PRODUCT_VIEW)) {
    return <Result status="403" title={tr('无权限')} subTitle={tr('当前账号无权限访问此页面')} />;
  }
  return <Workspace key={permissionScopeKey(user)} />;
}
