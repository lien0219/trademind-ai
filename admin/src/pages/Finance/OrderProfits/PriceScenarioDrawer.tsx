import { useMemo, useState } from 'react';
import { Collapse, InputNumber, Pagination, Space, Typography } from 'antd';
import AppDrawer from '@/components/AppDrawer';
import { tr } from '@/i18n';
import { formatProfitAmount, type AnalysisOrder, type ProfitGroup } from '@/services/profitability';
import { expenseLabel } from './insightLabels';
import { feeKeys } from './insights';
import { priceBasis, priceTarget } from './priceScenario';

type Props = { groups: ProfitGroup[]; orders: AnalysisOrder[]; onClose: () => void };
const pageSize = 8;

function metric(label: string, value: string, highlight = false) {
  return <div key={label}>
    <Typography.Text type="secondary">{label}</Typography.Text>
    <div>{highlight ? <strong>{value}</strong> : value}</div>
  </div>;
}

export default function PriceScenarioDrawer({ groups, orders, onClose }: Props) {
  const [margin, setMargin] = useState<number | null>(20);
  const [page, setPage] = useState(1);
  const index = useMemo(() => new Map(orders.map((order) => [order.orderId, order])), [orders]);
  const samples = useMemo(() => groups.slice((page - 1) * pageSize, page * pageSize)
    .map((group) => ({ group, basis: priceBasis(group, index) })), [groups, index, page]);
  const items = samples.map(({ group, basis }) => {
    const money = (value?: number | null) => formatProfitAmount(value, group.currency);
    const target = basis && priceTarget(basis, margin);
    return {
      key: `${group.currency}:${group.key}`,
      collapsible: basis ? undefined : 'disabled' as const,
      showArrow: !!basis,
      label: <div className="tm-price-scenario__item">
        <Space wrap>
          <strong>{group.label || group.key || tr('未归属')}</strong>
          {!basis && <Typography.Text type="warning">{group.currency} · {tr('核对明细后再试算')}</Typography.Text>}
        </Space>
        {basis && <div className="tm-price-scenario__values">
          {metric(tr('历史均价'), money(basis.average))}
          {metric(tr('保本单价'), money(basis.breakEven))}
          {metric(tr('目标单价'), money(target?.price), true)}
          {metric(tr('核实订单件数'), String(group.verifiedUnits))}
          {metric(tr('已核实利润'), money(group.verifiedProfitMinor))}
          {metric(tr('试算利润'), money(target?.profit), true)}
        </div>}
      </div>,
      children: basis && <div className="tm-price-scenario__values">
        {feeKeys.map((key) => metric(expenseLabel(key), money(basis.fees[key])))}
      </div>,
    };
  });
  return <AppDrawer open title={tr('定价试算')} onClose={onClose}>
    <div className="tm-price-scenario">
      <Space wrap>
        <label htmlFor="price-target-margin">{tr('目标利润率')}</label>
        <InputNumber id="price-target-margin" value={margin} min={0} max={99} precision={0} onChange={setMargin} />%
        <Typography.Text type="secondary">{tr('按历史件数和六项费用总额不变试算，不修改售价。')}</Typography.Text>
      </Space>
      <Collapse key={page} expandIconPosition="end" items={items} />
      <Pagination current={page} onChange={setPage} pageSize={pageSize} total={groups.length}
        size="small" hideOnSinglePage showSizeChanger={false} responsive />
    </div>
  </AppDrawer>;
}
