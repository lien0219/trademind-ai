import { Link } from '@umijs/max';
import { Alert, Button, Card, Empty, Input, Modal, Pagination, Select, Skeleton, Space, Tag } from 'antd';
import { useCallback, useEffect, useRef, useState } from 'react';
import { ErrorAlert, OperationToolbar } from '@/components/ui';
import { layoutTokens } from '@/constants/layoutTokens';
import { useTenantRead } from '@/hooks/useTenantRead';
import { tr } from '@/i18n';
import { compareForecast, listForecasts, saveForecast, type Comparison } from '@/services/cashFlow';
import { amount, ledgerLink } from '@/services/cashFlowReport';
import { captureTenantContext, isTenantContextCurrent, isTenantSwitching } from '@/utils/tenantContext';

type Props = { id?: string; page: number; historyPage: number; writable: boolean; patch: (next: { snapshot?: string; page?: string; historyPage?: string }) => void };
const stamp = (s: string) => `${s.slice(0, 19).replace('T', ' ')} UTC`;
function Review({ data, page, patch }: Pick<Props, 'page' | 'patch'> & { data: Comparison }) {
  const money = (v?: string) => amount(v, data.currency);
  const finished = data.status === 'complete';
  return <Card title={`${data.currency} · ${data.start} – ${data.end}`} size="small">
    <Space wrap>{stamp(data.createdAt)} · {tr('经办人')} {data.createdBy} · {tr('未计入')} {data.unconfirmed + data.blocked + data.review}</Space>
    {!finished && <Alert showIcon type="warning" message={data.status === 'ongoing' ? tr('进行中') : tr('凭据不完整，无法比较。')} />}
    <div className="cash-stats">{(['in', 'out', 'net'] as const).map((key) => <div key={key}>
      <strong>{key === 'in' ? tr('销售回款') : key === 'out' ? tr('采购付款') : tr('净现金流')}</strong>
      <span>{tr('预计')} {money(data.expected[key])}</span><span>{tr('实际')} {money(data.actual?.[key])}</span>
      <strong>{tr('偏差')} {money(data.delta?.[key])}</strong>
    </div>)}<div><strong>{tr('收支缺口')}</strong><span>{tr('预计')} {money(data.gap)}</span><span>{tr('实际')} {money(data.actualGap)}</span></div></div>
    {finished && <Link to={`/finance/cash-flow?tab=details&currency=${data.currency}&start=${data.start}&end=${data.end}`}>{tr('有效凭据')}</Link>}
    {data.sources.map((r) => <div key={`${r.direction}:${r.id}`} className="cash-line">
      <div><Link to={ledgerLink(r)}>{r.number}</Link> · {r.direction === 'in' ? tr('销售回款') : tr('采购付款')} · {r.due ?? '—'}
        <div>{r.added && <Tag>{tr('新增单据')}</Tag>}{r.changed && <Tag>{tr('凭据变更')}</Tag>}{r.adjustment && <Tag>{tr('退款 / 退货或调整')}</Tag>}{r.reversed && <Tag>{tr('已冲正')}</Tag>}
          {r.stillOpen && <Tag>{tr('未结清')} {money(r.stillOpen)}</Tag>}{!!r.early && <Tag>{tr('提前')} {r.early}</Tag>}{!!r.delayed && <Tag>{tr('延迟')} {r.delayed}</Tag>}</div>
      </div><span>{tr('预计')} {money(r.expected)} · {tr('实际')} {money(r.actual)}</span>
    </div>)}
    <Pagination responsive current={page} pageSize={20} total={data.total} showSizeChanger={false}
      style={{ marginTop: layoutTokens.fieldGroupGap }} onChange={(n) => patch({ page: String(n) })} />
  </Card>;
}
export default function Forecasts({ id, page, historyPage, writable, patch }: Props) {
  const [open, setOpen] = useState(false);
  const [currency, setCurrency] = useState('');
  const [days, setDays] = useState(7);
  const [failed, setFailed] = useState(false);
  const [saving, setSaving] = useState(false);
  const locked = useRef(false);
  const active = useRef(false);
  const [scope] = useState(captureTenantContext);
  useEffect(() => { active.current = true; return () => { active.current = false; }; }, []);
  const current = () => active.current && isTenantContextCurrent(scope) && !isTenantSwitching();
  const history = useTenantRead(useCallback(async () => {
    const list = await listForecasts(historyPage);
    if (!Array.isArray(list) || !list.every((r) => r.id && r.rule === 'enterprise_due_v1' && /^[A-Z]{3}$/.test(r.currency) &&
      typeof r.createdAt === 'string' && Number.isFinite(Date.parse(r.createdAt)))) throw new Error('Invalid snapshot history');
    return list;
  }, [historyPage]));
  const report = useTenantRead(useCallback(async () => {
    const result = await compareForecast(id!, page);
    if (result.id !== id || !result.expected || typeof result.createdAt !== 'string' || !/^[A-Z]{3}$/.test(result.currency) ||
      (result.status !== 'complete' && (result.delta || result.actual || result.actualGap)) || result.rule !== 'enterprise_due_v1' || !Array.isArray(result.sources) ||
      [result.gap, result.actualGap, ...[result.expected, result.actual, result.delta].flatMap((a) => a ? [a.in, a.out, a.net] : []),
        ...result.sources.flatMap((s) => [s.actual, s.expected, s.stillOpen])].some((v) => v !== undefined && (typeof v !== 'string' || !/^-?\d+$/.test(v)))) throw new Error('Invalid forecast');
    return result;
  }, [id, page]), !!id);
  const submit = async () => {
    if (!current() || !writable || locked.current || failed || !/^[A-Z]{3}$/.test(currency)) return;
    locked.current = true; setSaving(true);
    try {
      const result = await saveForecast({ days, currency, idempotencyKey: crypto.randomUUID() });
      if (!current()) return;
      if (!result?.id || result.currency !== currency) throw new Error('Invalid forecast');
      setOpen(false); history.retry(); patch({ snapshot: result.id, historyPage: undefined });
    } catch {
      if (current()) { setFailed(true); history.retry(); }
    } finally {
      locked.current = false;
      if (current()) setSaving(false);
    }
  };
  return <>
    <Card size="small">
      <OperationToolbar context={
        <Space wrap>
          {writable && <Button type="primary" onClick={() => { setOpen(true); setFailed(false); }}>{tr('保存资金预测')}</Button>}
          <Select style={{ minWidth: 230, maxWidth: '100%' }} aria-label={tr('历史预测')} placeholder={tr('历史预测')} value={id} loading={history.loading}
            options={history.data?.map((r) => ({ value: r.id, label: `${r.currency} · ${stamp(r.createdAt)} · ${r.end}` }))} onChange={(snapshot) => patch({ snapshot })} />
          <Button onClick={() => { history.retry(); report.retry(); }}>{tr('刷新')}</Button>
        </Space>
      }>
        <Button disabled={historyPage <= 1} onClick={() => patch({ historyPage: String(historyPage - 1), snapshot: undefined })}>{tr('上一页')}</Button>
        <Button disabled={history.data?.length !== 20} onClick={() => patch({ historyPage: String(historyPage + 1), snapshot: undefined })}>{tr('下一页')}</Button>
      </OperationToolbar>
    </Card>
    {(history.failed || report.failed) && <ErrorAlert title={tr('收支查询失败')} />}
    {(history.loading || report.loading) && <Skeleton active />}
    {!id && history.data?.length === 0 && <Empty description={tr('暂无历史预测')} />}
    {report.data && <Review data={report.data} patch={patch} page={page} />}
    {open && <Modal open centered title={tr('保存资金预测')} confirmLoading={saving} maskClosable={false} closable={!saving}
      cancelButtonProps={{ disabled: saving }} onCancel={() => !saving && setOpen(false)} onOk={() => void submit()} okButtonProps={{ disabled: failed || !/^[A-Z]{3}$/.test(currency) }}>
      <Space direction="vertical">
        <Alert type="info" showIcon message={tr('从明日算起，按全企业已确认余额保存，不发起收付款。')} />
        <Input placeholder={tr('币种')} aria-label={tr('币种')} value={currency} maxLength={3} onChange={(e) => setCurrency(e.target.value.toUpperCase())} disabled={saving || failed} />
        <Select aria-label={tr('日期范围')} value={days} onChange={setDays} disabled={saving || failed} options={[{ value: 7, label: tr('未来 7 天') }, { value: 30, label: tr('未来 30 天') }]} />
        {failed && <Alert type="error" message={tr('保存未确认，请先核对历史预测。')} />}
      </Space>
    </Modal>}
  </>;
}
