import { Link } from '@umijs/max';
import { Alert, Button, Descriptions, Grid, Skeleton, Space, Tag, Typography } from 'antd';
import { useEffect, useMemo, useState } from 'react';
import AppDrawer from '@/components/AppDrawer';
import { ErrorAlert } from '@/components/ui';
import { useLanguage } from '@/i18n/useLanguage';
import { tr, trFormat } from '@/i18n';
import { usePermission } from '@/hooks/usePermission';
import { getPurchasePayable, type EntryKind, type PurchasePayable } from '@/services/payables';
import type { PurchaseOrder } from '@/services/procurement';
import { formatDateTime } from '@/utils/formatTime';
import { PERMISSIONS } from '@/utils/permission';
import { createTenantReadGuard } from '@/utils/tenantAsync';
import { formatSupplierAmount } from '../helpers';
import EntryModal from './EntryModal';
import { validPayable } from './evidence';
import { actions, payableStatus } from './labels';

export default function PayableDrawer({ order, onClose }: { order: PurchaseOrder; onClose: () => void }) {
  useLanguage();
  const { can, readonly } = usePermission();
  const canRecord = !readonly && can(PERMISSIONS.PAYABLE_RECORD);
  const columns = Grid.useBreakpoint().sm ? 2 : 1;
  const [row, setRow] = useState<PurchasePayable | null>();
  const [kind, setKind] = useState<EntryKind>();
  const [attempt, setAttempt] = useState(0);
  const guard = useMemo(createTenantReadGuard, []);
  const { id, currency, supplierId } = order;
  const reload = () => { setKind(undefined); setRow(undefined); setAttempt((n) => n + 1); };
  useEffect(() => {
    const current = guard.begin();
    void getPurchasePayable(id).then((data) => {
      if (current()) setRow(validPayable(data, id, supplierId, currency) ? data : null);
    }).catch(() => { if (current()) setRow(null); });
    return () => guard.invalidate();
  }, [guard, id, supplierId, currency, attempt]);
  const money = (minor: string | null) => formatSupplierAmount(minor ?? '', currency);
  return <AppDrawer open title={tr('采购应付')} onClose={() => { if (!kind) onClose(); }}
    extra={<Button disabled={!!kind || row === undefined} onClick={reload}>{tr('刷新')}</Button>}>
    <div className="tm-payable">
      {row === undefined && <Skeleton active />}
      {row === null && <ErrorAlert title={tr('应付台账加载失败')} />}
      {row && <>
        <Space wrap><Typography.Text strong>{row.purchaseOrderNo}</Typography.Text>
          <Tag color={['credit', 'blocked', 'overdue'].includes(row.status) ? 'red' : 'blue'}>{payableStatus(row)}</Tag>
          {can(PERMISSIONS.SUPPLIER_VIEW) && <Link to={`/procurement/suppliers?drawer=supplier-statement&id=${encodeURIComponent(supplierId)}`}>{tr('供应商对账单')}</Link>}
        </Space>
        {row.status === 'blocked' ? <Alert type="warning" showIcon message={tr('收退货或台账凭据不足，暂不能核算。')} /> : <>
          <Descriptions bordered size="small" column={columns}>
            <Descriptions.Item label={tr('收货原额')}>{money(row.receivedMinor)}</Descriptions.Item>
            <Descriptions.Item label={tr('已退抵扣')}>{money(row.returnedMinor)}</Descriptions.Item>
            <Descriptions.Item label={tr('已付合计')}>{money(row.paidMinor)}</Descriptions.Item>
            <Descriptions.Item label={tr('未付余额')}><strong>{money(row.outstandingMinor)}</strong></Descriptions.Item>
            <Descriptions.Item label={tr('多付金额')}>{money(row.creditMinor)}</Descriptions.Item>
            <Descriptions.Item label={tr('约定到期日（UTC）')}>{row.dueDate ?? '—'}</Descriptions.Item>
            {row.outstandingMinor && row.outstandingMinor !== '0' && <Descriptions.Item label={tr('账龄 / 逾期天数')}>{row.ageDays} / {row.overdueDays}</Descriptions.Item>}
          </Descriptions>
          {row.status === 'unconfirmed' && <Alert type="info" showIcon message={tr('期初已付金额待确认，不计入欠款。')} />}
          {canRecord && <Space wrap>
            {row.status === 'unconfirmed' && <Button type="primary" onClick={() => setKind('confirm')}>{actions.confirm()}</Button>}
            {row.outstandingMinor && row.outstandingMinor !== '0' && <Button type="primary" onClick={() => setKind('payment')}>{actions.payment()}</Button>}
            {row.reversibleId && <Button danger onClick={() => setKind('reverse')}>{actions.reverse()}</Button>}
          </Space>}
          <div>
            <Typography.Title level={5}>{tr('收退货凭据')}</Typography.Title>
            {row.receipts?.map((item) => <div className="tm-payable__line" key={item.id}>
              <span>{item.number} · {formatDateTime(item.at)}</span><strong>{money(item.amountMinor)}</strong>
            </div>)}
            {row.returns?.map((item) => <div className="tm-payable__line" key={item.id}>
              <Link to={`/procurement/purchase-returns/${encodeURIComponent(item.id)}`}>{item.number} · {formatDateTime(item.at)}</Link>
              <strong>− {money(item.amountMinor)}</strong>
            </div>)}
          </div>
          {!!row.entries?.length && <div>
            <Typography.Title level={5}>{tr('登记记录')}</Typography.Title>
            {[...row.entries].reverse().map((entry) => <div className="tm-payable__line" key={entry.id}>
              <div>{actions[entry.kind]()} · {entry.reference}
                {entry.kind === 'payment' && <div>{tr('实际发生日（UTC）')} · {entry.occurredOn ?? '—'}</div>}
              {entry.reverses && <span> → {row.entries?.find((e) => e.id === entry.reverses)?.reference}</span>}
                <div><Typography.Text type="secondary">{formatDateTime(entry.createdAt)} · {trFormat('经办人 {id}', { id: entry.actorId })}</Typography.Text></div>
              </div>
              <strong>{entry.kind === 'reverse' ? '− ' : ''}{money(entry.amountMinor)}</strong>
            </div>)}
          </div>}
          {canRecord && kind && <EntryModal row={row} kind={kind} onReload={reload} onCancel={() => setKind(undefined)} />}
        </>}
      </>}
    </div>
  </AppDrawer>;
}
