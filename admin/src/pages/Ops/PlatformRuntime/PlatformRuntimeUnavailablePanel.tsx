import { tr, trFormat } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { SectionCard } from '@/components/ui';
import { PLATFORM_STATUS_META } from '@/constants/platformAppConfig';
import type { PlatformProviderMeta } from '@/services/shops';
import { Link } from '@umijs/max';
import { Alert, Button, Space, Tag, Typography } from 'antd';

const { Paragraph, Text } = Typography;

type Props = {
  meta: PlatformProviderMeta;
};

export default function PlatformRuntimeUnavailablePanel({ meta }: Props) {
  useLanguage();
  const st = PLATFORM_STATUS_META[meta.status] ?? { label: meta.status, color: 'default' };

  return (
    <SectionCard title={trFormat("{value0} 运行状态", { value0: meta.name })}>
      <Space direction="vertical" size={16} style={{ width: '100%' }}>
        <Alert
          showIcon
          type="warning"
          message={tr("暂不可用")}
          description={
            <Space direction="vertical" size={8}>
              <Text>
                {trFormat("{value0} 当前仅支持查看平台接入状态。", { value0: meta.name })}
              </Text>
            </Space>
          }
        />
        <Space wrap>
          <Text type="secondary">{tr("平台状态")}</Text>
          <Tag color={st.color}>{st.label}</Tag>
        </Space>
        <Paragraph type="secondary" style={{ marginBottom: 0 }}>
          {tr("如需配置应用凭证、授权店铺或开启同步能力，请前往平台接入设置。")}
        </Paragraph>
        <Space wrap>
          <Link to="/settings/platforms">
            <Button type="primary">{tr("前往平台接入设置")}</Button>
          </Link>
          <Link to="/shops/manage">
            <Button>{tr("店铺管理")}</Button>
          </Link>
        </Space>
      </Space>
    </SectionCard>
  );
}
