import { useEffect, useMemo, useState } from 'react';
import { Link } from '@umijs/max';
import { Alert, Button, Descriptions, Empty, Space, Table, Typography } from 'antd';
import AppDrawer from '@/components/AppDrawer';
import { ErrorAlert } from '@/components/ui';
import { tr, trFormat } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { getSupplierPerformance, type SupplierPerformance, type SupplierPriceChange } from '@/services/procurement';
import { createTenantReadGuard } from '@/utils/tenantAsync';
import { formatMinorAmount, formatReturnRate, formatSupplierAmount } from './helpers';

type Props = { supplierId: string; name?: string; onClose: () => void };

function exclusionReason(reason: string) {
  switch (reason) {
    case 'invalid_approval_time': return tr('审批时间异常');
    case 'invalid_receipt_time': return tr('收货时间异常');
    case 'invalid_currency': return tr('币种异常');
    case 'amount_mismatch': return tr('采购金额不一致');
    case 'return_mismatch': return tr('退货记录不一致');
    case 'receipt_mismatch': return tr('收货记录不一致');
    default: return tr('需要人工核对');
  }
}

function orderLink(id: string) {
  return `/procurement/purchase-orders/${encodeURIComponent(id)}`;
}

export default function SupplierPerformanceDrawer({ supplierId, name, onClose }: Props) {
  useLanguage();
  const guard = useMemo(createTenantReadGuard, []);
  const [attempt, setAttempt] = useState(0);
  const [data, setData] = useState<SupplierPerformance>();
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    const current = guard.begin();
    setData(undefined);
    setFailed(false);
    void getSupplierPerformance(supplierId).then((result) => {
      if (!current()) return;
      if (result?.supplierId !== supplierId || !Array.isArray(result.currencies) ||
        !Array.isArray(result.excluded) || !Array.isArray(result.priceChanges) ||
        !Number.isInteger(result.sampleSize) || result.sampleSize < 0 || result.sampleSize > 100 ||
        result.currencies.some((row) => !Number.isSafeInteger(row.orderCount) || row.orderCount < 1 ||
          !Number.isSafeInteger(row.received) || !Number.isSafeInteger(row.returned) || row.received < row.returned || row.returned < 0 ||
          formatSupplierAmount(row.amountMinor, row.currency) === '—') ||
        result.sampleSize !== result.excluded.length +
          result.currencies.reduce((sum, group) => sum + group.orderCount, 0)) {
        setFailed(true);
        return;
      }
      setData(result);
    }).catch(() => { if (current()) setFailed(true); });
    return () => guard.invalidate();
  }, [supplierId, guard, attempt]);

  const historyUrl = `/procurement/purchase-orders?supplierId=${encodeURIComponent(supplierId)}`;
  const result = data?.supplierId === supplierId ? data : undefined;
  return (
    <AppDrawer
      open
      title={tr('供应商表现')}
      width="min(820px, 100vw)"
      onClose={onClose}
      loading={!failed && !result}
      extra={result ? <Link to={historyUrl}>{tr('查看采购单')}</Link> : null}
    >
      {failed && <ErrorAlert title={tr('供应商表现加载失败')} actionHint={
        <Button onClick={() => setAttempt((n) => n + 1)}>{tr('重试')}</Button>
      } />}
      {result && (
        <div className="tm-supplier-performance">
          <div>
            <Typography.Title level={5}>{name || supplierId}</Typography.Title>
            <Typography.Text type="secondary">
              {result.hasMore ? tr('仅统计最近 100 张已审批且未取消的采购单')
                : trFormat('已审批且未取消的采购单：{count} 张', { count: result.sampleSize })}
            </Typography.Text>
          </div>
          {result.excluded.length > 0 && (
            <Alert type="warning" showIcon message={tr('以下单据资料不完整，已排除并暂停比价')}
              description={
                <div className="tm-supplier-performance__excluded">
                  {result.excluded.map((row) => (
                    <div key={row.id}>
                      <Link to={orderLink(row.id)}>{row.purchaseOrderNo}</Link> · {exclusionReason(row.reason)}
                    </div>
                  ))}
                </div>
              } />
          )}
          {result.sampleSize === 0 && <Empty description={tr('暂无已审批采购单')} />}
          {result.currencies.map((row) => (
            <Descriptions key={row.currency} size="small" bordered column={{ xs: 1, sm: 2 }}>
              <Descriptions.Item label={tr('已审批订单原额，未扣退货')} span={2}>
                <Typography.Text strong>{formatSupplierAmount(row.amountMinor, row.currency)}</Typography.Text>
              </Descriptions.Item>
              <Descriptions.Item label={tr('收齐单数 / 采购单数')}>{row.fullyReceived} / {row.orderCount}</Descriptions.Item>
              <Descriptions.Item label={tr('平均收齐用时')}>{row.averageReceiptHours == null ? '—'
                : trFormat('{count} 小时', { count: row.averageReceiptHours })}</Descriptions.Item>
              <Descriptions.Item label={tr('已收 / 订购')}>{row.received} / {row.ordered}</Descriptions.Item>
              <Descriptions.Item label={tr('待收数量')}>{row.outstanding}</Descriptions.Item>
              <Descriptions.Item label={tr('已退数量')}>{row.returned}</Descriptions.Item>
              <Descriptions.Item label={tr('退货率（按件）')}>{formatReturnRate(row.returnRateBps)}</Descriptions.Item>
            </Descriptions>
          ))}
          {result.priceChanges.length > 0 && (
            <div>
              <Typography.Title level={5}>{tr('最近两次采购价变化')}</Typography.Title>
              <Table<SupplierPriceChange>
                rowKey={(row) => `${row.productSkuId}-${row.currency}`}
                size="small" dataSource={result.priceChanges}
                scroll={{ x: 640 }} pagination={{ pageSize: 8, hideOnSinglePage: true, showSizeChanger: false }}
                columns={[
                  { title: tr('本地规格'), width: 170, ellipsis: true, render: (_, row) => row.skuCode || row.skuName || row.productSkuId },
                  { title: tr('上次采购'), render: (_, row) => (
                    <Space direction="vertical" size={2}>
                      {formatMinorAmount(row.previousUnitCostMinor, row.currency)}
                      <Link to={orderLink(row.previousOrderId)}>{row.previousOrderNo}</Link>
                    </Space>
                  ) },
                  { title: tr('本次采购'), render: (_, row) => (
                    <Space direction="vertical" size={2}>
                      {formatMinorAmount(row.unitCostMinor, row.currency)}
                      <Link to={orderLink(row.orderId)}>{row.orderNo}</Link>
                    </Space>
                  ) },
                  { title: tr('差额'), width: 112, align: 'right', render: (_, row) => {
                    const delta = row.unitCostMinor - row.previousUnitCostMinor;
                    return <Typography.Text type={delta > 0 ? 'warning' : 'success'}>
                      {delta > 0 ? '+' : ''}{formatMinorAmount(delta, row.currency)}
                    </Typography.Text>;
                  } },
                ]}
              />
            </div>
          )}
        </div>
      )}
    </AppDrawer>
  );
}
