import type { ProColumns } from '@ant-design/pro-components';
import { Link } from '@umijs/max';
import { Button, Card, Collapse, Empty, Grid, Space, Tag, Tooltip, Typography } from 'antd';
import { TmProTable } from '@/components/ui';
import { tr, trFormat } from '@/i18n';
import type { CashReport, Detail, Dimension, Group, Summary } from '@/services/cashFlow';
import { amount, delta, divided, ledgerLink, lengthOf, ratio, shift } from '@/services/cashFlowReport';

type Drill = (code: string, view: string, side?: string, group?: Group, dates?: { start: string; end: string }) => void;
type Props = { data: CashReport; drill: Drill };
const names = () => ({ in: tr('销售回款'), out: tr('采购付款'), net: tr('净现金流') });
const scope = (g: Dimension) => [g.platform, g.party || g.partyId, g.warehouse || g.warehouseId].filter(Boolean).join(' · ');
const signals = ['in', 'out', 'net'] as const;
const abs = (n: bigint) => n < 0n ? -n : n;
const strongest = (a: bigint, b: bigint) => a > abs(b) ? a : abs(b);

function Trend({ s, interval, data, drill }: Props & { s: Summary; interval: string }) {
  const visible = signals.filter((k) => k === 'net' ? s.current.net != null : k === 'in' ? !!s.incoming : !!s.outgoing);
  const peak = s.trend.reduce((p, point) => visible.reduce((v, k) => {
    const value = point[k];
    return value == null ? v : strongest(v, BigInt(value));
  }, p), 1n);
  return <section>
    <Space wrap><strong>{tr('收支趋势')}</strong>{visible.map((k) => <span key={k} className={`cash-${k}`}>{names()[k]}</span>)}</Space>
    {!s.trend.length ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} /> : <div className="cash-bars">
      {s.trend.map((point) => {
        const start = point.date < data.start ? data.start : point.date;
        const last = interval === 'month' ? shift(shift(point.date, 32).slice(0, 7) + '-01', -1) : shift(point.date, interval === 'week' ? 6 : 0);
        const end = last > data.end ? data.end : last;
        // The enterprise column is always net. A missing date must never
        // promote either gross side into the net column.
        const value = data.enterprise ? point.net : s.incoming ? point.in : point.out;
        const title = visible.map((k) => `${names()[k]} ${amount(point[k], s.currency)}`).join(' · ');
        return <Tooltip key={point.date} title={title}><button type="button" aria-label={`${start} ${title}`} onClick={() => drill(s.currency, 'entries', undefined, undefined, { start, end })}>
          <span>{start}</span><span className="cash-bars-track">{visible.map((k) => {
            const raw = point[k];
            if (raw == null) return null;
            const v = BigInt(raw);
            return <i key={k} className={`cash-${v < 0n ? 'negative' : k}`} style={{ width: `${Number(abs(v) * 10000n / peak) / 100}%` }} />;
          })}</span><strong>{amount(value, s.currency)}</strong>
        </button></Tooltip>;
      })}
    </div>}
  </section>;
}

