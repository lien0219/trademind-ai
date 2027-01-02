import { tr, trFormat } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { ReloadOutlined, SaveOutlined } from '@ant-design/icons';
import { ProCard } from '@ant-design/pro-components';
import { TmPageContainer } from '@/components/ui';
import { Alert, Button, Col, Divider, Form, Input, InputNumber, Row, Select, Switch, Tabs, Typography, message } from 'antd';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { PAGE_COPY } from '@/constants/copywriting';
import {
  ALERT_SEVERITY_OPTIONS,
  SYSTEM_TIMEZONE_OPTIONS,
  TASK_ALERT_CATEGORY_TOGGLES,
} from '@/constants/systemSettings';
import { fetchSettingsList, saveSettingsItems, type SettingsListData } from '@/services/settings';
import { generalChanges, generalValues, recoveryKey, type GeneralValues } from './generalSettings';
import RuntimeSettings from './RuntimeSettings';

const { Text } = Typography;

function AlertToggleItem({
  name,
  label,
  extra,
}: {
  name: (typeof TASK_ALERT_CATEGORY_TOGGLES)[number]['name'];
  label: string;
  extra: string;
}) {
  useLanguage();
  return (
    <div className="tm-system-settings__toggle-card">
      <div style={{ display: 'flex', alignItems: 'flex-start', justifyContent: 'space-between', gap: 12 }}>
        <div style={{ flex: 1, minWidth: 0 }}>
          <Text className="tm-system-settings__toggle-label">{tr(label)}</Text>
          <Text type="secondary" className="tm-system-settings__toggle-extra">
            {tr(extra)}
          </Text>
        </div>
        <Form.Item name={name} valuePropName="checked" style={{ marginBottom: 0, flexShrink: 0 }}>
          <Switch />
        </Form.Item>
      </div>
    </div>
  );
}

