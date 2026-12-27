import CashPeriod from './CashPeriod';
import { LeftOutlined, ReloadOutlined, RightOutlined } from '@ant-design/icons';
import { Link } from '@umijs/max';
import { Button, Card, DatePicker, Result, Select, Skeleton, Space, Typography } from 'antd';
import dayjs from 'dayjs';
import { useCallback, useMemo, useState } from 'react';
import { ErrorAlert, MetricCard } from '@/components/ui';
import { expenseLabel, gapLabels } from '@/constants/profitLabels';
import { PLATFORM_OPTIONS } from '@/constants/userFriendly';
import { usePermission } from '@/hooks/usePermission';
import { useUrlQueryState } from '@/hooks/useUrlState';
import { readRegionalPreferences, tr, trFormat } from '@/i18n';
import { formatMarginBps, formatProfitAmount } from '@/services/profitability';
import type { CurrencyOverview, ProfitGap } from '@/types/profitAnalysis';
import { PERMISSIONS } from '@/utils/permission';
import { feeKeys } from '@/utils/skuEvidence';
import { readSummary, periodDelta, reportPeriod, type Period } from './reportSummary';
import { readShops, useDashboardRead } from './useDashboardRead';

const keys = ['reportDate', 'overviewCurrency', 'platform', 'shopId'] as const;
type Scope = { start: string; end: string; platform?: string; shopId?: string };

function Metrics({ row, previous, scope }: { row: CurrencyOverview; previous?: CurrencyOverview[]; scope: Scope }) {
  const { currency, fees, verifiedCount, pendingCount } = row;
  const prior = previous?.find((item) => item.currency === currency);
  const money = (value?: number | null) => formatProfitAmount(value, currency);
  const change = (field: 'verifiedRevenueMinor' | 'verifiedProfitMinor') => {
    if (!previous) return undefined;
    const difference = periodDelta(row[field], prior?.[field]);
    return trFormat('较上期 {amount}', { amount: `${difference != null && difference > 0 ? '+' : ''}${money(difference)}` });
  };
  const link = (view: Record<string, string>) => {
    const params = new URLSearchParams({ view: 'analysis', currency, ...view });
    for (const [key, value] of Object.entries(scope)) if (value) params.set(key, value);
    return `/finance/order-profits?${params}`;
  };
  const gaps = (Object.keys(gapLabels) as ProfitGap[]).filter((key) => row.gapCounts[key]);
  return <>
    <div className="tm-report-metrics">
      <MetricCard title={tr('已核实收入')} value={money(row.verifiedRevenueMinor)} description={change('verifiedRevenueMinor')} />
      <MetricCard title={tr('已核实利润')} value={money(row.verifiedProfitMinor)} description={change('verifiedProfitMinor')}
        intent={row.verifiedProfitMinor != null && row.verifiedProfitMinor < 0 ? 'danger' : 'primary'} />
      <MetricCard title={tr('利润率')} value={formatMarginBps(row.marginBps)}
        description={`${tr('核算完整率')} ${formatMarginBps(row.completeBps)}`} />
      <MetricCard title={tr('待核算订单已知收入')} value={money(row.knownPendingRevenueMinor)}
        intent={pendingCount ? 'warning' : 'default'} description={trFormat('待核算 {count} 单，收入未知 {unknown} 单', {
          count: pendingCount, unknown: row.unknownRevenueCount,
        })} />
    </div>
    <div className="tm-report-sections">
      <Card size="small" title={tr('已核实费用')} extra={<Link to={link({ profitFocus: 'overview', overviewCurrency: currency })}>{tr('经营看板')}</Link>}>
        <div className="tm-report-fees">
          {feeKeys.map((fee) => <div key={fee}><Typography.Text type="secondary">{expenseLabel(fee)}</Typography.Text>
            <strong>{money(fees?.[fee])}</strong></div>)}
        </div>
      </Card>
      <Card size="small" title={tr('核算复核')} extra={<Link to={link({ profitFocus: 'pending' })}>{tr('待核算')} · {pendingCount}</Link>}>
        <div className="tm-report-review">
          <strong>{tr('已核实')} {verifiedCount} / {verifiedCount + pendingCount}</strong>
          {!!gaps.length && <Space wrap>{gaps.map((key) => (
            <Link key={key} to={link({ profitFocus: 'exceptions', profitGap: key })}>{gapLabels[key]()} · {row.gapCounts[key]}</Link>
          ))}</Space>}
          <Space wrap size="middle">
            <Link to={link({ profitFocus: 'loss' })}>{tr('亏损商品')}</Link>
            <Link to={link({ profitDimension: 'product', profitPerformance: 'potential' })}>{tr('潜力款')}</Link>
            <Link to={link({ profitDimension: 'sku' })}>{tr('规格利润')}</Link>
          </Space>
        </div>
      </Card>
    </div>
  </>;
}

