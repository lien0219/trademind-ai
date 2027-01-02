import { tr, trFormat } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { Button, Card, Col, Row, Skeleton, Tabs, Tag, Typography } from 'antd';
import { history, useLocation } from '@umijs/max';
import { usePermission } from '@/hooks/usePermission';
import { canOpenSecuritySettings } from '@/utils/menuAccess';
import { useSettingsRead } from '../useSettingsRead';
import SecurityOverview from './SecurityOverview';
import { ErrorAlert, TmPageContainer } from '@/components/ui';
import DouyinE2EPrecheckBanner from '@/components/platform/DouyinE2EPrecheckBanner';
import StoragePublicUrlBanner from '@/components/platform/StoragePublicUrlBanner';
import PermissionGuard from '@/components/PermissionGuard';
import { PAGE_COPY } from '@/constants/copywriting';
import { useListEmptyLocale } from '@/hooks/useListEmptyLocale';
import { fetchConfigStatusOverview, type ConfigStatusItem } from '@/services/configStatus';
import { PERMISSIONS } from '@/utils/permission';

function isSecurityCheck(item: ConfigStatusItem) {
  return item.key.startsWith('p4.') || item.key.startsWith('p42.') ||
    item.key.startsWith('p32_webhook') || item.title.toLowerCase().includes('tenant');
}

function statusLabel(status: string) {
  switch (status) {
    case 'ready': return tr('已就绪');
    case 'ready_with_warning': return tr('有警告');
    case 'not_ready': return tr('未就绪');
    case 'manual_required': return tr('待人工验证');
    default: return status;
  }
}

function statusColor(status: string) {
  if (status === 'ready') return 'success';
  if (status === 'not_ready') return 'error';
  if (status === 'ready_with_warning' || status === 'manual_required') return 'warning';
  if (status.includes('已配置') || status.includes('运行中')) return 'success';
  if (status.includes('异常') || status.includes('配置异常')) return 'error';
  if (status.includes('关闭') || status.includes('未配置')) return 'default';
  if (status.includes('降级')) return 'warning';
  if (status.includes('待')) return 'warning';
  return 'processing';
}

function StatusCard({ item }: { item: ConfigStatusItem }) {
  useLanguage();
  return (
    <Card size="small" title={<span style={{ whiteSpace: 'normal', overflowWrap: 'anywhere' }}>{item.title}</span>}
      style={{ height: '100%', overflowWrap: 'anywhere' }}
      extra={<Tag color={statusColor(item.status)}>{statusLabel(item.status)}</Tag>}>
      {item.summary ? <Typography.Paragraph type="secondary">{item.summary}</Typography.Paragraph> : null}
      {item.impactScope ? (
        <Typography.Text type="secondary" style={{ display: 'block', marginBottom: 8 }}>{trFormat("影响范围：{value0}", { value0: item.impactScope })}</Typography.Text>
      ) : null}
      {item.nextAction ? (
        <Typography.Text type="secondary" style={{ display: 'block', marginBottom: 8 }}>
          {PAGE_COPY.configStatus.nextStep}：{item.nextAction}
        </Typography.Text>
      ) : null}
      {item.settingsUrl && item.settingsUrl.startsWith('/') ? (
        <Button type="link" size="small" onClick={() => history.push(item.settingsUrl!)}>
          {PAGE_COPY.configStatus.goConfigure}
        </Button>
      ) : null}
    </Card>
  );
}

export default function ConfigStatusPage() {
  useLanguage();
  const emptyLocale = useListEmptyLocale('configStatus');
  const { user } = usePermission();
  const { pathname, search, hash } = useLocation();
  const params = new URLSearchParams(search);
  const canViewSecurity = canOpenSecuritySettings(user);
  const security = canViewSecurity && params.get('view') === 'security';
  const { data, loading, failed, reload } = useSettingsRead(fetchConfigStatusOverview);
  const all = data?.items ?? [];
  const items = security ? all.filter(isSecurityCheck) : all;
  const generatedAt = data?.generatedAt;
  const storagePublic = all.find((i) => i.key === 'storage_public_access');
  const douyinCred = all.find((i) => i.key === 'douyin_credential');

  const changeView = (key: string) => {
    if (key === 'security') params.set('view', key);
    else params.delete('view');
    history.replace({ pathname, search: params.toString(), hash });
  };

  const list = (
    <>
      {generatedAt && (
        <Typography.Text type="secondary" style={{ display: 'block', marginBottom: 16 }}>
          {PAGE_COPY.configStatus.snapshotAt}：{generatedAt}
        </Typography.Text>
      )}
      {loading ? <Skeleton active /> : failed ? (
        <ErrorAlert title={tr('加载失败')} action={<Button onClick={() => void reload()}>{tr('重试')}</Button>} />
      ) : !items.length ? emptyLocale.emptyText : (
        <Row gutter={[16, 16]}>
          {items.map((item) => (
            <Col key={item.key} xs={24} sm={12} lg={8}>
              <StatusCard item={item} />
            </Col>
          ))}
        </Row>
      )}
    </>
  );
  const overview = (
    <>
      <DouyinE2EPrecheckBanner
        blockedByCredentials={douyinCred?.status?.includes('待') || douyinCred?.status?.includes('未配置')}
      />
      <StoragePublicUrlBanner
        missing={storagePublic?.status?.includes('未配置') || storagePublic?.status?.includes('待')}
        localOnly={storagePublic?.summary?.includes('本地') || storagePublic?.summary?.includes('相对')}
      />
      {list}
    </>
  );

  return (
    <PermissionGuard require={PERMISSIONS.SETTINGS_MANAGE} showForbiddenPage>
      <TmPageContainer title={PAGE_COPY.configStatus.title}>
        {canViewSecurity ? (
          <Tabs activeKey={security ? 'security' : 'all'} onChange={changeView} items={[
            { key: 'all', label: tr('全部配置'), children: !security && overview },
            { key: 'security', label: tr('安全检查'), children: security && <><SecurityOverview />{list}</> },
          ]} />
        ) : overview}
      </TmPageContainer>
    </PermissionGuard>
  );
}
