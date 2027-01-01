import { permissionScopeKey } from '@/utils/shopActionAccess';
import { ArrowLeftOutlined, ReloadOutlined } from '@ant-design/icons';
import { Button, Card, Result, Select, Skeleton, Space, Tabs, Typography } from 'antd';
import { useCallback, useMemo, useState } from 'react';
import { ErrorAlert, TmPageContainer, TmPageHeaderExtra } from '@/components/ui';
import { usePermission } from '@/hooks/usePermission';
import { useTenantRead } from '@/hooks/useTenantRead';
import { useUrlQueryState } from '@/hooks/useUrlState';
import { tr, trFormat } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { getPayableRegister, type PayableRegister, type RegisterOrder } from '@/services/payables';
import { listSuppliers, listWarehouses } from '@/services/procurement';
import { PERMISSIONS } from '@/utils/permission';
import { formatSupplierAmount } from '../helpers';
import { bucketLabels, dimensionLabels } from './labels';
import { ageKeys, groups, matches, planKeys, spending, statusKeys, totalsByCurrency, validRegister,
  type Bucket, type Group } from './register';
import { BalanceStrip, OrderTable, SpendTable } from './RegisterTables';
import './register.less';

const keys = ['supplierId', 'warehouseId', 'currency', 'view', 'status', 'payableMonth', 'payableGroup'] as const;
const views = ['ledger', 'plan', 'aging', 'spending'] as const;
type View = typeof views[number];
const titles: Record<View, () => string> = {
  ledger: () => tr('应付明细'), plan: () => tr('付款计划'), aging: () => tr('账龄分析'), spending: () => tr('采购支出'),
};
const buckets: Record<View, readonly Bucket[]> = { ledger: statusKeys, plan: planKeys, aging: ageKeys, spending: [] };
const resetDrill = { status: undefined, payableMonth: undefined, payableGroup: undefined };

function Breakdown({ rows, date, view, selected, onSelect }: {
  rows: RegisterOrder[]; date: string; view: View; selected?: Bucket; onSelect: (value?: Bucket) => void;
}) {
  return <div className={`tm-ap-breakdown tm-ap-breakdown--${view}`}>
    {buckets[view].map((key) => {
      const members = rows.filter((row) => matches(row, key, date));
      const totals = view === 'ledger' ? [] : totalsByCurrency(members);
      return <button key={key} type="button" aria-pressed={selected === key}
        onClick={() => onSelect(selected === key ? undefined : key)}>
        <span>{key === 'outstanding' ? tr('未结清采购单') : bucketLabels[key]()}<strong>{members.length}</strong></span>
        {totals.map((entry) => <b key={entry.currency}>{formatSupplierAmount(entry.outstanding.toString(), entry.currency)}</b>)}
      </button>;
    })}
  </div>;
}

function Spending({ rows, group, month, onMonth, onGroup, canViewSupplier, canViewProduct }: {
  rows: RegisterOrder[]; group: Group; month?: string; onMonth: (month?: string) => void; onGroup: (value: Group) => void;
  canViewSupplier: boolean; canViewProduct: boolean;
}) {
  const [selection, setSelection] = useState<string>();
  const data = useMemo(() => spending(rows, group, month), [rows, group, month]);
  const months = [...new Set(rows.flatMap((row) => Object.keys(row.payments)))].sort().reverse();
  const selected = data.find((entry) => entry.key === selection);
  const amounts = new Map<string, bigint>();
  for (const entry of data) amounts.set(entry.currency, (amounts.get(entry.currency) ?? 0n) + entry.amount);
  if (selected) return <>
    <Space wrap><Button icon={<ArrowLeftOutlined />} onClick={() => setSelection(undefined)}>{tr('返回汇总')}</Button>
      <strong>{selected.name || tr('未归属')} · {formatSupplierAmount(selected.amount.toString(), selected.currency)}</strong>
    </Space>
    <OrderTable rows={selected.orders} canViewSupplier={canViewSupplier} spendingMonth={group === 'month' ? selected.name : month || 'all'} />
  </>;
  return <>
    <div className="tm-ap-spend-filters">
      <Select aria-label={tr('统计维度')} value={group} onChange={onGroup}
        options={groups.filter((g) => g !== 'product' || canViewProduct).map((g) => ({ value: g, label: dimensionLabels[g]() }))} />
      <Select allowClear aria-label={tr('登记月份')} placeholder={tr('全部月份')}
        value={month} onChange={onMonth} options={months.map((value) => ({ value }))} />
      <Typography.Text type="secondary">{tr('按登记月份统计有效付款，不含期初已付和已冲正记录。')}</Typography.Text>
    </div>
    {group === 'product' && <Typography.Text type="secondary">{tr('跨商品或无法核对的付款列为未归属，不分摊。')}</Typography.Text>}
    {amounts.size > 0 && <Space wrap size="middle">
      <Typography.Text>{tr('登记支出')}</Typography.Text>
      {[...amounts].map(([currency, amount]) => <strong key={currency}>{formatSupplierAmount(amount.toString(), currency)}</strong>)}
    </Space>}
    <SpendTable data={data} group={group} onDetails={(item) => setSelection(item.key)} />
  </>;
}

