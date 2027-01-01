import { permissionScopeKey, hasShopWriteScope } from '@/utils/shopActionAccess';
import { apiErrorReason } from '@/services/request';
import { inventoryDiagnostics, inventoryDispatchWarning, inventorySyncError, isUnconfirmed } from '@/utils/inventorySyncResult';
import { usePermission } from '@/hooks/usePermission';
import { tr, trFormat } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { type ActionType, type ProColumns, type ProFormInstance } from '@ant-design/pro-components';
import { TmPageContainer, TechnicalDetails, TaskJsonBlock, TmProTable as ProTable } from '@/components/ui';
import { Button, Drawer, Space, Tag, Typography, message } from 'antd';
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
  const [retrying, setRetrying] = useState(false);
  useEffect(() => () => { ++generation.current; }, []);
  const [tablePage, setTablePage] = useState(1);
  const [tablePageSize, setTablePageSize] = useState(20);

  const batchIdFromUrl = urlState.batchId;
  const taskIdFromUrl = urlState.id;
  const skuIdFromUrl = urlState.productSkuId;
  const statusFromUrl = urlState.status || urlState.syncStatus;

  const [detailRevision, setDetailRevision] = useState(0);
  const [detailOpen, setDetailOpen] = useState(false);
  const [detail, setDetail] = useState<InventorySyncTaskDTO | null>(null);
  const [failedSelectedIds, setFailedSelectedIds] = useState<string[]>([]);

  useEffect(() => {
    setTablePage(parsePositiveInt(urlState.page, 1));
    setTablePageSize(parsePositiveInt(urlState.pageSize, 20));
    formRef.current?.setFieldsValue?.({
      batchId: batchIdFromUrl,
      status: statusFromUrl,
      productSkuId: skuIdFromUrl,
      platform: urlState.platform,
      shopId: urlState.shopId,
      keyword: urlState.keyword,
    });
  }, [
    batchIdFromUrl,
    skuIdFromUrl,
    statusFromUrl,
    urlState.keyword,
    urlState.page,
    urlState.pageSize,
    urlState.platform,
    urlState.shopId,
  ]);

  useEffect(() => {
    if (!batchIdFromUrl && !statusFromUrl && !skuIdFromUrl) return;
    actionRef.current?.reload?.();
  }, [batchIdFromUrl, skuIdFromUrl, statusFromUrl]);

  useEffect(() => {
    let active = true;
    setDetail(null);
    setDetailOpen(false);
    if (taskIdFromUrl) {
      void getInventorySyncTask(taskIdFromUrl).then((data) => {
        if (!active) return;
        setDetail(data);
        setDetailOpen(true);
      }).catch(() => {
        if (active) message.error(tr('加载失败'));
      });
    }
    return () => { active = false; };
  }, [taskIdFromUrl, detailRevision]);

  const openTaskDetail = (taskId: string) => setUrlState({ drawer: 'task', id: taskId });

  const closeTaskDetail = () => {
    setDetailOpen(false);
    setDetail(null);
    setUrlState({ drawer: undefined, id: undefined }, { replace: true });
  };

  const confirmRetry = (ids: string[], batch: boolean) => {
    const sequence = generation.current;
    confirmFailureTaskRetry(ids.length, async () => {
      if (sequence !== generation.current || locked.current) return;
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
        title: tr("目标库存"),
        dataIndex: 'targetStock',
        width: 92,
        search: false,
      },
      {
        title: tr("状态"),
        dataIndex: 'status',
        width: 96,
        valueType: 'select',
        valueEnum: COLLECT_TASK_STATUS,
        render: (_, r) => tagFromStatus(r.status),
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
        title: tr("错误"),
        dataIndex: 'errorMessage',
        width: 240,
        ellipsis: false,
        search: false,
        render: (_, r) => inventorySyncError(r.errorMessage),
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
        search={{ labelWidth: 'auto', defaultCollapsed: false }}
        onReset={() => {
          setTablePage(1);
          setTablePageSize(20);
          closeTaskDetail();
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
          onChange: (keys) => setFailedSelectedIds(keys.map(String)),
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
          const bid =
            typeof params.batchId === 'string' && params.batchId.trim()
              ? params.batchId.trim()
              : batchIdFromUrl;
          const qp = {
            page: params.current ?? tablePage,
            pageSize: params.pageSize ?? tablePageSize,
            batchId: bid,
            shopId: (params.shopId as string | undefined)?.trim(),
            productId: (params.productId as string | undefined)?.trim(),
            productSkuId:
              (params.productSkuId as string | undefined)?.trim() || skuIdFromUrl,
            platform: (params.platform as string | undefined)?.trim(),
            status:
              (params.status as string | undefined)?.trim() || statusFromUrl,
            start: typeof params.start === 'string' ? params.start : undefined,
            end: typeof params.end === 'string' ? params.end : undefined,
          };
          setUrlState(
            {
              page: Number(qp.page) > 1 ? qp.page : undefined,
              pageSize: Number(qp.pageSize) !== 20 ? qp.pageSize : undefined,
              batchId: qp.batchId,
              shopId: qp.shopId,
              productSkuId: qp.productSkuId,
              platform: qp.platform,
              status: qp.status,
              syncStatus: qp.status,
              source: urlState.source,
              drawer: urlState.drawer,
              id: urlState.id,
            },
            { replace: true },
          );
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
        title={detail ? `${tr("库存同步")} ${detail.id}` : tr("详情")}
        open={detailOpen}
        destroyOnHidden
        onClose={closeTaskDetail}
      >
        {detail && (
          <Space direction="vertical" style={{ width: '100%', overflowWrap: 'anywhere' }} size="middle">
            <div>
              <Typography.Text strong>{tr("状态：")}</Typography.Text> {tagFromStatus(detail.status)}
            </div>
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
            {detail.errorMessage ? (
              <Typography.Paragraph>
                <Typography.Text strong>{tr("失败原因：")}</Typography.Text> {inventorySyncError(detail.errorMessage)}
              </Typography.Paragraph>
            ) : null}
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
