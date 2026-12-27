import { useEffect, useState } from 'react';
import {
  Alert,
  Button,
  DatePicker,
  Empty,
  Form,
  Input,
  Progress,
  Select,
  Space,
  Spin,
  Table,
  Tag,
  Typography,
} from 'antd';
import type { Dayjs } from 'dayjs';
import { tr } from '@/i18n';
import { getEvents, getStats, type McpOverview, type McpStats, type McpEvent } from '@/services/mcp';
import { captureTenantContext, isTenantContextCurrent } from '@/utils/tenantContext';
import { formatDateTime } from '@/utils/formatTime';
import { cents, statusName, toolName } from './labels';

export function useRead<T>(read: () => Promise<T>, key: string) {
  const [value, setValue] = useState<T>();
  const [error, setError] = useState(false);
  const [loading, setLoading] = useState(true);
  useEffect(() => {
    const context = captureTenantContext();
    let live = true;
    const valid = () => live && isTenantContextCurrent(context);
    setLoading(true);
    setError(false);
    setValue(undefined);
    read()
      .then((v) => {
        if (valid()) setValue(v);
      })
      .catch(() => {
        if (valid()) setError(true);
      })
      .finally(() => {
        if (valid()) setLoading(false);
      });
    return () => {
      live = false;
    };
  }, [key]);
  return { value, error, loading };
}
export function Overview({ data, refresh }: { data: McpOverview; refresh: number }) {
  const { value, error } = useRead(getStats, String(refresh));
  if (error) return <Alert type="error" message={tr('加载失败')} showIcon />;
  if (!value) return <Spin />;
  const { today, trend, limited, reserved } = value;
  const finished = today.success + today.failed;
  const clients = data.clients.filter((c) => c.state === 'active');
  const expires = clients.filter((c) => Date.parse(c.expiresAt) - Date.now() < 7 * 86400000);
  const metrics = [
    [tr('有效授权'), clients.length],
    [tr('今日调用'), today.calls],
    [tr('活跃客户端'), today.active],
    [tr('成功率'), finished ? `${((today.success / finished) * 100).toFixed(1)}%` : '—'],
    [tr('平均耗时'), today.average == null ? '—' : `${today.average.toFixed(0)} ms`],
    ['P95', today.p95 == null ? '—' : `${today.p95} ms`],
    [tr('待确认'), data.reviews.filter((r) => r.status === 'pending').length],
    [tr('已限流'), limited],
  ];
  const max = Math.max(...trend.map((t) => t.count), 1);
  const ranking = (label: string, items: McpStats['action']) => (
    <div className="tm-mcp__block">
      <Typography.Text strong>{label}</Typography.Text>
      {items.length ? (
        items.map((row) => (
          <div className="tm-mcp__summary" key={row.key}>
            <span>{toolName(row.key)}</span>
            <strong>{row.count}</strong>
          </div>
        ))
      ) : (
        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} />
      )}
    </div>
  );
  return (
    <div className="tm-mcp__stack">
      <Typography.Text type="secondary">UTC · {value.asOf.slice(0, 10)}</Typography.Text>
      <div className="tm-mcp__metrics">
        {metrics.map(([name, val]) => (
          <div key={name}>
            <Typography.Text type="secondary">{name}</Typography.Text>
            <strong>{val}</strong>
          </div>
        ))}
      </div>
      {expires.length > 0 && (
        <Alert
          type="warning"
          showIcon
          message={`${tr('七天内到期')}：${expires.map((c) => c.name).join('、')}`}
        />
      )}
      {(today.stuck > 0 || limited > 0 || (finished >= 5 && today.failed / finished >= 0.2)) && (
        <Alert
          type="warning"
          showIcon
          message={`${tr('调用异常，请核对日志')} · ${tr('未完成')} ${today.stuck} · ${tr('失败')} ${today.failed} · ${tr('已限流')} ${limited}`}
        />
      )}
      <div className="tm-mcp__columns">
        <div className="tm-mcp__block">
          <Typography.Text strong>{tr('近七天调用')}</Typography.Text>
          {trend.map((row) => (
            <div className="tm-mcp__bar" key={row.key}>
              <span>{row.key.slice(5)}</span>
              <Progress
                percent={(row.count / max) * 100}
                success={{ percent: ((row.count - row.failures) / max) * 100 }}
                strokeColor="var(--ant-color-error)"
                showInfo={false}
              />
              <span>{row.count}</span>
            </div>
          ))}
        </div>
        {ranking(tr('高频工具'), value.action)}
        {ranking(tr('失败原因'), value.error_code)}
      </div>
      {data.canManage && (
        <Space wrap>
          <Tag>
            {tr('每日调用上限')}：{today.calls} / {data.policy.dailyLimit}
          </Tag>
          <Tag>
            {tr('每日分析上限')}：{today.heavy} / {data.policy.heavyLimit}
          </Tag>
          <Tag>
            {tr('今日 AI 预留')}：¥{cents(reserved)} / ¥{cents(data.policy.aiBudget)}
          </Tag>
        </Space>
      )}
    </div>
  );
}

