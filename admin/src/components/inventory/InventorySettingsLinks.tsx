import { usePermission } from '@/hooks/usePermission';
import { tr } from '@/i18n';
import { Link } from '@umijs/max';
import { Space } from 'antd';

// These pages can span multiple shops with different sync policies.
export default function InventorySettingsLinks() {
  const { canManageSettings } = usePermission();
  if (!canManageSettings) return null;
  return (
    <Space wrap>
      <Link to="/settings/platforms">{tr('平台接入设置')}</Link>
      <Link to="/settings/inventory">{tr('设置 · 库存 / 订单')}</Link>
    </Space>
  );
}
