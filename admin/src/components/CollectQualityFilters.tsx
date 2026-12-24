import { Select, Space } from 'antd';
import { mapCollectFieldLabel } from '@/constants/collectErrors';
import { tr } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import type { CollectQualityFilter } from '@/services/collectTasks';

const qualityFields = ['title', 'price', 'currency', 'mainImages', 'detailImages', 'attributes', 'skus', 'stock'];

export function readCollectQualityFilter(urlState: { quality?: string; missingField?: string }): CollectQualityFilter {
  const quality = urlState.quality === 'partial' || urlState.quality === 'complete' || urlState.quality === 'unknown'
    ? urlState.quality : undefined;
  const missingField = qualityFields.find((field) => field === urlState.missingField);
  return { quality, missingField };
}

type Props = CollectQualityFilter & { onChange: (filter: CollectQualityFilter) => void };

export function CollectQualityFilters({ quality, missingField, onChange }: Props) {
  useLanguage();
  return (
    <Space wrap size={8}>
      <Select<CollectQualityFilter['quality']>
        allowClear
        aria-label={tr('采集质量')}
        placeholder={tr('采集质量')}
        style={{ width: 152 }}
        value={quality}
        options={[
          { value: 'partial', label: tr('字段待核对') },
          { value: 'complete', label: tr('字段完整') },
          { value: 'unknown', label: tr('质量未知') },
        ]}
        onChange={(value) => onChange({ quality: value, missingField: value === 'partial' ? missingField : undefined })}
      />
      <Select
        allowClear
        aria-label={tr('缺失字段')}
        placeholder={tr('缺失字段')}
        style={{ width: 152 }}
        value={missingField}
        options={qualityFields.map((value) => ({ value, label: mapCollectFieldLabel(value) }))}
        onChange={(value) => onChange({ missingField: value, quality: value ? 'partial' : quality })}
      />
    </Space>
  );
}
