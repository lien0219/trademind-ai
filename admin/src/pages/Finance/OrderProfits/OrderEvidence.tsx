import { Link } from '@umijs/max';
import { Button, Space, Table, Typography } from 'antd';
import { usePermission } from '@/hooks/usePermission';
import { PERMISSIONS, type PermissionKey } from '@/utils/permission';
import { tr, trFormat } from '@/i18n';
import { formatMarginBps, formatProfitAmount, type AllocationLine, type AnalysisOrder } from '@/services/profitability';
import { actions, expenseLabel, gapLabels } from './insightLabels';
import { feeKeys, type FeeKey, type Signal } from './insights';

const sources: Record<Exclude<FeeKey, 'productCost'>, [PermissionKey, string]> = {
  refund: [PERMISSIONS.SALES_RETURN_VIEW, '/orders/refund-executions'],
  platformFee: [PERMISSIONS.SETTLEMENT_VIEW, '/finance/settlement-reconciliation'],
  advertisingFee: [PERMISSIONS.ADVERTISING_FEE_VIEW, '/finance/advertising-fees'],
  freight: [PERMISSIONS.FREIGHT_FEE_VIEW, '/finance/freight-fees'],
  warehouseFee: [PERMISSIONS.WAREHOUSE_FEE_VIEW, '/finance/warehouse-fees'],
};

export function GapActions({ order, onOrder }: { order: AnalysisOrder; onOrder: (id: string) => void }) {
  const { can } = usePermission();
  return <Space wrap>{order.gaps?.map((gap) => {
    const fee = feeKeys.find((key) => key === gap);
    if (!fee) return <Typography.Text key={gap}>{gapLabels[gap]?.() ?? tr('待核算')}</Typography.Text>;
    // A current quote cannot repair a missing historical cost snapshot.
    if (fee === 'productCost') return <Button key={gap} type="link" size="small"
      onClick={() => onOrder(order.orderId)}>{actions[fee]()}</Button>;
    const [permission, path] = sources[fee];
    const target = fee === 'refund' ? order.orderId : order.orderNo;
    const query = target?.trim() && `${fee === 'refund' ? 'orderId' : 'orderNo'}=${encodeURIComponent(target)}`;
    return can(permission) && query ? <Link key={gap} to={`${path}?${query}`}>{actions[fee]()}</Link>
      : <Typography.Text key={gap}>{actions[fee]()}</Typography.Text>;
  })}</Space>;
}

export function Diagnosis({ signals }: { signals: Signal[] }) {
  return <Space direction="vertical">{signals.map(({ fee, share, median, sample }) => (
    <div key={fee}>
      <strong>{expenseLabel(fee)} · {formatMarginBps(share)}</strong>
      <div>{trFormat('同币种 {count} 单，中位数 {ratio}', { count: sample, ratio: formatMarginBps(median) })}</div>
      <Typography.Text type="secondary">{actions[fee]()}</Typography.Text>
    </div>
  ))}</Space>;
}

export function AllocationDetails({ order }: { order: AnalysisOrder }) {
  const money = (value: number) => formatProfitAmount(value, order.currency);
  if (!order.allocation?.length) return <Typography.Text type="warning">
    {tr('无法分摊')} · {gapLabels[order.allocationIssue ?? 'incomplete']()}
  </Typography.Text>;
  return <Table<AllocationLine> rowKey="orderItemId" size="small" dataSource={order.allocation} scroll={{ x: 1260 }}
    pagination={{ pageSize: 10, responsive: true, hideOnSinglePage: true, showSizeChanger: false }}
    columns={[
      { title: 'SKU', width: 188, render: (_, row) => <Typography.Text copyable={{ text: row.orderItemId }}>{row.skuCode || row.productSkuId}</Typography.Text> },
      { title: tr('数量'), dataIndex: 'quantity', width: 75 },
      { title: tr('订单收入'), render: (_, row) => money(row.revenueMinor) },
      ...feeKeys.map((fee) => ({ title: expenseLabel(fee), render: (_: unknown, row: AllocationLine) => money(row.fees[fee]) })),
      { title: tr('分摊试算利润'), render: (_, row) => money(row.profitMinor) },
    ]} />;
}
