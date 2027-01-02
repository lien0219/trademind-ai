import { permissionScopeKey, hasShopWriteScope } from '@/utils/shopActionAccess';
import { apiErrorReason } from '@/services/request';
import { inventoryDiagnostics, inventoryDispatchWarning, inventorySyncError, isUnconfirmed } from '@/utils/inventorySyncResult';
import { usePermission } from '@/hooks/usePermission';
import { tr, trFormat } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { type ActionType, type ProColumns, type ProFormInstance } from '@ant-design/pro-components';
import { OperationToolbar, TmPageContainer, TechnicalDetails, TaskJsonBlock, TmProTable as ProTable } from '@/components/ui';
import { Button, Drawer, Space, Spin, Tag, Typography, message } from 'antd';
import { confirmFailureTaskRetry } from '@/constants/sensitiveActions';
import { formatDateTime } from '@/utils/formatTime';
import dayjs from 'dayjs';
import { useEffect, useMemo, useRef, useState } from 'react';
import InventorySettingsLinks from '@/components/inventory/InventorySettingsLinks';
import { PAGE_COPY } from '@/constants/copywriting';
import { useListEmptyLocale } from '@/hooks/useListEmptyLocale';
import { useUrlQueryState } from '@/hooks/useUrlState';
import { COLLECT_TASK_STATUS } from '@/constants/status';
import { platformLabel } from '@/constants/userFriendly';
import { parsePositiveInt } from '@/utils/urlState';
import {
  getInventorySyncTask,
  queryInventorySyncTasks,
  retryInventorySyncTask,
  retryInventorySyncTasksBatch,
  type InventorySyncTaskDTO,
} from '@/services/inventory';

const SYNC_TASK_QUERY_KEYS = [
  'page',
  'pageSize',
  'keyword',
  'status',
  'syncStatus',
  'platform',
  'shopId',
  'productSkuId',
  'batchId',
  'drawer',
  'id',
  'source',
] as const;

function tagFromStatus(raw: string) {
  const c = COLLECT_TASK_STATUS[raw as keyof typeof COLLECT_TASK_STATUS];
  if (!c) return <Tag>{raw}</Tag>;
  return <Tag color={c.color}>{c.text}</Tag>;
}

const BATCH_RETRY_LIMIT = 100;

// Page the authorized shop/SKU query on demand. A page with no matching
// listing does not establish that an earlier attempt has been resolved.
function ListingHistory({ task, onOpen }: { task: InventorySyncTaskDTO; onOpen: (id: string) => void }) {
  const [page, setPage] = useState(0);
  const [result, setResult] = useState<Awaited<ReturnType<typeof queryInventorySyncTasks>>>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    if (!page) return;
    let active = true;
    setFailed(false);
    setResult(undefined);
    void queryInventorySyncTasks({ shopId: task.shopId, productSkuId: task.productSkuId, page, pageSize: 20 })
      .then((data) => { if (active) setResult(data); })
      .catch(() => { if (active) setFailed(true); });
    return () => { active = false; };
  }, [page, task.shopId, task.productSkuId]);

  const rows = result?.list.filter((row) => row.id !== task.id && row.shopId === task.shopId &&
    row.productSkuId === task.productSkuId && row.publicationSkuId === task.publicationSkuId);
  return (
    <Space direction="vertical" style={{ width: '100%' }}>
      <Button type="link" style={{ padding: 0, whiteSpace: 'normal', height: 'auto' }}
        aria-expanded={!!page} onClick={() => setPage(page ? 0 : 1)}>{tr('同刊登规格的其他任务')}</Button>
      {!!page && (failed ? <Typography.Text role="alert" type="danger">{tr('加载失败')}</Typography.Text> : !result ? <Spin size="small" /> : (
        <>
          {rows?.length ? rows.map((row) => (
            <div key={row.id}>
              <Button type="link" style={{ padding: 0, height: 'auto', whiteSpace: 'normal', overflowWrap: 'anywhere', maxWidth: '100%' }}
                onClick={() => onOpen(row.id)}>{row.id}</Button>
              <div>{tagFromStatus(row.status)} {formatDateTime(row.createdAt)} · {tr('目标库存：')} {row.targetStock}</div>
              {row.errorMessage && <Typography.Text type="warning">{inventorySyncError(row.errorMessage)}</Typography.Text>}
            </div>
          )) : <Typography.Text type="secondary">{tr('当前页没有其他同刊登任务')}</Typography.Text>}
          <OperationToolbar extra={<>
            <Button size="small" disabled={page === 1} onClick={() => setPage(page - 1)}>{tr('上一页')}</Button>
            <Button size="small" disabled={page * 20 >= result.pagination.total} onClick={() => setPage(page + 1)}>{tr('下一页')}</Button>
          </>}>
            <Typography.Text type="secondary">{trFormat('店铺规格任务第 {value0} 页', { value0: page })}</Typography.Text>
          </OperationToolbar>
        </>
      ))}
    </Space>
  );
}

