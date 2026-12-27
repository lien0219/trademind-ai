import { useEffect, useRef, useState } from 'react';
import { useLocation } from '@umijs/max';
import { Alert, Button, Modal, Space, Spin, Table, Tabs, Tag, Typography, message } from 'antd';
import { PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import { SectionCard, TmPageContainer } from '@/components/ui';
import { tr } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { captureTenantContext, isTenantContextCurrent, subscribeTenantSwitch } from '@/utils/tenantContext';
import { confirmSensitiveAction } from '@/utils/sensitiveConfirm';
import { formatDateTime } from '@/utils/formatTime';
import {
  changeClient,
  reconcileReview,
  decideReview,
  getMcp,
  grantConsent,
  issueClient,
  revokeClient,
  savePolicy,
  type McpClient,
  type McpPolicy,
  type McpOverview,
  type McpReview,
} from '@/services/mcp';
import { Overview, Events } from './Monitoring';
import { Clients } from './Clients';
import { Guide } from './Guide';
import { ReviewDialog } from './ReviewDialog';
import { ClientDialog, PolicyForm, ToolsPanel } from './Forms';
import { statusName, toolName } from './labels';
import './index.less';

const tableProps = {
  rowKey: 'id',
  scroll: { x: 800 },
  pagination: { pageSize: 10, showSizeChanger: false, hideOnSinglePage: true },
};
const clientActive = (row: McpClient) => !row.revokedAt && Date.parse(row.expiresAt) > Date.now();

export default function McpPage() {
  useLanguage();
  const location = useLocation();
  const [data, setData] = useState<McpOverview>();
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [editing, setEditing] = useState<McpClient>();
  const [tab, setTab] = useState('clients');
  const [filter, setFilter] = useState<string>();
  const [revision, setRevision] = useState(0);
  const dialogOpen = useRef(false);
  const [issuing, setIssuing] = useState(false);
  const [credential, setCredential] = useState<{ id: string; token: string }>();
  const [review, setReview] = useState<McpReview>();
  const context = useRef(captureTenantContext());
  const sequence = useRef(0);
  const lock = useRef(false);
  const mounted = useRef(true);
  const current = () => mounted.current && isTenantContextCurrent(context.current);
  const load = async () => {
    const seq = ++sequence.current;
    setLoading(true);
    setFailed(false);
    try {
      const result = await getMcp();
      if (seq === sequence.current && current()) {
        setData(result);
        setRevision(seq);
      }
    } catch {
      if (seq === sequence.current && current()) {
        setFailed(true);
        setData(undefined);
      }
    } finally {
      if (seq === sequence.current && current()) setLoading(false);
    }
  };
  useEffect(() => {
    mounted.current = true;
    void load();
    const stop = subscribeTenantSwitch((switching) => {
      if (switching) {
        ++sequence.current;
        setData(undefined);
        setCredential(undefined);
        setReview(undefined);
        setIssuing(false);
        setEditing(undefined);
      }
    });
    return () => {
      mounted.current = false;
      ++sequence.current;
      stop();
    };
  }, []);
  const mutate = async <T,>(request: () => Promise<T>, done?: (result: T) => void) => {
    if (lock.current || !current()) return;
    lock.current = true;
    setBusy(true);
    try {
      const result = await request();
      if (!current()) return;
      done?.(result);
      if (!done) message.success(tr('操作成功'));
      await load();
    } catch {
      if (current()) message.error(tr('操作未确认，请刷新后核实'));
    } finally {
      lock.current = false;
      if (current()) setBusy(false);
    }
  };
  const confirm = (title: string, content: string, action: () => Promise<void>) => {
    if (dialogOpen.current || lock.current || !current()) return;
    dialogOpen.current = true;
    confirmSensitiveAction({
      title,
      content,
      reversible: false,
      onOk: async () => {
        try {
          await action();
        } finally {
          dialogOpen.current = false;
        }
      },
      onCancel: () => {
        dialogOpen.current = false;
      },
    });
  };
  const refresh = (
    <Button
      key="refresh"
      icon={<ReloadOutlined />}
      onClick={() => void load()}
      loading={loading}
      disabled={busy}
    >
      {tr('刷新')}
    </Button>
  );
  const closeSecret = () => setCredential(undefined);
  const secretModal = credential && (
    <Modal
      open
      title={credential.token ? tr('独立令牌仅显示一次，请立即保存') : tr('授权 ID')}
      maskClosable={false}
      onCancel={closeSecret}
      footer={
        <Button type="primary" onClick={closeSecret}>
          {tr('关闭')}
        </Button>
      }
    >
      <Typography.Paragraph style={{ overflowWrap: 'anywhere' }} copyable>
        {credential.token || credential.id}
      </Typography.Paragraph>
    </Modal>
  );
  if (!data)
    return (
      <TmPageContainer title={tr('MCP 服务')} extra={[refresh]}>
        {secretModal}
        {failed ? <Alert type="error" showIcon message={tr('加载失败')} /> : <Spin />}
      </TmPageContainer>
    );

  const { policy, clients, reviews } = data;
  const endpoint = new URL(data.endpoint, window.location.origin).href;
  const clientName = (id: string) => clients.find((item) => item.id === id)?.name || id;
  const pending = reviews.filter((item) => item.status === 'pending').length;
  const query = new URLSearchParams(location.search);
  const oauth = Object.fromEntries(
    ['client_id', 'state', 'resource', 'code_challenge', 'redirect_uri'].map((key) => [
      key,
      query.get(key) || '',
    ]),
  );
  const client = clients.find(
    (item) =>
      item.id === oauth.client_id &&
      item.mine &&
      !item.paused &&
      item.redirect &&
      item.redirect === oauth.redirect_uri &&
      clientActive(item),
  );
  const isJob = data.tools.some((item) => item.name === review?.tool && item.mode === 'job');
  const save = (v: McpPolicy) =>
    confirm(tr('保存配置'), tr('停用服务或移除工具将撤销受影响的客户端授权。'), () =>
      mutate(() => savePolicy(v)),
    );
  const issued = ({ client, token }: { client: McpClient; token: string }) => {
    setIssuing(false);
    setEditing(undefined);
    setCredential({ id: client.id, token });
    setTab('clients');
  };
  return (
    <TmPageContainer
      className="tm-mcp"
      title={tr('MCP 服务')}
      extra={[
        refresh,
        <Button
          key="create"
          type="primary"
          disabled={!policy.enabled || !data.canCreate || !policy.tools.length || busy || loading}
          icon={<PlusOutlined />}
          onClick={() => setIssuing(true)}
        >
          {tr('新增授权')}
        </Button>,
      ]}
    >
      {query.has('client_id') &&
        (data.oauth && client && policy.enabled ? (
          <SectionCard title={tr('确认授权')}>
            <Space direction="vertical">
              <Typography.Text strong>{client.name}</Typography.Text>
              <Typography.Text>{client.redirect}</Typography.Text>
              <Typography.Text>{client.tools.map(toolName).join(' / ')}</Typography.Text>
              <Space wrap>
                <Button
                  type="primary"
                  loading={busy}
                  onClick={() =>
                    void mutate(
                      () => grantConsent(oauth),
                      ({ location: next }) => {
                        if (next.startsWith(`${client.redirect}?`)) window.location.assign(next);
                      },
                    )
                  }
                >
                  {tr('确认授权')}
                </Button>
                <Button disabled={busy} onClick={() => window.location.replace('/tenant/mcp')}>
                  {tr('取消')}
                </Button>
              </Space>
            </Space>
          </SectionCard>
        ) : (
          <Alert type="error" showIcon message={tr('客户端或回调地址不匹配')} />
        ))}
      <SectionCard>
        <div className="tm-mcp__summary">
          <Space wrap>
            <Tag color={policy.enabled && !data.stopped ? 'success' : 'default'}>
              {data.stopped ? tr('已紧急停用') : policy.enabled ? tr('已启用') : tr('未启用')}
            </Tag>
            <Typography.Text strong>Streamable HTTP</Typography.Text>
          </Space>
          <Typography.Text copyable code>
            {endpoint}
          </Typography.Text>
        </div>
        <Tabs
          activeKey={tab}
          onChange={(value) => {
            setTab(value);
            setFilter(undefined);
          }}
          items={[
            { key: 'overview', label: tr('服务概览'), children: <Overview data={data} refresh={revision} /> },
            {
              key: 'clients',
              label: tr('客户端授权'),
              children: (
                <Clients
                  data={data}
                  busy={busy || loading}
                  onAction={(row, action) => {
                    if (action === 'edit') {
                      setEditing(row);
                      setIssuing(true);
                      return;
                    }
                    if (action === 'revoke') {
                      confirm(tr('撤销授权'), row.name, () => mutate(() => revokeClient(row.id)));
                      return;
                    }
                    const title = toolName(`client.${action}`);
                    confirm(
                      title,
                      action === 'resume' ? row.name : `${row.name} · ${tr('待确认申请将失效')}`,
                      () => mutate(() => changeClient(row, action), action === 'rotate' ? issued : undefined),
                    );
                  }}
                />
              ),
            },
            {
              key: 'tools',
              label: tr('工具管理'),
              children: (
                <ToolsPanel
                  key={policy.version}
                  data={data}
                  busy={busy}
                  submit={save}
                  logs={(name) => {
                    setFilter(name);
                    setTab('events');
                  }}
                />
              ),
            },
            {
              key: 'reviews',
              label: `${tr('操作确认')} (${pending})`,
              children: (
                <Table<McpReview>
                  {...tableProps}
                  loading={loading}
                  dataSource={reviews}
                  columns={[
                    { title: tr('客户端名称'), render: (_, row) => clientName(row.clientId) },
                    { title: tr('工具'), render: (_, row) => toolName(row.tool) },
                    { title: tr('创建时间'), render: (_, row) => formatDateTime(row.createdAt) },
                    { title: tr('状态'), render: (_, row) => statusName(row.status) },
                    {
                      title: tr('操作'),
                      render: (_, row) =>
                        row.status === 'pending' ? (
                          <Button onClick={() => setReview(row)}>{tr('查看详情')}</Button>
                        ) : (
                          <Space wrap>
                            {row.resultId && <Typography.Text copyable>{row.resultId}</Typography.Text>}
                            {['submitted', 'executing', 'unconfirmed', 'dispatching'].includes(
                              row.status,
                            ) && (
                              <Button
                                disabled={busy}
                                onClick={() =>
                                  confirm(tr('核对任务'), toolName(row.tool), () =>
                                    mutate(
                                      () => reconcileReview(row.id),
                                      (res) => message.info(statusName(res.status)),
                                    ),
                                  )
                                }
                              >
                                {tr('核对任务')}
                              </Button>
                            )}
                          </Space>
                        ),
                    },
                  ]}
                />
              ),
            },
            {
              key: 'events',
              label: tr('调用日志'),
              children: <Events key={filter || 'all'} action={filter} data={data} refresh={revision} />,
            },
            ...(data.canManage
              ? [
                  {
                    key: 'policy',
                    label: tr('服务配置'),
                    children: <PolicyForm key={policy.version} data={data} busy={busy} submit={save} />,
                  },
                ]
              : []),
            { key: 'guide', label: tr('接入指南'), children: <Guide data={data} endpoint={endpoint} /> },
          ]}
        />
      </SectionCard>
      {issuing && (
        <ClientDialog
          data={data}
          busy={busy}
          client={editing}
          cancel={() => {
            if (!busy) {
              setIssuing(false);
              setEditing(undefined);
            }
          }}
          submit={(values) =>
            confirm(tr('确认授权'), `${values.name}: ${values.tools.map(toolName).join(' / ')}`, () =>
              mutate(() => (editing ? changeClient(editing, 'edit', values) : issueClient(values)), issued),
            )
          }
        />
      )}
      {secretModal}
      {review && (
        <ReviewDialog
          row={review}
          busy={busy}
          enabled={data.canCreate && policy.enabled}
          job={isJob}
          close={() => !busy && setReview(undefined)}
          decide={(choice, policyVersion) =>
            confirm(
              choice === 'approve' ? tr('确认执行') : tr('拒绝'),
              `${clientName(review.clientId)} · ${toolName(review.tool)}`,
              () =>
                mutate(
                  () => decideReview(review.id, choice, policyVersion),
                  (res) => {
                    setReview(undefined);
                    message.info(statusName(res.status));
                  },
                ),
            )
          }
        />
      )}
    </TmPageContainer>
  );
}
