import { tr, trFormat } from '@/i18n';
import { usePermission } from '@/hooks/usePermission';
import { permissionScopeKey } from '@/utils/shopActionAccess';
import { useLanguage } from '@/i18n/useLanguage';
import { Link } from '@umijs/renderer-react';
import { ReloadOutlined, SaveOutlined } from '@ant-design/icons';
import { ProCard } from '@ant-design/pro-components';
import { TmPageContainer, TmPageHeaderExtra } from '@/components/ui';
import { Button, Col, Divider, Form, InputNumber, Row, Switch, Typography, message } from 'antd';
import { useCallback, useEffect, useRef, useState } from 'react';
import {
  INVENTORY_ALERT_TOGGLES,
  INVENTORY_ORDER_TOGGLES,
  INVENTORY_PLATFORM_RATE_LIMITS,
} from '@/constants/inventorySettings';
import { INVENTORY_SYNC_BATCH_MAX_SIZE_LABEL } from '@/constants/userFriendly';
import { fetchSettingsList, saveSettingsItems, type SettingPutItem } from '@/services/settings';
import { pickGroup } from '@/utils/settingsForm';

const { Text } = Typography;

const GROUP = 'inventory';

function parseIntField(raw: unknown, fallback: number): number {
  const n = typeof raw === 'number' ? raw : parseInt(String(raw ?? ''), 10);
  if (Number.isNaN(n) || n < 0) return fallback;
  return n;
}

function effectiveWarningLimit(value?: string) {
  const text = value?.trim() || '';
  const n = Number(text);
  return /^\+?\d+$/.test(text) && n >= 1 && n <= 5000 ? n : 500;
}

function truthyStored(v: string | undefined): boolean {
  const s = String(v ?? '')
    .trim()
    .toLowerCase();
  return s === '1' || s === 'true' || s === 'yes' || s === 'on';
}

