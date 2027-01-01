import { permissionScopeKey } from '@/utils/shopActionAccess';
import { ReloadOutlined } from '@ant-design/icons';
import { Alert, Button, Card, Checkbox, Empty, Input, Result, Select, Skeleton, Space, Tabs, Typography } from 'antd';
import { useCallback, useMemo } from 'react';
import { ErrorAlert, TmPageContainer, TmPageHeaderExtra } from '@/components/ui';
import { usePermission } from '@/hooks/usePermission';
import { useTenantRead } from '@/hooks/useTenantRead';
import { useUrlQueryState } from '@/hooks/useUrlState';
import { tr } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import type { CashParams, Group } from '@/services/cashFlow';
import { listSuppliers, listWarehouses } from '@/services/procurement';
import { queryShops } from '@/services/shops';
import { readCash, range, utcDate } from '@/services/cashFlowReport';
import { PERMISSIONS as P } from '@/utils/permission';
import { Analysis, Details, Overview } from './Report';
import Forecasts from './Forecasts';
import './index.less';

const keys = ['start', 'end', 'basis', 'interval', 'platform', 'shopId', 'supplierId', 'warehouseId', 'direction', 'currency', 'tab', 'view', 'page', 'compare', 'snapshot', 'historyPage', 'cashGroup'] as const;
const shopsList = () => queryShops({ page: 1, pageSize: 200 });
const options = (values: Record<string, string>) => Object.entries(values).map(([value, label]) => ({ value, label }));
const clearAR = { platform: undefined, shopId: undefined };
const clearAP = { supplierId: undefined, warehouseId: undefined };