export function Overview({ data, compare, interval, drill }: Props & { compare: boolean; interval: string }) {
  const days = lengthOf(data.start, data.end);
  return <>{data.currencies.map((s) => {
    const code = s.currency;
    const sides = [s.incoming, s.outgoing];
    const excluded = sides.reduce((v, st) => v + (st ? st.review + st.unconfirmed + st.blocked : 0), 0);
    const missing = sides.reduce((v, st) => v + (st?.missing ?? 0), 0);
    return <Card size="small" title={code} key={code}>
      <Space wrap>
        {!!excluded && <Button type="link" onClick={() => drill(code, 'excluded')}>{trFormat('未计入 {count} 笔待确认、待复核或异常单据', { count: excluded })}</Button>}
        {!!missing && <Button type="link" danger onClick={() => drill(code, 'missing')}>{tr('缺少实际发生日')} · {missing}</Button>}
      </Space>
      <div className="cash-metrics">{signals.map((k) => {
        const side = k === 'net' ? undefined : k;
        const current = s.current[k];
        if (k === 'in' && !s.incoming || k === 'out' && !s.outgoing || k === 'net' && !data.enterprise) return null;
        return <button key={k} type="button" onClick={() => drill(code, 'entries', side)}>
          {names()[k]}<strong className={`cash-${current?.startsWith('-') ? 'negative' : k}`}>{amount(current, code)}</strong>
          {side && !excluded && !(missing && data.basis === 'actual') && <span>{tr('日均')} · {amount(current ? divided(BigInt(current), BigInt(days))?.toString() : undefined, code)}</span>}
          {compare && !excluded && !(missing && data.basis === 'actual') && <span>{tr('上期')} {amount(s.previous[k], code)} · Δ {delta(current, s.previous[k], code)}</span>}
        </button>;
      })}</div>
      <div className="cash-grid"><Trend s={s} interval={interval} drill={drill} data={data} />
        <section><strong>{tr('当前余额')} · {tr('资金预测')}</strong>
          {sides.map((st, i) => st && <div key={i} className="cash-line">
            <Button type="link" onClick={() => drill(code, 'open', i ? 'out' : 'in')}>{i ? tr('未付余额') : tr('未收余额')} {amount(st.count ? st.open : undefined, code)}</Button>
            <Button danger={!!st.lateCount} type="link" onClick={() => drill(code, 'overdue', i ? 'out' : 'in')}>{tr('已逾期')} {amount(st.count ? st.overdue : undefined, code)}</Button>
          </div>)}
          {([['today', tr('今日')], ['seven', tr('今日及未来 7 天')], ['thirty', tr('今日及未来 30 天')]] as const).map(([k, title]) => <div className="cash-line" key={k}>
            <Button type="link" onClick={() => drill(code, k === 'today' ? 'dueToday' : k === 'seven' ? 'due7' : 'due30')}>{title}</Button>
            <div>{signals.map((v) => s[k][v] != null && <div key={v} className={`cash-${s[k][v]?.startsWith('-') ? 'negative' : v}`}>{names()[v]} {amount(s[k][v], code)}</div>)}</div>
          </div>)}
        </section>
      </div>
      <div className="cash-grid">{(['in', 'out'] as const).map((side) => {
        const stats = side === 'in' ? s.incoming : s.outgoing;
        if (!stats) return null;
        const ranked = data.groups.filter((g) => g.direction === side && g.currency === code && g.count && g.period !== '0')
          .sort((a, b) => BigInt(a.period) === BigInt(b.period) ? 0 : BigInt(a.period) > BigInt(b.period) ? -1 : 1);
        return <section key={side}>
          <strong>{side === 'in' ? tr('平台回款分析') : tr('供应商付款分析')}</strong>
          <div className="cash-line"><span>{tr('金额加权天数')} · {ratio(stats.weightedDays, stats.weight)}</span>
            <span>{tr('逾期金额 / 到期金额')} · {ratio(stats.overdue, stats.dueAmount, true)}</span></div>
          {ranked.slice(0, 5).map((g) => <div key={`${g.partyId}:${g.warehouseId}:${g.platform}`} className="cash-line">
            <Button type="link" onClick={() => drill(code, 'entries', side, g)}>{scope(g)}</Button>
            <span>{amount(g.period, code)} · {ratio(g.period, stats.period, true)}</span>
          </div>)}
        </section>;
      })}</div>
    </Card>;
  })}</>;
}

function metrics(g: Group, total: string) {
  const money = (v: string) => amount(g.count ? v : undefined, g.currency);
  const ages = [tr('未逾期'), '1–7', '8–15', '16–30', '31–60', '61–90', '90+'];
  return [
    [g.direction === 'in' ? tr('确认应收') : tr('确认应付'), money(g.confirmed)], [tr('含期初'), money(g.paid)],
    [tr('未结清'), money(g.open)], [tr('多收 / 多付'), money(g.excess)], [tr('已逾期'), money(g.overdue)],
    [tr('今日及未来 7 天'), money(g.seven)], [tr('今日及未来 30 天'), money(g.thirty)],
    [tr('已结清 / 部分 / 未收付'), `${g.settled} / ${g.partial} / ${g.unpaid}`],
    [tr('完成率'), ratio((BigInt(g.confirmed) - BigInt(g.open)).toString(), g.confirmed, true)],
    [tr('逾期金额 / 到期金额'), ratio(g.overdue, g.dueAmount, true)],
    [tr('逾期单 / 到期单'), `${g.lateCount} / ${g.dueCount} · ${ratio(g.lateCount, g.dueCount, true)}`],
    [tr('平均逾期天数'), ratio(g.lateDays, g.lateCount)], [tr('期间金额占比'), ratio(g.period, total, true)],
    [tr('单笔平均天数'), ratio(g.days, g.samples)], [tr('金额加权天数'), ratio(g.weightedDays, g.weight)],
    [tr('最长天数'), g.maxDays ?? '—'], [tr('整单结清天数'), ratio(g.closedDays, g.closedSamples)],
    [tr('提前 / 当日 / 延迟'), `${g.early} / ${g.onTime} / ${g.late}`], [tr('缺少实际发生日'), g.missing],
    [tr('未计入'), g.unconfirmed + g.blocked + g.review], [tr('未计入整单周期'), g.excluded],
    ...g.aging.map((v, i) => [i ? `${tr('逾期天数')} ${ages[i]}` : ages[i], money(v)]),
  ];
}
export function Analysis({ data, side, drill }: Props & { side: string }) {
  const groups = data.groups.filter((g) => g.direction === side).sort((a, b) => a.currency.localeCompare(b.currency) ||
    (BigInt(a.period) === BigInt(b.period) ? 0 : BigInt(a.period) > BigInt(b.period) ? -1 : 1));
  const first = new Map<string, number>();
  const totals = new Map(data.currencies.map((s) => [s.currency, s]));
  groups.forEach((g, i) => { if (!first.has(g.currency)) first.set(g.currency, i); });
  return <>
    <Typography.Text type="secondary">{tr('周期按首次结算或末次收货至实际收付日计算；余额和周期按当前台账。')}</Typography.Text>
    {!groups.length ? <Empty /> : <Collapse items={groups.map((g, i) => {
      const s = totals.get(g.currency)!;
      return { key: `${g.currency}:${g.partyId}:${g.warehouseId}:${g.platform}`, label: <div className="cash-line">
        <span>{i - first.get(g.currency)! + 1}. {scope(g)}{(g.blocked + g.unconfirmed + g.review > 0 || (data.basis === 'actual' && g.missing > 0)) && <Tag color="warning">{tr('凭据不完整，无法比较。')}</Tag>}</span><strong>{amount(g.count && !(data.basis === 'actual' && g.missing && g.period === '0') ? g.period : undefined, g.currency)}</strong>
      </div>, children: <>
        <div className="cash-stats">{metrics(g, s.current[g.direction] ?? '0').map(([k, v]) => <div key={k}><span>{k}</span><strong>{v}</strong></div>)}</div>
        <Space wrap>{Object.entries({ entries: tr('有效凭据'), documents: tr('全部单据'), overdue: tr('已逾期'), excess: tr('多收 / 多付'), due7: tr('今日及未来 7 天'), largest: tr('未结余额从高到低') }).map(([v, label]) =>
          <Button key={v} onClick={() => drill(g.currency, v, side, g)}>{label}</Button>)}</Space>
      </> };
    })} />}
  </>;
}

