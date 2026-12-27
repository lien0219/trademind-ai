import { Button, Card, Col, Row, Select, Space, Table, Typography } from 'antd';
import { MetricCard } from '@/components/ui';
import { tr, trFormat } from '@/i18n';
import { formatMarginBps, formatProfitAmount, type CurrencyOverview, type ProfitGap, type ProfitPeriod } from '@/services/profitability';
import { dailyChange, feeKeys, shareBps } from './insights';
import { expenseLabel, gapLabels } from './insightLabels';

export default function ProfitOverview({ data, selected, onSelect, onGap }: {
  selected?: string;
  onSelect: (currency: string) => void;
  data: CurrencyOverview[];
  onGap: (currency: string, gap: ProfitGap) => void;
}) {
  const summary = data.find((s) => s.currency === selected) ?? data[0];
  if (!summary) return null;
  const { currency, days, fees } = summary;
  const money = (v: number | null) => formatProfitAmount(v, currency);
  const prior = new Map(days.map((d, i) => [d.date, days[i - 1]]));
  const peak = days.reduce((max, day) => Math.max(max, Math.abs(day.verifiedProfitMinor ?? 0)), 1);
  return <Card className="tm-profit-overview" title={tr('经营看板')} extra={
    <Select aria-label={tr('报表币种')} value={currency} onChange={onSelect} options={data.map((s) => ({ value: s.currency, label: s.currency }))} />
  }>
    <Row gutter={[12, 12]}>
      <Col xs={24} sm={12} xl={6}><MetricCard title={tr('已核实收入')} value={money(summary.verifiedRevenueMinor)}
        description={`${tr('毛利率')} ${formatMarginBps(summary.grossMarginBps)}`} /></Col>
      <Col xs={24} sm={12} xl={6}><MetricCard title={tr('已核实利润')} value={money(summary.verifiedProfitMinor)}
        intent={summary.verifiedProfitMinor != null && summary.verifiedProfitMinor < 0 ? 'danger' : 'primary'}
        description={`${tr('利润率')} ${formatMarginBps(summary.marginBps)}`} /></Col>
      <Col xs={24} sm={12} xl={6}><MetricCard title={tr('核算完整率')} value={formatMarginBps(summary.completeBps)}
        description={`${tr('已核实')} ${summary.verifiedCount} / ${summary.verifiedCount + summary.pendingCount}`} /></Col>
      <Col xs={24} sm={12} xl={6}><MetricCard title={tr('待核算订单已知收入')} value={money(summary.knownPendingRevenueMinor)}
        description={trFormat('待核算 {count} 单，收入未知 {unknown} 单', { count: summary.pendingCount, unknown: summary.unknownRevenueCount })} /></Col>
    </Row>
    <div className="tm-profit-costs">
      {feeKeys.map((fee) => <div key={fee}>
        <Typography.Text type="secondary">{expenseLabel(fee)}</Typography.Text>
        <Space wrap><strong>{money(fees?.[fee] ?? null)}</strong>
          <Typography.Text type="secondary">{fees && summary.verifiedRevenueMinor ? formatMarginBps(shareBps(fees[fee], summary.verifiedRevenueMinor)) : '—'}</Typography.Text>
        </Space>
      </div>)}
    </div>
    {!!Object.keys(summary.gapCounts).length && <Space wrap className="tm-profit-gap-counts">
      <Typography.Text strong>{tr('核算异常')}</Typography.Text>
      {(Object.keys(summary.gapCounts) as ProfitGap[]).map((key) => (
        <Button key={key} type="link" size="small" disabled={!currency || !Object.hasOwn(gapLabels, key)}
          onClick={() => onGap(currency, key)}>{gapLabels[key]?.() ?? tr('待核算')} · {summary.gapCounts[key]}</Button>
      ))}
    </Space>}
    <Table<ProfitPeriod> size="small" key={currency} rowKey={(r) => r.date ?? 'unknown'} dataSource={[...days].reverse()}
      scroll={{ x: 940 }} pagination={{ pageSize: 14, showSizeChanger: false, responsive: true, hideOnSinglePage: true }} columns={[
        { title: tr('日期（UTC）'), dataIndex: 'date', width: 138, render: (v) => v || '—' },
        { title: tr('已核实收入'), align: 'right', render: (_, d) => money(d.verifiedRevenueMinor) },
        { title: tr('已核实利润'), align: 'right', render: (_, d) => <div className="tm-profit-bar">
          {d.verifiedProfitMinor != null && <span className={d.verifiedProfitMinor < 0 ? 'loss' : ''} style={{ width: `${100 * Math.abs(d.verifiedProfitMinor) / peak}%` }} />}
          {money(d.verifiedProfitMinor)}</div> },
        { title: tr('较前日利润变化'), align: 'right', render: (_, d) => {
          const p = prior.get(d.date);
          return money(dailyChange(d.date, p?.date, d.verifiedProfitMinor, p?.verifiedProfitMinor ?? null));
        } },
        { title: tr('毛利率'), align: 'right', render: (_, d) => formatMarginBps(d.grossMarginBps) },
        { title: tr('利润率'), align: 'right', render: (_, d) => formatMarginBps(d.marginBps) },
        { title: tr('待核算'), dataIndex: 'pendingCount', align: 'right' },
      ]} />
  </Card>;
}
