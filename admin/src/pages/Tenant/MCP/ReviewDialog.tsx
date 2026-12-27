import { Alert, Button, Collapse, Descriptions, Modal, Spin, Table, Typography } from 'antd';
import { tr } from '@/i18n';
import { previewReview, type McpReview, type McpPreview } from '@/services/mcp';
import { cents, toolName } from './labels';
import { useRead } from './Monitoring';

export function ReviewDialog({
  row,
  busy,
  enabled,
  job,
  close,
  decide,
}: {
  row: McpReview;
  busy: boolean;
  enabled: boolean;
  job: boolean;
  close: () => void;
  decide: (choice: 'approve' | 'reject', policyVersion?: number) => void;
}) {
  const { value: v, error } = useRead(() => previewReview(row.id), row.id);
  const expired = Date.now() - Date.parse(row.createdAt) >= 86400000;
  const blocked =
    expired ||
    !v ||
    v.stale ||
    v.reserveCents === 0 ||
    !row.payload ||
    (job && row.tool !== 'create_collection_task' && v.policyVersion == null);
  const content = (label: string, text?: string) =>
    text !== undefined ? (
      <Descriptions.Item label={label}>
        <span className="tm-mcp__text">{text || '—'}</span>
      </Descriptions.Item>
    ) : null;
  return (
    <Modal
      open
      width={820}
      title={toolName(row.tool)}
      maskClosable={false}
      onCancel={close}
      footer={[
        <Button key="reject" danger disabled={busy} onClick={() => decide('reject')}>
          {tr('拒绝')}
        </Button>,
        <Button
          key="approve"
          type="primary"
          disabled={blocked || !enabled}
          loading={busy}
          onClick={() => decide('approve', v?.policyVersion)}
        >
          {tr('确认执行')}
        </Button>,
      ]}
    >
      <div className="tm-mcp__stack">
        <Alert
          showIcon
          type="warning"
          message={
            expired
              ? tr('已过期')
              : job
                ? tr('任务可能产生费用或访问外部服务。')
                : tr('仅修改本地草稿，不提交或发布。')
          }
        />
        {error ? (
          <Alert type="error" message={tr('无法核对最新数据，请刷新后重试')} />
        ) : !v ? (
          <Spin />
        ) : (
          <>
            {v.stale && <Alert type="error" message={tr('数据已变化，请重新申请')} />}
            <Descriptions column={1} size="small" bordered>
              {content(tr('申请 ID'), row.id)}
              {content(tr('商品'), v.productId)}
              {content(tr('仓库'), v.warehouse)}
              {content(tr('修改前标题'), v.beforeTitle)}
              {content(tr('新标题'), v.title)}
              {content(tr('修改前描述'), v.beforeDescription)}
              {content(tr('新描述'), v.description)}
              {content(tr('币种'), v.currency)}
              {content('1688 ID', v.offerId)}
              {content(tr('图片'), v.imageId)}
              {content(tr('操作'), v.operation)}
              {content(tr('单次 AI 预留（分）'), v.reserveCents?.toString())}
            </Descriptions>
            {v.lines && (
              <Table<NonNullable<McpPreview['lines']>[number]>
                rowKey="lineId"
                dataSource={v.lines}
                pagination={false}
                scroll={{ x: 740 }}
                columns={[
                  {
                    title: tr('规格'),
                    render: (_, line) => (
                      <>
                        {line.productTitle}
                        <br />
                        {line.sku}
                      </>
                    ),
                  },
                  { title: tr('供应商'), dataIndex: 'supplier' },
                  { title: tr('数量'), dataIndex: 'quantity' },
                  { title: tr('起订量'), dataIndex: 'minOrderQty' },
                  { title: tr('单价'), render: (_, l) => `${l.currency || ''} ${cents(l.unitCostMinor)}` },
                  {
                    title: tr('小计'),
                    render: (_, l) =>
                      l.blocked ? (
                        <Typography.Text type="danger">{tr('已阻断')}</Typography.Text>
                      ) : (
                        cents(l.subtotalMinor)
                      ),
                  },
                ]}
              />
            )}
            {Object.entries(v.totals ?? {}).map(([k, v]) => (
              <strong key={k}>
                {tr('合计')}：{k} {cents(v)}
              </strong>
            ))}
          </>
        )}
        <Collapse
          items={[
            {
              key: 'details',
              label: tr('技术详情'),
              children: <pre className="tm-mcp__payload">{JSON.stringify(row.payload, null, 2)}</pre>,
            },
          ]}
        />
      </div>
    </Modal>
  );
}
