import { Button, Card, Space, Typography } from 'antd';
import { tr, trFormat } from '@/i18n';
import type { StockHealth, StockRisk } from '@/services/procurement';
import { currencyMinorExponent } from '@/services/profitability';
import { riskLabels, stockRiskLabel } from './StockAnalysisDrawer';

function quoteAmount(value: string, currency: string) {
  const scale = currencyMinorExponent(currency);
  if (!/^\d+$/.test(value)) return '—';
  const digits = value.padStart(scale + 1, '0');
  return `${currency} ${scale ? `${digits.slice(0, -scale)}.${digits.slice(-scale)}` : digits}`;
}

export default function HealthSummary({ data, selected, onFilter }: {
  data: StockHealth;
  selected?: StockRisk;
  onFilter: (risk: StockRisk) => void;
}) {
  const verified = data.total - (data.counts.short_history ?? 0) - (data.counts.ledger_gap ?? 0);
  const risks = (Object.keys(riskLabels) as StockRisk[]).filter((key) => data.counts[key]);
  return (
    <Card size="small" title={trFormat('库存健康 · {count} 个规格', { count: data.total })}>
      <Space direction="vertical" size="middle" style={{ width: '100%' }}>
        <Space wrap>
          {risks.map((risk) => (
            <Button key={risk} aria-pressed={risk === selected} type={risk === selected ? 'primary' : 'default'}
              onClick={() => onFilter(risk)}>{stockRiskLabel(risk)} · {data.counts[risk]}</Button>
          ))}
        </Space>
        {verified > 0 && <Space wrap>
          <Typography.Text strong>{trFormat('滞销及高覆盖库存 {count} 件', { count: data.excessUnits })}</Typography.Text>
          {Object.entries(data.quoteMinor).map(([currency, value]) => (
            <Typography.Text key={currency}>{tr('按当前采购报价估算')} · {quoteAmount(value, currency)}</Typography.Text>
          ))}
          {data.unpriced > 0 && <Typography.Text type="warning">{trFormat('{count} 个规格缺少唯一报价，未计入估值', { count: data.unpriced })}</Typography.Text>}
        </Space>}
      </Space>
    </Card>
  );
}
