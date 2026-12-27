import { useState } from 'react';
import { Collapse, Descriptions, InputNumber, Space, Typography } from 'antd';
import { tr } from '@/i18n';
import type { ReplenishmentSuggestion } from '@/services/procurement';
import { formatDateTime } from '@/utils/formatTime';
import { stockScenario } from './stockScenario';

export default function StockScenarioPanel({ row, asOf, columns }: {
  row: ReplenishmentSuggestion; asOf?: string; columns: number;
}) {
  const [growth, setGrowth] = useState<number | null>(0);
  const [buffer, setBuffer] = useState<number | null>(0);
  if (!stockScenario(row, asOf, 0, 0)) return null;
  const result = stockScenario(row, asOf, growth, buffer);
  return <Collapse size="small" items={[{ key: 'scenario', label: tr('补货试算'), children: (
    <div className="tm-stock-analysis">
      <Space wrap size="middle">
        <Space wrap>
          <label htmlFor="outbound-growth">{tr('出库变化')}</label>
          <InputNumber id="outbound-growth" min={-90} max={200} precision={0} value={growth} onChange={setGrowth} />%
        </Space>
        <Space wrap>
          <label htmlFor="stock-buffer">{tr('缓冲天数')}</label>
          <InputNumber id="stock-buffer" min={0} max={90} precision={0} value={buffer} onChange={setBuffer} />
        </Space>
      </Space>
      {result ? <Descriptions size="small" bordered column={columns}>
        <Descriptions.Item label={tr('预计现货耗尽日')}>{row.availableStock === 0 ? tr('可用库存为零') : formatDateTime(result.depletion).split(' ')[0]}</Descriptions.Item>
        <Descriptions.Item label={tr('试算安全库存')}>{result.safety}</Descriptions.Item>
        <Descriptions.Item label={tr('按时到货时补货量')}>{result.withArrivals}</Descriptions.Item>
        <Descriptions.Item label={tr('未到货时补货量')}>{result.withoutArrivals}</Descriptions.Item>
      </Descriptions> : <Typography.Text type="warning">{tr('请检查试算参数或数量上限。')}</Typography.Text>}
      <Typography.Text type="secondary">{tr('安全库存不低于原值，补货量按起订量取整，不更改采购草稿。')}</Typography.Text>
    </div>
  ) }]} />;
}
