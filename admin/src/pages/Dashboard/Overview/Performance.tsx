import { ArrowRightOutlined } from '@ant-design/icons';
import { Link } from '@umijs/max';
import { Button, Skeleton, Typography } from 'antd';
import { useCallback, useState } from 'react';
import { EmptyState, ErrorAlert, SectionCard } from '@/components/ui';
import { useTenantRead } from '@/hooks/useTenantRead';
import { tr } from '@/i18n';
import { formatProfitAmount } from '@/services/profitability';
import type { CurrencyOverview, ProfitGroup } from '@/types/profitAnalysis';
import { Earnings, Expenses, OrderTrend } from './Charts';
import { analysisLink, dailySeries, readRankings, type Dimension, type ReportingWindow, type Scope } from './report';

function Ranking({ rows, dimension }: { rows: ProfitGroup[]; dimension: Dimension }) {
  const products = dimension === 'product';
  if (!rows.length) return <EmptyState compact title={tr('暂无已核实订单')} />;
  return <div className="tm-dash-ranking">
    <div>
      <span>{products ? tr('商品') : tr('店铺')}</span>
      <span>{products ? tr('核实订单件数') : tr('已核实收入')}</span>
      <span>{tr('已核实利润')}</span>
    </div>
    {rows.map((item, i) => <div key={item.key}>
      <span><b>{i + 1}</b>{item.label || item.key}</span>
      <span>{products ? item.verifiedUnits : formatProfitAmount(item.verifiedRevenueMinor, item.currency)}</span>
      <Typography.Text type={item.verifiedProfitMinor != null && item.verifiedProfitMinor < 0 ? 'danger' : undefined}>
        {formatProfitAmount(item.verifiedProfitMinor, item.currency)}
      </Typography.Text>
    </div>)}
  </div>;
}

export default function Performance({ row, scope, period }: {
  row: CurrencyOverview; scope: Scope; period: ReportingWindow;
}) {
  const [view, setView] = useState<'trend' | Dimension>('trend');
  const series = dailySeries(row, period);
  const canRank = row.verifiedCount + row.pendingCount <= 5000;
  const load = useCallback(() => readRankings(scope, row.currency), [scope, row.currency]);
  // A detail query includes orders. Only read it when a ranking is opened.
  const ranks = useTenantRead(load, view !== 'trend' && canRank && row.verifiedCount > 0);
  const views = { trend: tr('订单趋势'), shop: tr('店铺利润排行'), product: tr('商品件数排行') };
  const target: Record<string, string> = view === 'trend' ? { profitFocus: 'overview', overviewCurrency: row.currency } :
    { profitDimension: view, profitSort: view === 'product' ? 'units' : 'profit' };
  const tabs = <div className="tm-dash-switch">
    {(Object.keys(views) as (keyof typeof views)[]).map((key) => (
      <button key={key} type="button" aria-pressed={view === key} onClick={() => setView(key)}>{views[key]}</button>
    ))}
  </div>;
  const all = (view === 'trend' || canRank) &&
    <Link className="tm-dash-all" aria-label={`${tr('查看全部')} · ${views[view]}`}
      to={analysisLink(scope, row.currency, target)}>
      <span>{tr('查看全部')}</span><ArrowRightOutlined />
    </Link>;
  return <div className="tm-dash-finance">
    {series && <Earnings series={series} currency={row.currency} period={period} />}
    <SectionCard compact className="tm-dash-orders" title={tabs} headerExtra={all}>
      {view === 'trend' ? (series ? <OrderTrend series={series} period={period} /> :
        <ErrorAlert title={tr('每日数据与汇总不一致')} />) :
        !canRank ? <EmptyState compact title={tr('排行最多支持 5000 单，请缩小筛选范围')} /> :
        ranks.loading ? <Skeleton active /> :
        ranks.failed ? <ErrorAlert title={tr('排行加载失败')} actionHint={<Button onClick={ranks.retry}>{tr('重试')}</Button>} /> :
        <Ranking dimension={view} rows={ranks.data?.[view] ?? []} />}
    </SectionCard>
    <Expenses row={row} />
  </div>;
}
