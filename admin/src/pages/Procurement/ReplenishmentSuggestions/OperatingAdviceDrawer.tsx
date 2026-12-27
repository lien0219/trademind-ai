import { Link } from '@umijs/max';
import { Button, Card, Pagination, Select, Space, Spin, Tag, Typography } from 'antd';
import { useEffect, useMemo, useState } from 'react';
import AppDrawer from '@/components/AppDrawer';
import { ErrorAlert } from '@/components/ui';
import { tr, trFormat } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { formatMarginBps, formatProfitAmount, queryProfitAnalysis } from '@/services/profitability';
import type { ReplenishmentSuggestion } from '@/services/procurement';
import { formatDateTime } from '@/utils/formatTime';
import { createTenantReadGuard } from '@/utils/tenantAsync';
import { stockDays, stockRiskLabel } from './StockAnalysisDrawer';
import {
  indexProfit, operatingAdvice, priorities, profitWindow, type AdviceKind, type AdviceSnapshot, type ProfitIndex,
} from './operatingAdvice';

const labels: Record<AdviceKind, () => [string, string, string]> = {
  hotLoss: () => [tr('亏损热销'), 'red', tr('优先核对费用，再试算保本价。')],
  loss: () => [tr('亏损'), 'volcano', tr('核对成本和退款，再评估售价。')],
  shortage: () => [tr('畅销缺货风险'), 'orange', tr('核对到货进度，优先试算补货量。')],
  gap: () => [tr('交期缺口'), 'gold', tr('比较按时到货与未到货的补货量。')],
  inbound: () => [tr('依赖到货'), 'gold', tr('先核对待收和在途，避免重复采购。')],
  slow: () => [tr('滞销积压'), 'purple', tr('核对库存和退货，评估调拨或清仓。')],
  excess: () => [tr('覆盖满 90 天'), 'purple', tr('复核到货计划和库存占用。')],
  potential: () => [tr('潜力款'), 'green', tr('对比两期件数，评估增加曝光。')],
  hot: () => [tr('畅销款'), 'blue', tr('跟踪出库和交期变化。')],
  review: () => [tr('待核对'), 'default', tr('核对订单归属、币种及库存记录。')],
  regular: () => [tr('常规'), 'default', tr('跟踪出库和交期变化。')],
};

type Props = {
  snapshot: AdviceSnapshot;
  open: boolean;
  onInspect: (row: ReplenishmentSuggestion) => void;
  onClose: () => void;
};

function useProfitPeriod(snapshot: AdviceSnapshot, previous: boolean, enabled: boolean) {
  const guard = useMemo(createTenantReadGuard, []);
  const [attempt, setAttempt] = useState(0);
  const [result, setResult] = useState<ProfitIndex | null>();
  const range = useMemo(() => profitWindow(snapshot, previous), [snapshot, previous]);
  useEffect(() => {
    if (!enabled || !range) return;
    const current = guard.begin();
    setResult(undefined);
    void queryProfitAnalysis(range).then((data) => {
      if (current()) setResult(indexProfit(data) ?? null);
    }).catch(() => { if (current()) setResult(null); });
    return () => guard.invalidate();
  }, [guard, range, enabled, attempt]);
  return { range, result: range ? result : null, retry: () => setAttempt((n) => n + 1) };
}

