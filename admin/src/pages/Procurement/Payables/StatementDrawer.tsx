import { Link } from '@umijs/max';
import { Alert, Button, Checkbox, Empty, Pagination, Skeleton, Space, Tag, Typography } from 'antd';
import { useEffect, useMemo, useState } from 'react';
import AppDrawer from '@/components/AppDrawer';
import { ErrorAlert } from '@/components/ui';
import { tr, trFormat } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { getSupplierStatement, type SupplierStatement } from '@/services/payables';
import { formatDateTime } from '@/utils/formatTime';
import { createTenantReadGuard } from '@/utils/tenantAsync';
import { formatSupplierAmount } from '../helpers';
import { validStatement } from './evidence';
import { payableStatus } from './labels';

const pageSize = 10;
export default function StatementDrawer({ supplierId, name, onClose }: { supplierId: string; name?: string; onClose: () => void }) {
  useLanguage();
  const [statement, setStatement] = useState<SupplierStatement | null>();
  const [attempt, setAttempt] = useState(0);
  const [dueOnly, setDueOnly] = useState(false);
  const [page, setPage] = useState(1);
  const guard = useMemo(createTenantReadGuard, []);
  useEffect(() => {
    const current = guard.begin();
    void getSupplierStatement(supplierId).then((data) => {
      if (current()) setStatement(validStatement(data, supplierId) ? data : null);
    }).catch(() => { if (current()) setStatement(null); });
    return () => guard.invalidate();
  }, [guard, supplierId, attempt]);
  const rows = statement?.orders.filter((row) => !dueOnly || row.status === 'overdue' || row.status === 'due_today') ?? [];
  return <AppDrawer open title={tr('供应商对账单')} onClose={onClose} extra={
    <Button disabled={statement === undefined} onClick={() => { setStatement(undefined); setPage(1); setAttempt((n) => n + 1); }}>{tr('刷新')}</Button>
  }>
    <div className="tm-payable">
      <Typography.Text strong>{name || supplierId}</Typography.Text>
      {statement === undefined && <Skeleton active />}
      {statement === null && <ErrorAlert title={tr('对账单无法核实或超过 500 单，请逐单查看。')} />}
      {statement && <>
        <Typography.Text type="secondary">{tr('仅汇总已确认的收齐或关闭采购单，多付金额不抵其他单。')} · {formatDateTime(statement.asOf)}</Typography.Text>
        {!!(statement.unconfirmed || statement.blocked) && <Alert type="warning" showIcon
          message={trFormat('未计入：待确认 {pending} 单，凭据异常 {blocked} 单', { pending: statement.unconfirmed, blocked: statement.blocked })} />}
        {statement.currencies.map((c) => <div key={c.currency} className="tm-payable__totals">
          <div>{tr('未付余额')}<strong>{formatSupplierAmount(c.outstandingMinor, c.currency)}</strong></div>
          <div>{tr('其中逾期')}<strong>{formatSupplierAmount(c.overdueMinor, c.currency)}</strong></div>
          <div>{tr('多付金额')}<strong>{formatSupplierAmount(c.creditMinor, c.currency)}</strong></div>
        </div>)}
        <Checkbox checked={dueOnly} onChange={(event) => { setPage(1); setDueOnly(event.target.checked); }}>{tr('仅看今日到期及逾期')}</Checkbox>
        <div>
          {rows.slice((page - 1) * pageSize, page * pageSize).map((row) => (
            <div className="tm-payable__line" key={row.purchaseOrderId}>
              <div>
                <Space wrap>
                  <Link to={`/procurement/purchase-orders/${encodeURIComponent(row.purchaseOrderId)}?drawer=payable&id=${encodeURIComponent(row.purchaseOrderId)}`}>{row.purchaseOrderNo}</Link>
                  <Tag color={row.overdueDays ? 'red' : undefined}>{payableStatus(row)}</Tag>
                </Space>
                {row.dueDate && row.outstandingMinor !== '0' && <div><Typography.Text type="secondary">
                  {row.dueDate} · {tr('账龄 / 逾期天数')} {row.ageDays} / {row.overdueDays}
                </Typography.Text></div>}
              </div>
              <strong>{row.status === 'credit' ? formatSupplierAmount(row.creditMinor ?? '', row.currency)
                : formatSupplierAmount(row.outstandingMinor ?? '', row.currency)}</strong>
            </div>
          ))}
          {!rows.length && <Empty description={tr('暂无符合条件的采购单')} />}
        </div>
        <Pagination size="small" responsive hideOnSinglePage pageSize={pageSize} current={page} total={rows.length}
          showSizeChanger={false} onChange={setPage} />
      </>}
    </div>
  </AppDrawer>;
}
