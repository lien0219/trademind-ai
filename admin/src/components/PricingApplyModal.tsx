import { usePermission } from '@/hooks/usePermission';
import { PERMISSIONS } from '@/utils/permission';
import { createTenantReadGuard } from '@/utils/tenantAsync';
import { apiErrorReason } from '@/services/request';
import { useLanguage } from '@/i18n/useLanguage';
import { tr, trFormat } from '@/i18n';
import { Alert, Button, Checkbox, Form, InputNumber, Modal, Select, Space, Table, Tag, Typography, message } from 'antd';
import { useEffect, useMemo, useRef, useState } from 'react';
import {
  applyProductPricing,
  batchApplyProductPricing,
  type PricingApplySummary,
  type PricingPreviewLine,
  type PricingRule,
} from '@/services/pricing';

type Props = {
  open: boolean;
  onClose: () => void;
  onApplied?: () => void;
  mode: 'product' | 'batch';
  productId?: string;
  productIds?: string[];
  listFilters?: { status?: string; source?: string; keyword?: string };
};

type RuleFields = PricingRule & { platform: string };
const defaults: RuleFields = {
  platform: 'tiktok', costSource: 'collected', markupType: 'percent',
  markupPercent: 30, markupAmount: 0, markupMultiplier: 1.5, shippingCost: 0,
  shippingCostPerWeight: 0, platformCommissionPercent: 0, minProfit: 0,
  minMarginPercent: 10, exchangeRate: 1, roundingMode: '.99',
};

function pricingError(error: unknown, fallback: string) {
  const reason = apiErrorReason(error);
  if (reason === 'pricing preview changed') return tr('定价依据已变化，请重新试算');
  if (reason === 'invalid or oversized pricing selection') return tr('请核对定价范围或减少商品数量后重试。');
  return error instanceof Error ? error.message : fallback;
}

function priceIssue(row: PricingPreviewLine) {
  if (row.placeholder) return tr('待核对规格');
  if (!row.currency?.trim()) return tr('未填写商品币种');
  if (!['manual', 'sku_cost', 'current_price'].includes(row.costBasis)) return tr('缺少定价依据');
  if (row.belowProtection || !Number.isFinite(row.calculatedPrice) || row.calculatedPrice <= 0) return tr('未达到价格保护要求');
  return '';
}

function hasCostEvidence(row: PricingPreviewLine) {
  return !!row.currency && !row.placeholder && (row.costBasis === 'manual' || row.costBasis === 'sku_cost');
}

function amount(value?: number) {
  return typeof value === 'number' && Number.isFinite(value) ? value.toFixed(2) : '—';
}

export default function PricingApplyModal(props: Props) {
  // A change of scope discards the entire preview, including the confirmation checkbox.
  const { open, mode, productId, productIds, listFilters } = props;
  const { status, source, keyword } = listFilters ?? {};
  const key = JSON.stringify([mode, productId, productIds, status, source, keyword]);
  return open ? <PricingSession key={key} {...props} listFilters={{ status, source, keyword }} /> : null;
}

