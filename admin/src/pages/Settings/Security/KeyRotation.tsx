import { ReloadOutlined, SafetyCertificateOutlined } from '@ant-design/icons';
import type { ProColumns } from '@ant-design/pro-components';
import { Alert, Button, Col, Descriptions, Input, Modal, Progress, Row, Space, Tag, Typography, message } from 'antd';
import { useCallback, useEffect, useRef, useState } from 'react';
import { ErrorAlert, SectionCard, TmProTable } from '@/components/ui';
import { usePermission } from '@/hooks/usePermission';
import { tr, trFormat } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import {
  fetchKeyReferences, fetchKeyRotationJob, fetchKeyRotationProgress, fetchKeyRotationStatus,
  pauseKeyRotation, prepareKeyRotation, resumeKeyRotation, startKeyRotation, verifyKeyRotation,
  type KeyRotationJob, type KeyRotationStatus, type SecretReferenceCount,
} from '@/services/security';
import { PERMISSIONS } from '@/utils/permission';

const { Paragraph, Text } = Typography;
const ROTATION_PREPARE_PHRASE = 'ROTATE-KEYS-DRY-RUN';
const ROTATION_START_PHRASE = 'ROTATE-KEYS-START';

const ROTATION_STATUS_LABEL: Record<string, { text: string; color: string }> = {
  prepared: { get text() { return tr("已准备"); }, color: 'default' },
  dry_run_completed: { get text() { return tr("预检完成"); }, color: 'processing' },
  running: { get text() { return tr("运行中"); }, color: 'processing' },
  paused: { get text() { return tr("已暂停"); }, color: 'warning' },
  completed: { get text() { return tr("已完成"); }, color: 'success' },
  completed_with_warning: { get text() { return tr("完成（有警告）"); }, color: 'warning' },
  failed: { get text() { return tr("失败"); }, color: 'error' },
  verification_pending: { get text() { return tr("待验证"); }, color: 'warning' },
  verified: { get text() { return tr("已验证"); }, color: 'success' },
};