export default function SystemSettingsPage() {
  const language = useLanguage();
  const [form] = Form.useForm<GeneralValues>();
  const [recoveryDefault, setRecoveryDefault] = useState<boolean>();
  const [recoveryOnly, setRecoveryOnly] = useState(false);
  const [dirty, setDirty] = useState(false);
  const initial = useRef<GeneralValues>({});
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);
  const [runtime, setRuntime] = useState<SettingsListData>();
  const [saving, setSaving] = useState(false);
  const pending = useRef(false);
  const timezoneValue = Form.useWatch('timezone', form) as string | undefined;

  const timezoneOptions = useMemo(() => {
    if (!timezoneValue || SYSTEM_TIMEZONE_OPTIONS.some((o) => o.value === timezoneValue)) {
      return SYSTEM_TIMEZONE_OPTIONS;
    }
    return [{ label: trFormat("{value0}（当前）", { value0: timezoneValue }), value: timezoneValue }, ...SYSTEM_TIMEZONE_OPTIONS];
  }, [timezoneValue, language]);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const result = await fetchSettingsList();
      setRuntime(previous => previous ?? result);
      setFailed(false);
      setRecoveryDefault(result.alertRecoveryDefault);
      initial.current = generalValues(result);
      form.setFieldsValue(initial.current);
      setDirty(false);
      setRecoveryOnly(false);
    } catch (e: unknown) {
      setFailed(true);
      message.error((e as Error)?.message || tr("加载失败"));
    } finally {
      setLoading(false);
    }
  }, [form]);

  useEffect(() => {
    load();
  }, [load]);

  const onFinish = async (values: GeneralValues) => {
    if (pending.current || loading || failed) return;
    const changes = generalChanges(initial.current, values);
    if (!changes.length) return;
    pending.current = true;
    setSaving(true);
    try {
      await saveSettingsItems(changes);
      message.success(tr("已保存"));
      await load();
    } catch (e: unknown) {
      message.error((e as Error)?.message || tr("保存失败"));
    } finally {
      pending.current = false;
      setSaving(false);
    }
  };

  const general = (
      <div className="tm-system-settings">
        {failed && <Alert type="error" message={tr('加载失败')} action={<Button onClick={() => void load()} loading={loading}>{tr('重试')}</Button>} />}
        <Form<GeneralValues>
          form={form} layout="vertical" onFinish={onFinish} disabled={loading || failed || saving}
          onValuesChange={(_, values) => {
            const changes = generalChanges(initial.current, values);
            setDirty(changes.length > 0);
            setRecoveryOnly(changes.length === 1 && changes[0].itemKey === recoveryKey);
          }}
        >
          <ProCard
            variant="outlined"
            title={tr("常规设置")}
            className="tm-system-settings__panel"
            extra={
              <Button type="link" icon={<ReloadOutlined />} onClick={() => void load()} disabled={loading || saving}>{tr("重新加载")}</Button>
            }
          >
            <Row gutter={[24, 0]}>
              <Col xs={24} md={12} lg={recoveryDefault === undefined ? 12 : 8}>
                <Form.Item label={tr("站点名称")} name="site_name" rules={[{ required: !recoveryOnly, message: tr("请输入站点名称") }]}>
                  <Input placeholder={tr("贸灵 TradeMind")} />
                </Form.Item>
              </Col>
              <Col xs={24} md={12} lg={recoveryDefault === undefined ? 12 : 8}>
                <Form.Item
                  label={tr("时区")}
                  name="timezone"
                  rules={[{ required: !recoveryOnly, message: tr("请选择时区") }]}
                >
                  <Select
                    showSearch
                    optionFilterProp="label"
                    placeholder={tr("请选择时区")}
                    options={timezoneOptions}
                  />
                </Form.Item>
              </Col>
              {typeof recoveryDefault === 'boolean' && (
                <Col xs={24} lg={8}>
                  <Form.Item label={tr('系统告警恢复通知')} name={recoveryKey}>
                    <Select options={[
                      { value: '', label: recoveryDefault ? tr('沿用部署设置（开启）') : tr('沿用部署设置（关闭）') },
                      { value: 'true', label: tr('开启通知') },
                      { value: 'false', label: tr('关闭通知') },
                    ]} />
                  </Form.Item>
                </Col>
              )}
            </Row>
          </ProCard>

          <ProCard variant="outlined" title={tr("任务中心 · 站内告警策略")} className="tm-system-settings__panel">
            <Row gutter={[24, 16]}>
              <Col xs={24} md={12} lg={8}>
                <Form.Item label={tr("自动生成站内告警")} name="enable_task_alerts" valuePropName="checked">
                  <Switch />
                </Form.Item>
              </Col>
              <Col xs={24} md={12} lg={8}>
                <Form.Item
                  label={tr("最低告警等级")}
                  name="alert_min_severity"
                  tooltip={tr("留空表示不按等级过滤，仅依据下方分类开关与重复失败规则生成告警")}
                >
                  <Select allowClear placeholder={tr("未设置（不过滤等级）")} options={ALERT_SEVERITY_OPTIONS.map((option) => ({ ...option, label: tr(option.label) }))} />
                </Form.Item>
              </Col>
            </Row>

            <Divider orientation="left" plain>{tr("分类告警开关")}</Divider>
            <Row gutter={[12, 12]}>
              {TASK_ALERT_CATEGORY_TOGGLES.map((item) => (
                <Col xs={24} sm={12} lg={6} key={item.name}>
                  <AlertToggleItem name={item.name} label={item.label} extra={item.extra} />
                </Col>
              ))}
            </Row>

            <Divider orientation="left" plain>{tr("重复失败统计")}</Divider>
            <Form.Item
              noStyle
              shouldUpdate={(prev, next) => prev.alert_on_repeated_failures !== next.alert_on_repeated_failures}
            >
              {({ getFieldValue }) => {
                const repeatedFailuresEnabled = !!getFieldValue('alert_on_repeated_failures');
                return (
                  <>
                    <Row gutter={[24, 0]} align="middle">
                      <Col xs={24} md={8} lg={6}>
                        <Form.Item label={tr("开启重复失败统计")} name="alert_on_repeated_failures" valuePropName="checked">
                          <Switch />
                        </Form.Item>
                      </Col>
                      <Col xs={24} md={8} lg={6}>
                        <Form.Item
                          label={tr("重复失败次数阈值")}
                          name="repeated_failure_threshold"
                          tooltip={tr("同一任务在时间窗内连续失败达到此次数时生成告警；需同时开启上方开关并填写统计时间窗")}
                        >
                          <InputNumber
                            min={1}
                            style={{ width: '100%' }}
                            placeholder={tr("例如 3")}
                            disabled={!repeatedFailuresEnabled}
                          />
                        </Form.Item>
                      </Col>
                      <Col xs={24} md={8} lg={6}>
                        <Form.Item label={tr("统计时间窗（分钟）")} name="repeated_failure_window_minutes">
                          <InputNumber
                            min={5}
                            style={{ width: '100%' }}
                            placeholder={tr("例如 60")}
                            disabled={!repeatedFailuresEnabled}
                          />
                        </Form.Item>
                      </Col>
                    </Row>
                  </>
                );
              }}
            </Form.Item>

            <Divider orientation="left" plain>{tr("后台定时扫描")}</Divider>
            <Form.Item
              noStyle
              shouldUpdate={(prev, next) => prev.enable_alert_scan_worker !== next.enable_alert_scan_worker}
            >
              {({ getFieldValue }) => {
                const scanWorkerEnabled = !!getFieldValue('enable_alert_scan_worker');
                return (
                  <>
                    <Row gutter={[24, 0]}>
                      <Col xs={24} md={12} lg={8}>
                        <Form.Item
                          label={tr("启用告警定时扫描")}
                          name="enable_alert_scan_worker"
                          valuePropName="checked"
                          extra={tr("还需在部署环境中开启告警扫描总开关，进程内才会按间隔执行扫描")}
                        >
                          <Switch />
                        </Form.Item>
                      </Col>
                      <Col xs={24} md={12} lg={8}>
                        <Form.Item
                          label={tr("扫描间隔（秒）")}
                          name="alert_scan_interval_seconds"
                          tooltip={tr("留空时使用部署环境默认值；建议在此处配置业务间隔（不少于 10 秒）")}
                        >
                          <InputNumber
                            min={10}
                            style={{ width: '100%' }}
                            placeholder={tr("例如 300")}
                            disabled={!scanWorkerEnabled}
                          />
                        </Form.Item>
                      </Col>
                    </Row>
                  </>
                );
              }}
            </Form.Item>
          </ProCard>

          <ProCard variant="outlined" className="tm-system-settings__footer">
            <Button type="primary" htmlType="submit" disabled={!dirty || failed} loading={loading || saving} icon={<SaveOutlined />}>{tr("保存设置")}</Button>
          </ProCard>
        </Form>
      </div>
  );

  return (
    <TmPageContainer title={PAGE_COPY.systemSettings.title} contentMaxWidth={1200} fluid={false}>
      <Tabs items={[
        { key: 'general', label: tr('站点与告警'), children: general },
        ...(runtime?.runtimeLimits && Object.keys(runtime.runtimeLimits).length ? [{
          key: 'limits', label: tr('运行参数'),
          children: <RuntimeSettings data={runtime} onSaved={setRuntime} />,
        }] : []),
      ]} />
    </TmPageContainer>
  );
}
