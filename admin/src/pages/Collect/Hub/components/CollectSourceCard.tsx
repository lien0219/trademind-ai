import { useLanguage } from '@/i18n/useLanguage';
import { tr } from '@/i18n';
import { Button, Space, Tag, Tooltip, Typography } from 'antd';
import type { ReactNode } from 'react';
import type { CollectProviderRow } from '@/services/collectProviders';

const { Text, Title } = Typography;

export type CollectSourceCardCopy = {
  notes: string;
};

export type CollectSourceCardFeature = {
  key: string;
  label: string;
};

export type CollectSourceCardProps = {
  provider: CollectProviderRow;
  copy: CollectSourceCardCopy;
  features: CollectSourceCardFeature[];
  singleDisabled: boolean;
  singleTooltip?: string;
  batchDisabled: boolean;
  batchTooltip?: string;
  onSingleCollect: () => void;
  onBatchCollect: () => void;
  onSettings: () => void;
  settingsLabel: ReactNode;
  showSettings?: boolean;
};

export default function CollectSourceCard({
  provider,
  copy,
  features,
  singleDisabled,
  singleTooltip,
  batchDisabled,
  batchTooltip,
  onSingleCollect,
  onBatchCollect,
  onSettings,
  settingsLabel,
  showSettings = true,
}: CollectSourceCardProps) {
  useLanguage();
  const urlExamples = provider.urlPatterns?.join(' | ') ?? '';

  return (
    <article className="tm-collect-source-card">
      <header className="tm-collect-source-card__head">
        <Title level={5} className="tm-collect-source-card__title">
          {provider.name}
        </Title>
      </header>

      <div className="tm-collect-source-card__meta">
        <Text strong>{tr('支持链接')}</Text>
        <Tooltip title={urlExamples || undefined} placement="topLeft">
          <Text
            type="secondary"
            className="tm-collect-source-card__url"
            title={urlExamples || undefined}
            tabIndex={urlExamples ? 0 : undefined}
            aria-label={urlExamples || undefined}
          >
            {urlExamples || tr('暂无示例')}
          </Text>
        </Tooltip>
      </div>

      <div className="tm-collect-source-card__features">
        <Text strong>{tr('可采集字段')}</Text>
        {features.length ? (
          <Space wrap size={[4, 8]}>
            {features.map((feature) => (
              <Tag key={feature.key}>{tr(feature.label)}</Tag>
            ))}
          </Space>
        ) : (
          <Text type="secondary">{tr('暂无字段信息')}</Text>
        )}
      </div>

      <footer className="tm-collect-source-card__footer">
        <Space wrap size={8}>
          <Tooltip title={singleTooltip}>
            <Button type="primary" disabled={singleDisabled} onClick={onSingleCollect}>
              {tr('开始采集')}
            </Button>
          </Tooltip>
          <Tooltip title={batchTooltip}>
            <Button disabled={batchDisabled} onClick={onBatchCollect}>
              {tr('批量采集')}
            </Button>
          </Tooltip>
          {showSettings ? (
            <Button type="link" onClick={onSettings}>
              {settingsLabel}
            </Button>
          ) : null}
        </Space>
        {copy.notes ? (
          <Text type="secondary" className="tm-collect-source-card__notes">
            {tr(copy.notes)}
          </Text>
        ) : null}
      </footer>
    </article>
  );
}
