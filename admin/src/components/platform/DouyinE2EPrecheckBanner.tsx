import { usePermission } from '@/hooks/usePermission';
import { tr } from '@/i18n';
import { PERMISSIONS } from '@/utils/permission';
import { history } from '@umijs/max';
import { Alert, Button, Space } from 'antd';

type Props = {
  blockedByCredentials: boolean;
  compact?: boolean;
};

export default function DouyinE2EPrecheckBanner({ blockedByCredentials, compact = false }: Props) {
  const { can } = usePermission();
  if (!blockedByCredentials) return null;

  return (
    <Alert
      type="warning"
      showIcon
      style={{ marginBottom: compact ? 8 : 16 }}
      message={tr('抖店连接检查受阻，请核对应用凭证和店铺授权。')}
      description={
        compact ? undefined : (
          <Space wrap style={{ marginTop: 8 }}>
            <Button size="small" onClick={() => history.push('/settings/platforms?platform=douyin_shop')}>
              {tr('去配置平台凭证')}
            </Button>
            {can(PERMISSIONS.STORE_VIEW) && (
              <Button size="small" onClick={() => history.push('/shops/manage')}>
                {tr('前往店铺管理')}
              </Button>
            )}
            {can(PERMISSIONS.TASK_RETRY) && (
              <Button size="small" onClick={() => history.push('/ops/task-center/failures?platform=douyin_shop')}>
                {tr('查看失败任务')}
              </Button>
            )}
          </Space>
        )
      }
    />
  );
}
