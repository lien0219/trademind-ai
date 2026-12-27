import { Alert, Checkbox, Descriptions, Form, Input, Modal } from 'antd';
import { useEffect, useRef, useState } from 'react';
import { tr } from '@/i18n';
import { recordPayable, type EntryKind, type PurchasePayable } from '@/services/payables';
import { createProcurementIdempotencyKey } from '@/services/procurement';
import { idempotentCommandKey, type IdempotentCommandKey } from '@/utils/idempotentCommandKey';
import { captureTenantContext, isTenantContextCurrent, isTenantSwitching } from '@/utils/tenantContext';
import { formatSupplierAmount } from '../helpers';
import { minorUnits } from './evidence';
import { actions } from './labels';

type Props = { row: PurchasePayable; kind: EntryKind; onCancel: () => void; onReload: () => void };

export default function EntryModal({ row, kind, onCancel, onReload }: Props) {
  const [amount, setAmount] = useState('');
  const [reference, setReference] = useState('');
  const [dueDate, setDueDate] = useState('');
  const [occurredOn, setOccurredOn] = useState('');
  const today = new Date().toISOString().slice(0, 10);
  const [confirmed, setConfirmed] = useState(false);
  const [saving, setSaving] = useState(false);
  const [failed, setFailed] = useState(false);
  const lock = useRef(false);
  const active = useRef(true);
  const [scope] = useState(captureTenantContext);
  const command = useRef<IdempotentCommandKey>();
  useEffect(() => { active.current = true; return () => { active.current = false; }; }, []);
  const current = () => active.current && !isTenantSwitching() && isTenantContextCurrent(scope);
  const target = kind === 'reverse' ? row.entries?.find((entry) => entry.id === row.reversibleId) : undefined;
  const minor = kind === 'reverse' ? target?.amountMinor : minorUnits(amount.trim());
  const max = kind === 'confirm' ? row.receivedMinor : row.outstandingMinor;
  const validAmount = minor != null && (kind === 'reverse' || (max != null && BigInt(minor) <= BigInt(max) &&
    (kind === 'confirm' || minor !== '0')));
  const balance = validAmount && minor != null && row.receivedMinor != null && row.returnedMinor != null &&
    !(kind === 'reverse' && target?.kind === 'confirm')
    ? BigInt(row.receivedMinor) - BigInt(row.returnedMinor) - BigInt(row.paidMinor ?? '0')
      + (kind === 'reverse' ? BigInt(minor) : -BigInt(minor)) : undefined;
  const ref = reference.trim().toUpperCase();
  const validRef = /^[A-Z0-9][A-Z0-9._/-]{0,63}$/.test(ref);
  const canSubmit = validAmount && validRef && (kind !== 'confirm' || /^\d{4}-\d\d-\d\d$/.test(dueDate)) &&
    (kind !== 'payment' || (/^\d{4}-\d\d-\d\d$/.test(occurredOn) && occurredOn >= '1900-01-01' && occurredOn <= today)) && confirmed && !failed;
  const submit = async () => {
    if (!canSubmit || !current() || lock.current || !row.version || minor == null) return;
    const body = { kind, amountMinor: minor, reference: ref, currency: row.currency,
      occurredOn: kind === 'payment' ? occurredOn : undefined, dueDate: kind === 'confirm' ? dueDate : undefined, reverses: target?.id, expectedVersion: row.version };
    lock.current = true;
    setSaving(true);
    try {
      command.current = idempotentCommandKey(command.current, 'payable', body, createProcurementIdempotencyKey);
      const result = await recordPayable(row.purchaseOrderId, { ...body, idempotencyKey: command.current.key });
      if (!current()) return;
      if (result?.purchaseOrderId !== row.purchaseOrderId || !result.id || result.kind !== kind ||
          result.reference !== ref || result.amountMinor !== minor || result.currency !== row.currency ||
          result.occurredOn !== body.occurredOn || result.dueDate !== body.dueDate || result.reverses !== body.reverses) {
        setFailed(true);
        return;
      }
      onReload();
    } catch {
      if (current()) setFailed(true);
    } finally {
      lock.current = false;
      if (current()) setSaving(false);
    }
  };
  return <Modal open title={actions[kind]()} confirmLoading={saving} closable={!saving} maskClosable={false} keyboard={!saving}
    onOk={() => void submit()} onCancel={() => { if (!lock.current) { if (failed) onReload(); else onCancel(); } }} okText={tr('确认登记')}
    okButtonProps={{ disabled: !canSubmit, danger: kind === 'reverse' }} cancelButtonProps={{ disabled: saving }}>
    <div className="tm-payable">
      <Alert type="warning" showIcon message={tr('仅登记已核实的本地凭据，不发起付款或退款。')} />
      <Descriptions size="small" column={1}>
        <Descriptions.Item label={tr('采购单号')}>{row.purchaseOrderNo}</Descriptions.Item>
        {target ? <Descriptions.Item label={tr('冲正原记录')}>{actions[target.kind]()} · {target.reference} · {formatSupplierAmount(target.amountMinor, row.currency)}</Descriptions.Item>
          : <Descriptions.Item label={kind === 'confirm' ? tr('收货原额') : tr('未付余额')}>{formatSupplierAmount(max ?? '', row.currency)}</Descriptions.Item>}
        {balance != null && <Descriptions.Item label={balance < 0n ? tr('登记后多付') : tr('登记后未付')}>
          <strong>{formatSupplierAmount((balance < 0n ? -balance : balance).toString(), row.currency)}</strong>
        </Descriptions.Item>}
      </Descriptions>
      {target?.kind === 'confirm' && <Alert type="warning" showIcon message={tr('冲正期初后，此单将重新待确认，不再计入欠款。')} />}
      <Form layout="vertical" disabled={saving || failed} component="div">
        {kind !== 'reverse' && <Form.Item required label={kind === 'confirm' ? tr('期初已付金额') : tr('本次已付金额')} htmlFor="payable-amount"
          validateStatus={amount && !validAmount ? 'error' : undefined} help={amount && !validAmount ? tr('请检查金额上限及两位小数。') : undefined}>
          <Input id="payable-amount" prefix={row.currency} inputMode="decimal" maxLength={20} value={amount}
            onChange={(event) => { setConfirmed(false); setAmount(event.target.value); }} />
        </Form.Item>}
        {kind === 'confirm' && <Form.Item required label={tr('约定到期日（UTC）')} htmlFor="payable-due">
          <Input id="payable-due" type="date" min="1900-01-01" max="9999-12-31" value={dueDate}
            onChange={(event) => { setConfirmed(false); setDueDate(event.target.value); }} />
        </Form.Item>}
        {kind === 'payment' && <Form.Item required htmlFor="payment-occurred" label={tr('实际发生日（UTC）')}>
          <Input id="payment-occurred" type="date" min="1900-01-01" max={today} value={occurredOn}
            onChange={(event) => { setConfirmed(false); setOccurredOn(event.target.value); }} />
        </Form.Item>}
        <Form.Item required label={tr('凭据编号')} htmlFor="payable-reference"
          extra={tr('企业内唯一，仅填字母、数字或 . _ / -，不填银行账号。')} validateStatus={reference && !validRef ? 'error' : undefined}>
          <Input id="payable-reference" value={reference} maxLength={64} autoComplete="off"
            onChange={(event) => { setConfirmed(false); setReference(event.target.value); }} />
        </Form.Item>
        <Checkbox checked={confirmed} onChange={(e) => setConfirmed(e.target.checked)}>
          {kind === 'confirm' ? tr('已核对全部历史付款，未付时明确填 0。') : tr('已核对原始凭据及金额。')}
        </Checkbox>
      </Form>
      {failed && <Alert type="error" showIcon message={tr('登记结果未确认，请关闭后核对台账，勿重复登记。')} />}
    </div>
  </Modal>;
}
