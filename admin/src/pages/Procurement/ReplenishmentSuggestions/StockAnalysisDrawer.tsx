import { Link } from '@umijs/max';
import { Alert, Descriptions, Grid, Space, Tag, Typography } from 'antd';
import AppDrawer from '@/components/AppDrawer';
import { tr, trFormat } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { formatDateTime } from '@/utils/formatTime';
import type { ReplenishmentSuggestion, StockRisk } from '@/services/procurement';
import StockScenarioPanel from './StockScenarioPanel';

export const riskLabels: Record<StockRisk, { label: () => string; color: string }> = {
  out_of_stock: { label: () => tr('可用库存为零'), color: 'red' },
  lead_shortfall: { label: () => tr('交期内有缺口'), color: 'volcano' },
  inbound_dependent: { label: () => tr('依赖到货'), color: 'gold' },
  high_cover: { label: () => tr('覆盖满 90 天'), color: 'purple' },
  slow_moving: { label: () => tr('连续有货 90 天无出库'), color: 'orange' },
  no_outbound: { label: () => tr('期间无出库'), color: 'default' },
  lead_unknown: { label: () => tr('交期待核对'), color: 'default' },
  covered: { label: () => tr('现货覆盖交期'), color: 'green' },
  short_history: { label: () => tr('历史不足'), color: 'default' },
  ledger_gap: { label: () => tr('库存记录待核对'), color: 'red' },
};

export function stockRiskLabel(risk: StockRisk) {
  return riskLabels[risk]?.label() ?? tr('未知状态');
}

export function stockDays(value?: number) {
  return value != null && Number.isFinite(value) ? trFormat('{value0} 天', { value0: String(value) }) : '—';
}

type Props = {
  row: ReplenishmentSuggestion;
  asOf?: string;
  onClose: () => void;
};

export default function StockAnalysisDrawer({ row, asOf, onClose }: Props) {
  useLanguage();
  const columns = Grid.useBreakpoint().sm ? 2 : 1;
  const analysis = row.analysis;
  if (!analysis) return null;
  const sku = encodeURIComponent(row.productSkuId);
  const wh = encodeURIComponent(row.warehouseId);
  return (
    <AppDrawer title={tr('库存周转分析')} open onClose={onClose} width="min(760px, 100vw)">
      <div className="tm-stock-analysis">
        <div>
          <Typography.Title level={5}>{row.productTitle || tr('未命名商品')}</Typography.Title>
          <Space wrap>
            <span>{row.skuCode || row.skuName || row.productSkuId}</span>
            <span>{row.warehouseName}</span>
            <Tag color={riskLabels[analysis.risk]?.color}>{stockRiskLabel(analysis.risk)}</Tag>
          </Space>
        </div>
        <Descriptions size="small" bordered column={columns}>
          <Descriptions.Item label={tr('可用库存')}>{row.availableStock}</Descriptions.Item>
          <Descriptions.Item label={tr('安全库存')}>{row.safetyStock}</Descriptions.Item>
          <Descriptions.Item label={tr('在途调拨')}>{row.inTransitTransfer}</Descriptions.Item>
          <Descriptions.Item label={tr('待收采购')}>
            {row.pendingPurchase > 0 ? (
              <Link to={`/procurement/purchase-orders?warehouseId=${wh}&pendingSkuId=${sku}`}>{row.pendingPurchase}</Link>
            ) : row.pendingPurchase}
          </Descriptions.Item>
        </Descriptions>
        {analysis.outbound == null ? (
          <Alert showIcon type="warning" message={analysis.risk === 'short_history'
            ? tr('缺少完整期初记录，可缩短分析周期。') : tr('库存流水与账面记录无法核对，暂不计算周转。')} />
        ) : (
          <>
            <Descriptions size="small" bordered column={columns}
              title={trFormat('近 {count} 天', { count: analysis.days })}>
              <Descriptions.Item label={tr('订单出库')}>{analysis.outbound}</Descriptions.Item>
              <Descriptions.Item label={tr('日均出库')}>{analysis.dailyOutbound ?? '—'}</Descriptions.Item>
              <Descriptions.Item label={tr('销售退货入库')}>{analysis.salesReturns ?? '—'}</Descriptions.Item>
              <Descriptions.Item label={tr('退款回补')}>{analysis.refundRestores ?? '—'}</Descriptions.Item>
              <Descriptions.Item label={tr('平均在手')}>{analysis.averageOnHand ?? '—'}</Descriptions.Item>
              <Descriptions.Item label={tr('数量周转次数')}>{analysis.turnover ?? '—'}</Descriptions.Item>
              <Descriptions.Item label={tr('可用库存覆盖')}>{stockDays(analysis.coverageDays)}</Descriptions.Item>
              <Descriptions.Item label={tr('全部到货后覆盖')}>{stockDays(analysis.projectedCoverageDays)}</Descriptions.Item>
            </Descriptions>
            {analysis.leadTimeDays != null ? (
              <Descriptions size="small" bordered column={columns} title={row.supplierOptions?.[0]?.supplierName}>
                <Descriptions.Item label={tr('交期')}>{stockDays(analysis.leadTimeDays)}</Descriptions.Item>
                <Descriptions.Item label={tr('交期需求')}>{analysis.leadDemand ?? '—'}</Descriptions.Item>
                <Descriptions.Item label={tr('交期缺口')}>{analysis.leadGap ?? '—'}</Descriptions.Item>
                <Descriptions.Item label={tr('交期参考量')}>{analysis.referenceQuantity ?? '—'}</Descriptions.Item>
              </Descriptions>
            ) : analysis.outbound > 0 ? (
              <Alert type="info" showIcon message={tr('需唯一供应商和有效交期才能估算交期缺口。')} />
            ) : null}
            {analysis.leadTimeDays != null && (
              <Typography.Text type="secondary">{tr('交期参考量假设在途与待收均能按时到货，不会自动填入采购草稿。')}</Typography.Text>
            )}
          </>
        )}
        <StockScenarioPanel row={row} asOf={asOf} columns={columns} />
        <Space wrap>
          <Link to={`/inventory/overview?productSkuId=${sku}&warehouseId=${wh}`}>{tr('库存中心')}</Link>
          <Link to={`/inventory/deductions?productSkuId=${sku}`}>{tr('扣减记录')}</Link>
          {asOf && <Typography.Text type="secondary">{formatDateTime(asOf)}</Typography.Text>}
        </Space>
      </div>
    </AppDrawer>
  );
}
