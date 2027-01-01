import { tr, trFormat } from '@/i18n';
import { apiErrorReason } from '@/services/request';
import {
  batchUpdateStockSettings, previewBatchStockSettings,
  type BatchStockSettingsPreviewPayload, type BatchStockSettingsPreviewResult,
} from '@/services/inventory';
import { Button, Checkbox, Form, InputNumber, Modal, Radio, Typography, message } from 'antd';
import { useCallback, useEffect, useRef, useState } from 'react';

type Thresholds = { warningStock: number; safetyStock: number };
type Props = {
  filter: BatchStockSettingsPreviewPayload;
  selected: string[];
  onSaved: () => void;
  onClose: () => void;
};

function needsConfirmAll(p: BatchStockSettingsPreviewPayload): boolean {
  if (p.productSkuIds?.length) return false;
  if ((p.productId ?? '').trim()) return false;
  if ((p.platform ?? '').trim()) return false;
  if ((p.shopId ?? '').trim()) return false;
  if ((p.keyword ?? '').trim()) return false;
  if ((p.stockStatus ?? '').trim()) return false;
  if (p.onlyPublished) return false;
  if (p.alertTypes?.length) return false;
  if (!p.includeNormal) return false;
  return true;
}

// The parent unmounts the editor on reload or identity change. Freeze its
// arguments once so a subsequent render cannot broaden a fixed selection.
export default function StockSettingsBatchModal(props: Props) {
  const [{ filter, ids }] = useState(() => ({ filter: props.filter, ids: [...new Set(props.selected)] }));
  const [fixed, setFixed] = useState(ids.length > 0);
  const [form] = Form.useForm<Thresholds>();
  const [preview, setPreview] = useState<BatchStockSettingsPreviewResult>();
  const [values, setValues] = useState<Thresholds>();
  const [approved, setApproved] = useState(false);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const generation = useRef(0);
  const submitting = useRef(false);
  const build = useCallback(() => fixed ? { ...filter, productSkuIds: ids } : filter, [filter, fixed, ids]);
  // Both dialogs consume the full count and digest, never the sample titles.
  const readScope = useCallback(() => previewBatchStockSettings({ ...build(), page: 1, pageSize: 1 }), [build]);
  const load = useCallback(async () => {
    if (submitting.current) return;
    const ticket = ++generation.current;
    setPreview(undefined);
    setValues(undefined);
    setApproved(false);
    setLoading(true);
    try {
      const result = await readScope();
      if (ticket !== generation.current) return;
      if (!Number.isSafeInteger(result.matchedCount) || result.matchedCount < 0 ||
          !Number.isInteger(result.batchMaxSize) || result.batchMaxSize < 1 || result.batchMaxSize > 5000 ||
          !/^[a-f0-9]{64}$/.test(result.scopeDigest) || (fixed && result.matchedCount !== ids.length)) {
        message.warning(tr('无法核对最新数据，请刷新后重试'));
        return;
      }
      setPreview(result);
    } catch {
      if (ticket === generation.current) message.error(tr('预览失败'));
    } finally {
      if (ticket === generation.current) setLoading(false);
    }
  }, [readScope, fixed, ids]);
  useEffect(() => {
    void load();
    return () => { ++generation.current; };
  }, [load]);

  const all = needsConfirmAll(build());
  const large = Boolean(preview && preview.matchedCount > preview.batchMaxSize);
  const apply = async () => {
    if (!preview?.matchedCount || !values || submitting.current || (large && !approved)) return;
    const ticket = generation.current;
    submitting.current = true;
    setSaving(true);
    let sent = false;
    try {
      const latest = await readScope();
      if (ticket !== generation.current) return;
      if (latest.scopeDigest !== preview.scopeDigest || latest.matchedCount !== preview.matchedCount ||
          latest.batchMaxSize !== preview.batchMaxSize) {
        message.warning(tr('数据已被更新，请刷新后重试'));
        return;
      }
      sent = true;
      const result = await batchUpdateStockSettings({
        ...build(), ...values, scopeDigest: preview.scopeDigest,
        confirm: true, confirmLarge: large && approved, confirmAll: all,
      });
      if (ticket !== generation.current) return;
      if (result.updatedCount !== preview.matchedCount || result.matchedCount !== result.updatedCount) {
        message.warning(tr('更新结果未确认，请先刷新并核对预警线。'));
        return;
      }
      message.success(trFormat('已更新 {value0} 个规格的预警线', { value0: result.updatedCount }));
      props.onClose();
      props.onSaved();
    } catch (error) {
      if (ticket !== generation.current) return;
      if (apiErrorReason(error) === 'inventory: selected SKU scope changed, refresh the preview') {
        message.warning(tr('数据已被更新，请刷新后重试'));
      } else {
        message.error(sent ? tr('更新结果未确认，请先刷新并核对预警线。') : tr('无法核对最新数据，请刷新后重试'));
      }
    } finally {
      submitting.current = false;
      if (ticket === generation.current) {
        setSaving(false);
        setPreview(undefined);
        setValues(undefined);
        setApproved(false);
      }
    }
  };

  return (
    <>
      <Modal
        open title={filter.productId ? tr('批量设置预警线（本商品）') : tr('批量设置预警线')}
        okText={tr('应用')} okButtonProps={{ disabled: loading || !preview?.matchedCount || !!values }}
        onCancel={() => { if (!submitting.current) props.onClose(); }}
        onOk={async () => {
          const ticket = generation.current;
          const fields = await form.validateFields().catch(() => undefined);
          if (!fields || !preview?.matchedCount || ticket !== generation.current || submitting.current) return;
          if (fields.safetyStock > fields.warningStock) {
            message.error(tr('安全线不能大于预警线'));
            return;
          }
          setApproved(false);
          setValues(fields);
        }}
      >
        <Form form={form} layout="vertical" disabled={!!values} initialValues={{ warningStock: 10, safetyStock: 2 }}>
          <Form.Item label={tr('应用范围')}>
            <Radio.Group value={fixed} onChange={(e) => { setPreview(undefined); setFixed(e.target.value); }}>
              <Radio value={true} disabled={!ids.length}>{trFormat('仅选中行（{value0}）', { value0: ids.length })}</Radio>
              <Radio value={false}>{filter.productId ? tr('本商品全部规格') : tr('当前筛选结果（含列表搜索条件）')}</Radio>
            </Radio.Group>
          </Form.Item>
          <Typography.Paragraph type="secondary">
            {tr('影响数量：')}{loading ? tr('计算中…') : preview ? trFormat('{value0} 个规格', { value0: preview.matchedCount }) : '—'}
            {preview && <span> · {tr('预警线批量修改确认阈值')} {preview.batchMaxSize}</span>}
            <Button type="link" size="small" onClick={() => void load()} loading={loading}>{tr('刷新匹配数')}</Button>
          </Typography.Paragraph>
          <Form.Item name="warningStock" label={tr('预警库存线')} rules={[{ required: true }]}>
            <InputNumber min={0} precision={0} style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item name="safetyStock" label={tr('安全库存线')} rules={[{ required: true }]}>
            <InputNumber min={0} precision={0} style={{ width: '100%' }} />
          </Form.Item>
        </Form>
      </Modal>
      <Modal
        open={!!values} title={tr('确认仅修改预警线？')} okText={tr('确认应用')}
        onOk={apply} confirmLoading={saving} okButtonProps={{ disabled: large && !approved }}
        cancelButtonProps={{ disabled: saving }} closable={!saving} maskClosable={false}
        onCancel={() => { if (!submitting.current) setValues(undefined); }}
      >
        <Typography.Paragraph>
          {trFormat('将修改 {value0} 个规格的预警线和安全线；不会调整本地实际库存、写入库存流水或创建平台同步任务。', { value0: preview?.matchedCount ?? '—' })}
        </Typography.Paragraph>
        {!fixed && <Typography.Paragraph type="warning">{tr('筛选范围按提交时的数据确定，匹配的规格可能变化。')}</Typography.Paragraph>}
        {all && <Typography.Paragraph type="warning">{tr('当前为「含正常规格的全表筛选」，将按全表确认提交。')}</Typography.Paragraph>}
        {large && preview && (
          <Checkbox disabled={saving} checked={approved} onChange={(e) => setApproved(e.target.checked)}>
            {trFormat('超过 {value0} 个规格，确认批量修改', { value0: preview.batchMaxSize })}
          </Checkbox>
        )}
      </Modal>
    </>
  );
}
