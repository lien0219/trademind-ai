import { permissionScopeKey } from '@/utils/shopActionAccess';
import { ReloadOutlined } from '@ant-design/icons';
import type { ProColumns } from '@ant-design/pro-components';
import { Button, Card, Grid, Input, Result, Select, Skeleton, Space, Tabs, Tag, Typography } from 'antd';
import { useCallback, useState } from 'react';
import { TmPageContainer, TmProTable, ErrorAlert } from '@/components/ui';
import { platformDisplayLabel } from '@/constants/platformLabels';
import { usePermission } from '@/hooks/usePermission';
import { useTenantRead } from '@/hooks/useTenantRead';
import { useUrlDrawerState, useUrlQueryState } from '@/hooks/useUrlState';
import { tr, trFormat } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { getReceivables, type Receivable, type ReceiptState } from '@/services/receivables';
import { queryShops } from '@/services/shops';
import { PERMISSIONS } from '@/utils/permission';
import { money, validReport } from './evidence';
import { labels } from './labels';
import CashForecast from './CashForecast';
import ReceiptDrawer from './ReceiptDrawer';
import { summarize } from './summary';
import './index.less';

const keys = ['shopId', 'currency', 'orderNo', 'status', 'platform'] as const;
const readShops = () => queryShops({ page: 1, pageSize: 200 });