function RegisterContents({ report, canViewSupplier, canViewProduct }: {
  report: PayableRegister; canViewSupplier: boolean; canViewProduct: boolean;
}) {
  const { state, setState } = useUrlQueryState<Partial<Record<typeof keys[number], string>>>(keys);
  const view = views.find((item) => item === (state.view || 'ledger'));
  const group = groups.find((g) => g === (state.payableGroup || 'month'));
  const status = view && buckets[view].find((item) => item === state.status);
  const rows = useMemo(() => report.orders.filter((row) => !state.currency || row.currency === state.currency), [report, state.currency]);
  const selected = useMemo(() => rows.filter((row) => status ? matches(row, status, report.asOf) :
    view === 'ledger' || matches(row, 'outstanding', report.asOf)).sort((a, b) =>
    (a.dueDate || '9999-12-31').localeCompare(b.dueDate || '9999-12-31') || a.purchaseOrderNo.localeCompare(b.purchaseOrderNo)),
  [report, rows, status, view]);
  const excluded = rows.filter((row) => row.status === 'blocked').length;
  const pending = rows.filter((row) => row.status === 'unconfirmed').length;
  if (!view || (state.status && !status) || !group || (group === 'product' && !canViewProduct) ||
      (state.payableMonth && !/^\d{4}-(0[1-9]|1[0-2])$/.test(state.payableMonth))) {
    return <ErrorAlert title={tr('筛选条件无效，请重置。')} />;
  }
  return <>
    <Tabs activeKey={view} items={views.map((key) => ({ key, label: titles[key]() }))}
      onChange={(value) => setState({ view: value, ...resetDrill }, { replace: true })} />
    {!!(excluded || pending) && <Typography.Text type="warning">
      {trFormat('未计入：待确认 {pending} 单，凭据异常 {blocked} 单', { pending, blocked: excluded })}
    </Typography.Text>}
    {view === 'spending' ? <Spending key={`${group}:${state.payableMonth}:${state.currency}`} rows={rows} group={group}
      canViewSupplier={canViewSupplier} canViewProduct={canViewProduct} month={state.payableMonth}
      onGroup={(value) => setState({ payableGroup: value }, { replace: true })}
      onMonth={(value) => setState({ payableMonth: value }, { replace: true })} /> : <>
      {view !== 'ledger' && <Typography.Text type="secondary">
        {view === 'plan' ? tr('未来 30 天包含未来 7 天，两者均从明天算起。') : tr('按末次收货日起算，仅统计未付余额。')}
      </Typography.Text>}
      <Breakdown rows={rows} date={report.asOf} view={view} selected={status}
        onSelect={(value) => setState({ status: value }, { replace: true })} />
      <BalanceStrip rows={selected} />
      {status && <Space wrap><strong>{bucketLabels[status]()}</strong>
        <Button size="small" onClick={() => setState({ status: undefined }, { replace: true })}>{tr('查看全部')}</Button></Space>}
      <OrderTable key={`${view}:${status}:${state.currency}`} rows={selected} canViewSupplier={canViewSupplier} />
    </>}
  </>;
}

