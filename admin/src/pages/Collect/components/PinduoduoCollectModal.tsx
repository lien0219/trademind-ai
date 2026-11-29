import { useLanguage } from '@/i18n/useLanguage';
import { tr } from '@/i18n';
import { Alert, Button, Form, Input, Modal, Space, Switch, Typography, message } from 'antd';
import { useEffect, useMemo, useState } from 'react';
import { PinduoduoLoginPanel } from '@/pages/Collect/components/PinduoduoLoginPanel';
import type { ProviderPinduoduoAuthStatus } from '@/services/collectAuth';
import { createCollectTask } from '@/services/collectTasks';
import { COLLECT_SUCCESS_SHOP_HINT } from '@/constants/copywriting';
import { mapCollectErrorMessage } from '@/constants/collectErrors';
import {
  classifyPinduoduoUrl,
  isPinduoduoCollectSupportedUrl,
  hasPinduoduoLoginContext,
  pinduoduoUrlHint,
} from '@/utils/pinduoduoUrl';

type Props = {
  open: boolean;
  onClose: () => void;
  onSubmitted?: () => void;
};

export function PinduoduoCollectModal({ open, onClose, onSubmitted }: Props) {
  useLanguage();
  const [form] = Form.useForm<{ url: string }>();
  const url = Form.useWatch('url', form);
  const [submitting, setSubmitting] = useState(false);
  const [useBrowserProfile, setUseBrowserProfile] = useState(false);
  const [authStatus, setAuthStatus] = useState<ProviderPinduoduoAuthStatus | null>(null);

  useEffect(() => {
    if (!open) {
      form.resetFields();
      setUseBrowserProfile(false);
      setAuthStatus(null);
    }
  }, [open, form]);

  const urlHint = useMemo(() => {
    const u = url?.trim();
    if (!u) return null;
    return pinduoduoUrlHint(u);
  }, [url]);

  const urlType = useMemo(() => classifyPinduoduoUrl(url?.trim() ?? ''), [url]);
  const canSubmit = isPinduoduoCollectSupportedUrl(url?.trim() ?? '');

  const loginNotReady = useBrowserProfile && (!authStatus || !authStatus.loggedIn);

  const handleSubmit = async () => {
    const vals = await form.validateFields();
    const raw = vals.url?.trim();
    if (!raw) {
      message.warning(tr("请填写商品链接"));
      return;
    }
    if (!canSubmit) {
      message.warning(pinduoduoUrlHint(raw) ?? tr("请输入拼多多商品详情页链接"));
      return;
    }
    setSubmitting(true);
    try {
      await createCollectTask({
        source: 'pinduoduo',
        url: raw,
        useBrowserProfile,
      });
      message.success(COLLECT_SUCCESS_SHOP_HINT, 6);
      onSubmitted?.();
      onClose();
    } catch (e) {
      message.error(tr(mapCollectErrorMessage(e, 'pinduoduo')));
    } finally {
      setSubmitting(false);
    }
  };

  const loginUrl = hasPinduoduoLoginContext(url?.trim()) ? url!.trim() : undefined;

  return (
    <Modal
      title={tr("拼多多采集")}
      open={open}
      onCancel={onClose}
      width={680}
      destroyOnHidden
      footer={
        <Space>
          <Button onClick={onClose}>{tr("取消")}</Button>
          <Button type="primary" loading={submitting} disabled={!canSubmit || loginNotReady} onClick={() => void handleSubmit()}>
            {tr("开始采集")}</Button>
        </Space>
      }
    >
      <Form form={form} layout="vertical">
        <Form.Item
          label={tr("商品链接")}
          name="url"
          rules={[{ required: true, message: tr("请填写拼多多商品链接") }]}
        >
          <Input placeholder={tr("请输入拼多多批发商品详情链接（pifa.pinduoduo.com/goods/detail/?gid=）。")} />
        </Form.Item>
      </Form>
      {urlHint ? (
        <Alert
          type={urlType === 'wholesale_detail' ? 'warning' : 'info'}
          showIcon
          message={urlHint}
          style={{ marginBottom: 12 }}
        />
      ) : null}
      <Space direction="vertical" style={{ width: '100%' }} size="middle">
        <Space>
          <Switch
            aria-label={tr("使用已登录的采集浏览器（可选）")}
            checked={useBrowserProfile}
            onChange={(checked) => {
              setUseBrowserProfile(checked);
              if (!checked) setAuthStatus(null);
            }}
          />
          <Typography.Text>{tr("使用已登录的采集浏览器（可选）")}</Typography.Text>
        </Space>
        {useBrowserProfile ? (
          <PinduoduoLoginPanel loginUrl={loginUrl} onAuthChange={setAuthStatus} />
        ) : null}
        {useBrowserProfile && authStatus && !authStatus.loggedIn ? (
          <Typography.Text type="warning">
            {tr("当前未检测到登录态，任务可能因需要登录而失败，建议先完成登录后再采集。")}</Typography.Text>
        ) : null}
      </Space>
    </Modal>
  );
}
