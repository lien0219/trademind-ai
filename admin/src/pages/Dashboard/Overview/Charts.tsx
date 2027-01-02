import { EmptyState, SectionCard } from '@/components/ui';
import { expenseLabel } from '@/constants/profitLabels';
import { tr, trFormat } from '@/i18n';
import { formatProfitAmount } from '@/services/profitability';
import type { CurrencyOverview } from '@/types/profitAnalysis';
import { feeKeys } from '@/utils/skuEvidence';
import { InfoCircleOutlined } from '@ant-design/icons';
import { Button, Tooltip, Typography } from 'antd';
import { useState } from 'react';
import type { dailySeries, ReportingWindow } from './report';

type Series = NonNullable<ReturnType<typeof dailySeries>>;
type Line = 'revenue' | 'profit';

function dateTicks(dates: string[]) {
  const last = dates.length - 1;
  const showYear = Date.parse(dates[last]) - Date.parse(dates[0]) >= 365 * 86400000;
  const intervals = showYear ? 2 : last <= 6 ? last : 4;
  const ticks = new Map<number, string>();
  for (let i = 0; i <= intervals; i++) {
    const index = intervals ? Math.round(i * last / intervals) : 0;
    ticks.set(index, dates[index].slice(showYear ? 2 : 5));
  }
  return ticks;
}

function Plot({ series, currency, lines }: { series: Series; currency: string; lines?: Line[] }) {
  const money = (value: number | null | undefined) => formatProfitAmount(value, currency);
  const points = series.map(({ day }) => ({
    orders: day && day.verifiedCount + day.pendingCount,
    revenue: day?.verifiedRevenueMinor,
    profit: day?.verifiedProfitMinor,
  }));
  const values = points.flatMap((point) => lines ? lines.map((line) => point[line]) : [point.orders])
    .filter((value): value is number => value != null);
  if (!values.length) return <EmptyState compact title={tr('暂无已核实订单')} />;
  const ticks = dateTicks(series.map(({ date }) => date));
  const high = Math.max(0, ...values), low = Math.min(0, ...values);
  const span = high - low || 1;
  const level = (value: number) => (value - low) / span * 100;
  const zero = level(0);
  const amount = (value: number) => lines ? money(value).slice(currency.length + 1) : String(value);
  const x = (index: number) => (index + 0.5) / series.length * 100;
  return <div className="tm-dash-chart">
    <div className="tm-dash-axis">
      {high > 0 && zero < 84 && <span className="tm-dash-max">{amount(high)}</span>}
      <span style={{ bottom: `${zero}%` }}>0</span>
      {low < 0 && zero > 16 && <span>{amount(low)}</span>}
    </div>
    <div className="tm-dash-plot">
      <span className="tm-dash-baseline" style={{ bottom: `${zero}%` }} />
      {lines && <svg aria-hidden viewBox="0 0 100 100" preserveAspectRatio="none">
        {lines.map((line) => <path key={line} className={`is-${line}`} fill="none" stroke="currentColor" strokeWidth={2}
          vectorEffect="non-scaling-stroke" d={points.map((point, i) => {
            const value = point[line];
            if (value == null) return '';
            const command = points[i - 1]?.[line] == null ? 'M' : 'L';
            return `${command}${x(i)},${100 - level(value)}`;
          }).join(' ')} />)}
      </svg>}
      {series.map(({ date, label, day }, i) => {
        const point = points[i];
        const details = lines
          ? [`${tr('已核实收入')} ${money(point.revenue)}`, `${tr('已核实利润')} ${money(point.profit)}`]
          : [`${tr('订单数')} ${point.orders ?? '—'}`, `${tr('已核实')} ${day?.verifiedCount ?? '—'}`, `${tr('待核算')} ${day?.pendingCount ?? '—'}`];
        const tick = ticks.get(i);
        return <Tooltip key={date} trigger={['hover', 'focus', 'click']}
          title={<>{label}{details.map((text) => <div key={text}>{text}</div>)}</>}>
          <div className="tm-dash-column" role="img" tabIndex={0} aria-label={[label, ...details].join(' · ')}>
            {lines ? lines.map((line) => {
              const value = point[line];
              if (value == null) return null;
              return <i key={line} className={`is-${line}`} style={{ bottom: `calc(${level(value)}% - 3px)` }} />;
            }) : day && point.orders != null && <div className="tm-dash-stack" style={{ height: `${level(point.orders)}%` }}>
              {series.length <= 7 && <b>{point.orders}</b>}
              <i className="is-pending" style={{ flexGrow: day.pendingCount }} />
              <i className="is-verified" style={{ flexGrow: day.verifiedCount }} />
            </div>}
            {tick && <small>{tick}</small>}
          </div>
        </Tooltip>;
      })}
    </div>
  </div>;
}

