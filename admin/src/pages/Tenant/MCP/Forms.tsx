import { useState } from 'react';
import {
  Alert,
  Button,
  Collapse,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Typography,
} from 'antd';
import { tr } from '@/i18n';
import type { McpClient, McpGrant, McpOverview, McpPolicy, McpTool } from '@/services/mcp';
import { checkTools, moduleName, riskName, toolName, toolOptions } from './labels';

const toolRules = (required: boolean, tools: McpTool[]) => [
  { type: 'array' as const, required, min: required ? 1 : 0, message: tr('请选择工具') },
  { validator: (_: unknown, selected: string[]) => checkTools(selected, tools) },
];
type Props = { data: McpOverview; busy: boolean; cancel: () => void };
export function ClientDialog({
  data,
  busy,
  cancel,
  submit,
  client,
}: Props & { submit: (grant: McpGrant) => void; client?: McpClient }) {
  const [form] = Form.useForm<McpGrant>();
  const tools = data.tools.filter(
    (item) =>
      data.policy.tools.includes(item.name) &&
      (item.mode !== 'job' || item.name === 'create_collection_task' || data.policy.aiReserve > 0),
  );
  const defaults = client
    ? {
        name: client.name,
        note: client.note,
        rpm: client.rpm,
        dailyLimit: client.dailyLimit,
        tools: client.tools,
        days: Math.max(1, Math.min(90, Math.ceil((Date.parse(client.expiresAt) - Date.now()) / 86400000))),
      }
    : { days: 30, tools: [] };
  const templates = ['products', 'orders', 'inventory', 'purchase', 'finance', 'all']
    .map((key) => ({
      label: key === 'all' ? tr('全部只读') : moduleName(key),
      value: key,
      names: tools
        .filter(
          (t) =>
            t.mode === 'read' &&
            (key === 'all' || t.module === key) &&
            (t.steps ?? []).every(
              (k) => key === 'all' || tools.some((item) => item.name === k && item.module === key),
            ),
        )
        .map((t) => t.name),
    }))
    .filter((t) => t.names.length > 0);
  return (
    <Modal
      open
      width={640}
      title={client ? tr('编辑授权') : tr('新增授权')}
      onCancel={cancel}
      onOk={form.submit}
      confirmLoading={busy}
      maskClosable={false}
      okText={tr('确认授权')}
      cancelText={tr('取消')}
    >
      <Form
        layout="vertical"
        form={form}
        onFinish={(values) => submit({ ...values, redirect: client ? client.redirect : values.redirect })}
        initialValues={defaults}
      >
        <div className="tm-mcp__fields">
          <Form.Item name="name" label={tr('客户端名称')} rules={[{ required: true, whitespace: true }]}>
            <Input maxLength={80} autoComplete="off" />
          </Form.Item>
          <Form.Item name="days" label={tr('有效期（天）')} rules={[{ required: true }]}>
            <InputNumber min={1} max={90} precision={0} />
          </Form.Item>
          <Form.Item name="rpm" label={tr('每分钟请求上限')}>
            <InputNumber min={0} max={data.policy.rpm} precision={0} placeholder={tr('跟随企业')} />
          </Form.Item>
          <Form.Item name="dailyLimit" label={tr('每日调用上限')}>
            <InputNumber min={0} max={data.policy.dailyLimit} precision={0} placeholder={tr('跟随企业')} />
          </Form.Item>
        </div>
        <Form.Item name="note" label={tr('备注')}>
          <Input maxLength={200} />
        </Form.Item>
        {data.oauth && !client && (
          <Form.Item name="redirect" label={tr('OAuth 回调地址（留空使用独立令牌）')}>
            <Input placeholder="https://example.com/callback" maxLength={512} />
          </Form.Item>
        )}
        <Form.Item label={tr('只读模板')}>
          <Select
            allowClear
            options={templates}
            onChange={(key) =>
              form.setFieldValue('tools', templates.find((t) => t.value === key)?.names ?? [])
            }
          />
        </Form.Item>
        <Form.Item name="tools" label={tr('授权工具')} rules={toolRules(true, tools)}>
          <Select
            mode="multiple"
            maxTagCount={6}
            options={toolOptions(tools)}
            optionFilterProp="label"
            allowClear
          />
        </Form.Item>
        <Alert
          type="warning"
          showIcon
          message={
            client
              ? tr('保存后重算有效期，旧凭据和待确认申请失效。')
              : tr('所选工具可向外部 AI 返回企业数据，仅授权可信客户端。')
          }
        />
      </Form>
    </Modal>
  );
}