function buildPutItems(values: Record<string, unknown>): SettingPutItem[] {
  const tenantId = 0;
  const boolStr = (b: unknown) => (b ? 'true' : 'false');
  const syncAfter = boolStr(values.inventory_sync_after_deduct);
  const defWarn = parseIntField(values.default_warning_stock, 5);
  const defSafe = parseIntField(values.default_safety_stock, 0);
  const mismatchTh = parseIntField(values.platform_stock_mismatch_threshold, 0);
  const batchMax = parseIntField(values.inventory_sync_batch_max_size, 500);
  const batchWarn = parseIntField(values.inventory_stock_settings_batch_max_size, 500);
  const rlTiktok = parseIntField(values.inventory_sync_platform_rate_limit_per_minute_tiktok, 60);
  const rlShopee = parseIntField(values.inventory_sync_platform_rate_limit_per_minute_shopee, 60);
  const rlLazada = parseIntField(values.inventory_sync_platform_rate_limit_per_minute_lazada, 60);
  const rlAmazon = parseIntField(values.inventory_sync_platform_rate_limit_per_minute_amazon, 30);
  const rows: SettingPutItem[] = [
    { tenantId, groupKey: GROUP, itemKey: 'default_warning_stock', itemValue: String(defWarn), valueType: 'string', isEncrypted: false, remark: '' },
    { tenantId, groupKey: GROUP, itemKey: 'default_safety_stock', itemValue: String(defSafe), valueType: 'string', isEncrypted: false, remark: '' },
    { tenantId, groupKey: GROUP, itemKey: 'enable_inventory_alerts', itemValue: boolStr(values.enable_inventory_alerts), valueType: 'string', isEncrypted: false, remark: '' },
    { tenantId, groupKey: GROUP, itemKey: 'alert_out_of_stock', itemValue: boolStr(values.alert_out_of_stock), valueType: 'string', isEncrypted: false, remark: '' },
    { tenantId, groupKey: GROUP, itemKey: 'alert_platform_stock_mismatch', itemValue: boolStr(values.alert_platform_stock_mismatch), valueType: 'string', isEncrypted: false, remark: '' },
    { tenantId, groupKey: GROUP, itemKey: 'platform_stock_mismatch_threshold', itemValue: String(mismatchTh), valueType: 'string', isEncrypted: false, remark: '' },
    { tenantId, groupKey: GROUP, itemKey: 'auto_match_order_skus', itemValue: boolStr(values.auto_match_order_skus), valueType: 'string', isEncrypted: false, remark: '' },
    { tenantId, groupKey: GROUP, itemKey: 'auto_deduct_after_sku_match', itemValue: boolStr(values.auto_deduct_after_sku_match), valueType: 'string', isEncrypted: false, remark: '' },
    { tenantId, groupKey: GROUP, itemKey: 'auto_deduct_manual_orders', itemValue: boolStr(values.auto_deduct_manual_orders), valueType: 'string', isEncrypted: false, remark: '' },
    { tenantId, groupKey: GROUP, itemKey: 'auto_deduct_platform_orders', itemValue: boolStr(values.auto_deduct_platform_orders), valueType: 'string', isEncrypted: false, remark: '' },
    { tenantId, groupKey: GROUP, itemKey: 'auto_restore_cancelled_orders', itemValue: boolStr(values.auto_restore_cancelled_orders), valueType: 'string', isEncrypted: false, remark: '' },
    { tenantId, groupKey: GROUP, itemKey: 'auto_sync_inventory_after_order_deduct', itemValue: syncAfter, valueType: 'string', isEncrypted: false, remark: '' },
    { tenantId, groupKey: GROUP, itemKey: 'auto_sync_platform_inventory_after_deduct', itemValue: syncAfter, valueType: 'string', isEncrypted: false, remark: '' },
    { tenantId, groupKey: GROUP, itemKey: 'allow_manual_sku_bind_after_deduct', itemValue: boolStr(values.allow_manual_sku_bind_after_deduct), valueType: 'string', isEncrypted: false, remark: '' },
    { tenantId, groupKey: GROUP, itemKey: 'allow_negative_stock', itemValue: boolStr(values.allow_negative_stock), valueType: 'string', isEncrypted: false, remark: '' },
    { tenantId, groupKey: GROUP, itemKey: 'inventory_sync_batch_max_size', itemValue: String(batchMax), valueType: 'string', isEncrypted: false, remark: '' },
    {
      tenantId,
      groupKey: GROUP,
      itemKey: 'inventory_stock_settings_batch_max_size',
      itemValue: String(batchWarn),
      valueType: 'string',
      isEncrypted: false,
      remark: '',
    },
    {
      tenantId,
      groupKey: GROUP,
      itemKey: 'inventory_sync_platform_rate_limit_enabled',
      itemValue: boolStr(values.inventory_sync_platform_rate_limit_enabled),
      valueType: 'string',
      isEncrypted: false,
      remark: '',
    },
    {
      tenantId,
      groupKey: GROUP,
      itemKey: 'inventory_sync_platform_rate_limit_per_minute_tiktok',
      itemValue: String(rlTiktok),
      valueType: 'string',
      isEncrypted: false,
      remark: '',
    },
    {
      tenantId,
      groupKey: GROUP,
      itemKey: 'inventory_sync_platform_rate_limit_per_minute_shopee',
      itemValue: String(rlShopee),
      valueType: 'string',
      isEncrypted: false,
      remark: '',
    },
    {
      tenantId,
      groupKey: GROUP,
      itemKey: 'inventory_sync_platform_rate_limit_per_minute_lazada',
      itemValue: String(rlLazada),
      valueType: 'string',
      isEncrypted: false,
      remark: '',
    },
    {
      tenantId,
      groupKey: GROUP,
      itemKey: 'inventory_sync_platform_rate_limit_per_minute_amazon',
      itemValue: String(rlAmazon),
      valueType: 'string',
      isEncrypted: false,
      remark: '',
    },
  ];
  return rows;
}

