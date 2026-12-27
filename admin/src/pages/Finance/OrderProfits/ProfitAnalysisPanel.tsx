import { ArrowLeftOutlined, ReloadOutlined } from '@ant-design/icons';
import { Alert, Button, Grid, InputNumber, Popconfirm, Radio, Select, Space, Spin, Tag, Tooltip, Typography } from 'antd';
import type { ProColumns } from '@ant-design/pro-components';
import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { ErrorAlert, TmProTable } from '@/components/ui';
import { platformDisplayLabel } from '@/constants/platformLabels';
import { tr, trFormat } from '@/i18n';
import { useUrlQueryState } from '@/hooks/useUrlState';
import {
  formatMarginBps, formatProfitAmount, isLossProduct, isLowGrossMargin, queryProfitAnalysis,
  type AnalysisOrder, type OrderProfitListParams, type ProfitAnalysis, type ProfitDimension, type ProfitGroup, type ProfitGap,
} from '@/services/profitability';
import { createTenantReadGuard } from '@/utils/tenantAsync';
import { formatDateTime } from '@/utils/formatTime';

import ProfitOverview from './ProfitOverview';
import { AllocationDetails, Diagnosis, GapActions } from './OrderEvidence';
import { expenseSignals, productPerformance, type Performance } from './insights';
import { gapLabels, performanceLabels } from './insightLabels';
import { profitViewKeys, readProfitView, type ProfitViewQuery, type Focus } from './profitView';
import PriceScenarioDrawer from './PriceScenarioDrawer';

type Props = {
  filters: ReactNode;
  params: OrderProfitListParams;
  onOrder: (id: string) => void;
};

function pendingLabel(reason?: string) {
  switch (reason) {
    case 'payment': return tr('付款状态待核对');
    case 'historical_cost_snapshot_missing':
    case 'supplier_cost_missing':
    case 'order_items_missing':
    case 'cost_snapshot': return tr('待核实履约成本');
    case 'freight_billing_unresolved':
    case 'freight_bill': return tr('待核实承运商账单');
    case 'refund_execution_missing':
    case 'refund_execution_unresolved':
    case 'refund_ledger': return tr('退款待核对');
    default: return tr('待核算');
  }
}

function profitCell(row: ProfitGroup | AnalysisOrder) {
  const value = row.verifiedProfitMinor;
  return <Typography.Text type={value != null && value < 0 ? 'danger' : undefined}>
    {formatProfitAmount(value, row.currency)}
  </Typography.Text>;
}

