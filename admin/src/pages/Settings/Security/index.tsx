import { SafetyCertificateOutlined } from '@ant-design/icons';
import { history, useLocation } from '@umijs/max';
import { Alert, Button, Skeleton, Tabs, Tag } from 'antd';
import { ErrorAlert, TmPageContainer, TmPageHeaderExtra } from '@/components/ui';
import { SECURITY_CHECKS_PATH, sessionModeLabel } from '@/constants/securitySettings';
import { tr } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { fetchSecurityOverview } from '@/services/security';
import LoginDevices from './LoginDevices';
import SecurityManagement from './SecurityManagement';
import SecurityPolicy from './SecurityPolicy';
import { useSettingsRead } from '../useSettingsRead';
import './index.less';

export default function SecuritySettingsPage() {
  useLanguage();
  const { pathname, search, hash } = useLocation();
  const params = new URLSearchParams(search);
  const tab = params.get('tab');
  const activeKey = tab === 'devices' || tab === 'management' ? tab : 'policy';
  const { data, failed, reload } = useSettingsRead(fetchSecurityOverview);

  const changeTab = (key: string) => {
    if (key === 'policy') params.delete('tab');
    else params.set('tab', key);
    history.replace({ pathname, search: params.toString(), hash });
  };

  return (
    <TmPageContainer title={tr('安全设置')} className="tm-security" extra={
      <TmPageHeaderExtra>
        {data && !failed && <Tag>{sessionModeLabel(data.authSessionMode)}</Tag>}
        <Button icon={<SafetyCertificateOutlined aria-hidden />} onClick={() => history.push(SECURITY_CHECKS_PATH)}>
          {tr('安全检查')}
        </Button>
      </TmPageHeaderExtra>
    }>
      {failed && <ErrorAlert title={tr('安全中心数据加载失败')}
        action={<Button onClick={() => void reload()}>{tr('重试')}</Button>} />}
      {data?.productionDebugSurface && <Alert type="warning" showIcon message={tr('生产调试面已开启')}
        description={tr('Swagger、调试接口或 Dev 路由仍处于启用状态，生产环境应关闭。')} />}
      <Tabs activeKey={activeKey} onChange={changeTab} items={[
        { key: 'policy', label: tr('登录策略'), children: <SecurityPolicy /> },
        {
          key: 'devices', label: tr('登录设备'),
          children: data ? <LoginDevices overview={data} refreshOverview={reload} /> : failed ? null : <Skeleton active />,
        },
        { key: 'management', label: tr('安全管理'), children: <SecurityManagement /> },
      ]} />
    </TmPageContainer>
  );
}