function Legend({ name, label }: { name: string; label: string }) {
  return <span className={`tm-dash-key is-${name}`}><i aria-hidden />{label}</span>;
}

function Interval({ step, tail }: ReportingWindow) {
  const label = step === 1 ? tr('按日') : trFormat('每 {count} 天', { count: step });
  return <Typography.Text type="secondary">
    {label}{tail > 0 && ` · ${trFormat('最后一组 {count} 天', { count: tail })}`} · UTC
  </Typography.Text>;
}

export function OrderTrend({ series, period }: { series: Series; period: ReportingWindow }) {
  return <>
    <div className="tm-dash-chart-head">
      <Legend name="verified" label={tr('已核实')} />
      <Legend name="pending" label={tr('待核算')} />
      <Interval {...period} />
    </div>
    <Plot series={series} currency="" />
  </>;
}

// Keep the time axis discoverable without assigning a currency or plotting made-up zero amounts.
export function EmptyEarnings({ period }: { period: ReportingWindow }) {
  const ticks = dateTicks(period.dates);
  const labels = <div className="tm-dash-chart-head">
    <Legend name="revenue" label={tr('已核实收入')} />
    <Legend name="profit" label={tr('已核实利润')} />
  </div>;
  return <SectionCard compact className="tm-dash-earnings" title={tr('收入与利润')} headerExtra={labels}>
    <div className="tm-dash-empty-plot" role="img" aria-label={tr('暂无已核实订单')}>
      {period.dates.map((date, i) => <span key={date}>{ticks.get(i)}</span>)}
    </div>
  </SectionCard>;
}

export function Earnings({ series, currency, period }: { series: Series; currency: string; period: ReportingWindow }) {
  const [solo, setSolo] = useState<Line>();
  const labels = { revenue: tr('已核实收入'), profit: tr('已核实利润') };
  const lines: Line[] = ['revenue', 'profit'];
  const basis = tr('按下单时间统计，已核实利润不是会计利润。');
  const title = <>{tr('收入与利润')} <Tooltip title={basis} trigger={['hover', 'focus', 'click']}>
    <Button type="text" size="small" icon={<InfoCircleOutlined />} aria-label={basis} />
  </Tooltip></>;
  return <SectionCard compact className="tm-dash-earnings" title={title} headerExtra={currency}>
    <div className="tm-dash-chart-head">
      {lines.map((line) => <button key={line} type="button" aria-pressed={!solo || solo === line}
        onClick={() => setSolo(solo === line ? undefined : line)}>
        <Legend name={line} label={labels[line]} />
      </button>)}
      <Interval {...period} />
    </div>
    <Plot series={series} lines={solo ? [solo] : lines} currency={currency} />
  </SectionCard>;
}

export function Expenses({ row }: { row: CurrencyOverview }) {
  const { fees, currency } = row;
  const amounts = fees ? feeKeys.map((key) => ({ key, value: fees[key] })).sort((a, b) => b.value - a.value) : [];
  const low = Math.min(0, ...amounts.map(({ value }) => value));
  const span = Math.max(0, ...amounts.map(({ value }) => value)) - low || 1;
  return <SectionCard compact title={tr('已核实费用')} headerExtra={currency}>
    {!fees ? <EmptyState compact title={tr('暂无已核实订单')} /> : <div className="tm-dash-expenses">
      {amounts.map(({ key, value }) => <div key={key}>
        <span>{expenseLabel(key)}</span>
        <span className="tm-dash-track" aria-hidden><i style={{
          marginInlineStart: `${(Math.min(value, 0) - low) / span * 100}%`,
          width: `${Math.abs(value) / span * 100}%`,
          background: value < 0 ? 'var(--ant-color-success)' : 'var(--ant-color-info)',
        }} /></span>
        <strong>{formatProfitAmount(value, currency)}</strong>
      </div>)}
    </div>}
  </SectionCard>;
}
