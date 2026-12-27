import { tr, trFormat } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { DownloadOutlined, PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import { history, Link } from '@umijs/max';
import type { ActionType, ProColumns } from '@ant-design/pro-components';
import { Alert, Button, Input, Select, Tag, Typography, message } from 'antd';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import PermissionGuard from '@/components/PermissionGuard';
import { ErrorAlert, TmPageContainer, TmPageHeaderExtra, TmProTable } from '@/components/ui';
import { useUrlQueryState } from '@/hooks/useUrlState';
import { usePermission } from '@/hooks/usePermission';
import {
  createProcurementIdempotencyKey,
  createPurchaseOrderFromReplenishment,
  downloadReplenishmentSuggestions,
  extractProcurementAPIError,
  listWarehouses,
  procurementErrorMessage,
  queryReplenishmentSuggestions,
  type AnalysisDays,
  type StockRisk,
  type StockHealth,
  type ReplenishmentSuggestion,
  type Warehouse,
} from '@/services/procurement';
import { PERMISSIONS } from '@/utils/permission';
import { idempotentCommandKey, type IdempotentCommandKey } from '@/utils/idempotentCommandKey';
import { createTenantReadGuard } from '@/utils/tenantAsync';
import { captureTenantContext, isTenantContextCurrent, isTenantSwitching, type TenantContextSnapshot } from '@/utils/tenantContext';
import HealthSummary from './HealthSummary';
import OperatingAdviceDrawer from './OperatingAdviceDrawer';
import type { AdviceSnapshot } from './operatingAdvice';
import StockAnalysisDrawer, { riskLabels, stockDays, stockRiskLabel } from './StockAnalysisDrawer';
import CreateDraftModal from './CreateDraftModal';
import { formatMinorAmount } from '../helpers';
import '../index.less';

const queryKeys = ['warehouseId', 'status', 'analysisDays', 'risk'] as const;

const STATUS_META: Record<string, { source: string; color: string }> = {
  actionable: { source: "可人工采购", color: 'green' },
  not_needed: { source: "暂不需要", color: 'default' },
  blocked_inventory_mismatch: { source: "库存账不一致", color: 'red' },
  blocked_inventory_unmigrated: { source: "库存账待迁移", color: 'orange' },
  blocked_supplier_missing: { source: "无供应商", color: 'red' },
  blocked_supplier_selection: { source: "需选择供应商", color: 'gold' },
};

function statusTag(status: string) {
  const meta = STATUS_META[status] ?? { source: status || '未知状态', color: 'default' };
  return <Tag color={meta.color}>{tr(meta.source)}</Tag>;
}

function canCreateDraft(row: ReplenishmentSuggestion) {
  return (row.status === 'actionable' || row.status === 'blocked_supplier_selection')
    && row.deficit > 0
    && row.suggestionHash?.length === 64
    && (row.supplierOptions?.length ?? 0) > 0;
}

export default function ReplenishmentSuggestionsPage() {
  useLanguage();
  const { can, readonly } = usePermission();
  const actionRef = useRef<ActionType>();
  const [warehouses, setWarehouses] = useState<Warehouse[]>([]);
  const [warehouseLoading, setWarehouseLoading] = useState(true);
  const [warehouseError, setWarehouseError] = useState('');
  const { state: query, setState: setQuery } = useUrlQueryState<Record<(typeof queryKeys)[number], string | undefined>>(queryKeys);
  const [keyword, setKeyword] = useState('');
  const [inspected, setInspected] = useState<ReplenishmentSuggestion>();
  const [snapshot, setSnapshot] = useState<AdviceSnapshot>();
  const [showAdvice, setShowAdvice] = useState(false);
  const [exporting, setExporting] = useState(false);
  const canRead = can(PERMISSIONS.PROCUREMENT_VIEW);
  const canAnalyze = canRead && can(PERMISSIONS.INVENTORY_VIEW);
  const canAdvise = canAnalyze && can(PERMISSIONS.ORDER_PROFIT_VIEW);
  const warehouseId = warehouses.find((warehouse) => warehouse.id === query.warehouseId)?.id ?? '';
  const status = query.status ?? '';
  const analysisDays: AnalysisDays | undefined = !canAnalyze || query.analysisDays === 'off' ? undefined
    : query.analysisDays === '7' ? 7 : query.analysisDays === '90' ? 90 : 30;
  const risks = (Object.keys(riskLabels) as StockRisk[]).filter((key) => key !== 'slow_moving' || analysisDays === 90);
  const risk = analysisDays ? risks.find((key) => key === query.risk) : undefined;
  const invalidAnalysis = canAnalyze && (
    (!!query.analysisDays && !['7', '30', '90', 'off'].includes(query.analysisDays)) || (!!query.risk && !risk)
  );
  const [showHealth, setShowHealth] = useState(false);
  const [health, setHealth] = useState<{ scope: string; data: StockHealth }>();
  const healthEnabled = showHealth && !!analysisDays;
  const scope = JSON.stringify([healthEnabled, warehouseId, keyword, status, analysisDays, risk, invalidAnalysis]);
  const [listError, setListError] = useState('');
  const [selectedRows, setSelectedRows] = useState<ReplenishmentSuggestion[]>([]);
  const [draftModalOpen, setDraftModalOpen] = useState(false);
  const [draftSubmitting, setDraftSubmitting] = useState(false);
  const [draftIdempotencyKey, setDraftIdempotencyKey] = useState('');
  const draftSubmittingRef = useRef(false);
  const draftCommandRef = useRef<IdempotentCommandKey>();
  const warehouseRead = useMemo(createTenantReadGuard, []);
  const suggestionsRead = useMemo(createTenantReadGuard, [scope]);
  const draftScopeRef = useRef<{
    context: TenantContextSnapshot;
    warehouseId: string;
    items: Array<{ productSkuId: string; suggestionHash: string }>;
  }>();

  const loadWarehouses = useCallback(async () => {
    const isCurrent = warehouseRead.begin();
    setWarehouseLoading(true);
    setWarehouseError('');
    setWarehouses([]);
    try {
      const result = await listWarehouses();
      if (!isCurrent()) return;
      const active = (result.list ?? []).filter((row) => row.status === 'active');
      setWarehouses(active);
    } catch (error) {
      if (isCurrent()) setWarehouseError((error as Error)?.message || '仓库列表加载失败，请稍后重试。');
    } finally {
      if (isCurrent()) setWarehouseLoading(false);
    }
  }, [warehouseRead]);

  useEffect(() => {
    if (canRead) void loadWarehouses();
    return () => warehouseRead.invalidate();
  }, [canRead, loadWarehouses, warehouseRead]);

  useEffect(() => {
    setSelectedRows([]);
    setInspected(undefined);
    setListError('');
    setSnapshot(undefined);
    setShowAdvice(false);
    if (!draftSubmittingRef.current) {
      setDraftModalOpen(false);
      draftScopeRef.current = undefined;
    }
    return () => {
      suggestionsRead.invalidate();
      draftScopeRef.current = undefined;
    };
  }, [suggestionsRead]);

  const invalidateSelection = () => {
    setShowAdvice(false);
    setSelectedRows([]);
    setInspected(undefined);
    draftScopeRef.current = undefined;
    if (!draftSubmittingRef.current) setDraftModalOpen(false);
  };

  const warehouseLabel = useMemo(() => {
    const row = warehouses.find((item) => item.id === warehouseId);
    return row ? `${row.code} · ${row.name}` : '';
  }, [warehouseId, warehouses]);

  const analysisColumns: ProColumns<ReplenishmentSuggestion>[] = analysisDays ? [
    {
      title: trFormat('近 {count} 天出库', { count: analysisDays }), key: 'outbound', width: 124, align: 'right',
      render: (_, row) => row.analysis?.outbound ?? '—',
    },
    {
      title: tr('日均出库'), key: 'dailyOutbound', width: 102, align: 'right',
      render: (_, row) => row.analysis?.dailyOutbound ?? '—',
    },
    {
      title: tr('可用库存覆盖'), key: 'coverageDays', width: 132, align: 'right',
      render: (_, row) => stockDays(row.analysis?.coverageDays),
    },
  ] : [];

  const columns: ProColumns<ReplenishmentSuggestion>[] = [
    {
      title: tr("商品 / 规格"),
      dataIndex: 'productTitle',
      width: 212,
      search: false,
      render: (_, row) => {
        const sku = row.skuCode || row.skuName || row.productSkuId;
        const analysis = row.analysis;
        return (
          <div className="tm-replenishment-identity">
            <Typography.Text strong>{row.productTitle || tr('未命名商品')}</Typography.Text>
            <Typography.Text type="secondary">{sku}</Typography.Text>
            {analysis && analysis.days === analysisDays && (
              <Button
                type="link" size="small" className="tm-stock-analysis-link"
                aria-label={`${sku} · ${stockRiskLabel(analysis.risk)}`}
                onClick={() => setInspected(row)}
              >
                <Tag color={riskLabels[analysis.risk].color}>{stockRiskLabel(analysis.risk)}</Tag>
              </Button>
            )}
          </div>
        );
      },
    },
    { title: tr("状态"), dataIndex: 'status', width: 130, search: false, render: (_, row) => statusTag(row.status) },
    ...analysisColumns,
    { title: tr("可用"), dataIndex: 'availableStock', width: 78, align: 'right', search: false },
    { title: tr("在途调拨"), dataIndex: 'inTransitTransfer', width: 94, align: 'right', search: false },
    {
      title: tr('待收采购'), dataIndex: 'pendingPurchase', width: 94, align: 'right', search: false,
      render: (_, row) => row.pendingPurchase > 0 && row.warehouseId === warehouseId ? (
        <Link
          aria-label={trFormat('查看 {sku} 待收采购', { sku: row.skuCode || row.skuName || row.productSkuId })}
          to={`/procurement/purchase-orders?warehouseId=${encodeURIComponent(row.warehouseId)}&pendingSkuId=${encodeURIComponent(row.productSkuId)}`}
        >{row.pendingPurchase}</Link>
      ) : row.pendingPurchase,
    },
    { title: tr("预警 / 安全"), dataIndex: 'warningStock', width: 112, align: 'right', search: false, render: (_, row) => `${row.warningStock} / ${row.safetyStock}` },
    { title: tr("缺口"), dataIndex: 'deficit', width: 78, align: 'right', search: false },
    { title: tr("建议采购量"), dataIndex: 'suggestedQuantity', width: 106, align: 'right', search: false, render: (_, row) => row.suggestedQuantity || '—' },
    { title: tr("供应商 / 起订量"), dataIndex: 'supplierName', minWidth: 170, search: false, render: (_, row) => row.supplierName ? `${row.supplierName} / ${row.minOrderQty}` : row.supplierOptions?.length ? trFormat('{value0} 个可选供应商', { value0: new Set(row.supplierOptions.map((option) => option.supplierId)).size }) : '—' },
    { title: tr("采购价"), dataIndex: 'unitCostMinor', width: 118, align: 'right', search: false, render: (_, row) => row.supplierName ? formatMinorAmount(row.unitCostMinor, row.currency) : '—' },
    { title: tr("交期"), dataIndex: 'leadTimeDays', width: 70, align: 'right', search: false, render: (_, row) => row.supplierName && row.leadTimeDays > 0 ? stockDays(row.leadTimeDays) : '—' },
    { title: tr("阻断原因"), dataIndex: 'blockReason', minWidth: 230, search: false, ellipsis: true, render: (_, row) => row.blockReason ? <Typography.Text type="danger" ellipsis={{ tooltip: row.blockReason }}>{row.blockReason}</Typography.Text> : '—' },
  ];

  const statusOptions = Object.entries(STATUS_META).map(([value, meta]) => ({ value, label: tr(meta.source) }));
  const canManage = !readonly && can(PERMISSIONS.PROCUREMENT_MANAGE);

  const download = async () => {
    if (!warehouseId || exporting || !canRead || invalidAnalysis) return;
    setExporting(true);
    try {
      if (await downloadReplenishmentSuggestions({ warehouseId, keyword, status, analysisDays, risk })) {
        message.success(tr('已开始下载筛选结果'));
      }
    } catch (error) {
      message.error(error instanceof Error ? error.message : tr('导出失败，请稍后重试。'));
    } finally {
      setExporting(false);
    }
  };

  const openDraftModal = () => {
    if (!canManage || !warehouseId || !selectedRows.length || invalidAnalysis || isTenantSwitching()) return;
    if (selectedRows.some((row) => row.warehouseId !== warehouseId || !canCreateDraft(row))) return;
    draftScopeRef.current = {
      context: captureTenantContext(),
      warehouseId,
      items: selectedRows.map((row) => ({ productSkuId: row.productSkuId, suggestionHash: row.suggestionHash })),
    };
    draftCommandRef.current = undefined;
    setDraftIdempotencyKey(createProcurementIdempotencyKey('replenishment-draft'));
    setDraftModalOpen(true);
  };

  const createDraft = async (body: Parameters<typeof createPurchaseOrderFromReplenishment>[0]) => {
    if (draftSubmittingRef.current || draftSubmitting || !canManage || !draftModalOpen) return;
    const scope = draftScopeRef.current;
    if (!scope || !isTenantContextCurrent(scope.context) || isTenantSwitching()
      || scope.warehouseId !== warehouseId || body.warehouseId !== scope.warehouseId
      || body.items.length !== scope.items.length
      || body.items.some((item, index) =>
        item.productSkuId !== scope.items[index].productSkuId ||
        item.suggestionHash !== scope.items[index].suggestionHash)) return;
    const payload = { warehouseId: body.warehouseId, supplierId: body.supplierId, remark: body.remark, items: body.items };
    const command = idempotentCommandKey(
      draftCommandRef.current, 'replenishment-draft', payload,
      createProcurementIdempotencyKey, draftIdempotencyKey,
    );
    draftCommandRef.current = command;
    draftSubmittingRef.current = true;
    setDraftSubmitting(true);
    try {
      const order = await createPurchaseOrderFromReplenishment({ ...payload, idempotencyKey: command.key });
      if (draftScopeRef.current !== scope || !isTenantContextCurrent(scope.context)) return;
      message.success(tr("采购草稿已创建，请继续提交审批"));
      draftScopeRef.current = undefined;
      draftCommandRef.current = undefined;
      setDraftModalOpen(false);
      setSelectedRows([]);
      actionRef.current?.reload();
      history.push(`/procurement/purchase-orders/${order.id}`);
    } catch (error) {
      if (draftScopeRef.current !== scope || !isTenantContextCurrent(scope.context)) return;
      const apiError = extractProcurementAPIError(error);
      if (apiError.message.toLowerCase().includes('replenishment ')) {
        draftScopeRef.current = undefined;
        draftCommandRef.current = undefined;
        setDraftModalOpen(false);
        setSelectedRows([]);
        actionRef.current?.reload();
      }
      message.error(tr(procurementErrorMessage(
        apiError,
        '采购草稿创建失败，建议可能已变化，请重新加载后确认。',
      )));
    } finally {
      draftSubmittingRef.current = false;
      setDraftSubmitting(false);
    }
  };

  return <PermissionGuard require={PERMISSIONS.PROCUREMENT_VIEW} showForbiddenPage>
    <TmPageContainer
      className="tm-procurement-page"
      title={tr("补货建议")}
      extra={(
        <TmPageHeaderExtra>
          <Button icon={<DownloadOutlined />} loading={exporting} disabled={!warehouseId || invalidAnalysis} onClick={() => void download()}>
            {tr('导出筛选结果')}
          </Button>
          <Button type="primary" icon={<PlusOutlined />} disabled={!canManage || !warehouseId || !selectedRows.length || invalidAnalysis} onClick={openDraftModal}>
            {tr('创建采购草稿')}{selectedRows.length ? `（${selectedRows.length}）` : ''}
          </Button>
        </TmPageHeaderExtra>
      )}
    >
      {warehouseError && <ErrorAlert title={tr(warehouseError)} actionHint={
        <Button icon={<ReloadOutlined />} onClick={() => void loadWarehouses()}>{tr('重试')}</Button>
      } />}
      {!canManage && <Alert type="warning" showIcon message={tr('当前账号仅可查看和导出补货建议，不能创建采购草稿。')} />}
      <div className="tm-stock-analysis-filters">
        <Select
          aria-label={tr('目标仓库')} showSearch optionFilterProp="label" placeholder={tr('请选择目标仓库（必选）')}
          loading={warehouseLoading} disabled={!warehouseLoading && !warehouses.length} value={warehouseId || undefined}
          options={warehouses.map((row) => ({ value: row.id, label: `${row.code} · ${row.name}` }))}
          onChange={(value) => { invalidateSelection(); setQuery({ warehouseId: value }); }}
        />
        <Input.Search
          aria-label={tr('搜索商品或规格')} allowClear placeholder={tr('搜索商品标题、规格编码或名称')}
          onSearch={(value) => { invalidateSelection(); setKeyword(value.trim()); }}
          onChange={(event) => { if (!event.target.value) { invalidateSelection(); setKeyword(''); } }}
        />
        <Select
          aria-label={tr('建议状态')} allowClear placeholder={tr('全部状态')} value={status || undefined} options={statusOptions}
          onChange={(value) => { invalidateSelection(); setQuery({ status: value }); }}
        />
        {canAnalyze && (
          <div className="tm-stock-analysis-filters__period">
            <Select
              aria-label={tr('分析周期')} value={analysisDays ?? 'off'}
              options={[
                ...([7, 30, 90] as const).map((value) => ({ value, label: trFormat('近 {count} 天', { count: value }) })),
                { value: 'off', label: tr('仅补货建议') },
              ]}
              onChange={(value) => {
                invalidateSelection();
                setQuery({ analysisDays: value, risk: value === 'off' || (value !== 90 && risk === 'slow_moving') ? undefined : risk });
              }}
            />
            <Select
              allowClear disabled={!analysisDays} aria-label={tr('库存风险')} value={risk} placeholder={tr('全部库存风险')}
              options={risks.map((value) => ({ value, label: stockRiskLabel(value) }))}
              onChange={(value) => { invalidateSelection(); setQuery({ risk: value }); }}
            />
          </div>
        )}
        {analysisDays && warehouseId && !invalidAnalysis && (
          <div className="tm-stock-analysis-filters__actions">
            <Button aria-pressed={healthEnabled} type={healthEnabled ? 'primary' : 'default'}
              onClick={() => { invalidateSelection(); setShowHealth(!showHealth); }}>{tr('库存健康')}</Button>
            {canAdvise && <Button disabled={!snapshot?.rows.length || !snapshot.asOf || !!listError}
              onClick={() => setShowAdvice(true)}>{tr('经营建议')}</Button>}
          </div>
        )}
      </div>
      {healthEnabled && health?.scope === scope && !listError && (
        <HealthSummary data={health.data} selected={risk} onFilter={(next) => {
          invalidateSelection(); setQuery({ risk: next === risk ? undefined : next });
        }} />
      )}
      {invalidAnalysis && (
        <ErrorAlert
          title={tr('分析周期或库存风险无效，请重置筛选。')}
          actionHint={<Button onClick={() => setQuery({ analysisDays: undefined, risk: undefined }, { replace: true })}>{tr('重置')}</Button>}
        />
      )}
      {!warehouseLoading && !warehouseError && !warehouses.length ? <Alert type="warning" showIcon message={tr("暂无启用仓库，维护仓库后才能查看补货建议。")} /> : null}
      {!warehouseId ? <Alert type="warning" showIcon message={tr("必须选择目标仓库后才会加载建议。")} /> : null}
      {listError ? <ErrorAlert title={tr(listError)} actionHint={<Button onClick={() => actionRef.current?.reload()}>{tr("重新加载")}</Button>} /> : null}
      <TmProTable<ReplenishmentSuggestion>
        key={scope}
        className="tm-procurement-table"
        actionRef={actionRef}
        rowKey="productSkuId"
        columns={columns}
        search={false}
        cardBordered
        scroll={{ x: analysisDays ? 1900 : 1540 }}
        rowSelection={canManage ? {
          selectedRowKeys: selectedRows.map((row) => row.productSkuId),
          onChange: (_, rows) => setSelectedRows(rows.filter((row) => row.warehouseId === warehouseId && canCreateDraft(row))),
          getCheckboxProps: (row) => ({
            disabled: !canCreateDraft(row),
            'aria-label': trFormat("选择 {value0}", { value0: String(row.skuCode || row.skuName || row.productSkuId) }),
          }),
        } : undefined}
        locale={{ emptyText: warehouseId ? (listError || invalidAnalysis ? tr('补货建议暂不可用') : tr('暂无符合条件的规格')) : tr('请选择目标仓库') }}
        request={async (params) => {
          const isCurrent = suggestionsRead.begin();
          setSnapshot(undefined);
          invalidateSelection();
          if (!warehouseId || !canRead || invalidAnalysis) return { data: [], total: 0, success: true };
          try {
            setHealth(undefined);
            const result = await queryReplenishmentSuggestions({ health: healthEnabled, warehouseId, keyword, status, analysisDays, risk, page: params.current, pageSize: params.pageSize });
            if (!isCurrent()) return { data: [], total: 0, success: false };
            if (result?.warehouseId !== warehouseId || !Array.isArray(result.list) || result.list.some((row) =>
              row.warehouseId !== warehouseId || (row.analysis && (row.analysis.days !== analysisDays
                || !Object.prototype.hasOwnProperty.call(riskLabels, row.analysis.risk))) || (risk && row.analysis?.risk !== risk))) {
              throw new Error(tr('补货建议暂不可用'));
            }
            if (healthEnabled) {
              if (!result.health) throw new Error(tr('补货建议暂不可用'));
              setHealth({ scope, data: result.health });
            }
            if (analysisDays && result.list.length) {
              setSnapshot({ rows: result.list, days: analysisDays, warehouseId, asOf: result.analysisAsOf ?? '' });
            }
            setListError('');
            return { data: result.list ?? [], total: result.total ?? 0, success: true };
          } catch (error) {
            if (isCurrent()) setListError((error as Error)?.message || '补货建议加载失败，请稍后重试。');
            return { data: [], total: 0, success: false };
          }
        }}
        pagination={{ defaultPageSize: 20, showSizeChanger: true }}
      />
      {canAdvise && showAdvice && snapshot && snapshot.warehouseId === warehouseId && snapshot.days === analysisDays && (
        <OperatingAdviceDrawer snapshot={snapshot} open={!inspected} onClose={() => setShowAdvice(false)} onInspect={setInspected} />
      )}
      {canAnalyze && inspected && inspected.warehouseId === warehouseId && inspected.analysis?.days === analysisDays && (
        <StockAnalysisDrawer row={inspected} asOf={snapshot?.asOf} onClose={() => setInspected(undefined)} />
      )}
      <CreateDraftModal
        open={draftModalOpen}
        warehouseId={warehouseId}
        warehouseLabel={warehouseLabel}
        rows={selectedRows}
        idempotencyKey={draftIdempotencyKey}
        submitting={draftSubmitting}
        onCancel={() => {
          if (draftSubmittingRef.current) return;
          draftScopeRef.current = undefined;
          draftCommandRef.current = undefined;
          setDraftModalOpen(false);
        }}
        onSubmit={(body) => void createDraft(body)}
      />
    </TmPageContainer>
  </PermissionGuard>;
}
