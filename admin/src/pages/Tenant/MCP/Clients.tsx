import { Button, Dropdown, Empty, Space, Table, Tag, Typography } from 'antd';
import { tr } from '@/i18n';
import type { McpClient, McpOverview, McpChange } from '@/services/mcp';
import { formatDateTime } from '@/utils/formatTime';
import { statusName, toolName } from './labels';

export function Clients({
  data,
  busy,
  onAction,
}: {
  data: McpOverview;
  busy: boolean;
  onAction: (row: McpClient, action: McpChange | 'revoke') => void;
}) {
  return (
    <Table<McpClient>
      rowKey="id"
      dataSource={data.clients}
      scroll={{ x: 1020 }}
      pagination={{ pageSize: 10, hideOnSinglePage: true }}
      locale={{
        emptyText: (
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description={
              !data.policy.enabled && data.canManage ? tr('请先在服务配置中启用 MCP') : tr('暂无数据')
            }
          />
        ),
      }}
      columns={[
        {
          title: tr('客户端名称'),
          width: 245,
          render: (_, r) => (
            <>
              <strong>{r.name}</strong> <Tag>{r.redirect ? 'OAuth' : 'Bearer'}</Tag>
              <br />
              <Typography.Text type="secondary" copyable>
                {r.id}
              </Typography.Text>
              {r.note && <p>{r.note}</p>}
            </>
          ),
        },
        {
          title: tr('授权工具'),
          width: '26%',
          render: (_, r) => (
            <>
              {r.tools.slice(0, 3).map(toolName).join(' / ')}
              {r.tools.length > 3 && (
                <details>
                  <summary>+{r.tools.length - 3}</summary>
                  {r.tools.slice(3).map(toolName).join(' / ')}
                </details>
              )}
            </>
          ),
        },
        {
          title: tr('最近使用'),
          render: (_, r) => (
            <>
              {formatDateTime(r.lastUsedAt)}
              <br />
              <Typography.Text type="secondary">{r.lastNetwork}</Typography.Text>
            </>
          ),
        },
        {
          title: tr('到期时间'),
          render: (_, r) => (
            <Typography.Text
              type={
                !r.revokedAt && Date.parse(r.expiresAt) - Date.now() < 7 * 86400000 ? 'warning' : undefined
              }
            >
              {formatDateTime(r.expiresAt)}
            </Typography.Text>
          ),
        },
        {
          title: tr('状态'),
          render: (_, r) => (
            <Tag color={r.state === 'active' ? 'success' : 'default'}>
              {statusName(r.state || (r.revokedAt ? 'revoked' : 'active'))}
            </Tag>
          ),
        },
        {
          title: tr('操作'),
          align: 'right',
          render: (_, r) => {
            const actions: { key: McpChange; label: string }[] = [];
            if (data.canCreate && !r.revokedAt && Date.parse(r.expiresAt) > Date.now()) {
              if (r.mine) actions.push({ key: 'edit', label: tr('编辑授权') });
              if (r.mine && !r.redirect) actions.push({ key: 'rotate', label: tr('轮换令牌') });
              if (r.mine || (data.canManage && !r.paused))
                actions.push(
                  r.paused ? { key: 'resume', label: tr('恢复') } : { key: 'pause', label: tr('暂停') },
                );
            }
            return (
              <Space size={2} wrap>
                {actions.length > 0 && (
                  <Dropdown
                    disabled={busy}
                    trigger={['click']}
                    menu={{ items: actions, onClick: ({ key }) => onAction(r, key as McpChange) }}
                  >
                    <Button type="link">{tr('管理')}</Button>
                  </Dropdown>
                )}
                <Button
                  type="link"
                  danger
                  disabled={busy || !!r.revokedAt || (!data.canManage && !r.mine)}
                  onClick={() => onAction(r, 'revoke')}
                >
                  {tr('撤销授权')}
                </Button>
              </Space>
            );
          },
        },
      ]}
    />
  );
}
