import { Link } from '@umijs/max';
import { Alert, Button, Descriptions, Grid, Skeleton, Space, Tag, Typography } from 'antd';
import { useCallback, useState } from 'react';
import AppDrawer from '@/components/AppDrawer';
import { ErrorAlert } from '@/components/ui';
import { useTenantRead } from '@/hooks/useTenantRead';
import { usePermission } from '@/hooks/usePermission';
import { tr } from '@/i18n';
import { getReceivables, type ReceiptKind } from '@/services/receivables';
import { formatProfitAmount } from '@/services/profitability';
import { formatDateTime } from '@/utils/formatTime';
import { PERMISSIONS } from '@/utils/permission';
import { validReport, money } from './evidence';
import { labels, actions } from './labels';
import ReceiptModal from './ReceiptModal';

export default function ReceiptDrawer({ id, shopId, onClose, onChange }: {
  id: string; shopId?: string; onClose: () => void; onChange: () => void;
}) {
  const { can, readonly } = usePermission();
  const [kind, setKind] = useState<ReceiptKind>();
  const columns = Grid.useBreakpoint().sm ? 2 : 1;
  const load = useCallback(async () => {
    const report = await getReceivables({ id, shopId });
    if (!validReport(report, { id, shopId })) throw new Error('Invalid receipt evidence');
    return report.rows[0];
  }, [id, shopId]);
  const { data: row, loading, failed, retry } = useTenantRead(load);
  const canRecord = row?.canRecord && !readonly && can(PERMISSIONS.RECEIVABLE_RECORD) && row.state !== 'blocked';
  return <AppDrawer open title={tr('回款明细')} onClose={() => { if (!kind) onClose(); }}
    extra={<Button loading={loading} disabled={!!kind} onClick={retry}>{tr('刷新')}</Button>}>
    <div className="tm-ar-form">
      {loading && <Skeleton active />}
      {failed && <ErrorAlert title={tr('应收台账加载失败')} />}
      {row && <>
        <Space wrap><strong>{row.orderNo}</strong>{row.shopName}<Tag>{labels[row.state]()}</Tag></Space>
        {row.state === 'blocked' && <Alert type="warning" message={tr('请核对结算、付款状态及退款凭据，暂不计入应收。')} />}
        {row.state === 'review' && <Alert type="warning" message={tr('结算或退款已变化，复核前不计入应收。')} />}
        <Descriptions bordered size="small" column={columns}>
          <Descriptions.Item label={tr('平台费用')}>{formatProfitAmount(row.platformFeeMinor, row.currency)}</Descriptions.Item>
          <Descriptions.Item label={tr('结算金额')}>{formatProfitAmount(row.settlementAmountMinor, row.currency)}</Descriptions.Item>
          <Descriptions.Item label={tr('成功退款')}>{money(row.refundMinor, row.currency)}</Descriptions.Item>
          <Descriptions.Item label={tr('确认应收')}>{money(row.netMinor, row.currency)}</Descriptions.Item>
          <Descriptions.Item label={tr('已收合计')}>{money(row.receivedMinor, row.currency)}</Descriptions.Item>
          <Descriptions.Item label={tr('未收余额')}><strong>{money(row.outstandingMinor, row.currency)}</strong></Descriptions.Item>
          <Descriptions.Item label={tr('多收金额')}>{money(row.excessMinor, row.currency)}</Descriptions.Item>
          <Descriptions.Item label={tr('约定到期日（UTC）')}>{row.dueDate || '—'}</Descriptions.Item>
          {row.outstandingMinor && row.outstandingMinor !== '0' && <Descriptions.Item span={columns} label={tr('账龄 / 逾期天数')}>
            {row.ageDays} / {row.overdueDays}
          </Descriptions.Item>}
        </Descriptions>
        <Space wrap>
          <Link to={`/finance/settlement-reconciliation?drawer=settlement-reconciliation&id=${encodeURIComponent(id)}`}>{tr('结算对账详情')}</Link>
          {row.orderId && can(PERMISSIONS.ORDER_VIEW) && <Link to={`/orders/${encodeURIComponent(row.orderId)}`}>{tr('订单详情')}</Link>}
          {row.orderId && can(PERMISSIONS.SALES_RETURN_VIEW) && <Link to={`/orders/refund-executions?orderId=${encodeURIComponent(row.orderId)}`}>{tr('退款执行')}</Link>}
        </Space>
        {canRecord && <Space wrap>
          {row.state === 'unconfirmed' ? <Button type="primary" onClick={() => setKind('confirm')}>{actions.confirm()}</Button> : <>
            {row.outstandingMinor && row.outstandingMinor !== '0' && <Button type="primary" onClick={() => setKind('receipt')}>{actions.receipt()}</Button>}
            <Button onClick={() => setKind('review')}>{actions.review()}</Button>
            {row.lastReceipt && row.state !== 'review' && <Button danger onClick={() => setKind('reverse')}>{actions.reverse()}</Button>}
          </>}
        </Space>}
        {!!row.entries?.length && <div>
          <Typography.Title level={5}>{tr('登记记录')}</Typography.Title>
          {[...row.entries].reverse().map((entry) => <div className="tm-ar-entry" key={entry.id}>
            <div>{actions[entry.kind]()} · {entry.reference}
              {entry.kind === 'receipt' && <div>{tr('实际发生日（UTC）')} · {entry.occurredOn ?? '—'}</div>}
              {entry.reverses && <span> → {row.entries?.find((item) => item.id === entry.reverses)?.reference}</span>}
              <div><Typography.Text type="secondary">{formatDateTime(entry.createdAt)} · {entry.actorId}</Typography.Text></div>
              {entry.dueDate && <div>{entry.dueDate} · {tr('确认应收')} {money(entry.netMinor, row.currency)}
                {entry.refundTreatment === 'deduct' ? ` · ${tr('结算金额未扣退款')}` : entry.refundTreatment === 'included' ? ` · ${tr('结算金额已扣退款')}` : ''}</div>}
            </div>
            <strong>{entry.dueDate ? `${tr('期初已收金额')} ` : entry.kind === 'reverse' ? '− ' : ''}{money(entry.amountMinor, row.currency)}</strong>
          </div>)}
        </div>}
        {canRecord && kind && <ReceiptModal row={row} kind={kind} close={(refresh) => {
          setKind(undefined);
          if (refresh) { retry(); onChange(); }
        }} />}
      </>}
    </div>
  </AppDrawer>;
}
