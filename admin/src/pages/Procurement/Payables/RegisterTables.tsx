import { Link } from '@umijs/max';
import { Button, Grid, Space, Tag, Typography } from 'antd';
import type { ProColumns } from '@ant-design/pro-components';
import { TmProTable } from '@/components/ui';
import { tr } from '@/i18n';
import type { RegisterOrder } from '@/services/payables';
import { formatSupplierAmount } from '../helpers';
import { bucketLabels, dimensionLabels, payableStatus } from './labels';
import { totalsByCurrency, type Group, type SpendGroup } from './register';

const pagination = { defaultPageSize: 20, responsive: true, showSizeChanger: false };
const money = (amount: string | null, currency: string) => formatSupplierAmount(amount ?? '', currency);

export function OrderTable({ rows, canViewSupplier, spendingMonth }: {
  rows: RegisterOrder[]; canViewSupplier: boolean; spendingMonth?: string;
}) {
  const narrow = !Grid.useBreakpoint().md;
  const orderLink = (row: RegisterOrder) => {
    const id = encodeURIComponent(row.purchaseOrderId);
    return <Link to={`/procurement/purchase-orders/${id}?drawer=payable&id=${id}`}>{row.purchaseOrderNo}</Link>;
  };
  const badge = (row: RegisterOrder) => <Tag color={row.status === 'overdue' || row.status === 'blocked' ? 'red'
    : row.status === 'credit' || row.status === 'due_today' ? 'gold' : undefined}>{payableStatus(row)}</Tag>;
  const expense = (row: RegisterOrder) => spendingMonth === 'all'
    ? Object.values(row.payments).reduce((sum, n) => sum + BigInt(n), 0n).toString() : row.payments[spendingMonth ?? ''];
  const columns: ProColumns<RegisterOrder>[] = [
    { title: tr('采购单号'), width: 185, render: (_, row) => orderLink(row) },
    { title: tr('状态'), width: 130, render: (_, row) => badge(row) },
    { title: tr('未付余额'), width: 150, align: 'right', render: (_, row) => <strong>{money(row.outstandingMinor, row.currency)}</strong> },
    { title: tr('约定到期日（UTC）'), width: 150, render: (_, row) => row.dueDate ?? '—' },
    { title: tr('账龄 / 逾期天数'), width: 140, render: (_, row) => row.outstandingMinor && row.outstandingMinor !== '0'
      ? `${row.ageDays} / ${row.overdueDays}` : '—' },
    { title: tr('供应商'), width: 160, ellipsis: true, render: (_, row) => canViewSupplier && row.supplierName
      ? <Link to={`/procurement/suppliers?drawer=supplier-statement&id=${encodeURIComponent(row.supplierId)}`}>{row.supplierName}</Link>
      : row.supplierId },
    { title: tr('收货仓库'), width: 140, ellipsis: true, render: (_, row) => row.warehouseName || row.warehouseId },
    { title: tr('多付金额'), width: 140, align: 'right', render: (_, row) => money(row.creditMinor, row.currency) },
    { title: tr('已付合计'), width: 145, align: 'right', render: (_, row) => money(row.paidMinor, row.currency) },
  ];
  if (spendingMonth) columns.splice(1, 0, {
    title: tr('登记支出'), width: 160, align: 'right', render: (_, row) => <strong>{money(expense(row), row.currency)}</strong>,
  });
  const compact: ProColumns<RegisterOrder>[] = [{
    title: spendingMonth ? tr('登记支出') : tr('应付明细'), render: (_, row) => <div className="tm-ap-line">
      <div>{orderLink(row)}{badge(row)}</div>
      <div><Typography.Text type="secondary">{row.supplierName || row.supplierId}</Typography.Text>
        <strong>{money(spendingMonth ? expense(row) : row.status === 'credit' ? row.creditMinor : row.outstandingMinor, row.currency)}</strong>
      </div>
      {row.dueDate && row.outstandingMinor !== '0' && <div><span>{row.dueDate}</span><span>{tr('账龄 / 逾期天数')} {row.ageDays} / {row.overdueDays}</span></div>}
    </div>,
  }];
  return <TmProTable<RegisterOrder> rowKey="purchaseOrderId" cardBordered columns={narrow ? compact : columns} dataSource={rows}
    search={false} options={false} pagination={pagination} scroll={narrow ? undefined : { x: spendingMonth ? 1500 : 1340 }}
    locale={{ emptyText: tr('暂无符合条件的采购单') }} />;
}

export function SpendTable({ data, group, onDetails }: { data: SpendGroup[]; group: Group; onDetails: (item: SpendGroup) => void }) {
  const narrow = !Grid.useBreakpoint().md;
  const details = (item: SpendGroup) => <Button size="small" type="link" onClick={() => onDetails(item)}>{tr('查订单')}</Button>;
  return <TmProTable<SpendGroup> rowKey="key" cardBordered search={false} options={false} pagination={pagination}
    dataSource={data} scroll={narrow ? undefined : { x: 650 }} locale={{ emptyText: tr('暂无已登记付款') }} columns={narrow ? [
      { title: tr('登记支出'), render: (_, item) => <div className="tm-ap-line">
        <div><span>{item.name || tr('未归属')}</span><strong>{money(item.amount.toString(), item.currency)}</strong></div>
        <div><Typography.Text type="secondary">{tr('采购单数')} · {item.orders.length}</Typography.Text>{details(item)}</div>
      </div> },
    ] : [
      { title: dimensionLabels[group](), width: 220, render: (_, item) => item.name || tr('未归属') },
      { title: tr('登记支出'), width: 180, align: 'right', render: (_, item) => <strong>{money(item.amount.toString(), item.currency)}</strong> },
      { title: tr('采购单数'), width: 110, align: 'right', render: (_, item) => item.orders.length },
      { title: tr('操作'), width: 120, render: (_, item) => details(item) },
    ]} />;
}

export function BalanceStrip({ rows }: { rows: RegisterOrder[] }) {
  const currencies = totalsByCurrency(rows);
  if (!currencies.length) return null;
  return <div className="tm-ap-balances">{currencies.map((entry) => (
    <div key={entry.currency} className="tm-ap-balances__row">
      <Space wrap><strong>{entry.currency}</strong><Typography.Text type="secondary">{tr('已确认')} · {entry.count}</Typography.Text></Space>
      {(['outstanding', 'overdue', 'credit'] as const).map((key) => <div key={key}>
        <Typography.Text type="secondary">{key === 'overdue' ? tr('其中逾期') : key === 'credit' ? tr('多付金额') : bucketLabels[key]()}</Typography.Text>
        <strong>{money(entry[key].toString(), entry.currency)}</strong>
      </div>)}
    </div>
  ))}</div>;
}
