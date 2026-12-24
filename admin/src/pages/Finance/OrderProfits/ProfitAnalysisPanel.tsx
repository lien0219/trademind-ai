import { ArrowLeftOutlined, ReloadOutlined } from '@ant-design/icons';
import { Alert, Button, InputNumber, Radio, Space, Tag, Tooltip, Typography } from 'antd';
import type { ProColumns } from '@ant-design/pro-components';
import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { ErrorAlert, TmProTable } from '@/components/ui';
import { platformDisplayLabel } from '@/constants/platformLabels';
import { tr } from '@/i18n';
import {
  formatMarginBps, formatProfitAmount, isLossProduct, isLowGrossMargin, queryProfitAnalysis,
  type AnalysisOrder, type OrderProfitListParams, type ProfitAnalysis, type ProfitDimension, type ProfitGroup,
} from '@/services/profitability';
import { createTenantReadGuard } from '@/utils/tenantAsync';
import { formatDateTime } from '@/utils/formatTime';

type Props = {
  filters: ReactNode;
  params: OrderProfitListParams;
  onOrder: (id: string) => void;
};

type Focus = 'all' | 'loss' | 'low' | 'pending';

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
  const [dimension, setDimension] = useState<ProfitDimension>('shop');
  const [focus, setFocus] = useState<Focus>('all');
  const [threshold, setThreshold] = useState(10);
  const [selected, setSelected] = useState<ProfitGroup>();
  const [report, setReport] = useState<ProfitAnalysis>();
  const [error, setError] = useState('');
  const [refresh, setRefresh] = useState(0);
  const guard = useMemo(createTenantReadGuard, []);
  const { orderNo, platform, shopId, warehouseId, currency, status, start, end } = params;
  useEffect(() => {
    const current = guard.begin();
    setReport(undefined);
    setSelected(undefined);
    setError('');
    void queryProfitAnalysis({ orderNo, platform, shopId, warehouseId, currency, status, start, end })
      .then((data) => { if (current()) setReport(data); })
      .catch((cause) => {
        if (current()) setError((cause as Error)?.message || tr('经营利润加载失败'));
      });
    return () => guard.invalidate();
  }, [guard, orderNo, platform, shopId, warehouseId, currency, status, start, end, refresh]);

  const dimensions = { shop: tr('店铺'), platform: tr('平台'), product: tr('商品'), sku: 'SKU' };
  const orders = report?.orders ?? [];
  const loss = report?.groups.product.filter(isLossProduct) ?? [];
  const low = orders.filter((order) => isLowGrossMargin(order, threshold));
  const pending = orders.filter((order) => order.verifiedProfitMinor == null);
  const groups = focus === 'loss' ? loss : report?.groups[dimension] ?? [];
  const members = new Set(selected?.orderIds);
  const unattributed = new Set(selected?.unattributedOrderIds);
  const orderRows = selected ? orders.filter((row) => members.has(row.orderId)) : focus === 'low' ? low : pending;
  const showOrders = !!selected || focus === 'low' || focus === 'pending';
  const label = (row: ProfitGroup) => {
    if (!row.key) return tr('未归属');
    return dimension === 'platform' ? platformDisplayLabel(row.key) : row.label || row.key;
  };
  const groupColumns: ProColumns<ProfitGroup>[] = [
    {
      title: dimensions[dimension], width: 210, ellipsis: true,
      render: (_, row) => <Tooltip title={row.key}><span>{label(row)}</span></Tooltip>,
    },
    { title: tr('币种'), dataIndex: 'currency', width: 80 },
    { title: tr('已核实'), dataIndex: 'verifiedCount', width: 96, align: 'right' },
    { title: tr('待核算'), width: 96, align: 'right', render: (_, row) => (
      <Typography.Text type={row.pendingCount ? 'warning' : undefined}>{row.pendingCount}</Typography.Text>
    ) },
    { title: tr('已核实收入'), width: 155, align: 'right', render: (_, row) => formatProfitAmount(row.verifiedRevenueMinor, row.currency) },
    { title: tr('已核实利润'), width: 155, align: 'right', render: (_, row) => profitCell(row) },
    { title: tr('利润率'), width: 110, align: 'right', render: (_, row) => formatMarginBps(row.marginBps) },
    {
      title: tr('操作'), width: 104, fixed: 'right',
      render: (_, row) => <Button type="link" size="small" onClick={() => setSelected(row)}>{tr('查订单')}</Button>,
    },
  ];
  const orderColumns: ProColumns<AnalysisOrder>[] = [
    { title: tr('订单号'), dataIndex: 'orderNo', width: 210, ellipsis: true },
    { title: tr('币种'), dataIndex: 'currency', width: 80 },
    { title: tr('核算状态'), width: 175, render: (_, row) => {
      if (unattributed.has(row.orderId)) return <Tag color="warning">{tr('归属待核对')}</Tag>;
      return row.verifiedProfitMinor == null ? <Tag color="warning">{pendingLabel(row.pendingReason)}</Tag> : <Tag color="success">{tr('已核实')}</Tag>;
    } },
    { title: tr('已核实收入'), width: 155, align: 'right', render: (_, row) => unattributed.has(row.orderId) ? '—' : formatProfitAmount(row.verifiedRevenueMinor, row.currency) },
    { title: tr('已核实利润'), width: 155, align: 'right', render: (_, row) => unattributed.has(row.orderId) ? '—' : profitCell(row) },
    { title: tr('利润率'), width: 110, align: 'right', render: (_, row) => unattributed.has(row.orderId) ? '—' : formatMarginBps(row.marginBps) },
    { title: tr('毛利率'), width: 110, align: 'right', render: (_, row) => unattributed.has(row.orderId) ? '—' : formatMarginBps(row.grossMarginBps) },
    { title: tr('操作'), width: 106, fixed: 'right', render: (_, row) => (
      <Button type="link" size="small" onClick={() => onOrder(row.orderId)}>{tr('查来源')}</Button>
    ) },
  ];
  const controls = (
    <div className="tm-profit-analysis-controls">
      {filters}
      <Space wrap>
        {selected ? <>
          <Button icon={<ArrowLeftOutlined />} onClick={() => setSelected(undefined)}>{tr('返回汇总')}</Button>
          <Typography.Text strong className="tm-profit-group-name">{label(selected)} · {selected.currency}</Typography.Text>
        </> : <>
          <Radio.Group
            optionType="button"
            size="small"
            aria-label={tr('分析维度')}
            options={(Object.keys(dimensions) as ProfitDimension[]).map((value) => ({ value, label: dimensions[value] }))}
            value={focus === 'all' ? dimension : undefined}
            onChange={(event) => { setDimension(event.target.value); setFocus('all'); }}
          />
          {([
            ['loss', tr('亏损商品'), loss.length],
            ['low', tr('低毛利订单'), low.length],
            ['pending', tr('待核算'), pending.length],
          ] as const).map(([key, title, count]) => (
            <Button key={key} aria-pressed={focus === key} type={focus === key ? 'primary' : 'default'}
              onClick={() => {
                if (key === 'loss') setDimension('product');
                setFocus(focus === key ? 'all' : key);
              }}>
              {title}{report ? ` (${count})` : ''}
            </Button>
          ))}
          {focus === 'low' && <Space>
            <label htmlFor="profit-threshold">{tr('毛利率低于')}</label>
            <InputNumber id="profit-threshold" min={1} max={100} precision={0} value={threshold}
              onChange={(value) => { if (value != null) setThreshold(value); }} />%
          </Space>}
        </>}
        <Button icon={<ReloadOutlined />} aria-label={tr('重新加载')} onClick={() => setRefresh((n) => n + 1)} />
      </Space>
      {report && <Typography.Text type="secondary">{tr('计算时间')} {formatDateTime(report.calculatedAt)}</Typography.Text>}
    </div>
  );
  const tableProps = {
    search: false as const, options: false as const, cardBordered: true, filterBar: controls,
    loading: !report && !error, scroll: { x: showOrders ? 1101 : 1030 }, pagination: { pageSize: 20, showSizeChanger: false, responsive: true },
    locale: { emptyText: error ? tr('经营利润加载失败') : tr('暂无符合条件的订单') },
  };
  return <>
    <Alert showIcon type="info" message={tr('已核实仅指履约成本快照、运费实账和各项费用齐全，非会计实际利润。')}
      description={focus === 'low' ? tr('毛利率按扣除退款后的收入减商品成本计算，净收入为零时不参与筛选。')
        : (dimension === 'product' || dimension === 'sku') && focus !== 'pending'
          ? tr('跨组订单仅计入各组待核算。亏损商品只含全部订单已核实的商品。') : undefined} />
    {error && <ErrorAlert title={error} />}
    {showOrders ? (
      <TmProTable<AnalysisOrder> {...tableProps} key={`${focus}-${selected?.key}`} rowKey="orderId" columns={orderColumns} dataSource={orderRows} />
    ) : (
      <TmProTable<ProfitGroup> {...tableProps} key={`${focus}-${dimension}`} rowKey={(row) => `${row.currency}:${row.key}`} columns={groupColumns} dataSource={groups} />
    )}
  </>;
}
