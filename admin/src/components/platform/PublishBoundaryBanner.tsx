import { DRAFT_CAPABILITY } from '@/constants/publishLabels';
import { TechnicalDetails } from '@/components/ui';
import { tr, trFormat } from '@/i18n';
import { Alert, Space } from 'antd';

type Props = {
  items: readonly { capability: string }[];
};

export default function PublishBoundaryBanner({ items }: Props) {
  const capabilities = Array.from(new Set(items.map((item) => item.capability)));
  const local = capabilities.includes(DRAFT_CAPABILITY.local);
  const platform = capabilities.includes(DRAFT_CAPABILITY.platform);
  if (!local && !platform) return null;

  return (
    <Alert
      type="info"
      showIcon
      style={{ marginBottom: 16 }}
      message={
        <Space direction="vertical" size={4}>
          {local && <span>{tr('本地草稿仅保存在 TradeMind，不会提交到平台。')}</span>}
          {platform && <span>{tr('创建平台草稿不会自动上架商品。请到平台后台确认并提交。')}</span>}
        </Space>
      }
      description={
        <TechnicalDetails label={tr('技术详情')}>
          {trFormat('能力标识：{capability}', { capability: capabilities.join(', ') })}
        </TechnicalDetails>
      }
    />
  );
}
