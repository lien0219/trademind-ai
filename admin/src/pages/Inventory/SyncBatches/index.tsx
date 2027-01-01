import { type ActionType, type ProColumns } from '@ant-design/pro-components';
import { canAdministerShops, hasShopWriteScope, permissionScopeKey } from '@/utils/shopActionAccess';
import { usePermission } from '@/hooks/usePermission';
import { apiErrorReason } from '@/services/request';
import { inventorySkipSummary, inventoryDiagnostics, inventoryDispatchWarning, inventorySyncError, isUnconfirmed } from '@/utils/inventorySyncResult';
import { tr } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { TmPageContainer, TechnicalDetails, TaskJsonBlock, TmProTable as ProTable } from '@/components/ui';
import { Button, Drawer, Popconfirm, Space, Spin, Table, Tabs, Tag, Typography, message } from 'antd';
import { formatDateTime } from '@/utils/formatTime';
import dayjs from 'dayjs';
import { history, Link } from '@umijs/max';
import { useEffect, useMemo, useRef, useState } from 'react';
import { COLLECT_TASK_STATUS } from '@/constants/status';
import { platformLabel } from '@/constants/userFriendly';
import {
  getInventorySyncBatch,
  queryInventorySyncBatchTasks,
  queryInventorySyncBatches,
  retryInventorySyncBatchFailed,
  type InventorySyncBatchDTO,
  type InventorySyncTaskDTO,
} from '@/services/inventory';

const SOURCE_LABEL: Record<string, () => string> = {
  manual: () => tr('手动'),
  inventory_alert: () => tr('库存预警'),
  product_detail: () => tr('商品详情'),
  failed_retry: () => tr('失败重试'),
  order_deduct: () => tr('订单扣减'),
  system: () => tr('系统'),
};

const BATCH_STATUS_META: Record<string, { color: string; text: () => string }> = {
  pending: { color: 'default', text: () => tr("待执行") },
  running: { color: 'processing', text: () => tr("执行中") },
  success: { color: 'success', text: () => tr("成功") },
  partial_success: { color: 'warning', text: () => tr("部分成功") },
  failed: { color: 'error', text: () => tr("失败") },
  cancelled: { color: 'default', text: () => tr("已取消") },
};

function batchStatusTag(raw: string) {
  const m = BATCH_STATUS_META[raw];
  if (!m) return <Tag>{raw}</Tag>;
  return <Tag color={m.color}>{m.text()}</Tag>;
}

function taskTagFromStatus(raw: string) {
  const c = COLLECT_TASK_STATUS[raw as keyof typeof COLLECT_TASK_STATUS];
  if (!c) return <Tag>{raw}</Tag>;
  return <Tag color={c.color}>{c.text}</Tag>;
}

export default function InventorySyncBatchesPage() {
  const { user } = usePermission();
  return <Workspace key={permissionScopeKey(user)} />;
}