function PayableWorkspace() {
  const { can } = usePermission();
  const { state, setState, clearState } = useUrlQueryState<Partial<Record<typeof keys[number], string>>>(keys);
  const { supplierId, warehouseId, currency } = state;
  const canViewSupplier = can(PERMISSIONS.SUPPLIER_VIEW);
  const canViewWarehouse = can(PERMISSIONS.WAREHOUSE_VIEW);
  const suppliers = useTenantRead(listSuppliers, canViewSupplier);
  const warehouses = useTenantRead(listWarehouses, canViewWarehouse);
  const load = useCallback(async () => {
    const scope = { supplierId, warehouseId };
    const result = await getPayableRegister(scope);
    if (!validRegister(result, scope)) throw new Error('Invalid payable register');
    return result;
  }, [supplierId, warehouseId]);
  const { data, failed, loading, retry } = useTenantRead(load);
  const currencies = [...new Set(data?.orders.map((row) => row.currency).filter((code) => /^[A-Z]{3}$/.test(code)))].sort();
  return <TmPageContainer className="tm-ap-workspace" title={tr('采购应付')} extra={<TmPageHeaderExtra>
    {data && <Typography.Text type="secondary">{data.asOf.slice(0, 10)} UTC</Typography.Text>}
    <Button icon={<ReloadOutlined />} loading={loading} onClick={retry}>{tr('刷新')}</Button>
  </TmPageHeaderExtra>}>
    <Card size="small">
      <Space wrap className="tm-filter-fields">
        {(canViewSupplier || supplierId) && <Select allowClear showSearch optionFilterProp="label" aria-label={tr('供应商')} placeholder={tr('全部供应商')}
          loading={suppliers.loading} value={supplierId} options={suppliers.data?.list.map((row) => ({ value: row.id, label: `${row.code} · ${row.name}` }))}
          onChange={(value) => setState({ supplierId: value, currency: undefined, payableMonth: undefined }, { replace: true })} />}
        {(canViewWarehouse || warehouseId) && <Select allowClear showSearch optionFilterProp="label" aria-label={tr('收货仓库')} placeholder={tr('全部仓库')}
          loading={warehouses.loading} value={warehouseId} options={warehouses.data?.list.map((row) => ({ value: row.id, label: `${row.code} · ${row.name}` }))}
          onChange={(value) => setState({ warehouseId: value, currency: undefined, payableMonth: undefined }, { replace: true })} />}
        <Select allowClear aria-label={tr('币种')} placeholder={tr('全部币种')} value={currency} options={currencies.map((value) => ({ value }))}
          onChange={(value) => setState({ currency: value, payableMonth: undefined }, { replace: true })} />
        <Button onClick={() => clearState(keys, { replace: true })}>{tr('重置筛选')}</Button>
      </Space>
    </Card>
    {suppliers.failed && <ErrorAlert title={tr('供应商列表加载失败')} actionHint={<Button onClick={suppliers.retry}>{tr('重试')}</Button>} />}
    {warehouses.failed && <ErrorAlert title={tr('仓库列表加载失败')} actionHint={<Button onClick={warehouses.retry}>{tr('重试')}</Button>} />}
    {loading && <Skeleton active paragraph={{ rows: 5 }} />}
    {failed && <ErrorAlert title={tr('应付台账加载失败')} description={tr('请核对筛选条件，超过 2000 单时按供应商或仓库缩小范围。')} />}
    {data && <RegisterContents report={data} canViewSupplier={canViewSupplier} canViewProduct={can(PERMISSIONS.PRODUCT_VIEW)} />}
  </TmPageContainer>;
}

export default function PayablePage() {
  useLanguage();
  const { can, user } = usePermission();
  if (user?.tenantId === 0 || !can(PERMISSIONS.PROCUREMENT_VIEW) || !can(PERMISSIONS.PAYABLE_VIEW)) {
    return <Result status="403" title={tr('无权限')} />;
  }
  return <PayableWorkspace key={permissionScopeKey(user)} />;
}
