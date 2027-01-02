import { ReloadOutlined } from '@ant-design/icons';
import type { ProColumns } from '@ant-design/pro-components';
import { history } from '@umijs/max';
import { Alert, Button, Grid, List, Modal, Skeleton, Space, Tag, Typography, message } from 'antd';
import { useRef, useState } from 'react';
import { EmptyState, ErrorAlert, SectionCard, TmProTable } from '@/components/ui';
import { AUTH_SESSION_LEGACY, AUTH_SESSION_SECURE } from '@/constants/auth';
import { tr, trFormat } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import {
  fetchAuthSessions, logoutAllSessions, revokeAuthSession, revokeOtherAuthSessions,
  type AuthSessionRow, type SecurityOverview,
} from '@/services/security';
import { formatDateTime } from '@/utils/formatTime';
import { useSettingsRead } from '../useSettingsRead';

function sessionStatus(row: AuthSessionRow) {
  if (row.isCurrent) return <Tag color="blue">{tr('当前会话')}</Tag>;
  if (row.status === 'active') return <Tag color="success">{tr('活跃')}</Tag>;
  if (row.status === 'revoked') return <Tag>{tr('已撤销')}</Tag>;
  if (row.status === 'expired') return <Tag>{tr('已过期')}</Tag>;
  return <Tag>{tr('未知')}</Tag>;
}

type Action = { kind: 'single'; row: AuthSessionRow } | { kind: 'others' | 'all' };

export default function LoginDevices({ overview, refreshOverview }: {
  overview: SecurityOverview;
  refreshOverview: () => Promise<void>;
}) {
  useLanguage();
  const { md } = Grid.useBreakpoint();
  const { data, loading, failed, reload } = useSettingsRead(fetchAuthSessions);
  const [action, setAction] = useState<Action>();
  const [submitting, setSubmitting] = useState(false);
  const pending = useRef(false);
  const sessions = data?.items ?? [];
  const local = overview.authSessionMode === AUTH_SESSION_LEGACY;
  const secure = overview.authSessionMode === AUTH_SESSION_SECURE;
  const refresh = () => Promise.all([reload(), refreshOverview()]);

  const confirm = async () => {
    if (!action || pending.current) return;
    pending.current = true;
    setSubmitting(true);
    try {
      if (action.kind === 'all') {
        await logoutAllSessions();
        message.success(tr('已全部登出'));
        history.push('/user/login');
        return;
      }
      if (action.kind === 'single') {
        await revokeAuthSession(action.row.id);
        message.success(tr('会话已撤销'));
      } else {
        const result = await revokeOtherAuthSessions();
        message.success(trFormat('已撤销 {value0} 个会话', { value0: result.revoked }));
      }
      setAction(undefined);
      await refresh();
    } catch (error) {
      message.error((error as Error)?.message || tr('操作失败，请重试'));
    } finally {
      pending.current = false;
      setSubmitting(false);
    }
  };

  const revokeButton = (row: AuthSessionRow) => row.isCurrent || row.status !== 'active' ? null : (
    <Button danger type="link" size="small" disabled={loading || submitting}
      onClick={() => setAction({ kind: 'single', row })}>{tr('撤销')}</Button>
  );
  const columns: ProColumns<AuthSessionRow>[] = [
    { title: tr('设备'), dataIndex: 'deviceSummary', ellipsis: true,
      render: (_, row) => row.deviceSummary || row.userAgentSummary || '—' },
    { title: tr('浏览器'), dataIndex: 'browserSummary', ellipsis: true, width: 150 },
    { title: tr('状态'), dataIndex: 'status', width: 130, render: (_, row) => sessionStatus(row) },
    { title: tr('最近活动'), dataIndex: 'lastActivityAt', width: 190,
      render: (_, row) => formatDateTime(row.lastActivityAt || row.createdAt) },
    { title: tr('操作'), valueType: 'option', width: 110, render: (_, row) => revokeButton(row) },
  ];
  const title = action?.kind === 'single' ? tr('撤销此会话')
    : action?.kind === 'others' ? tr('撤销其他会话') : tr('全部登出');

  return (
    <SectionCard title={secure && typeof overview.activeSessionCount === 'number'
      ? trFormat('登录设备（{count} 个活跃会话）', { count: overview.activeSessionCount }) : tr('我的登录设备')} headerExtra={
      <Space wrap>
        {secure && !failed && data && (
          <>
            <Button disabled={loading || submitting} onClick={() => setAction({ kind: 'others' })}>
              {tr('撤销其他会话')}
            </Button>
            <Button danger disabled={loading || submitting} onClick={() => setAction({ kind: 'all' })}>
              {tr('全部登出')}
            </Button>
          </>
        )}
        <Button icon={<ReloadOutlined aria-hidden />} loading={loading} disabled={submitting} onClick={() => void refresh()}>
          {tr('刷新')}
        </Button>
      </Space>
    }>
      {local && <Alert type="info" showIcon message={tr('当前登录仅保存在此浏览器，无法远程退出。请从右上角账号菜单退出登录。')} />}
      {failed ? <ErrorAlert title={tr('会话列表加载失败')} /> : loading && !data ? <Skeleton active /> :
        !sessions.length ? (!local && <EmptyState compact title={tr('暂无登录设备记录')} />) : !md ? (
          <List rowKey="id" dataSource={sessions} loading={loading} renderItem={row => (
            <List.Item>
              <div className="tm-security__device">
                <Typography.Text strong ellipsis={{ tooltip: true }}>
                  {row.deviceSummary || row.userAgentSummary || '—'}
                </Typography.Text>
                <Typography.Text type="secondary">
                  {row.browserSummary || '—'} · {formatDateTime(row.lastActivityAt || row.createdAt)}
                </Typography.Text>
                <div>{sessionStatus(row)}{revokeButton(row)}</div>
              </div>
            </List.Item>
          )} />
        ) : (
          <TmProTable<AuthSessionRow> rowKey="id" cardProps={false} search={false} options={false}
            pagination={false} loading={loading} dataSource={sessions} columns={columns} size="small"
            scroll={{ x: 780 }} />
        )}
      <Modal
        title={title} open={!!action} onOk={() => void confirm()} okText={title}
        okButtonProps={{ danger: true }} confirmLoading={submitting}
        onCancel={() => { if (!pending.current) setAction(undefined); }}
        cancelButtonProps={{ disabled: submitting }} closable={!submitting}
      >
        {action?.kind === 'single' ? (
          <Space direction="vertical">
            <strong style={{ overflowWrap: 'anywhere' }}>{action.row.deviceSummary || action.row.userAgentSummary || action.row.browserSummary}</strong>
            {tr('该设备将被强制退出登录。')}
          </Space>
        ) : action?.kind === 'others' ? tr('除当前浏览器外，其他已登录设备将被强制退出。')
          : tr('包括当前会话在内的所有设备将被强制退出，需重新登录。')}
      </Modal>
    </SectionCard>
  );
}