export default function ProfitAnalysisPanel({ filters, params, onOrder }: Props) {
  const narrow = !Grid.useBreakpoint().md;
  const [filtersOpen, setFiltersOpen] = useState(false);
  const { state: view, setState: setView } = useUrlQueryState<ProfitViewQuery>(profitViewKeys);
  const [pricing, setPricing] = useState(false);
  const [prior, setPrior] = useState<{ key: string; count: number }>();
  const [confirmedScope, setConfirmedScope] = useState<string>();
  const [selected, setSelected] = useState<ProfitGroup>();
  const [report, setReport] = useState<ProfitAnalysis>();
  const [error, setError] = useState('');
  const [refresh, setRefresh] = useState(0);
  const guard = useMemo(createTenantReadGuard, []);
  const { orderNo, platform, shopId, warehouseId, currency, status, start, end } = params;
  const scope = JSON.stringify([orderNo, platform, shopId, warehouseId, currency, status, start, end]);
  const filterCount = [orderNo, platform, shopId, warehouseId, currency, status, start || end].filter(Boolean).length;
  const { overview, dimension, focus, gap, performance, sort, threshold } = readProfitView(view, confirmedScope === scope);
  const allocation = confirmedScope === scope && !overview;
  useEffect(() => {
    if (confirmedScope && (confirmedScope !== scope || overview)) setConfirmedScope(undefined);
  }, [scope, confirmedScope, overview]);
  useEffect(() => {
    const current = guard.begin();
    setReport(undefined);
    setPricing(false);
    setSelected(undefined);
    setError('');
    void queryProfitAnalysis({ orderNo, platform, shopId, warehouseId, currency, status, start, end,
      mode: overview ? 'overview' : undefined, allocation: allocation ? 'sales_units_v1' : undefined })
      .then((data) => {
        if (!current()) return;
        if ((allocation && data.allocationVersion !== 'sales_units_v1') || (overview && data.mode !== 'overview')) {
          throw new Error(tr('经营利润加载失败'));
        }
        setReport(data);
      })
      .catch((cause) => {
        if (current()) setError((cause as Error)?.message || tr('经营利润加载失败'));
      });
    return () => guard.invalidate();
  }, [guard, orderNo, platform, shopId, warehouseId, currency, status, start, end, refresh, overview, allocation]);

  const dimensions = { shop: tr('店铺'), platform: tr('平台'), product: tr('商品'), sku: 'SKU' };
  const orders = report?.orders ?? [];
  const loss = useMemo(() => report?.groups.product.filter(isLossProduct) ?? [], [report]);
  const low = orders.filter((order) => isLowGrossMargin(order, threshold));
  const pending = orders.filter((order) => order.verifiedProfitMinor == null);
  const exceptions = useMemo(() => report?.orders.filter((r) => r.gaps?.length) ?? [], [report]);
  const gapCounts = useMemo(() => {
    const counts: Partial<Record<ProfitGap, number>> = {};
    for (const row of exceptions) {
      for (const reason of row.gaps ?? []) counts[reason] = (counts[reason] ?? 0) + 1;
    }
    return counts;
  }, [exceptions]);
  const projections = orders.filter((r) => r.allocation?.length || r.allocationIssue);
  const { signals, eligible } = useMemo(() => expenseSignals(report?.orders ?? []), [report]);
  const products = dimension === 'product' || dimension === 'sku';
  const skuFilter = dimension === 'sku' && focus === 'all' ? view.productSkuId : undefined;
  const classify = useMemo(() => productPerformance(report?.groups[dimension] ?? []), [dimension, report]);
  const groups = useMemo(() => (focus === 'loss' ? loss : report?.groups[dimension] ?? [])
    .filter((row) => !skuFilter || row.key === skuFilter)
    .filter((row) => !products || focus === 'loss' || !performance || classify(row) === performance)
    .sort((a, b) => {
      if (a.currency !== b.currency) return a.currency.localeCompare(b.currency);
      if (sort === 'units') return (b.verifiedUnits ?? 0) - (a.verifiedUnits ?? 0);
      if (a.verifiedProfitMinor == null || b.verifiedProfitMinor == null) return Number(a.verifiedProfitMinor == null) - Number(b.verifiedProfitMinor == null);
      return (a.verifiedProfitMinor - b.verifiedProfitMinor) * (sort === 'loss' ? 1 : -1);
    }), [focus, report, loss, products, performance, classify, dimension, sort, skuFilter]);
  const members = new Set(selected?.orderIds);
  const unattributed = new Set(selected?.unattributedOrderIds);
  const orderRows = selected ? orders.filter((row) => members.has(row.orderId))
    : focus === 'low' ? low : focus === 'diagnosis' ? orders.filter((r) => signals.has(r.orderId))
      : focus === 'exceptions' ? exceptions.filter((r) => !gap || r.gaps?.includes(gap))
        : focus === 'allocation' ? projections : pending;
  const showOrders = !!selected || !['all', 'loss'].includes(focus);
  const changeFocus = (next: Focus) => {
    setView({ profitFocus: focus === next || next === 'all' ? undefined : next,
      profitGap: undefined, profitPerformance: undefined, productSkuId: undefined,
      ...(next === 'loss' ? { profitDimension: 'product', profitSort: undefined } : {}),
    }, { replace: true });
  };
  const reviewKey = focus === 'exceptions' || focus === 'pending' ? JSON.stringify([scope, focus, gap]) : undefined;
  useEffect(() => { setPrior(undefined); }, [reviewKey]);
  const reload = () => {
    setPrior(report && reviewKey ? { key: reviewKey, count: orderRows.length } : undefined);
    setRefresh((n) => n + 1);
  };
  const label = (row: ProfitGroup) => {
    if (!row.key) return tr('未归属');
    return dimension === 'platform' ? platformDisplayLabel(row.key) : row.label || row.key;
  };
  const groupColumns: ProColumns<ProfitGroup>[] = [
    {
      title: dimensions[dimension], width: 182, ellipsis: true,
      render: (_, row) => <Tooltip title={row.key}><span>{label(row)}</span></Tooltip>,
    },
    { title: tr('币种'), dataIndex: 'currency', width: 80 },
    { title: tr('已核实'), dataIndex: 'verifiedCount', width: 86, align: 'right' },
    { title: tr('待核算'), width: 86, align: 'right', render: (_, row) => (
      <Typography.Text type={row.pendingCount ? 'warning' : undefined}>{row.pendingCount}</Typography.Text>
    ) },
    { title: tr('已核实收入'), width: 143, align: 'right', render: (_, row) => formatProfitAmount(row.verifiedRevenueMinor, row.currency) },
    { title: tr('已核实利润'), width: 143, align: 'right', render: (_, row) => profitCell(row) },
    { title: tr('利润率'), width: 92, align: 'right', render: (_, row) => formatMarginBps(row.marginBps) },
    {
      title: tr('操作'), width: 104, fixed: 'right',
      render: (_, row) => <Button type="link" size="small" onClick={() => setSelected(row)}>{tr('查订单')}</Button>,
    },
  ];
  groupColumns.splice(2, 0, { title: tr('核实订单件数'), dataIndex: 'verifiedUnits', width: 120, align: 'right',
    render: (_, row) => row.verifiedCount ? row.verifiedUnits ?? '—' : '—' });
  if (products) groupColumns.splice(2, 0, { title: tr('经营表现'), width: 118,
    render: (_, row) => <Tag>{performanceLabels[classify(row)]()}</Tag> });
  if (products && allocation) groupColumns.splice(-1, 0, {
    title: tr('分摊试算利润'), width: 185, align: 'right', render: (_, row) => (
      <span>{formatProfitAmount(row.allocatedProfitMinor, row.currency)}{row.allocatedCount ? ` (${row.allocatedCount})` : ''}</span>
    ),
  });
  const orderColumns: ProColumns<AnalysisOrder>[] = [
    { title: tr('订单号'), dataIndex: 'orderNo', width: 210, ellipsis: true },
    { title: tr('币种'), dataIndex: 'currency', width: 80 },
    { title: tr('核算状态'), width: 175, render: (_, row) => {
      if (unattributed.has(row.orderId)) return <Tag color="warning">{tr('归属待核对')}</Tag>;
      return row.verifiedProfitMinor == null ? <Tag color="warning">{pendingLabel(row.pendingReason)}</Tag> : <Tag color="success">{tr('已核实')}</Tag>;
    } },
    { title: tr('已核实收入'), width: 143, align: 'right', render: (_, row) => unattributed.has(row.orderId) ? '—' : formatProfitAmount(row.verifiedRevenueMinor, row.currency) },
    { title: tr('已核实利润'), width: 143, align: 'right', render: (_, row) => unattributed.has(row.orderId) ? '—' : profitCell(row) },
    { title: tr('利润率'), width: 92, align: 'right', render: (_, row) => unattributed.has(row.orderId) ? '—' : formatMarginBps(row.marginBps) },
    { title: tr('毛利率'), width: 92, align: 'right', render: (_, row) => unattributed.has(row.orderId) ? '—' : formatMarginBps(row.grossMarginBps) },
    { title: tr('操作'), width: 106, fixed: 'right', render: (_, row) => (
      <Button type="link" size="small" onClick={() => onOrder(row.orderId)}>{tr('查来源')}</Button>
    ) },
  ];
  if (focus === 'exceptions' || focus === 'pending') orderColumns.splice(3, 0, {
    title: tr('核对项目'), width: 300, render: (_, row) => <GapActions order={row} onOrder={onOrder} />,
  });
  if (focus === 'diagnosis') orderColumns.splice(3, 0, {
    title: tr('异常费用占比'), width: 320, render: (_, row) => <Diagnosis signals={signals.get(row.orderId) ?? []} />,
  });
  if (focus === 'allocation') orderColumns.splice(3, 0, { title: tr('费用分摊'), width: 196,
    render: (_, row) => row.allocationIssue ? `${tr('无法分摊')} · ${gapLabels[row.allocationIssue]()}` : tr('仅试算'),
  });
  const controls = (
    <div className="tm-profit-analysis-controls">
      {narrow && <Button aria-expanded={filtersOpen} onClick={() => setFiltersOpen(!filtersOpen)}>
        {tr('筛选')}{filterCount ? ` (${filterCount})` : ''}
      </Button>}
      {(!narrow || filtersOpen) && filters}
      <Space wrap>
        <Button type={overview ? 'primary' : 'default'} aria-pressed={overview} onClick={() => {
          changeFocus('overview'); setSelected(undefined); setConfirmedScope(undefined);
        }}>{overview ? tr('返回明细') : tr('经营看板')}</Button>
        {overview ? null : selected ? <>
          <Button icon={<ArrowLeftOutlined />} onClick={() => setSelected(undefined)}>{tr('返回汇总')}</Button>
          <Typography.Text strong className="tm-profit-group-name">{label(selected)} · {selected.currency}</Typography.Text>
        </> : <>
          <Radio.Group
            optionType="button"
            aria-label={tr('分析维度')}
            options={(Object.keys(dimensions) as ProfitDimension[]).map((value) => ({ value, label: dimensions[value] }))}
            value={focus === 'all' ? dimension : undefined}
            onChange={(event) => setView({
              profitDimension: event.target.value, profitFocus: undefined, profitPerformance: undefined, profitGap: undefined, productSkuId: undefined,
            }, { replace: true })}
          />
          {([
            ['loss', tr('亏损商品'), loss.length],
            ['low', tr('低毛利订单'), low.length],
            ['pending', tr('待核算'), pending.length],
            ['exceptions', tr('核算异常'), exceptions.length],
            ['diagnosis', tr('AI 经营诊断'), signals.size],
          ] as const).map(([key, title, count]) => (
            <Button key={key} aria-pressed={focus === key} type={focus === key ? 'primary' : 'default'}
              onClick={() => changeFocus(key)}>
              {title}{report ? ` (${count})` : ''}
            </Button>
          ))}
          {allocation ? <>
            <Button aria-pressed={focus === 'allocation'} type={focus === 'allocation' ? 'primary' : 'default'} onClick={() => changeFocus('allocation')}>{tr('分摊明细')} ({projections.length})</Button>
            <Button onClick={() => { setConfirmedScope(undefined); changeFocus('all'); }}>{tr('退出试算')}</Button>
          </> : <Popconfirm title={tr('确认按件数分摊运费和仓库费，按销售额分摊平台费和广告费？')}
            styles={{ root: { maxWidth: 'min(420px, calc(100vw - 32px))' } }}
            description={tr('退款按原单明细归属。仅试算，不计入已核实利润。')}
            onConfirm={() => { setConfirmedScope(scope); changeFocus('allocation'); }}>
            <Button disabled={!report}>{tr('费用分摊')}</Button>
          </Popconfirm>}
          {focus === 'exceptions' && <Select aria-label={tr('核对项目')} style={{ width: 192 }} allowClear placeholder={tr('核对项目')}
            value={gap} onChange={(value) => setView({ profitGap: value }, { replace: true })} options={(Object.keys(gapLabels) as ProfitGap[]).map((key) => ({ value: key,
              label: `${gapLabels[key]()} (${gapCounts[key] ?? 0})` }))} />}
          {focus === 'all' && <Select aria-label={tr('排序')} value={sort} onChange={(value) => setView({ profitSort: value }, { replace: true })} style={{ width: 154 }} options={[
            { value: 'loss', label: tr('利润从低到高') }, { value: 'profit', label: tr('利润从高到低') }, { value: 'units', label: tr('件数从高到低') },
          ]} />}
          {focus === 'all' && products && <Select aria-label={tr('经营表现')} allowClear value={performance} onChange={(value) => setView({ profitPerformance: value }, { replace: true })}
            placeholder={tr('经营表现')} style={{ width: 146 }} options={(Object.keys(performanceLabels) as Performance[]).map((key) => ({ value: key, label: performanceLabels[key]() }))} />}
          {skuFilter && <Tag closable className="tm-profit-sku-filter" onClose={() => setView({ productSkuId: undefined }, { replace: true })}>
            {tr('规格')} · {report?.groups.sku.find((row) => row.key === skuFilter)?.label || skuFilter}
          </Tag>}
          {focus === 'all' && dimension === 'sku' && <Button disabled={!groups.length} onClick={() => setPricing(true)}>
            {tr('定价试算')}
          </Button>}
          {focus === 'low' && <Space>
            <label htmlFor="profit-threshold">{tr('毛利率低于')}</label>
            <InputNumber id="profit-threshold" min={1} max={100} precision={0} value={threshold}
              onChange={(value) => { if (value != null) setView({ grossThreshold: value }, { replace: true }); }} />%
          </Space>}
        </>}
        <Button icon={<ReloadOutlined />} aria-label={tr('重新加载')} onClick={reload} />
      </Space>
      {allocation && <Typography.Text type="warning">{tr('退款按原单明细归属。仅试算，不计入已核实利润。')} · V1</Typography.Text>}
      {focus === 'diagnosis' && <Typography.Text type="secondary">{tr('本地近邻检测：同币种至少 12 笔已核实正收入订单，异常仅供复核。')}</Typography.Text>}
      {report && prior && prior.key === reviewKey && <Typography.Text>
        {trFormat('刷新前 {before} 单，当前 {after} 单', { before: prior.count, after: orderRows.length })}
      </Typography.Text>}
      {report && <Typography.Text type="secondary">{tr('计算时间')} {formatDateTime(report.calculatedAt)}</Typography.Text>}
    </div>
  );
  const tableProps = {
    search: false as const, options: false as const, cardBordered: true, filterBar: controls,
    loading: !report && !error, scroll: { x: (showOrders ? orderColumns : groupColumns).reduce((sum, col) => sum + Number(col.width), 0) + (allocation && showOrders ? 54 : 0) }, pagination: { pageSize: 20, showSizeChanger: false, responsive: true },
    locale: { emptyText: error ? tr('经营利润加载失败') : focus === 'diagnosis' && !eligible ? tr('样本不足') : tr('暂无符合条件的订单') },
  };
  return <>
    <Alert showIcon type="info" message={tr('已核实仅指履约成本快照、运费实账和各项费用齐全，非会计实际利润。')}
      description={overview ? tr('看板最多汇总 30000 单，按 UTC 日期分组。') : focus === 'low' ? tr('毛利率按扣除退款后的收入减商品成本计算，净收入为零时不参与筛选。')
        : products && (focus === 'all' || focus === 'loss')
          ? tr('跨组订单仅计入各组待核算。亏损商品只含全部订单已核实的商品。') : undefined} />
    {error && <ErrorAlert title={error} />}
    {pricing && report && focus === 'all' && dimension === 'sku' && (
      <PriceScenarioDrawer groups={groups} orders={orders} onClose={() => setPricing(false)} />
    )}
    {overview ? <>
      {controls}
      {!report && !error && <Spin aria-label={tr('加载中')} />}
      {report && !report.overview?.length && <Typography.Text>{tr('暂无符合条件的订单')}</Typography.Text>}
      {report && <ProfitOverview data={report.overview ?? []} selected={view.overviewCurrency}
        onSelect={(value) => setView({ overviewCurrency: value }, { replace: true })}
        onGap={(code, reason) => setView({
          currency: code, profitFocus: 'exceptions', profitGap: reason, profitPerformance: undefined, page: undefined,
        })} />}
    </> : showOrders ? (
      <TmProTable<AnalysisOrder> {...tableProps} key={`${focus}-${selected?.key}`} rowKey="orderId" columns={orderColumns} dataSource={orderRows}
        expandable={allocation ? { rowExpandable: (row) => !!row.allocation?.length || !!row.allocationIssue,
          expandedRowRender: (row) => <AllocationDetails order={row} /> } : undefined} />
    ) : (
      <TmProTable<ProfitGroup> {...tableProps} key={`${focus}-${dimension}`} rowKey={(row) => `${row.currency}:${row.key}`} columns={groupColumns} dataSource={groups} />
    )}
  </>;
}