export default function InventorySyncTasksPage() {
  const { user } = usePermission();
  return <Workspace key={permissionScopeKey(user)} />;
}

function Workspace() {
  const { user, canWriteInventory, readonly } = usePermission();
  const canRetry = (row: InventorySyncTaskDTO) => row.status === 'failed' && !isUnconfirmed(row.errorMessage) && canWriteInventory && !readonly && hasShopWriteScope(user, row.shopId);
  const language = useLanguage();
  const emptyLocale = useListEmptyLocale('inventorySyncTasks', { permissionScoped: true });
  const { state: urlState, setState: setUrlState, clearState: clearUrlState } =
    useUrlQueryState<Record<(typeof SYNC_TASK_QUERY_KEYS)[number], string | undefined>>(
      SYNC_TASK_QUERY_KEYS,
    );
  const actionRef = useRef<ActionType>();
  const formRef = useRef<ProFormInstance>();
  const generation = useRef(0);
  const locked = useRef(false);
  const confirmation = useRef(0);
  const [retrying, setRetrying] = useState(false);
  useEffect(() => () => { ++generation.current; ++confirmation.current; }, []);
  const [tablePage, setTablePage] = useState(() => parsePositiveInt(urlState.page, 1));
  const [tablePageSize, setTablePageSize] = useState(() => parsePositiveInt(urlState.pageSize, 20));

  const batchIdFromUrl = urlState.batchId;
  const taskIdFromUrl = urlState.id;
  const skuIdFromUrl = urlState.productSkuId;
  const statusFromUrl = urlState.status || urlState.syncStatus;
  // Only submitted URL filters drive the list. Drawer navigation must not
  // refetch it, and browser history must replace stale ProTable values.
  const listFilters = useMemo(() => ({
    batchId: batchIdFromUrl,
    status: statusFromUrl,
    productSkuId: skuIdFromUrl,
    platform: urlState.platform,
    shopId: urlState.shopId,
  }), [batchIdFromUrl, statusFromUrl, skuIdFromUrl, urlState.platform, urlState.shopId]);

  const [detailRevision, setDetailRevision] = useState(0);
  const [detailFailed, setDetailFailed] = useState(false);
  const [detail, setDetail] = useState<InventorySyncTaskDTO | null>(null);
  const [failedSelectedIds, setFailedSelectedIds] = useState<string[]>([]);

  useEffect(() => {
    ++confirmation.current;
    setFailedSelectedIds([]);
    setTablePage(parsePositiveInt(urlState.page, 1));
    setTablePageSize(parsePositiveInt(urlState.pageSize, 20));
    formRef.current?.setFieldsValue?.(listFilters);
  }, [listFilters, urlState.page, urlState.pageSize]);

  useEffect(() => {
    let active = true;
    ++confirmation.current;
    setDetail(null);
    setDetailFailed(false);
    if (taskIdFromUrl) {
      void getInventorySyncTask(taskIdFromUrl).then((data) => {
        if (!active) return;
        if (data?.id === taskIdFromUrl) setDetail(data);
        else setDetailFailed(true);
      }).catch(() => {
        if (active) setDetailFailed(true);
      });
    }
    return () => { active = false; };
  }, [taskIdFromUrl, detailRevision]);

  const openTaskDetail = (taskId: string) => setUrlState({ drawer: 'task', id: taskId });

  const closeTaskDetail = () => {
    setDetail(null);
    setUrlState({ drawer: undefined, id: undefined }, { replace: true });
  };

  const confirmRetry = (ids: string[], batch: boolean) => {
    const sequence = generation.current;
    const current = ++confirmation.current;
    confirmFailureTaskRetry(ids.length, async () => {
      if (current !== confirmation.current || sequence !== generation.current || locked.current) return;
      locked.current = true;
      setRetrying(true);
      try {
        const result = batch ? await retryInventorySyncTasksBatch(ids) : await retryInventorySyncTask(ids[0]);
        if (sequence !== generation.current) return;
        message.success(batch ? trFormat("已创建批次 {value0}", { value0: result.batchNo ?? result.id }) : tr("已提交重试"));
      } catch (e) {
        if (sequence === generation.current) message.warning(inventoryDispatchWarning(apiErrorReason(e), batch ? undefined : ids[0]), 8);
      } finally {
        locked.current = false;
        setRetrying(false);
        if (sequence === generation.current) {
          ++generation.current;
          setFailedSelectedIds([]);
          if (taskIdFromUrl && ids.includes(taskIdFromUrl)) setDetailRevision((current) => current + 1);
          actionRef.current?.reload();
        }
      }
    });
  };

  const columns: ProColumns<InventorySyncTaskDTO>[] = useMemo(
    () => [
      {
        title: tr("批次 ID"),
        dataIndex: 'batchId',
        hideInTable: true,
      },
      {
        title: tr("创建时间范围"),
        dataIndex: 'createdRange',
        hideInTable: true,
        valueType: 'dateTimeRange',
        search: {
          transform: ([start, end]: [unknown, unknown]) => ({
            start: start ? dayjs(start as string).toISOString() : undefined,
            end: end ? dayjs(end as string).toISOString() : undefined,
          }),
        },
      },
      {
        title: tr("创建时间"),
        dataIndex: 'createdAt',
        width: 168,
        search: false,
        render: (_, r) => formatDateTime(r.createdAt),
      },
      {
        title: tr("商品 ID"),
        dataIndex: 'productId',
        hideInTable: true,
      },
      {
        title: tr("规格编号"),
        dataIndex: 'productSkuId',
        hideInTable: true,
      },
      {
        title: tr("店铺 ID"),
        dataIndex: 'shopId',
        hideInTable: true,
      },
      {
        title: tr("店铺"),
        dataIndex: 'shopName',
        width: 140,
        search: false,
        ellipsis: true,
        render: (_, r) => r.shopName || '—',
      },
      {
        title: tr("商品标题"),
        dataIndex: 'productTitle',
        width: 140,
        search: false,
        ellipsis: true,
        render: (_, r) => r.productTitle || '—',
      },
      {
        title: tr("规格编码"),
        dataIndex: 'skuCode',
        width: 120,
        search: false,
        ellipsis: true,
        render: (_, r) => r.skuCode || '—',
      },
      {
        title: tr("目标库存"),
        dataIndex: 'targetStock',
        width: 92,
        search: false,
      },
      {
        title: tr("状态"),
        dataIndex: 'status',
        width: 96,
        order: -1,
        valueType: 'select',
        valueEnum: COLLECT_TASK_STATUS,
        render: (_, r) => tagFromStatus(r.status),
      },
      {
        title: tr("错误"),
        dataIndex: 'errorMessage',
        width: 240,
        ellipsis: false,
        search: false,
        render: (_, r) => isUnconfirmed(r.errorMessage)
          ? <Typography.Text type="warning">{inventorySyncError(r.errorMessage)}</Typography.Text>
          : inventorySyncError(r.errorMessage),
      },
      {
        title: tr("批次号"),
        dataIndex: 'batchNo',
        width: 132,
        search: false,
        ellipsis: true,
        render: (_, r) => r.batchNo || '—',
      },
      {
        title: tr("平台"),
        dataIndex: 'platform',
        width: 100,
        render: (_, r) => platformLabel(r.platform),
      },
      {
        title: tr("开始"),
        dataIndex: 'startedAt',
        width: 156,
        search: false,
        render: (_, r) => (r.startedAt ? formatDateTime(r.startedAt) : '—'),
      },
      {
        title: tr("结束"),
        dataIndex: 'finishedAt',
        width: 156,
        search: false,
        render: (_, r) => (r.finishedAt ? formatDateTime(r.finishedAt) : '—'),
      },
      {
        title: tr("操作"),
        valueType: 'option',
        width: 140,
        render: (_, r) => (
          <Space wrap>
            <a
              onClick={() => {
                void openTaskDetail(r.id);
              }}
            >
              {tr("查看")}
            </a>
            {canRetry(r) ? (
              <Button
                type="link"
                size="small"
                style={{ padding: 0 }}
                disabled={retrying}
                onClick={() => confirmRetry([r.id], false)}
              >
                {tr("重试")}
              </Button>
            ) : null}
          </Space>
        ),
      },
    ],
    [language, user, canWriteInventory, readonly, retrying, taskIdFromUrl],
  );

  return (
    <TmPageContainer title={PAGE_COPY.inventorySyncTasks.title}>
      <ProTable<InventorySyncTaskDTO>
        scroll={{ x: 1800 }}
        rowKey="id"
        actionRef={actionRef}
        formRef={formRef}
        columns={columns}
        params={listFilters}
        search={{ labelWidth: 'auto', defaultCollapsed: false }}
        onSubmit={(values) => {
          const field = (key: keyof typeof listFilters) => (values[key] as string | undefined)?.trim() || undefined;
          setTablePage(1);
          setUrlState({
            page: undefined,
            batchId: field('batchId'),
            productSkuId: field('productSkuId'),
            platform: field('platform'),
            shopId: field('shopId'),
            status: field('status'),
            syncStatus: field('status'),
          }, { replace: true });
        }}
        onReset={() => {
          setTablePage(1);
          setTablePageSize(20);
          clearUrlState(SYNC_TASK_QUERY_KEYS, { replace: true });
        }}
        pagination={{
          current: tablePage,
          pageSize: tablePageSize,
          showSizeChanger: true,
          onChange: (page, pageSize) => {
            setTablePage(page);
            setTablePageSize(pageSize);
            setUrlState({
              page: page > 1 ? page : undefined,
              pageSize: pageSize !== 20 ? pageSize : undefined,
            });
          },
        }}
        headerTitle={<InventorySettingsLinks />}
        rowSelection={{
          selectedRowKeys: failedSelectedIds,
          onChange: (keys) => {
            ++confirmation.current;
            setFailedSelectedIds(keys.map(String));
          },
          getCheckboxProps: (record) => ({
            disabled: retrying || !canRetry(record),
          }),
        }}
        tableAlertRender={false}
        locale={emptyLocale}
        toolBarRender={() => !canWriteInventory || readonly ? [] : [
          <Button
            key="batch-retry"
            disabled={retrying || failedSelectedIds.length === 0}
            onClick={() => {
              if (failedSelectedIds.length > BATCH_RETRY_LIMIT) {
                message.warning(trFormat("单次最多选择 {value0} 条失败任务", { value0: BATCH_RETRY_LIMIT }));
                return;
              }
              confirmRetry(failedSelectedIds, true);
            }}
          >
            {trFormat("批量重试失败（最多 {value0} 条）", { value0: BATCH_RETRY_LIMIT })}
          </Button>,
        ]}
        request={async (params) => {
          const sequence = ++generation.current;
          setFailedSelectedIds([]);
          const qp = {
            ...listFilters,
            page: params.current ?? tablePage,
            pageSize: params.pageSize ?? tablePageSize,
            productId: (params.productId as string | undefined)?.trim(),
            start: typeof params.start === 'string' ? params.start : undefined,
            end: typeof params.end === 'string' ? params.end : undefined,
          };
          try {
            const res = await queryInventorySyncTasks(qp);
            if (sequence !== generation.current) return { data: [], success: false, total: 0 };
            return { data: res.list, total: res.pagination.total, success: true };
          } catch {
            if (sequence === generation.current) message.error(tr('加载失败'));
            return { data: [], success: false, total: 0 };
          }
        }}
      />

      <Drawer
        width="min(560px, 100vw)"
        title={tr('库存同步')}
        open={!!taskIdFromUrl}
        destroyOnHidden
        onClose={closeTaskDetail}
      >
        {detailFailed && <Typography.Text type="danger">{tr('加载失败')}</Typography.Text>}
        {!detailFailed && !detail && <Spin />}
        {detail && detail.id === taskIdFromUrl && (
          <Space direction="vertical" style={{ width: '100%', overflowWrap: 'anywhere' }} size="middle">
            <div>
              <Typography.Text strong>{tr("状态：")}</Typography.Text> {tagFromStatus(detail.status)}
              {isUnconfirmed(detail.errorMessage) && <Tag color="warning">{tr('不可重试')}</Tag>}
              {detail.errorMessage && (
                <div style={{ marginTop: 8 }}>{inventorySyncError(detail.errorMessage)}</div>
              )}
            </div>
            <Space wrap size="middle" style={{ width: '100%', justifyContent: 'space-between' }}>
              <div>{tr('创建时间')}<br />{formatDateTime(detail.createdAt)}</div>
              <div>{tr('开始')}<br />{detail.startedAt ? formatDateTime(detail.startedAt) : '—'}</div>
              <div>{tr('结束')}<br />{detail.finishedAt ? formatDateTime(detail.finishedAt) : '—'}</div>
            </Space>
            <Typography.Paragraph style={{ marginBottom: 0 }}>
              <Typography.Text strong>{tr("店铺：")}</Typography.Text> {detail.shopName || detail.shopId}{' '}
              <Typography.Text type="secondary">({detail.platform})</Typography.Text>
            </Typography.Paragraph>
            <Typography.Paragraph style={{ marginBottom: 0 }}>
              <Typography.Text strong>{tr("商品：")}</Typography.Text> {detail.productTitle || detail.productId}
            </Typography.Paragraph>
            <Typography.Paragraph style={{ marginBottom: 0 }}>
              <Typography.Text strong>SKU：</Typography.Text> {detail.skuCode || detail.productSkuId || '—'}
            </Typography.Paragraph>
            <Typography.Paragraph style={{ marginBottom: 0 }}>
              <Typography.Text strong>{tr("目标库存：")}</Typography.Text> {detail.targetStock}
            </Typography.Paragraph>
            <Typography.Paragraph copyable={{ text: detail.id }}>
              <Typography.Text strong>{tr("任务编号：")}</Typography.Text> {detail.id}
            </Typography.Paragraph>
            {detail.batchId && (
              <Typography.Link href={'/inventory/sync-tasks?batchId=' + encodeURIComponent(detail.batchId)}>
                {tr('批次 ID')} {detail.batchId}
              </Typography.Link>
            )}
            {detail.publicationSkuId && (
              <Typography.Paragraph copyable={{ text: detail.publicationSkuId }} style={{ marginBottom: 0 }}>
                <Typography.Text strong>{tr('刊登规格 ID')}</Typography.Text> {detail.publicationSkuId}
              </Typography.Paragraph>
            )}
            {detail.shopId && detail.productSkuId && detail.publicationSkuId && (
              <ListingHistory key={detail.id} task={detail} onOpen={openTaskDetail} />
            )}
            <TechnicalDetails>
              <TaskJsonBlock title={tr("任务输入")} value={inventoryDiagnostics(detail.input)} />
              <TaskJsonBlock title={tr("任务输出")} value={inventoryDiagnostics(detail.output)} last />
            </TechnicalDetails>
          </Space>
        )}
      </Drawer>
    </TmPageContainer>
  );
}