function Workspace({ ar, ap }: { ar: boolean; ap: boolean }) {
  const { can, readonly } = usePermission();
  const { state, setState, clearState } = useUrlQueryState<Partial<Record<typeof keys[number], string>>>(keys);
  const { cashGroup, tab = 'overview', basis = 'actual', interval = 'day', currency, platform, supplierId, warehouseId, shopId, direction, view = 'entries' } = state;
  const today = utcDate();
  const start = state.start ?? range('30', today).start, end = state.end ?? today;
  const page = Number(state.page ?? 1);
  const history = ar && ap && can(P.SUPPLIER_VIEW) && can(P.WAREHOUSE_VIEW);
  const disabled = !ar && !!(platform || shopId || direction === 'in' || tab === 'in') || !ap && !!(supplierId || warehouseId || direction === 'out' || tab === 'out') ||
    (!history && tab === 'forecast') || (!!supplierId && !can(P.SUPPLIER_VIEW)) || (!!warehouseId && !can(P.WAREHOUSE_VIEW));
  const shops = useTenantRead(shopsList, !disabled && tab !== 'forecast' && ar && can(P.STORE_VIEW));
  const vendors = useTenantRead(listSuppliers, !disabled && tab !== 'forecast' && ap && can(P.SUPPLIER_VIEW));
  const warehouses = useTenantRead(listWarehouses, !disabled && tab !== 'forecast' && ap && can(P.WAREHOUSE_VIEW));
  const params = useMemo<CashParams>(() => ({ start, end, basis, interval, currency, platform, shopId, supplierId, warehouseId,
    group: (tab === 'in' || tab === 'out') && cashGroup === 'party' ? 'party' : undefined,
    direction: tab === 'in' || tab === 'out' ? tab : direction ?? (!ap ? 'in' : !ar ? 'out' : undefined),
    view: tab === 'details' ? view : 'overview', page: tab === 'details' ? page : 1 }), [start, end, basis, interval, currency, platform, shopId, supplierId, warehouseId, direction, tab, view, page, cashGroup, ar, ap]);
  const read = useCallback(() => readCash(params), [params]);
  const { data, loading, failed, retry } = useTenantRead(read, !disabled && tab !== 'forecast');
  const patch = (next: Partial<Record<typeof keys[number], string | undefined>>) => setState({ page: undefined, ...next });
  const drill = (code: string, target: string, side?: string, group?: Group, dates?: { start: string; end: string }) => patch({
    tab: 'details', currency: code, view: target, direction: side ?? direction, ...dates,
    ...(group?.direction === 'in' ? { ...clearAP, shopId: group.partyId ?? shopId, platform: group.platform } : {}),
    ...(group?.direction === 'out' ? { ...clearAR, supplierId: group.partyId, warehouseId: group.warehouseId ?? warehouseId } : {}),
  });
  const choices = { today: tr('今日'), yesterday: tr('昨日'), '7': tr('近 7 天'), '30': tr('近 30 天'), '90': tr('近 90 天'), week: tr('本周'), month: tr('本月') };
  const preset = Object.keys(choices).find((key) => { const r = range(key, today); return r.start === start && r.end === end; });
  const tabs = { overview: tr('收支概览'), details: tr('收支明细'), ...(ar ? { in: tr('平台回款分析') } : {}), ...(ap ? { out: tr('供应商付款分析') } : {}), ...(history ? { forecast: tr('预测与实际') } : {}) };
  const views = { entries: tr('有效凭据'), reversed: tr('已冲正'), missing: tr('缺少实际发生日'), documents: tr('全部单据'), open: tr('未结清'), largest: tr('未结余额从高到低'), overdue: tr('已逾期'), long: tr('逾期超过 90 天'), dueToday: tr('今日到期'), due7: tr('今日及未来 7 天'), due30: tr('今日及未来 30 天'), excess: tr('多收 / 多付'), excluded: tr('未计入') };
  const reset = () => clearState(keys);
  return <TmPageContainer className="tm-cash" title={tr('经营现金流')} extra={<TmPageHeaderExtra>
    <Button onClick={reset}>{tr('重置筛选')}</Button>
    {tab !== 'forecast' && <Button icon={<ReloadOutlined />} loading={loading} onClick={retry}>{tr('刷新')}</Button>}
  </TmPageHeaderExtra>}>
    <Tabs activeKey={tab} items={Object.entries(tabs).map(([key, label]) => ({ key, label }))}
      onChange={(key) => patch({ tab: key, ...(key === 'in' ? { ...clearAP, direction: 'in' } : key === 'out' ? { ...clearAR, direction: 'out' } : {}), view: undefined })} />
    {disabled ? <Result status="403" title={tr('无权限')} /> : tab === 'forecast' ?
      <Forecasts id={state.snapshot} page={page} historyPage={Number(state.historyPage ?? 1)} patch={patch} writable={!readonly && can(P.RECEIVABLE_RECORD) && can(P.PAYABLE_RECORD)} /> : <>
      <Card size="small"><div className="tm-cash-filters">
        <Select aria-label={tr('日期范围')} placeholder={tr('自定义日期')} value={preset} options={options(choices)} onChange={(value) => patch(range(value))} />
        <Input aria-label={tr('开始日期')} type="date" min="1900-01-01" max={end} value={start} onChange={(e) => patch({ start: e.target.value })} />
        <Input aria-label={tr('结束日期')} type="date" min={start} max={today} value={end} onChange={(e) => patch({ end: e.target.value })} />
        <Select aria-label={tr('日期口径')} value={basis} options={options({ actual: tr('实际发生日（UTC）'), registered: tr('登记日期（UTC）') })} onChange={(value) => patch({ basis: value })} />
        <Select aria-label={tr('币种')} allowClear showSearch placeholder={tr('全部币种')} value={currency}
          options={data?.currencies.map((s) => ({ value: s.currency }))} onChange={(v) => patch({ currency: v })} />
        {ar && ap && <Select aria-label={tr('收支方向')} allowClear value={direction} placeholder={tr('收支方向')} options={options({ in: tr('销售回款'), out: tr('采购付款') })}
          onChange={(v) => patch({ direction: v, ...clearAR, ...clearAP, tab: ['in', 'out'].includes(tab) ? v ?? 'overview' : tab })} />}
        {ar && <Select allowClear showSearch aria-label={tr('平台')} placeholder={tr('全部平台')} value={platform}
          options={[...new Set(data?.groups.map((g) => g.platform).filter(Boolean))].map((value) => ({ value }))}
          onChange={(v) => patch({ platform: v, shopId: undefined, ...clearAP, direction: undefined, tab: tab === 'out' ? 'in' : tab })} />}
        {ar && (can(P.STORE_VIEW) || shopId) && <Select allowClear showSearch optionFilterProp="label" aria-label={tr('店铺')} placeholder={tr('全部店铺')} value={shopId}
          options={shops.data?.list.map((s) => ({ value: s.id, label: s.shopName }))} loading={shops.loading}
          onChange={(v) => patch({ shopId: v, ...clearAP, direction: undefined, tab: tab === 'out' ? 'in' : tab })} />}
        {ap && can(P.SUPPLIER_VIEW) && <Select allowClear showSearch optionFilterProp="label" aria-label={tr('供应商')} placeholder={tr('全部供应商')} value={supplierId}
          options={vendors.data?.list.map((s) => ({ value: s.id, label: s.name }))} loading={vendors.loading}
          onChange={(v) => patch({ supplierId: v, ...clearAR, direction: undefined, tab: tab === 'in' ? 'out' : tab })} />}
        {ap && can(P.WAREHOUSE_VIEW) && <Select allowClear showSearch optionFilterProp="label" aria-label={tr('收货仓库')} placeholder={tr('全部仓库')} value={warehouseId}
          options={warehouses.data?.list.map((s) => ({ value: s.id, label: s.name }))} loading={warehouses.loading}
          onChange={(v) => patch({ warehouseId: v, ...clearAR, direction: undefined, tab: tab === 'in' ? 'out' : tab })} />}
        {tab === 'overview' && <><Select aria-label={tr('收支趋势')} value={interval} options={options({ day: tr('按日'), week: tr('按周'), month: tr('按月') })} onChange={(v) => patch({ interval: v })} />
          <Checkbox checked={state.compare !== 'off'} onChange={(e) => patch({ compare: e.target.checked ? undefined : 'off' })}>{tr('对比上期')}</Checkbox></>}
        {(tab === 'in' || tab === 'out') && <Select aria-label={tr('分组')} value={cashGroup ?? 'detail'}
          options={options({ detail: tab === 'in' ? tr('平台 / 店铺') : tr('供应商 / 收货仓库'), party: tab === 'in' ? tr('平台') : tr('供应商') })}
          onChange={(value) => patch({ cashGroup: value })} />}
        {tab === 'details' && <Select aria-label={tr('明细类型')} value={view} options={options(views)} onChange={(v) => patch({ view: v })} />}
      </div></Card>
      {(shops.failed || vendors.failed || warehouses.failed) && <ErrorAlert title={tr('筛选项加载失败')} />}
      {loading && <Skeleton active />}
      {failed && <ErrorAlert title={tr('收支查询失败')} description={tr('请核对日期和范围，或按店铺、供应商、币种缩小查询。')} />}
      {data && <>
        <Space wrap><Typography.Text type="secondary">{tr('截至')} {data.asOf.slice(0, 19).replace('T', ' ')} UTC · {tr('仅统计当前有效凭据，不代表银行余额或利润。')}</Typography.Text>
          {!data.enterprise && <Typography.Text type="warning">{tr('单侧范围，不计算净额。')}</Typography.Text>}</Space>
        {tab === 'details' && !['entries', 'reversed'].includes(view) && <Alert type="info" showIcon message={tr('按当前台账查看，不限发生日期。')} />}
        {!data.currencies.length ? <Empty /> : tab === 'details' ? <Details rows={data.rows} page={page} total={data.total} onPage={(n) => patch({ page: String(n) })} /> :
          tab === 'overview' ? <Overview data={data} compare={state.compare !== 'off'} interval={interval} drill={drill} /> :
          <Analysis data={data} side={tab} drill={drill} />}
      </>}
    </>}
  </TmPageContainer>;
}

export default function CashFlow() {
  useLanguage();
  const { can, role, user } = usePermission();
  const ar = can(P.RECEIVABLE_VIEW) && can(P.SETTLEMENT_VIEW);
  const ap = role === 'admin' && can(P.PAYABLE_VIEW) && can(P.PROCUREMENT_VIEW);
  if (!user?.tenantId || (!ar && !ap)) return <Result status="403" title={tr('无权限')} />;
  return <Workspace key={permissionScopeKey(user)} ar={ar} ap={ap} />;
}