function PricingSession({ open, onClose, onApplied, mode, productId, productIds, listFilters }: Props) {
  useLanguage();
  const { can, readonly } = usePermission();
  const canApply = !readonly && can(PERMISSIONS.PRODUCT_WRITE);
  const [form] = Form.useForm<RuleFields>();
  const [step, setStep] = useState<'form' | 'preview' | 'done'>('form');
  const [loading, setLoading] = useState(false);
  const [preview, setPreview] = useState<PricingPreviewLine[]>([]);
  const [summary, setSummary] = useState<PricingApplySummary | null>(null);
  const [checked, setChecked] = useState<{ fields: RuleFields; revision: string }>();
  const [confirmApply, setConfirmApply] = useState(false);
  const [allVisible, setAllVisible] = useState(false);
  const guard = useMemo(createTenantReadGuard, []);
  const busy = useRef(false);
  useEffect(() => () => guard.invalidate(), [guard]);
  const unfiltered = mode === 'batch' && !productIds?.length &&
    ![listFilters?.keyword, listFilters?.status, listFilters?.source].some((v) => v?.trim());
  const blocked = !checked || !preview.length || preview.some((row) => !!priceIssue(row));
  const hasFallback = preview.some((row) => row.costBasis === 'current_price');

  const request = async (fields: RuleFields, revision?: string) => {
    const { platform, ...rule } = fields;
    const body = { platform, rule, confirm: Boolean(revision), previewRevision: revision };
    if (mode === 'product') {
      if (!productId) throw new Error(tr('无效的商品 ID'));
      return applyProductPricing(productId, body);
    }
    if (unfiltered && !allVisible) throw new Error(tr('请先勾选商品'));
    return batchApplyProductPricing({
      ...body, productIds: productIds?.length ? [...productIds] : undefined,
      filters: productIds?.length ? undefined : listFilters, confirmAll: unfiltered && allVisible,
    });
  };

  const back = () => {
    setChecked(undefined);
    setConfirmApply(false);
    setPreview([]);
    setStep('form');
  };

  const runPreview = async (fields: RuleFields) => {
    if (step !== 'form' || busy.current || (unfiltered && !allVisible)) return;
    busy.current = true;
    const current = guard.begin();
    setLoading(true);
    try {
      const result = await request(fields);
      if (!current()) return;
      if (!result?.skuCount) {
        message.warning(tr('没有可计算的商品规格'));
        return;
      }
      if (!result.previewRevision || !Array.isArray(result.preview) || result.preview.length !== result.skuCount || result.preview.some((row) => !row?.productSkuId || !row.productId)) throw new Error(tr('试算失败'));
      setChecked({ fields, revision: result.previewRevision });
      setPreview(result.preview);
      setConfirmApply(false);
      setStep('preview');
    } catch (error) {
      if (current()) message.error(pricingError(error, tr('试算失败')));
    } finally {
      busy.current = false;
      if (current()) setLoading(false);
    }
  };

  const runApply = async () => {
    if (busy.current || !canApply || !confirmApply || blocked || !checked) return;
    busy.current = true;
    const current = guard.begin();
    setLoading(true);
    try {
      const result = await request(checked.fields, checked.revision);
      if (!current()) return;
      setSummary(result);
      setStep('done');
      message.success(trFormat('已更新 {count} 个商品规格的销售价', { count: result.updated ?? 0 }));
      onApplied?.();
    } catch (error) {
      if (!current()) return;
      back();
      message.error(pricingError(error, tr('应用失败')));
    } finally {
      busy.current = false;
      if (current()) setLoading(false);
    }
  };

  return (
    <Modal
      title={mode === 'product' ? tr("应用定价规则") : tr("批量设置发布价")}
      open={open}
      onCancel={() => { if (!loading) onClose(); }}
      closable={!loading}
      width="min(1080px, calc(100vw - 32px))"
      destroyOnHidden
      footer={
        step === 'form' ? (
          <Space size="middle" className="tm-action-space">
            <Button disabled={loading} onClick={onClose}>{tr("取消")}</Button>
            <Button type="primary" loading={loading} disabled={unfiltered && !allVisible} onClick={() => form.submit()}>
              {tr("预览试算")}
            </Button>
          </Space>
        ) : step === 'preview' ? (
          <Space size="middle" className="tm-action-space">
            <Button disabled={loading} onClick={back}>{tr("返回修改")}</Button>
            <Button type="primary" loading={loading} disabled={!canApply || !confirmApply || blocked} onClick={() => void runApply()}>
              {tr("确认应用")}
            </Button>
          </Space>
        ) : (
          <Button type="primary" onClick={onClose}>
            {tr("关闭")}
          </Button>
        )
      }
    >
      <div hidden={step !== 'form'}>
          <Alert
            type="info"
            showIcon
            style={{ marginBottom: 16 }}
            message={tr("仅更新本地商品规格销售价，不会自动刊登到平台")}
          />
          {unfiltered && (
            <Checkbox disabled={loading} checked={allVisible} onChange={(e) => setAllVisible(e.target.checked)}>
              {tr('试算全部可见商品')}
            </Checkbox>
          )}
          <Form form={form} layout="vertical" initialValues={defaults} onFinish={runPreview} disabled={loading}
            style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(min(100%, 280px), 1fr))', columnGap: 20 }}>
            <Form.Item name="platform" label={tr("目标平台（用于读取平台默认加价）")} rules={[{ required: true }]}>
              <Select
                options={[
                  { label: 'TikTok', value: 'tiktok' },
                  { label: 'Shopee', value: 'shopee' },
                  { label: 'Lazada', value: 'lazada' },
                  { label: 'Amazon', value: 'amazon' },
                ]}
              />
            </Form.Item>
            <Form.Item name="markupType" label={tr("加价方式")} rules={[{ required: true }]}>
              <Select
                options={[
                  { label: tr("百分比加价"), value: 'percent' },
                  { label: tr("固定金额加价"), value: 'fixed' },
                  { label: tr("倍率加价"), value: 'multiplier' },
                  { label: tr("不加价"), value: 'none' },
                ]}
              />
            </Form.Item>
            <Form.Item name="costSource" label={tr("成本价来源")} rules={[{ required: true }]}>
              <Select
                options={[
                  { label: tr("采集价格 / 规格成本价"), value: 'collected' },
                  { label: tr("手动填写"), value: 'manual' },
                ]}
              />
            </Form.Item>
            <Form.Item name="manualCostPrice" label={tr('手动成本价')} dependencies={['costSource']}
              rules={[({ getFieldValue }) => ({ required: getFieldValue('costSource') === 'manual', type: 'number', min: 0 })]}>
              <InputNumber min={0} precision={2} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item name="markupPercent" label={tr("加价比例（%）")}>
              <InputNumber min={0} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item name="markupAmount" label={tr("固定加价金额")}>
              <InputNumber min={0} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item name="markupMultiplier" label={tr("倍率加价")}>
              <InputNumber min={0} step={0.1} precision={2} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item name="shippingCost" label={tr("固定运费成本")}>
              <InputNumber min={0} precision={2} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item name="weight" label={tr("商品重量（可选）")}>
              <InputNumber min={0} precision={3} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item name="shippingCostPerWeight" label={tr("按重量运费单价")}>
              <InputNumber min={0} precision={2} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item name="platformCommissionPercent" label={tr("平台佣金（%）")}>
              <InputNumber min={0} max={95} precision={2} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item name="exchangeRate" label={tr("汇率（CNY → 目标币种）")}>
              <InputNumber min={0.0001} precision={6} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item name="minProfit" label={tr("最低利润保护")}>
              <InputNumber min={0} precision={2} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item name="minMarginPercent" label={tr("最低利润率保护（%）")}>
              <InputNumber min={0} max={95} precision={2} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item name="minPublishPrice" label={tr("最低发布价（可选，覆盖规格级保护）")}>
              <InputNumber min={0} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item name="roundingMode" label={tr("尾数规则")}>
              <Select
                options={[
                  { label: tr("不处理"), value: 'none' },
                  { label: tr("取整"), value: 'integer' },
                  { label: '.9', value: '.9' },
                  { label: '.99', value: '.99' },
                  { label: '.95', value: '.95' },
                  { label: '9.99', value: '9.99' },
                  { label: '19.90', value: '19.90' },
                ]}
              />
            </Form.Item>
          </Form>
      </div>
      {step === 'preview' && (
        <>
          <Typography.Paragraph>{trFormat('共 {count} 个规格', { count: preview.length })}</Typography.Paragraph>
          {hasFallback && <Alert type="warning" showIcon message={tr('部分规格以当前售价试算，不代表采购成本，未展示其预估利润。')} />}
          {blocked && <Alert type="error" showIcon message={tr('请先处理异常规格，再重新试算。')} />}
          <Table<PricingPreviewLine>
            size="small"
            rowKey="productSkuId"
            pagination={{ pageSize: 10 }}
            dataSource={preview}
            scroll={{ x: 1210 }}
            columns={[
              {
                title: tr('规格'), width: 174,
                render: (_, row) => (
                  <Space direction="vertical" size={2}>
                    <Typography.Link target="_blank" rel="noopener noreferrer" href={`/product/drafts/${encodeURIComponent(row.productId)}?tab=skus&section=local-skus`}>
                      {row.skuCode || row.skuName || row.productSkuId}
                    </Typography.Link>
                    {priceIssue(row) && <Tag color="error">{priceIssue(row)}</Tag>}
                  </Space>
                ),
              },
              { title: tr('币种'), dataIndex: 'currency', width: 78 },
              { title: tr('成本依据'), width: 136, render: (_, row) => {
                if (row.costBasis === 'current_price') return <Tag color="warning">{tr('当前价')}</Tag>;
                if (row.costBasis === 'manual') return tr('手动成本价');
                return row.costBasis === 'sku_cost' ? tr('规格成本价') : '—';
              } },
              { title: tr('试算基数'), dataIndex: 'basePrice', width: 94, render: (v, row) => row.costBasis === 'missing' ? '—' : amount(v) },
              { title: tr('运费'), dataIndex: 'shippingCost', width: 90, render: amount },
              { title: tr('含运费成本'), dataIndex: 'landedCost', width: 116, render: (v, row) => row.costBasis === 'missing' ? '—' : amount(v) },
              { title: tr('当前价'), dataIndex: 'currentPrice', width: 94, render: amount },
              { title: tr('计算后'), dataIndex: 'calculatedPrice', width: 96, render: amount },
              { title: tr('佣金'), dataIndex: 'commissionFee', width: 86, render: amount },
              {
                title: tr('预估利润'), width: 100,
                render: (_, row) => !hasCostEvidence(row) ? '—' : (
                  <Typography.Text type={row.estimatedProfit != null && row.estimatedProfit < 0 ? 'danger' : undefined}>
                    {amount(row.estimatedProfit)}
                  </Typography.Text>
                ),
              },
              { title: tr('利润率'), width: 96, render: (_, row) => !hasCostEvidence(row) || row.profitMarginPercent == null ? '—' : `${amount(row.profitMarginPercent)}%` },
              {
                title: tr("差额"),
                dataIndex: 'delta',
                width: 80,
                render: (v, row) => {
                  if (row.currentPrice == null || !Number.isFinite(v)) return '—';
                  const n = Number(v);
                  const color = n > 0 ? 'var(--ant-color-success)' : n < 0 ? 'var(--ant-color-error)' : undefined;
                  return <span style={{ color }}>{n >= 0 ? `+${n.toFixed(2)}` : n.toFixed(2)}</span>;
                },
              },
            ]}
          />
          <Alert
            type="warning"
            showIcon
            style={{ marginTop: 12 }}
            message={
              <Checkbox disabled={loading || blocked || !canApply} checked={confirmApply} onChange={(e) => setConfirmApply(e.target.checked)}>
                {tr("我确认将上述计算结果写入本地规格销售价（不自动刊登）")}
              </Checkbox>
            }
          />
        </>
      )}
      {step === 'done' && summary && (
        <Typography.Paragraph>
          {tr("已更新")} <Typography.Text strong>{summary.updated ?? 0}</Typography.Text> / {summary.skuCount ?? 0} {tr("个规格。")}
        </Typography.Paragraph>
      )}
    </Modal>
  );
}