function Summary({ current, previous, currency, onCurrency }: {
  current: Scope; previous: Scope; currency?: string; onCurrency: (value: string) => void;
}) {
  const [compare, setCompare] = useState(false);
  const report = useDashboardRead(useCallback(() => readSummary(current), [current]));
  const prior = useDashboardRead(useCallback(() => readSummary(previous), [previous]), compare);
  if (report.loading) return <Skeleton active paragraph={{ rows: 5 }} />;
  if (!report.data) return <ErrorAlert title={tr('经营利润加载失败')} actionHint={
    <Button onClick={report.retry}>{tr('重新加载')}</Button>} />;
  if (!report.data.length) return <Result title={tr('暂无符合条件的订单')} />;
  const row = currency ? report.data.find((item) => item.currency === currency) : report.data[0];
  return <>
    <div className="tm-report-heading">
      <Space wrap>
        <Select aria-label={tr('报表币种')} value={currency || row?.currency} onChange={onCurrency}
          options={report.data.map((item) => ({ value: item.currency, label: item.currency }))} />
        {row && <Button aria-pressed={compare} loading={prior.loading} onClick={() => setCompare(!compare)}>
          {compare ? tr('退出对比') : tr('对比上期')}
        </Button>}
      </Space>
      <Typography.Text type="secondary">{tr('按下单时间统计，已核实利润不是会计利润。')}</Typography.Text>
    </div>
    {prior.failed && <ErrorAlert title={tr('上期数据加载失败')} actionHint={<Button onClick={prior.retry}>{tr('重试')}</Button>} />}
    {row ? <Metrics row={row} previous={prior.data} scope={current} /> : <Result title={tr('该币种暂无订单，请切换币种。')} />}
  </>;
}

export default function PeriodReport({ period }: { period: Period }) {
  const { state, setState } = useUrlQueryState<Partial<Record<typeof keys[number], string>>>(keys);
  const { can } = usePermission();
  const canSeeStores = can(PERMISSIONS.STORE_VIEW);
  const shops = useDashboardRead(readShops, canSeeStores);
  const { platform, shopId, reportDate, overviewCurrency } = state;
  const [asOf, setAsOf] = useState(Date.now);
  const prefs = readRegionalPreferences();
  const zone = prefs.timeZone || Intl.DateTimeFormat().resolvedOptions().timeZone;
  const periodInfo = useMemo(() => reportPeriod(period, reportDate, zone, asOf), [period, reportDate, zone, asOf]);
  const scopes = useMemo(() => periodInfo && ({
    current: { ...periodInfo.current, platform, shopId }, previous: { ...periodInfo.previous, platform, shopId },
  }), [periodInfo, platform, shopId]);
  const selectDate = (date?: string) => { setAsOf(Date.now()); setState({ reportDate: date }, { replace: true }); };
  if (!periodInfo || !scopes) return <ErrorAlert title={tr('报表日期无效')} actionHint={
    <Button onClick={() => selectDate()}>{tr('重置筛选')}</Button>} />;
  const { date, first, last, back, forward, partial, today } = periodInfo;
  return <section className="tm-period-report">
    <Card size="small">
      <div className="tm-report-heading">
        <div className="tm-report-filters">
          <Space.Compact>
            <Button icon={<LeftOutlined />} aria-label={tr('上一期')} onClick={() => selectDate(back)} />
            <DatePicker allowClear={false} aria-label={tr('报表日期')} format={prefs.dateFormat} value={dayjs(date)}
              disabledDate={(value) => value.format('YYYY-MM-DD') > today}
              onChange={(value) => value && selectDate(value.format('YYYY-MM-DD'))} />
            <Button icon={<RightOutlined />} aria-label={tr('下一期')} disabled={partial} onClick={() => selectDate(forward)} />
          </Space.Compact>
          <Select allowClear aria-label={tr('平台')} placeholder={tr('全部平台')} options={PLATFORM_OPTIONS}
            value={platform} onChange={(value) => setState({ platform: value, shopId: undefined }, { replace: true })} />
          {(canSeeStores || shopId) && <Select allowClear showSearch optionFilterProp="label" aria-label={tr('店铺')}
            placeholder={tr('全部店铺')} value={shopId} loading={shops.loading}
            options={shops.data?.list?.map((shop) => ({ value: shop.id, label: shop.shopName || shop.id }))}
            onChange={(value) => setState({ shopId: value }, { replace: true })} />}
          <Button icon={<ReloadOutlined />} onClick={() => setAsOf(Date.now())}>{tr('刷新')}</Button>
        </div>
        <Typography.Text type="secondary">
          {dayjs(first).format(prefs.dateFormat)}{last !== first ? ` – ${dayjs(last).format(prefs.dateFormat)}` : ''}{partial ? ` · ${dayjs(asOf).tz(zone).format('HH:mm')}` : ''} · {zone}
        </Typography.Text>
      </div>
    </Card>
    {shops.failed && <ErrorAlert title={tr('店铺列表加载失败')} actionHint={<Button onClick={shops.retry}>{tr('重试')}</Button>} />}
    <CashPeriod key={JSON.stringify([asOf, date, platform, shopId])} start={first} end={last} platform={platform} shopId={shopId} />
    <Summary key={JSON.stringify([asOf, date, zone, platform, shopId])} {...scopes} currency={overviewCurrency}
      onCurrency={(value) => setState({ overviewCurrency: value }, { replace: true })} />
  </section>;
}