function Ledger() {
  const narrow = !Grid.useBreakpoint().md;
  const { can } = usePermission();
  const { state, setState, clearState } = useUrlQueryState<Partial<Record<typeof keys[number], string>>>(keys);
  const drawer = useUrlDrawerState('receivable');
  const { shopId, currency, status, orderNo, platform } = state;
  const [input, setInput] = useState(orderNo ?? '');
  const shops = useTenantRead(readShops, can(PERMISSIONS.STORE_VIEW));
  const load = useCallback(async () => {
    const report = await getReceivables({ shopId });
    if (!validReport(report, { shopId })) throw new Error('Invalid receivable report');
    return report;
  }, [shopId]);
  const { data, failed, loading, retry } = useTenantRead(load);
  const list = data?.rows ?? [];
  const platforms = [...new Set(list.map((row) => row.platform))].sort();
  const currencies = [...new Set(list.map((row) => row.currency).filter(Boolean))].sort();
  const visible = list.filter((row) => (!currency || row.currency === currency) && (!platform || row.platform === platform) &&
    (!orderNo || row.orderNo.toLowerCase().includes(orderNo.toLowerCase())));
  const rows = visible.filter((row) => !status || row.state === status).sort((a, b) =>
    (a.dueDate || '9999-12-31').localeCompare(b.dueDate || '9999-12-31') || a.orderNo.localeCompare(b.orderNo));
  const { totals, excluded } = summarize(rows, data?.asOf ?? '');
  const launch = (row: Receivable) => <Button type="link" size="small" onClick={() => drawer.openDrawer(row.id)}>{row.orderNo}</Button>;
  const badge = (row: Receivable) => <Tag color={['overdue', 'blocked', 'excess'].includes(row.state) ? 'red'
    : row.state === 'settled' ? 'green' : 'gold'}>{labels[row.state]()}</Tag>;
  const columns: ProColumns<Receivable>[] = narrow ? [{
    title: tr('回款明细'), render: (_, row) => <div className="tm-ar-compact">
      <div>{launch(row)}{badge(row)}</div>
      <div><span>{platformDisplayLabel(row.platform)} · {row.shopName}</span><strong>{money(row.state === 'excess' ? row.excessMinor : row.outstandingMinor, row.currency)}</strong></div>
      {row.dueDate && <div><span>{tr('约定到期日（UTC）')}</span><span>{row.dueDate}</span></div>}
    </div>,
  }] : [
    { title: tr('订单号'), width: 185, render: (_, row) => launch(row) },
    { title: tr('状态'), width: 125, render: (_, row) => badge(row) },
    { title: tr('平台 / 店铺'), width: 175, render: (_, row) => `${platformDisplayLabel(row.platform)} · ${row.shopName}` },
    { title: tr('未收余额'), width: 140, align: 'right', render: (_, row) => <strong>{money(row.outstandingMinor, row.currency)}</strong> },
    { title: tr('约定到期日（UTC）'), width: 155, render: (_, row) => row.dueDate ?? '—' },
    { title: tr('账龄 / 逾期天数'), width: 140, render: (_, row) => row.outstandingMinor && row.outstandingMinor !== '0' ? `${row.ageDays} / ${row.overdueDays}` : '—' },
    { title: tr('确认应收'), width: 145, align: 'right', render: (_, row) => money(row.netMinor, row.currency) },
    { title: tr('已收合计'), width: 145, align: 'right', render: (_, row) => money(row.receivedMinor, row.currency) },
    { title: tr('多收金额'), width: 145, align: 'right', render: (_, row) => money(row.excessMinor, row.currency) },
  ];
  return <>
    <Card size="small"><Space wrap className="tm-filter-fields">
      {(can(PERMISSIONS.STORE_VIEW) || shopId) && <Select allowClear showSearch optionFilterProp="label" aria-label={tr('店铺')}
        placeholder={tr('全部店铺')} value={shopId} loading={shops.loading}
        options={shops.data?.list?.map((shop) => ({ value: shop.id, label: shop.shopName || shop.id }))}
        onChange={(value) => setState({ shopId: value, platform: undefined, currency: undefined }, { replace: true })} />}
      <Select allowClear aria-label={tr('平台')} value={platform} placeholder={tr('全部平台')}
        options={platforms.map((value) => ({ value, label: platformDisplayLabel(value) }))}
        onChange={(value) => setState({ platform: value }, { replace: true })} />
      <Select allowClear aria-label={tr('币种')} value={currency} placeholder={tr('全部币种')}
        options={currencies.map((value) => ({ value }))} onChange={(value) => setState({ currency: value }, { replace: true })} />
      <Input.Search allowClear aria-label={tr('订单号')} placeholder={tr('订单号')} value={input} onChange={(e) => setInput(e.target.value)}
        onSearch={(value) => setState({ orderNo: value.trim() }, { replace: true })} />
      <Space wrap className="tm-action-space">
        <Button loading={loading} icon={<ReloadOutlined />} onClick={retry}>{tr('刷新')}</Button>
        <Button onClick={() => { setInput(''); clearState(keys, { replace: true }); }}>{tr('重置筛选')}</Button>
      </Space>
    </Space></Card>
    {shops.failed && <ErrorAlert title={tr('店铺列表加载失败')} actionHint={<Button onClick={shops.retry}>{tr('重试')}</Button>} />}
    {loading && <Skeleton active />}
    {failed && <ErrorAlert title={tr('应收台账加载失败')} description={tr('请按店铺缩小范围，单次最多 5000 个对账组。')} />}
    {data && <>
      <div className="tm-ar-heading">
        <Select allowClear aria-label={tr('回款状态')} placeholder={tr('全部状态')} value={status} style={{ width: 215 }}
          options={(Object.keys(labels) as ReceiptState[]).map((key) => ({ value: key,
            label: `${labels[key]()} (${visible.filter((item) => item.state === key).length})` }))}
          onChange={(value) => setState({ status: value }, { replace: true })} />
        <Typography.Text type="secondary">{data.asOf.slice(0, 10)} UTC</Typography.Text>
      </div>
      {!!excluded && <Typography.Text type="warning">{trFormat('未计入 {count} 笔待确认、待复核或异常单据', { count: excluded })}</Typography.Text>}
      {totals.map((item) => <Card size="small" key={item.currency}>
        <div className="tm-ar-totals">{item.values.map(([label, value]) => <div key={label}>
          <Typography.Text type="secondary">{label}</Typography.Text><strong>{value}</strong>
        </div>)}</div>
      </Card>)}
      <TmProTable<Receivable> key={JSON.stringify(state)} search={false} cardBordered rowKey="id" options={false}
        dataSource={rows} columns={columns} scroll={narrow ? undefined : { x: 1390 }}
        pagination={{ defaultPageSize: 20, responsive: true, showSizeChanger: false }} locale={{ emptyText: tr('暂无符合条件的订单') }} />
    </>}
    {drawer.id && <ReceiptDrawer key={`${shopId}:${drawer.id}`} id={drawer.id} shopId={shopId} onClose={drawer.closeDrawer} onChange={retry} />}
  </>;
}

export default function ReceivablesPage() {
  useLanguage();
  const { user, can, role } = usePermission();
  const { state, setState } = useUrlQueryState<{ view?: string; currency?: string }>(['view', 'currency']);
  const canForecast = role === 'admin' && can(PERMISSIONS.PAYABLE_VIEW) && can(PERMISSIONS.PROCUREMENT_VIEW);
  if (user?.tenantId === 0 || !can(PERMISSIONS.SETTLEMENT_VIEW) || !can(PERMISSIONS.RECEIVABLE_VIEW)) {
    return <Result status="403" title={tr('无权限')} />;
  }
  const forecast = state.view === 'forecast' && canForecast;
  return <TmPageContainer key={permissionScopeKey(user)} title={tr('销售应收')} className="tm-ar-workspace">
    {canForecast && <Tabs activeKey={forecast ? 'forecast' : 'ledger'} onChange={(view) => setState({ view }, { replace: true })}
      items={[{ key: 'ledger', label: tr('回款明细') }, { key: 'forecast', label: tr('资金预测') }]} />}
    {forecast ? <CashForecast currency={state.currency} /> : <Ledger />}
  </TmPageContainer>;
}
