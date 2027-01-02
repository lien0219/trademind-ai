import { ReloadOutlined, TagOutlined } from '@ant-design/icons';
import { Button, message } from 'antd';
import { useEffect, useRef, useState } from 'react';
import { tr, trFormat } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import { getLatestVersion } from '@/services/version';

declare const __TM_ADMIN_VERSION__: string;
const noticeKey = 'admin-version-check';

export default function AppVersion() {
  useLanguage();
  const pending = useRef<AbortController>();
  const [checking, setChecking] = useState(false);
  const checkLabel = tr('检查更新');

  useEffect(() => () => pending.current?.abort(), []);

  async function checkVersion() {
    if (pending.current) return;
    const controller = new AbortController();
    pending.current = controller;
    setChecking(true);
    try {
      const latest = await getLatestVersion(controller.signal);
      if (controller.signal.aborted) return;
      if (latest === __TM_ADMIN_VERSION__) {
        message.success({ key: noticeKey, content: tr('已是最新版本') });
      } else {
        message.info({ key: noticeKey, content: trFormat('最新正式版：v{version}', { version: latest }), duration: 6 });
      }
    } catch {
      if (!controller.signal.aborted) {
        message.error({ key: noticeKey, content: tr('获取最新版本失败，请稍后重试') });
      }
    } finally {
      pending.current = undefined;
      if (!controller.signal.aborted) setChecking(false);
    }
  }

  return (
    <div className="tm-app-sider-footer__version">
      <TagOutlined aria-hidden="true" />
      <span className="tm-app-sider-footer__version-number" title={tr('当前版本')}>
        v{__TM_ADMIN_VERSION__}
      </span>
      <Button
        type="text"
        icon={<ReloadOutlined />}
        aria-label={checkLabel}
        title={checkLabel}
        loading={checking}
        disabled={checking}
        onClick={checkVersion}
      />
    </div>
  );
}