function Workspace() {
  const { user, canWriteInventory, canManageSettings, readonly } = usePermission();
  const listSequence = useRef(0);
  const drawerSequence = useRef(0);
  const retryLock = useRef(false);
  const pageSequence = useRef(0);
  const confirmation = useRef<InventorySyncBatchDTO | null>(null);
  const [retrying, setRetrying] = useState(false);
  useEffect(() => () => {
    ++listSequence.current;
    ++drawerSequence.current;
    confirmation.current = null;
  }, []);
  const language = useLanguage();
  const actionRef = useRef<ActionType>();
  const tasksActionRef = useRef<ActionType>();
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [drawerLoading, setDrawerLoading] = useState(false);
  const [drawerBatch, setDrawerBatch] = useState<InventorySyncBatchDTO | null>(null);

  const canRetry = (batch: InventorySyncBatchDTO) => {
    if (retrying || !canWriteInventory || readonly || !batch.failedCount) return false;
    if (batch.recentTasks?.some((task) => isUnconfirmed(task.errorMessage))) return false;
    if (batch.shopId) return hasShopWriteScope(user, batch.shopId);
    // A multi-store batch may have only a sample. The server checks every task.
    return canAdministerShops(user) || Boolean(user?.storePermissions?.some((g) => hasShopWriteScope(user, g.storeId)) &&
      (batch.recentTasks ?? []).every((task) => hasShopWriteScope(user, task.shopId)));
  };

  const openBatch = async (id: string) => {
    confirmation.current = null;
    const sequence = ++drawerSequence.current;
    setDrawerOpen(true);
    setDrawerLoading(true);
    setDrawerBatch(null);
    try {
      const batch = await getInventorySyncBatch(id, { recentTasks: 15 });
      if (sequence !== drawerSequence.current) return;
      if (batch.id !== id) throw new Error('Batch identity mismatch');
      setDrawerBatch(batch);
    } catch {
      if (sequence !== drawerSequence.current) return;
      message.error(tr('加载失败'));
      setDrawerOpen(false);
    } finally {
      if (sequence === drawerSequence.current) setDrawerLoading(false);
    }
  };

  const retryBatch = async (batch: InventorySyncBatchDTO, inDrawer = false) => {
    if (confirmation.current !== batch || retryLock.current || !canRetry(batch)) return;
    confirmation.current = null;
    const sequence = drawerSequence.current;
    const list = listSequence.current;
    retryLock.current = true;
    setRetrying(true);
    try {
      await retryInventorySyncBatchFailed(batch.id);
      if (list === listSequence.current) message.success(tr("已提交重试"));
    } catch (e: unknown) {
      if (list === listSequence.current) {
        message.warning(inventoryDispatchWarning(apiErrorReason(e)), 8);
      }
    } finally {
      retryLock.current = false;
      setRetrying(false);
      if (list === listSequence.current) actionRef.current?.reload();
      if (inDrawer && sequence === drawerSequence.current) void openBatch(batch.id);
    }
  };

  const columns: ProColumns<InventorySyncBatchDTO>[] = useMemo(
    () => [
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
        title: tr("批次号"),
        dataIndex: 'batchNo',
        width: 148,
        ellipsis: true,
        search: false,
      },
      {
        title: tr("来源"),
        dataIndex: 'source',
        width: 108,
        search: false,
        render: (_, r) => SOURCE_LABEL[r.source]?.() || r.source,
      },
      {
        title: tr("来源筛选"),
        dataIndex: 'source',
        hideInTable: true,
        valueType: 'select',
        valueEnum: Object.fromEntries(Object.entries(SOURCE_LABEL).map(([k, label]) => [k, { text: label() }])),
      },
      {
        title: tr("平台"),
        dataIndex: 'platform',
        width: 96,
        render: (_, r) => platformLabel(r.platform),
      },
      {
        title: tr("店铺 ID"),
        dataIndex: 'shopId',
        hideInTable: true,
      },
      {
        title: tr("商品 ID"),
        dataIndex: 'productId',
        hideInTable: true,
      },
      {
        title: tr("状态"),
        dataIndex: 'status',
        width: 112,
        valueType: 'select',
        valueEnum: Object.fromEntries(
          Object.entries(BATCH_STATUS_META).map(([k, v]) => [k, { text: v.text() }]),
        ),
        render: (_, r) => batchStatusTag(r.status),
      },
      {
        title: tr("总计"),
        dataIndex: 'totalCount',
        width: 72,
        search: false,
      },
      {
        title: tr("成功"),
        dataIndex: 'successCount',
        width: 72,
        search: false,
      },
      {
        title: tr("失败"),
        dataIndex: 'failedCount',
        width: 72,
        search: false,
      },
      {
        title: tr("跳过"),
        dataIndex: 'skippedCount',
        width: 72,
        search: false,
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
        title: tr("操作"),
        valueType: 'option',
        width: 220,
        fixed: 'right',
        render: (_, r) => (
          <Space wrap size="small">
            <a
              onClick={() => void openBatch(r.id)}
            >
              {tr("详情")}
            </a>
            <a
              onClick={() => {
                history.push(`/inventory/sync-tasks?batchId=${encodeURIComponent(r.id)}`);
              }}
            >
              {tr("任务列表")}
            </a>
            <Popconfirm
              title={tr("对该批次内失败任务发起重试？")}
              disabled={!canRetry(r)}
              onOpenChange={(open) => { if (open) confirmation.current = r; }}
              onConfirm={() => retryBatch(r)}
            >
              <Button type="link" size="small" style={{ padding: 0 }} disabled={!canRetry(r)}>
                {tr("重试失败")}
              </Button>
            </Popconfirm>
          </Space>
        ),
      },
    ],
    [language, retrying, user, canWriteInventory, readonly],
  );

  const taskColumns: ProColumns<InventorySyncTaskDTO>[] = useMemo(
    () => [
      {
        title: tr("创建时间"),
        dataIndex: 'createdAt',
        width: 156,
        search: false,
        render: (_, r) => formatDateTime(r.createdAt),
      },
      { title: tr("平台"), dataIndex: 'platform', width: 88, render: (_, r) => platformLabel(r.platform) },
      { title: tr("店铺"), dataIndex: 'shopName', width: 120, ellipsis: true, render: (_, r) => r.shopName || '—' },
      { title: tr("规格编号"), dataIndex: 'skuCode', width: 112, ellipsis: true, render: (_, r) => r.skuCode || '—' },
      {
        title: tr("状态"),
        dataIndex: 'status',
        width: 96,
        search: false,
        render: (_, r) => taskTagFromStatus(r.status),
      },
      {
        title: tr("错误"),
        dataIndex: 'errorMessage',
        ellipsis: true,
        search: false,
        render: (_, r) => inventorySyncError(r.errorMessage),
      },
    ],
    [language],
  );

  return (
    <TmPageContainer title={tr("库存同步批次")}>
      <ProTable<InventorySyncBatchDTO>
        rowKey="id"
        actionRef={actionRef}
        columns={columns}
        scroll={{ x: 1280 }}
        search={{ labelWidth: 'auto', defaultCollapsed: false }}
        pagination={{ pageSize: 20, showSizeChanger: true }}
        headerTitle={canManageSettings ? <Link to="/settings/inventory">{tr("每批任务上限")}</Link> : undefined}
        request={async (params) => {
          confirmation.current = null;
          const sequence = ++listSequence.current;
          try {
            const res = await queryInventorySyncBatches({
              page: params.current,
              pageSize: params.pageSize,
              source: params.source as string | undefined,
              status: params.status as string | undefined,
              platform: params.platform as string | undefined,
              shopId: params.shopId as string | undefined,
              productId: params.productId as string | undefined,
              start: typeof params.start === 'string' ? params.start : undefined,
              end: typeof params.end === 'string' ? params.end : undefined,
            });
            if (sequence !== listSequence.current) return { data: [], total: 0, success: false };
            return { data: res.items ?? [], total: res.pagination.total, success: true };
          } catch {
            if (sequence === listSequence.current) message.error(tr('加载失败'));
            return { data: [], total: 0, success: false };
          }
        }}
      />

      <Drawer
        width="min(720px, 100vw)"
        title={drawerBatch ? `${tr("批次")} ${drawerBatch.batchNo}` : tr("批次详情")}
        open={drawerOpen}
        destroyOnHidden
        onClose={() => {
          ++drawerSequence.current;
          confirmation.current = null;
          setDrawerOpen(false);
          setDrawerBatch(null);
        }}
      >
        <Spin spinning={drawerLoading}>
          {drawerBatch ? (
            <Tabs
              items={[
                {
                  key: 'summary',
                  label: tr("概要"),
                  children: (
                    <Space direction="vertical" style={{ width: '100%' }} size="middle">
                      <Space wrap>
                        {batchStatusTag(drawerBatch.status)}
                        <Tag>{SOURCE_LABEL[drawerBatch.source]?.() || drawerBatch.source}</Tag>
                        {drawerBatch.platform ? <Tag>{platformLabel(drawerBatch.platform)}</Tag> : null}
                      </Space>
                      <Typography.Paragraph style={{ marginBottom: 0 }}>
                        <Typography.Text strong>{tr("计数：")}</Typography.Text>{' '}
                        {tr("总计")} {drawerBatch.totalCount} · {tr("待处理")} {drawerBatch.pendingCount} · {tr("运行中")} {drawerBatch.runningCount} · {tr("成功")} {drawerBatch.successCount} · {tr("失败")} {drawerBatch.failedCount} · {tr("跳过")} {drawerBatch.skippedCount}
                      </Typography.Paragraph>
                      {drawerBatch.skippedCount > 0 ? (
                        <Typography.Paragraph>
                          <Typography.Text strong>{tr("跳过摘要：")}</Typography.Text> {inventorySkipSummary(drawerBatch.skippedReason)}
                        </Typography.Paragraph>
                      ) : null}
                      <TechnicalDetails>
                        <TaskJsonBlock title={tr("批次输入")} value={inventoryDiagnostics(drawerBatch.input)} />
                        <TaskJsonBlock title={tr("批次输出")} value={inventoryDiagnostics(drawerBatch.output)} last />
                      </TechnicalDetails>
                      <Typography.Paragraph style={{ marginBottom: 0 }}>
                        <Typography.Text strong>{tr("最近任务（最多 15 条）")}</Typography.Text>
                      </Typography.Paragraph>
                      <Table<InventorySyncTaskDTO>
                        size="small"
                        pagination={false}
                        rowKey="id"
                        dataSource={drawerBatch.recentTasks ?? []}
                        columns={[
                          {
                            title: tr("状态"),
                            dataIndex: 'status',
                            width: 96,
                            render: (v: string) => taskTagFromStatus(v),
                          },
                          {
                            title: tr("平台"),
                            dataIndex: 'platform',
                            width: 88,
                            render: (_: unknown, row: InventorySyncTaskDTO) => platformLabel(row.platform),
                          },
                          {
                            title: tr("规格编号"),
                            dataIndex: 'skuCode',
                            ellipsis: true,
                            render: (_: unknown, row: InventorySyncTaskDTO) => row.skuCode || row.productSkuId || '—',
                          },
                          {
                            title: tr("错误"),
                            dataIndex: 'errorMessage',
                            ellipsis: true,
                            render: (t: string | undefined) => inventorySyncError(t),
                          },
                        ]}
                      />
                      <Space wrap className="tm-action-space">
                        <Button
                          type="primary"
                          onClick={() =>
                            history.push(`/inventory/sync-tasks?batchId=${encodeURIComponent(drawerBatch.id)}`)
                          }
                        >
                          {tr("打开任务列表（按批次筛选）")}
                        </Button>
                        <Popconfirm
                          title={tr("对该批次内失败任务发起重试？")}
                          disabled={!canRetry(drawerBatch)}
                          onOpenChange={(open) => { if (open) confirmation.current = drawerBatch; }}
                          onConfirm={() => retryBatch(drawerBatch, true)}
                        >
                          <Button disabled={!canRetry(drawerBatch)}>{tr("重试失败项")}</Button>
                        </Popconfirm>
                      </Space>
                    </Space>
                  ),
                },
                {
                  key: 'tasks',
                  label: tr("任务分页"),
                  children: (
                    <ProTable<InventorySyncTaskDTO>
                      rowKey="id"
                      actionRef={tasksActionRef}
                      search={false}
                      options={false}
                      pagination={{ pageSize: 15, showSizeChanger: true }}
                      columns={taskColumns}
                      request={async (p) => {
                        const sequence = drawerSequence.current;
                        const page = ++pageSequence.current;
                        const current = () => sequence === drawerSequence.current && page === pageSequence.current;
                        try {
                          const res = await queryInventorySyncBatchTasks(drawerBatch.id, {
                            page: p.current,
                            pageSize: p.pageSize,
                          });
                          if (current()) return { data: res.list, total: res.pagination.total, success: true };
                        } catch {
                          if (current()) message.error(tr('加载失败'));
                        }
                        return { data: [], total: 0, success: false };
                      }}
                    />
                  ),
                },
              ]}
            />
          ) : null}
        </Spin>
      </Drawer>
    </TmPageContainer>
  );
}
