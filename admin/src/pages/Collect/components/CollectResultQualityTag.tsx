import { Tag, Tooltip } from 'antd';
import { mapCollectFieldLabel } from '@/constants/collectErrors';
import { tr, trFormat } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import type { CollectResultQuality } from '@/services/collectTasks';

type CollectResultQualityTagProps = {
  quality?: CollectResultQuality;
};

export function CollectResultQualityTag({ quality }: CollectResultQualityTagProps) {
  const language = useLanguage();
  if (quality?.status !== 'partial') return null;

  const missingFields = [...new Set((quality.missingFields ?? []).map((field) => field.trim()).filter(Boolean))];
  const details: string[] = [];
  if (missingFields.length > 0) {
    const labels = missingFields.map(mapCollectFieldLabel);
    const fields = new Intl.ListFormat(language, { style: 'narrow', type: 'conjunction' }).format(labels);
    details.push(trFormat('缺失字段：{fields}', { fields }, language));
  }
  if ((quality.warningCount ?? 0) > 0) {
    details.push(trFormat('质量提醒：{count}', { count: quality.warningCount ?? 0 }, language));
  }
  const label = tr('字段待核对', language);
  const detailText = details.join(' · ') || tr('部分采集结果字段待核对', language);
  const accessibleLabel = trFormat('{value0}：{value1}', { value0: label, value1: detailText }, language);

  return (
    <Tooltip title={detailText}>
      <Tag color="warning" tabIndex={0} aria-label={accessibleLabel}>
        {label}
      </Tag>
    </Tooltip>
  );
}