const pageSize = 6;
export default function OperatingAdviceDrawer({ snapshot, open, onInspect, onClose }: Props) {
  useLanguage();
  const [compare, setCompare] = useState(false);
  const [filter, setFilter] = useState<AdviceKind>();
  const [page, setPage] = useState(1);
  const current = useProfitPeriod(snapshot, false, true);
  const prior = useProfitPeriod(snapshot, true, compare);
  const entries = useMemo(() => current.result ? operatingAdvice(snapshot, current.result, prior.result ?? undefined) : [],
    [snapshot, current.result, prior.result]);
  const filtered = filter ? entries.filter((entry) => entry.kind === filter) : entries;
  const options = priorities.flatMap((kind) => {
    const count = entries.filter((entry) => entry.kind === kind).length;
    return count ? [{ value: kind, label: `${labels[kind]()[0]} (${count})` }] : [];
  });
  const failure = current.result === null ? current : (compare && prior.result === null ? prior : undefined);
  return <AppDrawer open={open} title={tr('本页经营建议')} onClose={onClose}>
    <div className="tm-operating-advice">
      <div>
        <Space wrap>
          <Typography.Text strong>{snapshot.rows[0].warehouseName}</Typography.Text>
          <span>{trFormat('近 {count} 天', { count: snapshot.days })}</span>
          <Typography.Text type="secondary">{formatDateTime(snapshot.asOf)}</Typography.Text>
        </Space>
        <div><Typography.Text type="secondary">{tr('利润按可见店铺下单时间统计，库存按全仓出库时间统计。')}</Typography.Text></div>
      </div>
      {current.result === undefined && <Spin aria-label={tr('加载中')} />}
      {failure && <ErrorAlert title={failure === current ? tr('经营利润加载失败') : tr('上期数据加载失败')}
        actionHint={failure.range && <Button onClick={failure.retry}>{tr('重试')}</Button>} />}
      {current.result && <Space wrap>
        <Select aria-label={tr('经营表现')} allowClear placeholder={tr('全部建议')} value={filter} options={options}
          onChange={(value) => { setFilter(value); setPage(1); }} style={{ width: 200 }} />
        {prior.result === undefined && <Button onClick={() => setCompare(true)} loading={compare}
          disabled={compare}>{tr('对比上期')}</Button>}
        {prior.result && <Typography.Text type="secondary">{tr('核实订单件数：上期 → 本期')}</Typography.Text>}
      </Space>}
      {filtered.slice((page - 1) * pageSize, page * pageSize).map(({ row, group, priorUnits, currency, kind, threshold, change }) => {
        const [label, color, suggestion] = labels[kind]();
        const analysis = row.analysis;
        const path = current.range && currency && new URLSearchParams({ ...current.range, currency,
          view: 'analysis', profitDimension: 'sku', productSkuId: row.productSkuId });
        return <Card size="small" key={`${row.productSkuId}:${currency}`}>
          <div className="tm-operating-advice__heading">
            <Typography.Text strong>{row.productTitle || tr('未命名商品')} · {row.skuCode || row.skuName || row.productSkuId}</Typography.Text>
            <Space wrap size="small">
              {change != null && <Tag>{change > 0 ? trFormat('增长 {count} 件', { count: change })
                : change < 0 ? trFormat('减少 {count} 件', { count: -change }) : tr('件数持平')}</Tag>}
              <Tag color={color}>{label}</Tag>
            </Space>
          </div>
          <div className="tm-operating-advice__metrics">
            <div>{tr('核实订单件数')}<strong>{prior.result && `${priorUnits ?? '—'} → `}{group?.verifiedUnits ?? '—'}</strong></div>
            <div>{tr('已核实利润')}<strong>{group ? formatProfitAmount(group.verifiedProfitMinor, group.currency) : `${currency || ''} —`}</strong></div>
            <div>{tr('利润率')}<strong>{formatMarginBps(group?.marginBps)}</strong></div>
            <div>{tr('可用库存')}<strong>{row.availableStock}</strong></div>
            <div>{tr('可用库存覆盖')}<strong>{stockDays(analysis?.coverageDays)}</strong></div>
            <div>{tr('交期缺口')}<strong>{analysis?.leadGap ?? '—'}</strong></div>
          </div>
          <Space wrap>
            {analysis && !['gap', 'shortage', 'inbound', 'slow', 'excess'].includes(kind) && <Tag>{stockRiskLabel(analysis.risk)}</Tag>}
            {threshold != null && <Tag>{trFormat('同币种前 20%：至少 {count} 件', { count: threshold })}</Tag>}
            <span>{suggestion}</span>
          </Space>
          <div className="tm-operating-advice__links">
            {analysis && <Button size="small" onClick={() => onInspect(row)}>{tr('库存周转分析')}</Button>}
            {path && <Link to={`/finance/order-profits?${path}`}>{tr('经营利润分析')}</Link>}
          </div>
        </Card>;
      })}
      <Pagination current={page} onChange={setPage} total={filtered.length} pageSize={pageSize}
        size="small" hideOnSinglePage showSizeChanger={false} responsive />
    </div>
  </AppDrawer>;
}