type PolicyProps = Pick<Props, 'data' | 'busy'> & { submit: (policy: McpPolicy) => void };
export function PolicyForm({ data, busy, submit }: PolicyProps) {
  const [form] = Form.useForm<McpPolicy>();
  const enabled = Form.useWatch('enabled', form) ?? data.policy.enabled;
  const limits: [keyof McpPolicy, string, number, number][] = [
    ['rpm', tr('每个客户端每分钟请求上限'), 1, 600],
    ['dailyLimit', tr('每日调用上限'), 1, 1000000],
    ['concurrency', tr('单客户端并发上限'), 1, 32],
    ['heavyLimit', tr('每日分析上限'), 1, 50000],
    ['batchLimit', tr('单批商品上限'), 1, 8],
    ['retentionDays', tr('日志可查天数'), 1, 3650],
    ['aiBudget', tr('每日预留预算（分）'), 0, 100000000],
    ['aiReserve', tr('单次 AI 预留（分）'), 0, 100000000],
  ];
  return (
    <Form
      layout="vertical"
      initialValues={data.policy}
      form={form}
      onFinish={(values) => submit({ ...data.policy, ...values })}
    >
      <Form.Item name="enabled" valuePropName="checked" label={tr('启用 MCP')}>
        <Switch />
      </Form.Item>
      <Form.Item name="tools" label={tr('开放工具')} rules={toolRules(enabled, data.tools)}>
        <Select
          mode="multiple"
          maxTagCount={8}
          options={toolOptions(data.tools)}
          optionFilterProp="label"
          allowClear
        />
      </Form.Item>
      <div className="tm-mcp__fields">
        {limits.map(([key, label, min, max]) => (
          <Form.Item
            key={key}
            name={key}
            label={label}
            dependencies={key === 'aiReserve' ? ['aiBudget'] : []}
            rules={[
              { required: true },
              {
                validator: async (_, value: number) => {
                  const budget = form.getFieldValue('aiBudget');
                  if (key === 'aiReserve' && (value > budget || (budget > 0 && !value)))
                    throw new Error(tr('单次预留必须在预算内'));
                },
              },
            ]}
          >
            <InputNumber min={min} max={max} precision={0} />
          </Form.Item>
        ))}
      </div>
      <Alert
        type="info"
        showIcon
        message={tr('预算为人民币预留额，不是实际账单。设为零时禁止提交 AI 任务。')}
      />
      <Button className="tm-mcp__save" type="primary" htmlType="submit" loading={busy}>
        {tr('保存配置')}
      </Button>
    </Form>
  );
}

