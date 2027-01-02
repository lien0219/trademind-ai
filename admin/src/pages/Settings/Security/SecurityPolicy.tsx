import { ReloadOutlined, SaveOutlined } from '@ant-design/icons';
import { Alert, Button, Collapse, Form, Input, InputNumber, Select, Skeleton, Switch, message } from 'antd';
import { useRef, useState } from 'react';
import { ActionBar, ErrorAlert } from '@/components/ui';
import { SECURITY_SESSION_TIMEOUT_PRESETS } from '@/constants/securitySettings';
import { tr } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { fetchSettingsList, saveSettingsItems, type SettingsListData } from '@/services/settings';
import { pickGroup, toPutItems } from '@/utils/settingsForm';
import RuntimeSettings from '../System/RuntimeSettings';
import { useSettingsRead } from '../useSettingsRead';

const fields = {
  session_idle_timeout_min: {},
  force_https: {},
  ops_webhook_secret: { encrypted: true },
};

function reservedValues(data: SettingsListData) {
  const group = pickGroup(data.items, 'security');
  return {
    session_idle_timeout_min: group.session_idle_timeout_min ? Number(group.session_idle_timeout_min) : 60,
    force_https: /^(1|true|yes|on)$/i.test((group.force_https ?? '').trim()),
    ops_webhook_secret: group.ops_webhook_secret || '',
  };
}

// These persisted settings are independent from the enforced runtime_limits.
function ReservedSettings({ initial }: { initial: SettingsListData }) {
  useLanguage();
  const [form] = Form.useForm<ReturnType<typeof reservedValues>>();
  const [busy, setBusy] = useState<'save' | 'reload'>();
  const pending = useRef(false);
  const timeout = Form.useWatch('session_idle_timeout_min', form);

  const update = async (values?: ReturnType<typeof reservedValues>) => {
    if (pending.current) return;
    pending.current = true;
    setBusy(values ? 'save' : 'reload');
    try {
      if (values) {
        await saveSettingsItems(toPutItems('security', fields, values));
        message.success(tr('已保存'));
        form.setFieldValue('ops_webhook_secret', '');
      }
      const result = await fetchSettingsList();
      form.setFieldsValue(reservedValues(result));
    } catch (error) {
      message.error((error as Error)?.message || tr('操作失败，请重试'));
    } finally {
      pending.current = false;
      setBusy(undefined);
    }
  };

  return (
    <Form form={form} name="security" layout="vertical" disabled={!!busy}
      initialValues={reservedValues(initial)} onFinish={update}>
      <Alert type="warning" showIcon message={tr('以下配置仅保存，当前版本尚未启用。')} />
      <div className="tm-security__reserved">
        <Form.Item label={tr('会话空闲超时')} name="session_idle_timeout_min" rules={[
          { required: true, message: tr('请填写会话空闲超时') },
          { type: 'number', min: 5, max: 10080, message: tr('范围 5–10080 分钟') },
        ]}>
          <InputNumber min={5} max={10080} style={{ width: '100%' }} suffix={tr('分钟')} />
        </Form.Item>
        <Form.Item label={tr('快捷选择')}>
          <Select
            aria-label={tr('快捷选择')} placeholder={tr('选择常用时长')}
            value={SECURITY_SESSION_TIMEOUT_PRESETS.find(preset => preset.value === timeout)?.value}
            options={SECURITY_SESSION_TIMEOUT_PRESETS.map(preset => ({ label: preset.label, value: preset.value }))}
            onChange={value => form.setFieldValue('session_idle_timeout_min', value)}
          />
        </Form.Item>
        <Form.Item label={tr('强制 HTTPS')} name="force_https" valuePropName="checked">
          <Switch aria-label={tr('强制 HTTPS')} />
        </Form.Item>
        <Form.Item label={tr('运维回调签名密钥')} name="ops_webhook_secret" extra={tr('与告警回调密钥相互独立。')}>
          <Input.Password autoComplete="new-password" placeholder={tr('保存后脱敏；留空则不修改')} />
        </Form.Item>
      </div>
      <ActionBar>
        <Button icon={<ReloadOutlined aria-hidden />} loading={busy === 'reload'} onClick={() => void update()}>{tr('重新加载')}</Button>
        <Button htmlType="submit" icon={<SaveOutlined aria-hidden />} loading={busy === 'save'}>{tr('保存预留配置')}</Button>
      </ActionBar>
    </Form>
  );
}

export default function SecurityPolicy() {
  useLanguage();
  const { data, setData, failed, loading, reload } = useSettingsRead(fetchSettingsList);
  if (loading) return <Skeleton active />;
  if (failed || !data) return <ErrorAlert title={tr('加载失败')}
    action={<Button onClick={() => void reload()}>{tr('重试')}</Button>} />;

  return (
    <>
      <RuntimeSettings data={data} onSaved={setData} loginOnly />
      <Collapse className="tm-security__advanced" items={[{
        key: 'reserved', label: tr('预留配置'), children: <ReservedSettings initial={data} />,
      }]} />
    </>
  );
}