export default function KeyRotation() {
  useLanguage();
  const { user, can } = usePermission();
  const canRotateKeys = user?.role === 'admin' && can(PERMISSIONS.SECURITY_KEY_ROTATE);
  const [rotationStatus, setRotationStatus] = useState<KeyRotationStatus | null>(null);
  const [rotationJob, setRotationJob] = useState<KeyRotationJob | null>(null);
  const [keyReferences, setKeyReferences] = useState<SecretReferenceCount[]>([]);
  const [rotationLoading, setRotationLoading] = useState(false);
  const [prepareOpen, setPrepareOpen] = useState(false);
  const [startOpen, setStartOpen] = useState(false);
  const [confirmPhrase, setConfirmPhrase] = useState('');
  const rotationPollRef = useRef<number | null>(null);

  const [failed, setFailed] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const pending = useRef(false);
  const active = useRef(false);

  const loadRotation = useCallback(async () => {
    if (!canRotateKeys) {
      setRotationStatus(null);
      setRotationJob(null);
      setKeyReferences([]);
      return;
    }
    setRotationLoading(true);
    setFailed(false);
    try {
      const [status, refs] = await Promise.all([fetchKeyRotationStatus(), fetchKeyReferences()]);
      setRotationStatus(status);
      setKeyReferences(refs.items || []);
    } catch {
      setFailed(true);
    } finally {
      setRotationLoading(false);
    }
  }, [canRotateKeys]);

  const pollRotationJob = useCallback(async (jobId: string) => {
    if (!active.current) return;
    if (rotationPollRef.current != null) window.clearTimeout(rotationPollRef.current);
    try {
      const job = await fetchKeyRotationProgress(jobId);
      if (!active.current) return;
      setRotationJob(job);
      if (job.status === 'running') {
        rotationPollRef.current = window.setTimeout(() => {
          void pollRotationJob(jobId);
        }, 3000);
      }
    } catch {
      if (active.current) message.error(tr('密钥轮换状态加载失败'));
    }
  }, []);

  useEffect(() => {
    active.current = canRotateKeys;
    void loadRotation();
    return () => {
      active.current = false;
      if (rotationPollRef.current != null) window.clearTimeout(rotationPollRef.current);
    };
  }, [canRotateKeys, loadRotation]);

  const rotationProgressPercent = rotationJob && rotationJob.totalRecords > 0
    ? Math.min(100, Math.round((rotationJob.processedRecords / rotationJob.totalRecords) * 100)) : 0;

  const keyRefColumns: ProColumns<SecretReferenceCount>[] = [
    { title: tr("表"), dataIndex: 'tableName', width: 140 },
    { title: tr("字段"), dataIndex: 'fieldName', width: 140 },
    { title: tr('密钥标识'), dataIndex: 'keyId', width: 120, ellipsis: true },
    { title: tr("引用数"), dataIndex: 'referenceCount', width: 90 },
    {
      title: tr("解密失败"),
      dataIndex: 'decryptFailures',
      width: 90,
      render: (v) => (Number(v) > 0 ? <Text type="danger">{v}</Text> : v),
    },
    { title: tr("未知格式"), dataIndex: 'unknownFormat', width: 90 },
  ];

  const runAction = async (action: () => Promise<void>) => {
    if (pending.current || !canRotateKeys) return;
    pending.current = true;
    setSubmitting(true);
    try {
      await action();
    } catch (error) {
      message.error((error as Error)?.message || tr('操作失败，请重试'));
    } finally {
      pending.current = false;
      setSubmitting(false);
    }
  };

  const submitRotation = () => {
    if (confirmPhrase !== (prepareOpen ? ROTATION_PREPARE_PHRASE : ROTATION_START_PHRASE)) return;
    void runAction(async () => {
      if (prepareOpen) {
        setRotationStatus(await prepareKeyRotation(confirmPhrase));
        message.success(tr('密钥轮换预检完成'));
        setPrepareOpen(false);
      } else {
        const job = await startKeyRotation(confirmPhrase);
        setRotationJob(job);
        message.success(tr('密钥轮换任务已启动'));
        setStartOpen(false);
        if (job.id) void pollRotationJob(job.id);
        await loadRotation();
      }
      setConfirmPhrase('');
    });
  };

  return (
    <>
      <SectionCard
        title={tr("主密钥轮换")}
        headerExtra={
          <Space wrap>
            <Button disabled={!canRotateKeys || submitting} onClick={() => setPrepareOpen(true)}>{tr("预检（Dry Run）")}</Button>
            <Button disabled={!canRotateKeys || submitting} danger onClick={() => setStartOpen(true)}>{tr("启动轮换")}</Button>
            <Button disabled={!canRotateKeys || submitting} icon={<ReloadOutlined aria-hidden />} onClick={() => void loadRotation()} loading={rotationLoading}>{tr("刷新")}</Button>
          </Space>
        }
      >
        {!canRotateKeys ? <Alert type="info" showIcon message={tr("仅全局系统管理员可管理密钥轮换")} /> : null}
        {canRotateKeys && failed ? <ErrorAlert title={tr('密钥轮换状态加载失败')} /> : null}
        {canRotateKeys && !failed && rotationStatus ? (
          <Descriptions size="small" column={{ xs: 1, sm: 2, md: 3 }} style={{ marginBottom: 16 }}>
            <Descriptions.Item label={tr("当前密钥标识")}>{rotationStatus.activeKeyId}</Descriptions.Item>
            <Descriptions.Item label={tr("待重加密")}>{rotationStatus.pendingReencrypt}</Descriptions.Item>
            <Descriptions.Item label={tr("历史密钥数")}>{rotationStatus.previousKeyCount}</Descriptions.Item>
          </Descriptions>
        ) : null}

        {canRotateKeys && rotationJob ? (
          <div style={{ marginBottom: 16 }}>
            <Space wrap style={{ marginBottom: 8 }}>
              <Text strong>{tr("当前任务")}</Text>
              <Tag color={ROTATION_STATUS_LABEL[rotationJob.status]?.color || 'default'}>
                {ROTATION_STATUS_LABEL[rotationJob.status]?.text || rotationJob.status}
              </Tag>
              <Text type="secondary">{rotationJob.id}</Text>
            </Space>
            <Progress percent={rotationProgressPercent} status={rotationJob.status === 'failed' ? 'exception' : 'active'} />
            <Row gutter={16} style={{ marginTop: 8 }}>
              <Col>
                <Text type="secondary">{trFormat("已处理 {value0} / {value1}，成功 {value2}，跳过 {value3}，失败 {value4}", { value0: rotationJob.processedRecords, value1: rotationJob.totalRecords, value2: rotationJob.reencryptedRecords, value3: rotationJob.skippedRecords, value4: rotationJob.failedRecords })}</Text>
              </Col>
            </Row>
            <Space className="tm-action-space" style={{ marginTop: 12 }} wrap>
              {rotationJob.status === 'running' ? (
                <Button
                  disabled={submitting}
                  onClick={() => void runAction(async () => {
                    await pauseKeyRotation(rotationJob.id);
                    message.success(tr("已暂停"));
                    const job = await fetchKeyRotationJob(rotationJob.id);
                    setRotationJob(job);
                  })}
                >{tr("暂停")}</Button>
              ) : null}
              {rotationJob.status === 'paused' ? (
                <Button
                  type="primary"
                  disabled={submitting}
                  onClick={() => void runAction(async () => {
                    await resumeKeyRotation(rotationJob.id);
                    message.success(tr("已恢复"));
                    void pollRotationJob(rotationJob.id);
                  })}
                >{tr("恢复")}</Button>
              ) : null}
              <Button
                icon={<SafetyCertificateOutlined aria-hidden />}
                disabled={submitting}
                onClick={() => void runAction(async () => {
                  const res = await verifyKeyRotation(rotationJob.id);
                  if (res.ok) message.success(tr("验证通过"));
                  else message.error(tr("验证未通过"));
                  const job = await fetchKeyRotationJob(rotationJob.id);
                  setRotationJob(job);
                })}
              >{tr("验证轮换")}</Button>
            </Space>
          </div>
        ) : null}

        {canRotateKeys && !failed && !rotationLoading && !keyReferences.length ? (
          <Text type="secondary">{tr('暂无旧密钥引用')}</Text>
        ) : canRotateKeys && !failed ? (
          <TmProTable<SecretReferenceCount>
            cardProps={false}
            scroll={{ x: 720 }}
            headerTitle={tr("旧密钥引用统计")}
            rowKey={(row) => `${row.tableName}-${row.fieldName}-${row.keyId}-${row.tenantId}`}
            search={false}
            options={false}
            pagination={false}
            loading={rotationLoading}
            dataSource={keyReferences}
            columns={keyRefColumns}
            size="small"
          />
        ) : null}
      </SectionCard>

      <Modal
        title={tr("密钥轮换预检")}
        open={canRotateKeys && prepareOpen}
        onCancel={() => {
          setPrepareOpen(false);
          setConfirmPhrase('');
        }}
        onOk={submitRotation}
        confirmLoading={submitting}
        cancelButtonProps={{ disabled: submitting }}
        closable={!submitting}
        maskClosable={!submitting}
        keyboard={!submitting}
        okButtonProps={{ disabled: confirmPhrase !== ROTATION_PREPARE_PHRASE }}
      >
        <Paragraph type="secondary">{tr("预检不会修改数据，仅统计待重加密的敏感字段数量。请输入确认短语")}<Text code>{ROTATION_PREPARE_PHRASE}</Text>。
        </Paragraph>
        <Input
          disabled={submitting}
          aria-label={tr('请输入确认短语')}
          value={confirmPhrase}
          onChange={(e) => setConfirmPhrase(e.target.value)}
          placeholder={ROTATION_PREPARE_PHRASE}
        />
      </Modal>

      <Modal
        title={tr("启动密钥轮换")}
        open={canRotateKeys && startOpen}
        onCancel={() => {
          setStartOpen(false);
          setConfirmPhrase('');
        }}
        onOk={submitRotation}
        confirmLoading={submitting}
        cancelButtonProps={{ disabled: submitting }}
        closable={!submitting}
        maskClosable={!submitting}
        keyboard={!submitting}
        okButtonProps={{ disabled: confirmPhrase !== ROTATION_START_PHRASE, danger: true }}
        okText={tr("确认启动")}
      >
        <Alert
          type="warning"
          showIcon
          style={{ marginBottom: 12 }}
          message={tr("高风险操作")}
          description={tr("将启动后台重加密任务，期间请避免修改 Master Key 配置。")}
        />
        <Paragraph type="secondary">{tr("请输入确认短语")}<Text code>{ROTATION_START_PHRASE}</Text>。
        </Paragraph>
        <Input
          disabled={submitting}
          aria-label={tr('请输入确认短语')}
          value={confirmPhrase}
          onChange={(e) => setConfirmPhrase(e.target.value)}
          placeholder={ROTATION_START_PHRASE}
        />
      </Modal>
    </>
  );
}