export function ToolsPanel({ data, busy, submit, logs }: PolicyProps & { logs: (name: string) => void }) {
  const [names, setNames] = useState(data.policy.tools);
  const [q, setQ] = useState('');
  const [group, setGroup] = useState<string>();
  const [risk, setRisk] = useState<string>();
  const [detail, setDetail] = useState<McpTool>();
  const choices = (keys: string[], label: (k: string) => string) =>
    [...new Set(keys)].map((value) => ({ value, label: label(value) }));
  const rows = data.tools.filter(
    (t) =>
      (!group || t.module === group) &&
      (!risk || t.risk === risk) &&
      `${toolName(t.name)} ${t.name}`.toLowerCase().includes(q.trim().toLowerCase()),
  );
  const clients = data.clients.filter(
    (c) => detail && c.tools.includes(detail.name) && !c.revokedAt && Date.parse(c.expiresAt) > Date.now(),
  );
  return (
    <div className="tm-mcp__stack">
      <Space wrap>
        <Input.Search allowClear placeholder={tr('搜索工具')} onChange={(e) => setQ(e.target.value)} />
        <Select
          allowClear
          placeholder={tr('业务模块')}
          style={{ minWidth: 145 }}
          options={choices(
            data.tools.map((t) => t.module || 'products'),
            moduleName,
          )}
          onChange={setGroup}
        />
        <Select
          allowClear
          placeholder={tr('风险等级')}
          style={{ minWidth: 145 }}
          options={choices(
            data.tools.map((t) => t.risk || t.mode),
            riskName,
          )}
          onChange={setRisk}
        />
        {data.canManage && (
          <>
            <Button
              onClick={() =>
                setNames([
                  ...new Set([...names, ...rows.filter((t) => t.risk === 'read').map((t) => t.name)]),
                ])
              }
            >
              {tr('选中普通只读')}
            </Button>
            <Button
              type="primary"
              loading={busy}
              onClick={async () => {
                try {
                  await checkTools(names, data.tools);
                } catch (err) {
                  Modal.warning({ title: (err as Error).message });
                  return;
                }
                if (data.policy.enabled && !names.length) {
                  Modal.warning({ title: tr('请选择工具') });
                  return;
                }
                submit({ ...data.policy, tools: names });
              }}
            >
              {tr('保存配置')} ({names.length})
            </Button>
          </>
        )}
      </Space>
      <Table<McpTool>
        rowKey="name"
        dataSource={rows}
        scroll={{ x: 760 }}
        pagination={{ pageSize: 12, showSizeChanger: false }}
        columns={[
          {
            title: tr('工具'),
            render: (_, t) => (
              <>
                <Button type="link" onClick={() => setDetail(t)}>
                  {toolName(t.name)}
                </Button>
                <br />
                <Typography.Text type="secondary" code>
                  {t.name}
                </Typography.Text>
              </>
            ),
          },
          { title: tr('业务模块'), render: (_, t) => moduleName(t.module || '') },
          {
            title: tr('风险等级'),
            render: (_, t) => (
              <Tag color={t.mode === 'job' ? 'orange' : t.risk === 'read' ? 'green' : 'blue'}>
                {riskName(t.risk || t.mode)}
              </Tag>
            ),
          },
          {
            title: tr('开放工具'),
            render: (_, t) => (
              <Switch
                aria-label={toolName(t.name)}
                checked={names.includes(t.name)}
                disabled={!data.canManage || busy}
                onChange={(on) => setNames(on ? [...names, t.name] : names.filter((n) => n !== t.name))}
              />
            ),
          },
          {
            title: tr('操作'),
            render: (_, t) => (
              <Button type="link" onClick={() => logs(t.name)}>
                {tr('调用日志')}
              </Button>
            ),
          },
        ]}
      />
      {detail && (
        <Modal
          open
          title={toolName(detail.name)}
          onCancel={() => setDetail(undefined)}
          footer={null}
          width={720}
        >
          <Typography.Paragraph code copyable>
            {detail.name}
          </Typography.Paragraph>
          <p>
            {tr('依赖工具')}：{detail.steps?.map(toolName).join(' / ') || '—'}
          </p>
          <p>
            {tr('客户端授权')}：{clients.map((c) => c.name).join(' / ') || '—'}
          </p>
          <p>
            {tr('权限')}：{detail.permissions?.join(' / ') || '—'}{' '}
            {detail.adminOnly && <Tag>{tr('仅管理员')}</Tag>}
          </p>
          <Collapse
            items={[
              [tr('参数示例'), detail.example],
              [tr('返回示例'), detail.outputExample],
              ['Input Schema', detail.inputSchema],
              ['Output Schema', detail.outputSchema],
            ].map(([label, body]) => ({
              key: String(label),
              label: tr(String(label)),
              children: <pre className="tm-mcp__payload">{JSON.stringify(body, null, 2)}</pre>,
            }))}
          />
        </Modal>
      )}
    </div>
  );
}
