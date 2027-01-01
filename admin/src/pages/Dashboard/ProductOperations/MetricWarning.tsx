import { Alert, Button } from 'antd';
import { tr } from '@/i18n';

export default function MetricWarning({ retry, loading }: { retry: () => void; loading?: boolean }) {
  return <Alert type="warning" showIcon message={tr('部分指标未能完整加载')}
    action={<Button loading={loading} onClick={retry}>{tr('重试')}</Button>} />;
}