const stateLabel = (key: string) => ({ overdue: tr('已逾期'), due_today: tr('今日到期'), settled: tr('已结清'), excess: tr('多收待核对'), credit: tr('多付待核对'),
  unconfirmed: tr('待确认期初'), review: tr('应收待复核'), blocked: tr('凭据异常'), partial: tr('部分回款'), open: tr('待付款'), pending: tr('待回款') }[key]);
export function Details({ rows, page, total, onPage }: { rows: Detail[]; page: number; total: number; onPage: (page: number) => void }) {
  const narrow = !Grid.useBreakpoint().md;
  const source = (r: Detail) => <div><Link to={ledgerLink(r)}>{r.number}</Link><div>{scope(r)}</div>
    <Tag>{names()[r.direction]}</Tag>{r.entryId ? r.reversal ? `${tr('已冲正')} → ${r.reversal}` : tr('有效凭据') : stateLabel(r.state)}</div>;
  const money = (r: Detail) => <div><strong>{amount(r.amount ?? r.confirmed, r.currency)}</strong>
    {!r.entryId && r.open && <div>{tr('未结清')} {amount(r.open, r.currency)}</div>}
    {r.excess && r.excess !== '0' && <div>{tr('多收 / 多付')} {amount(r.excess, r.currency)}{r.creditSince && ` · ${tr('记录起日')} ${r.creditSince}`}</div>}
    {r.adjusted && r.adjusted !== '0' && <div>{tr('退款 / 退货')} {amount(r.adjusted, r.currency)}</div>}</div>;
  const dates = (r: Detail) => <div>{r.entryId && <div>{tr('实际发生日（UTC）')} {r.occurredOn ?? '—'}<div>{tr('周期天数')} {r.cycle ?? '—'}</div></div>}
    {r.first && <div>{r.direction === 'in' ? tr('结算') : tr('收货')} {r.first} – {r.last}</div>}
    {r.due && <div>{tr('约定到期日（UTC）')} {r.due}</div>}</div>;
  const evidence = (r: Detail) => r.entryId && <div>{r.reference}<div>{r.createdAt?.slice(0, 19).replace('T', ' ')} UTC</div><small>{r.actor}</small></div>;
  const columns: ProColumns<Detail>[] = narrow ? [{ title: tr('收支明细'), render: (_, r) => <div className="cash-mobile">{source(r)}{money(r)}{dates(r)}{evidence(r)}</div> }] : [
    { title: tr('业务来源'), width: 230, render: (_, r) => source(r) }, { title: tr('日期'), width: 280, render: (_, r) => dates(r) },
    { title: `${tr('凭据编号')} / ${tr('登记时间')} / ${tr('经办人')}`, width: 235, render: (_, r) => evidence(r) },
    { title: tr('金额'), align: 'right', width: 215, render: (_, r) => money(r) },
  ];
  return <TmProTable<Detail> columns={columns} search={false} options={false} rowKey={(r) => `${r.direction}:${r.entryId ?? r.id}`}
    scroll={narrow ? undefined : { x: 960 }} dataSource={rows} pagination={{ current: page, total, pageSize: 20, responsive: true, showSizeChanger: false, onChange: onPage }} />;
}
