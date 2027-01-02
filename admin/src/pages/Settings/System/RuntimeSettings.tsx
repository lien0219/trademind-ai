import { SectionCard } from '@/components/ui';
import { tr, trFormat } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { saveSettingsItems, type SettingsListData } from '@/services/settings';
import { SaveOutlined, UndoOutlined } from '@ant-design/icons';
import { Alert, Button, Col, Form, InputNumber, Row, Space, Typography, message } from 'antd';
import { useRef, useState } from 'react';
import { runtimeChanges, runtimeSections, runtimeValues, type RuntimeValues } from './runtimeLimits';

type Props = {
  data: SettingsListData;
  onSaved: (data: SettingsListData) => void;
  loginOnly?: boolean;
};

function loginSettings(data: SettingsListData): SettingsListData {
  const entries = Object.entries(data.runtimeLimits ?? {}).filter(([key]) => key.startsWith('auth_'));
  return { ...data, runtimeLimits: Object.fromEntries(entries) };
}

export default function RuntimeSettings({ data: settings, onSaved, loginOnly = false }: Props) {
  useLanguage();
  const data = loginOnly ? loginSettings(settings) : settings;
  const [form] = Form.useForm<RuntimeValues>();
  const pending = useRef(false);
  const [saving, setSaving] = useState(false);
  const [dirty, setDirty] = useState(false);
  const initial = runtimeValues(data);
  const limits = data.runtimeLimits ?? {};
  const groups = runtimeSections.map(section => ({
    ...section,
    entries: Object.entries(section.fields).filter(([key]) => limits[key]),
  })).filter(section => section.entries.length > 0);

  const save = async (values: RuntimeValues) => {
    if (pending.current) return;
    const changes = runtimeChanges(data, values);
    if (!changes.length) return;
    pending.current = true;
    setSaving(true);
    try {
      const result = await saveSettingsItems(changes);
      onSaved(result);
      form.setFieldsValue(runtimeValues(loginOnly ? loginSettings(result) : result));
      setDirty(false);
      message.success(tr('已保存'));
    } catch (error) {
      message.error((error as Error)?.message || tr('保存失败'));
    } finally {
      pending.current = false;
      setSaving(false);
    }
  };

  if (loginOnly && !groups.length) {
    return <Alert type="info" showIcon message={tr('当前服务未提供登录策略。')} />;
  }

  return (
    <div className="tm-system-settings">
      <Form<RuntimeValues>
        name="limits" className="tm-system-settings__limits" form={form} layout="vertical" disabled={saving}
        initialValues={initial} onFinish={save} scrollToFirstError
        onValuesChange={(_, values) => setDirty(runtimeChanges(data, values).length > 0)}
      >
        {!loginOnly && <Alert type="info" showIcon message={tr('留空沿用部署默认值。保存参数不会启用任务或真实平台访问。')} />}
        {groups.map(({ title, entries }) => (
          <SectionCard key={entries[0][0]} title={title}
            headerExtra={<Typography.Text type="secondary">
              {limits[entries[0][0]].restart ? tr('重启后端生效') : tr('下次提交生效')}
            </Typography.Text>}
          >
            <Row gutter={[20, 16]}>
              {entries.map(([key, label]) => {
                const field = limits[key];
                const saved = initial[key];
                const pendingRestart = field.restart && field.active !== (saved ?? field.default);
                const sessionLimit = key.startsWith('auth_');
                const outsidePolicy = sessionLimit && saved != null && (saved < field.min || saved > field.max);
                const hint = outsidePolicy
                  ? trFormat('受部署限制，当前值 {value0}。请清空或调整', { value0: field.active })
                  : pendingRestart ? trFormat('待重启，当前值 {value0}', { value0: field.active }) : null;
                const isStaleThreshold = key === 'worker_stale_after_seconds';
                const base = isStaleThreshold
                  ? 'worker_heartbeat_interval_seconds'
                  : key.endsWith('_retry_max_delay_seconds') ? key.replace('_max_', '_base_') : '';
                return (
                  <Col key={key} xs={24} sm={12}
                    lg={entries.length === 2 || entries.length % 4 === 0 ? 12 : 8}
                    xl={entries.length === 2 ? 12 : entries.length % 3 === 0 ? 8 : 6}
                  >
                    <Form.Item
                      name={key} label={tr(label)} style={{ marginBottom: 0 }}
                      dependencies={base ? [base] : undefined}
                      extra={hint
                        ? <Typography.Text type="warning">{hint}</Typography.Text>
                        : sessionLimit ? trFormat('可设范围 {value0}–{value1}', { value0: field.min, value1: field.max }) : undefined}
                      rules={[
                        { type: 'integer', min: field.min, max: field.max,
                          // A retained override outside the new deployment policy is not submitted with unrelated edits.
                          transform: value => outsidePolicy && value === saved ? undefined : value,
                          message: trFormat('请输入 {value0} 到 {value1} 的整数', { value0: field.min, value1: field.max }) },
                        ({ getFieldValue }) => ({
                          async validator(_, value) {
                            if (!base || !limits[base]) return;
                            const lower = getFieldValue(base) ?? limits[base].default;
                            const upper = value ?? field.default;
                            if (isStaleThreshold && upper <= lower) {
                              throw new Error(tr('失联判定时长必须大于心跳间隔'));
                            }
                            if (upper < lower) throw new Error(tr('最大间隔不能小于初始间隔'));
                          },
                        }),
                      ]}
                    >
                      <InputNumber
                        style={{ width: '100%' }} aria-valuemin={field.min} aria-valuemax={field.max}
                        placeholder={trFormat('默认 {value0}', { value0: field.default })}
                      />
                    </Form.Item>
                  </Col>
                );
              })}
            </Row>
          </SectionCard>
        ))}
        <SectionCard className="tm-system-settings__footer" compact>
          {loginOnly && <Typography.Text type="secondary">{tr('留空使用系统默认值')}</Typography.Text>}
          <Space wrap>
            <Button icon={<UndoOutlined />} disabled={!dirty || saving} onClick={() => {
              form.setFieldsValue(initial);
              setDirty(false);
            }}>{tr('撤销更改')}</Button>
            <Button type="primary" htmlType="submit" disabled={!dirty} loading={saving} icon={<SaveOutlined />}>
              {loginOnly ? tr('保存登录策略') : tr('保存运行参数')}
            </Button>
          </Space>
        </SectionCard>
      </Form>
    </div>
  );
}
