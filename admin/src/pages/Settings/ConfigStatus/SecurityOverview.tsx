import { ReloadOutlined } from '@ant-design/icons';
import { Button, Descriptions, Skeleton } from 'antd';
import { ErrorAlert, SectionCard } from '@/components/ui';
import { sessionModeLabel } from '@/constants/securitySettings';
import { tr } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { fetchSecurityOverview } from '@/services/security';
import { useSettingsRead } from '../useSettingsRead';

export default function SecurityOverview() {
  useLanguage();
  const { data, loading, failed, reload } = useSettingsRead(fetchSecurityOverview);
  return (
    <SectionCard title={tr('认证与密钥')} headerExtra={
      <Button icon={<ReloadOutlined aria-hidden />} loading={loading} onClick={() => void reload()}>{tr('刷新')}</Button>
    }>
      {failed ? <ErrorAlert title={tr('安全中心数据加载失败')} /> : !data ? <Skeleton active /> : (
        <Descriptions column={{ xs: 1, sm: 2, lg: 3 }} size="small" contentStyle={{ overflowWrap: 'anywhere' }}>
          <Descriptions.Item label={tr('认证模式')}>{sessionModeLabel(data.authSessionMode)}</Descriptions.Item>
          <Descriptions.Item label={tr('访问令牌（分钟）')}>{data.accessTokenTTLMinutes ?? '—'}</Descriptions.Item>
          <Descriptions.Item label={tr('安全会话刷新令牌（天）')}>{data.refreshTokenTTLDays ?? '—'}</Descriptions.Item>
          <Descriptions.Item label={tr('签名密钥标识')}>{data.jwtActiveKeyId || '—'}</Descriptions.Item>
          <Descriptions.Item label={tr('主密钥标识')}>{data.appMasterActiveKeyId || '—'}</Descriptions.Item>
        </Descriptions>
      )}
    </SectionCard>
  );
}