type Filters = {
  clientId?: string;
  action?: string;
  status?: string;
  traceId?: string;
  reviewId?: string;
  range?: [Dayjs, Dayjs];
};
export function Events({ data, action, refresh }: { data: McpOverview; action?: string; refresh: number }) {
  const [form] = Form.useForm<Filters>();
  const [page, setPage] = useState(1);
  const [filters, setFilters] = useState<Filters>({ action });
  const query = new URLSearchParams({ page: String(page), pageSize: '20' });
  for (const [k, v] of Object.entries(filters)) if (typeof v === 'string' && v.trim()) query.set(k, v.trim());
  if (filters.range) {
    query.set('start', filters.range[0].format('YYYY-MM-DD'));
    query.set('end', filters.range[1].format('YYYY-MM-DD'));
  }
  const { value, loading, error } = useRead(() => getEvents(query.toString()), `${refresh}:${query}`);
  const names = new Map(data.clients.map((c) => [c.id, c.name]));
  return (
    <div className="tm-mcp__stack">
      <Form
        layout="vertical"
        form={form}
        initialValues={{ action }}
        onFinish={(v) => {
          setPage(1);
          setFilters(v);
        }}
      >
        <div className="tm-mcp__filters">
          <Form.Item name="range" label={`${tr('时间')} (UTC)`}>
            <DatePicker.RangePicker />
          </Form.Item>
          <Form.Item name="clientId" label={tr('客户端名称')}>
            <Select
              allowClear
              showSearch
              optionFilterProp="label"
              options={data.clients.map((c) => ({ label: c.name, value: c.id }))}
            />
          </Form.Item>
          <Form.Item name="action" label={tr('工具')}>
            <Select
              allowClear
              showSearch
              optionFilterProp="label"
              options={data.tools.map((t) => ({ label: toolName(t.name), value: t.name }))}
            />
          </Form.Item>
          <Form.Item name="status" label={tr('状态')}>
            <Select
              allowClear
              options={[
                'success',
                'failed',
                'limited',
                'started',
                'submitted',
                'rejected',
                'expired',
                'unconfirmed',
                'draft_created',
                'completed',
                'job_failed',
              ].map((s) => ({ label: statusName(s), value: s }))}
            />
          </Form.Item>
          <Form.Item name="traceId" label={tr('追踪 ID')}>
            <Input allowClear />
          </Form.Item>
          <Form.Item name="reviewId" label={tr('申请 ID')}>
            <Input allowClear />
          </Form.Item>
          <Form.Item>
            <Space>
              <Button type="primary" htmlType="submit">
                {tr('查询')}
              </Button>
              <Button
                onClick={() => {
                  form.resetFields();
                  form.setFieldValue('action', undefined);
                  setFilters({});
                  setPage(1);
                }}
              >
                {tr('重置')}
              </Button>
            </Space>
          </Form.Item>
        </div>
      </Form>
      {error && <Alert showIcon type="error" message={tr('加载失败')} />}
      <Table<McpEvent>
        rowKey="id"
        loading={loading}
        dataSource={value?.list || []}
        scroll={{ x: 920 }}
        pagination={{
          current: page,
          total: value?.total ?? 0,
          pageSize: 20,
          showSizeChanger: false,
          onChange: setPage,
        }}
        expandable={{
          expandedRowRender: (row) => (
            <div className="tm-mcp__stack">
              {[
                [tr('操作人'), row.owner],
                [tr('失败原因'), row.errorCode],
                [tr('追踪 ID'), row.traceId],
                [tr('申请 ID'), row.reviewId],
                [tr('参数字段'), row.summary],
              ].map(([label, val]) =>
                val ? (
                  <div key={label}>
                    {label}：<Typography.Text copyable>{val}</Typography.Text>
                  </div>
                ) : null,
              )}
            </div>
          ),
        }}
        columns={[
          { title: tr('时间'), render: (_, r) => formatDateTime(r.createdAt) },
          {
            title: tr('客户端名称'),
            render: (_, r) => (r.action === 'policy.update' ? '—' : names.get(r.clientId) || r.clientId),
          },
          { title: tr('操作'), render: (_, r) => toolName(r.action) },
          {
            title: tr('状态'),
            render: (_, r) => (
              <Tag color={r.status === 'failed' ? 'error' : undefined}>{statusName(r.status)}</Tag>
            ),
          },
          {
            title: tr('耗时'),
            render: (_, r) => (r.kind === 'call' && r.status !== 'started' ? `${r.durationMs} ms` : '—'),
          },
          { title: tr('失败原因'), render: (_, r) => (r.errorCode ? toolName(r.errorCode) : '—') },
        ]}
      />
    </div>
  );
}