function SettingsToggleCard({
  name,
  label,
  extra,
  link,
}: {
  name: string;
  label: string;
  extra: string;
  link?: { href: string; text: string };
}) {
  useLanguage();
  return (
    <div className="tm-system-settings__toggle-card">
      <div style={{ display: 'flex', alignItems: 'flex-start', justifyContent: 'space-between', gap: 12 }}>
        <div style={{ flex: 1, minWidth: 0 }}>
          <Text className="tm-system-settings__toggle-label">{tr(label)}</Text>
          <Text type="secondary" className="tm-system-settings__toggle-extra">
            {tr(extra)}
            {link ? (
              <>
                {' '}
                <Link to={link.href}>{tr(link.text)}</Link>
              </>
            ) : null}
          </Text>
        </div>
        <Form.Item name={name} valuePropName="checked" style={{ marginBottom: 0, flexShrink: 0 }}>
          <Switch />
        </Form.Item>
      </div>
    </div>
  );
}

export default function InventorySettingsPage() {
  const { user, readonly, canManageSettings } = usePermission();
  return <InventorySettingsForm key={permissionScopeKey(user)} writable={canManageSettings && !readonly} />;
}

function InventorySettingsForm({ writable }: { writable: boolean }) {
  useLanguage();
  const [form] = Form.useForm();
  const [loading, setLoading] = useState(true);
  const [ready, setReady] = useState(false);
  const [saving, setSaving] = useState(false);
  const generation = useRef(0);
  const submitting = useRef(false);

  const load = useCallback(async () => {
    const ticket = ++generation.current;
    setLoading(true);
    setReady(false);
    try {
      const { items } = await fetchSettingsList();
      if (ticket !== generation.current) return;
      const g = pickGroup(items, GROUP);
      const syncAfter =
        truthyStored(g.auto_sync_inventory_after_order_deduct) ||
        truthyStored(g.auto_sync_platform_inventory_after_deduct);
      const parseN = (s: string | undefined, d: number) => {
        const n = parseInt(String(s ?? '').trim(), 10);
        return Number.isNaN(n) || n < 0 ? d : n;
      };
      form.setFieldsValue({
        default_warning_stock: parseN(g.default_warning_stock, 5),
        default_safety_stock: parseN(g.default_safety_stock, 0),
        enable_inventory_alerts: truthyStored(g.enable_inventory_alerts) || g.enable_inventory_alerts === '' || g.enable_inventory_alerts === undefined,
        alert_out_of_stock: truthyStored(g.alert_out_of_stock) || g.alert_out_of_stock === '' || g.alert_out_of_stock === undefined,
        alert_platform_stock_mismatch:
          truthyStored(g.alert_platform_stock_mismatch) ||
          g.alert_platform_stock_mismatch === '' ||
          g.alert_platform_stock_mismatch === undefined,
        platform_stock_mismatch_threshold: parseN(g.platform_stock_mismatch_threshold, 0),
        auto_match_order_skus:
          g.auto_match_order_skus === '' ? true : truthyStored(g.auto_match_order_skus),
        auto_deduct_after_sku_match: truthyStored(g.auto_deduct_after_sku_match),
        auto_deduct_manual_orders: truthyStored(g.auto_deduct_manual_orders),
        auto_deduct_platform_orders: truthyStored(g.auto_deduct_platform_orders),
        auto_restore_cancelled_orders:
          g.auto_restore_cancelled_orders === '' ? true : truthyStored(g.auto_restore_cancelled_orders),
        inventory_sync_after_deduct: syncAfter,
        allow_manual_sku_bind_after_deduct:
          g.allow_manual_sku_bind_after_deduct === '' ? true : truthyStored(g.allow_manual_sku_bind_after_deduct),
        allow_negative_stock: truthyStored(g.allow_negative_stock),
        inventory_sync_batch_max_size: parseN(g.inventory_sync_batch_max_size, 500),
        inventory_stock_settings_batch_max_size: effectiveWarningLimit(g.inventory_stock_settings_batch_max_size),
        inventory_sync_platform_rate_limit_enabled:
          g.inventory_sync_platform_rate_limit_enabled === ''
            ? true
            : truthyStored(g.inventory_sync_platform_rate_limit_enabled),
        inventory_sync_platform_rate_limit_per_minute_tiktok: parseN(g.inventory_sync_platform_rate_limit_per_minute_tiktok, 60),
        inventory_sync_platform_rate_limit_per_minute_shopee: parseN(g.inventory_sync_platform_rate_limit_per_minute_shopee, 60),
        inventory_sync_platform_rate_limit_per_minute_lazada: parseN(g.inventory_sync_platform_rate_limit_per_minute_lazada, 60),
        inventory_sync_platform_rate_limit_per_minute_amazon: parseN(g.inventory_sync_platform_rate_limit_per_minute_amazon, 30),
      });
      if (!Object.keys(g).length) {
        form.setFieldsValue({
          default_warning_stock: 5,
          default_safety_stock: 0,
          enable_inventory_alerts: true,
          alert_out_of_stock: true,
          alert_platform_stock_mismatch: true,
          platform_stock_mismatch_threshold: 0,
          auto_match_order_skus: true,
          auto_deduct_after_sku_match: false,
          auto_deduct_manual_orders: false,
          auto_deduct_platform_orders: false,
          auto_restore_cancelled_orders: true,
          inventory_sync_after_deduct: false,
          allow_manual_sku_bind_after_deduct: true,
          allow_negative_stock: false,
          inventory_sync_batch_max_size: 500,
          inventory_stock_settings_batch_max_size: 500,
          inventory_sync_platform_rate_limit_enabled: true,
          inventory_sync_platform_rate_limit_per_minute_tiktok: 60,
          inventory_sync_platform_rate_limit_per_minute_shopee: 60,
          inventory_sync_platform_rate_limit_per_minute_lazada: 60,
          inventory_sync_platform_rate_limit_per_minute_amazon: 30,
        });
      }
      setReady(true);
    } catch {
      if (ticket === generation.current) message.error(tr("加载失败"));
    } finally {
      if (ticket === generation.current) setLoading(false);
    }
  }, [form]);

  useEffect(() => {
    void load();
    return () => { ++generation.current; };
  }, [load]);

  const onFinish = async (values: Record<string, unknown>) => {
    if (!writable || !ready || loading || submitting.current) return;
    const ticket = generation.current;
    submitting.current = true;
    setSaving(true);
    try {
      await saveSettingsItems(buildPutItems(values));
      if (ticket !== generation.current) return;
      message.success(tr("已保存"));
      await load();
    } catch {
      if (ticket === generation.current) {
        setReady(false);
        message.error(tr('无法核对最新数据，请刷新后重试'));
      }
    } finally {
      submitting.current = false;
      setSaving(false);
    }
  };

  return (
    <TmPageContainer
      title={tr("库存与订单")}
      extra={
        <TmPageHeaderExtra>
          <Link to="/inventory/effects">{tr("订单库存影响")}</Link>
          <Link to="/inventory/logs">{tr("库存流水")}</Link>
          <Link to="/inventory/alerts">{tr("库存预警")}</Link>
        </TmPageHeaderExtra>
      }
    >
      <div className="tm-system-settings">
        <Form form={form} layout="vertical" onFinish={onFinish} disabled={!writable || !ready || saving}>
          <ProCard
            variant="outlined"
            title={tr("库存预警")}
            className="tm-system-settings__panel"
            extra={
              <Button type="link" icon={<ReloadOutlined />} onClick={() => void load()} disabled={loading || saving}>{tr("重新加载")}</Button>
            }
          >
            <Row gutter={[24, 0]}>
              <Col xs={24} md={12} lg={8}>
                <Form.Item label={tr("新建规格默认预警线")} name="default_warning_stock">
                  <InputNumber min={0} style={{ width: '100%' }} placeholder="5" />
                </Form.Item>
              </Col>
              <Col xs={24} md={12} lg={8}>
                <Form.Item label={tr("新建规格默认安全线")} name="default_safety_stock" extra={tr("0 表示不设置安全库存下限")}>
                  <InputNumber min={0} style={{ width: '100%' }} placeholder="0" />
                </Form.Item>
              </Col>
              <Col xs={24} md={12} lg={8}>
                <Form.Item
                  label={tr("平台库存差异阈值")}
                  name="platform_stock_mismatch_threshold"
                  tooltip={tr("平台与本地库存差值超过此数视为不一致；0 表示必须完全一致")}
                >
                  <InputNumber min={0} style={{ width: '100%' }} placeholder="0" />
                </Form.Item>
              </Col>
            </Row>
            <Divider plain>{tr("预警开关")}</Divider>
            <Row gutter={[12, 12]}>
              {INVENTORY_ALERT_TOGGLES.map((item) => (
                <Col xs={24} sm={12} lg={8} key={item.name}>
                  <SettingsToggleCard name={item.name} label={item.label} extra={item.extra} />
                </Col>
              ))}
            </Row>
          </ProCard>

          <ProCard variant="outlined" title={tr("订单与库存联动")} className="tm-system-settings__panel">
            <Row gutter={[12, 12]}>
              {INVENTORY_ORDER_TOGGLES.map((item) => (
                <Col xs={24} sm={12} lg={8} key={item.name}>
                  <SettingsToggleCard
                    name={item.name}
                    label={item.label}
                    extra={item.extra}
                    link={'link' in item ? item.link : undefined}
                  />
                </Col>
              ))}
            </Row>
          </ProCard>

          <ProCard variant="outlined" title={tr("批量同步与限流")} className="tm-system-settings__panel">
            <Row gutter={[24, 0]}>
              <Col xs={24} md={12}>
                <Form.Item label={INVENTORY_SYNC_BATCH_MAX_SIZE_LABEL} name="inventory_sync_batch_max_size">
                  <InputNumber min={1} max={5000} style={{ width: '100%' }} placeholder="500" />
                </Form.Item>
              </Col>
              <Col xs={24} md={12}>
                <Form.Item
                  label={tr("预警线批量修改确认阈值")}
                  name="inventory_stock_settings_batch_max_size"
                  rules={[{ required: true, type: 'integer', min: 1, max: 5000 }]}
                >
                  <InputNumber precision={0} min={1} max={5000} style={{ width: '100%' }} placeholder="500" />
                </Form.Item>
              </Col>
            </Row>
            <Form.Item label={tr("启用平台节流")} name="inventory_sync_platform_rate_limit_enabled" valuePropName="checked">
              <Switch />
            </Form.Item>
            <Form.Item
              noStyle
              shouldUpdate={(prev, next) =>
                prev.inventory_sync_platform_rate_limit_enabled !== next.inventory_sync_platform_rate_limit_enabled
              }
            >
              {({ getFieldValue }) => {
                const rateLimitEnabled = !!getFieldValue('inventory_sync_platform_rate_limit_enabled');
                return (
                  <>
                    <Row gutter={[16, 0]}>
                      {INVENTORY_PLATFORM_RATE_LIMITS.map((item) => (
                        <Col xs={24} sm={12} md={6} key={item.name}>
                          <Form.Item label={trFormat("{value0} 每分钟配额", { value0: item.label })} name={item.name}>
                            <InputNumber min={1} style={{ width: '100%' }} disabled={!rateLimitEnabled} placeholder="60" />
                          </Form.Item>
                        </Col>
                      ))}
                    </Row>
                  </>
                );
              }}
            </Form.Item>
          </ProCard>

          <ProCard variant="outlined" className="tm-system-settings__footer">
            <Button type="primary" htmlType="submit" disabled={!ready || !writable} loading={loading || saving} icon={<SaveOutlined />}>{tr("保存配置")}</Button>
          </ProCard>
        </Form>
      </div>
    </TmPageContainer>
  );
}
