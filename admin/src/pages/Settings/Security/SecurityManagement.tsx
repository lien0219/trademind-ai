import { CheckCircleOutlined, ReloadOutlined } from '@ant-design/icons';
import { history } from '@umijs/max';
import { Alert, Button, Select, Skeleton, Space, Statistic, Tag, Typography, message } from 'antd';
import { useRef, useState } from 'react';
import { ErrorAlert, SectionCard } from '@/components/ui';
import { tr, trFormat } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { fetchAuditIntegrityStatus, fetchFileSecurityStats, verifyAuditIntegrity } from '@/services/security';
import KeyRotation from './KeyRotation';
import { useSettingsRead } from '../useSettingsRead';

function FileSecurity() {
  useLanguage();
  const { data, loading, failed, reload } = useSettingsRead(fetchFileSecurityStats);
  const labels: Record<string, string> = {
    clean: tr('已通过'), pending_scan: tr('待扫描'), scanning: tr('扫描中'), rejected: tr('已拒绝'),
    quarantined: tr('已隔离'), scan_failed: tr('扫描失败'), uploaded: tr('已上传'),
  };
  return (
    <SectionCard title={tr('文件安全')} headerExtra={
      <Button icon={<ReloadOutlined aria-hidden />} onClick={() => void reload()} loading={loading}>{tr('刷新')}</Button>
    }>
      {failed ? <ErrorAlert title={tr('文件安全统计加载失败')} /> : !data ? <Skeleton active /> : (
        <>
          <div className="tm-security__stats">
            <Statistic title={tr('文件总数')} value={data.total} />
            {Object.entries(data.byStatus).filter(([, count]) => count > 0).map(([status, count]) => (
              <Statistic key={status} title={labels[status] ?? tr('未知')} value={count}
                valueStyle={['quarantined', 'rejected', 'scan_failed'].includes(status)
                  ? { color: 'var(--ant-color-error)' } : undefined} />
            ))}
          </div>
          {data.partial && <Alert type="info" showIcon message={tr('部分统计')}
            description={trFormat('状态分布基于最近 {value0} 条文件记录估算；总数 {value1}。完整明细请查看文件管理。',
              { value0: data.sampled, value1: data.total })} />}
        </>
      )}
    </SectionCard>
  );
}

function AuditIntegrity() {
  useLanguage();
  const { data, setData, failed, loading, reload } = useSettingsRead(fetchAuditIntegrityStatus);
  const [days, setDays] = useState(7);
  const [checking, setChecking] = useState(false);
  const [verifyFailed, setVerifyFailed] = useState(false);
  const pending = useRef(false);
  const verify = async () => {
    if (pending.current || loading) return;
    pending.current = true;
    setChecking(true);
    setVerifyFailed(false);
    try {
      const result = await verifyAuditIntegrity(days);
      setData(result);
      if (result.ok) message.success(trFormat('已校验 {value0} 条审计记录', { value0: result.checked }));
      else message.error(tr('校验失败'));
    } catch {
      setVerifyFailed(true);
    } finally {
      pending.current = false;
      setChecking(false);
    }
  };

  return (
    <SectionCard title={tr('审计完整性')} headerExtra={
      <Button icon={<ReloadOutlined aria-hidden />} disabled={checking} loading={loading}
        onClick={() => { setVerifyFailed(false); void reload(); }}>{tr('刷新状态')}</Button>
    }>
      <Space direction="vertical" size="middle">
        {failed || verifyFailed ? <ErrorAlert title={verifyFailed ? tr('校验失败') : tr('审计完整性状态加载失败')} /> :
          !data ? <Skeleton active /> : (
            <Space wrap>
              {data.ok ? <Tag icon={<CheckCircleOutlined />} color="success">{tr('链完整')}</Tag>
                : <Tag color="error">{tr('链异常')}</Tag>}
              <Typography.Text>{trFormat('已检查 {count} 条操作日志', { count: data.checked })}</Typography.Text>
            </Space>
          )}
        <Space wrap>
          <Select value={days} aria-label={tr('校验范围')} disabled={checking} onChange={setDays} options={[
            { label: tr('近 7 天'), value: 7 }, { label: tr('近 14 天'), value: 14 },
            { label: tr('近 30 天'), value: 30 },
          ]} />
          <Button loading={checking} disabled={loading || failed} onClick={() => void verify()}>{tr('执行校验')}</Button>
          <Button type="link" onClick={() => history.push('/system/operation-logs')}>{tr('查看操作日志')}</Button>
        </Space>
      </Space>
    </SectionCard>
  );
}

export default function SecurityManagement() {
  return (
    <>
      <div className="tm-security__monitoring">
        <FileSecurity />
        <AuditIntegrity />
      </div>
      <KeyRotation />
    </>
  );
}
