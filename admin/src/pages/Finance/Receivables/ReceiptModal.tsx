import { Alert, Checkbox, Form, Input, Modal, Select } from 'antd';
import { useEffect, useRef, useState } from 'react';
import { tr } from '@/i18n';
import { recordReceipt, type ReceiptCommand, type ReceiptKind, type Receivable } from '@/services/receivables';
import { captureTenantContext, isTenantContextCurrent, isTenantSwitching } from '@/utils/tenantContext';
import { actions } from './labels';
import { money, parseReceipt } from './evidence';

type Props = { row: Receivable; kind: ReceiptKind; close: (refresh: boolean) => void };
export default function ReceiptModal({ row, kind, close }: Props) {
  const terms = kind === 'confirm' || kind === 'review';
  const target = kind === 'reverse' ? row.entries?.find((item) => item.id === row.lastReceipt) : undefined;
  const [value, setValue] = useState('');
  const [due, setDue] = useState('');
  const [treatment, setTreatment] = useState<ReceiptCommand['refundTreatment']>(row.refundMinor === '0' ? 'none' : undefined);
  const [reference, setReference] = useState('');
  const [occurredOn, setOccurredOn] = useState('');
  const today = new Date().toISOString().slice(0, 10);
  const [confirmed, setConfirmed] = useState(false);
  const [saving, setSaving] = useState(false);
  const [failed, setFailed] = useState(false);
  const [scope] = useState(captureTenantContext);
  const active = useRef(true);
  const lock = useRef(false);
  useEffect(() => { active.current = true; return () => { active.current = false; }; }, []);
  const current = () => active.current && !isTenantSwitching() && isTenantContextCurrent(scope);
  const { currency } = row;
  const minor = target?.amountMinor ?? parseReceipt(value.trim(), currency);
  const gross = BigInt(row.settlementAmountMinor!);
  const net = terms ? gross - (treatment === 'deduct' ? BigInt(row.refundMinor!) : 0n) : BigInt(row.netMinor!);
  const saved = kind === 'confirm' ? 0n : BigInt(terms ? row.installmentsMinor! : row.receivedMinor!);
  const received = minor == null ? null : saved + BigInt(minor) * (target ? -1n : 1n);
  const valid = minor != null && received != null && received >= 0n && received <= BigInt(Number.MAX_SAFE_INTEGER) && net >= 0n &&
    (terms ? BigInt(minor) <= gross || (kind === 'review' && minor === row.openingMinor)
      : minor !== '0' && (kind === 'reverse' ? !!target : received <= net));
  const ref = reference.trim().toUpperCase();
  const validRef = /^[A-Z0-9][A-Z0-9._/-]{0,63}$/.test(ref);
  const ready = valid && validRef && (!terms || (treatment && due >= '1900-01-01' && /^\d{4}-\d\d-\d\d$/.test(due))) &&
    (kind !== 'receipt' || (/^\d{4}-\d\d-\d\d$/.test(occurredOn) && occurredOn >= '1900-01-01' && occurredOn <= today)) && confirmed && !failed;
  const submit = async () => {
    if (!ready || !current() || lock.current || !row.version || !row.canRecord || minor == null) return;
    lock.current = true;
    setSaving(true);
    try {
      const body: ReceiptCommand = {
        kind, shopId: row.shopId, amountMinor: minor, reference: ref, currency, expectedVersion: row.version,
        occurredOn: kind === 'receipt' ? occurredOn : undefined, dueDate: terms ? due : undefined, refundTreatment: terms ? treatment : undefined, reverses: target?.id,
        idempotencyKey: `receipt-${globalThis.crypto?.randomUUID?.() ?? `${Date.now()}-${Math.random().toString(36).slice(2)}`}`,
      };
      const result = await recordReceipt(row.id, body);
      if (!current()) return;
      if (result?.id && result.reconciliationId === row.id && result.kind === kind && result.reference === ref &&
          result.amountMinor === minor && result.currency === currency && result.reverses === body.reverses &&
          result.refundTreatment === body.refundTreatment && result.occurredOn === body.occurredOn && result.dueDate === body.dueDate) close(true);
      else setFailed(true);
    } catch {
      if (current()) setFailed(true);
    } finally {
      if (current()) setSaving(false);
    }
  };
  return <Modal open title={actions[kind]()} centered maskClosable={false} keyboard={!saving} closable={!saving}
    okText={tr('确认登记')} confirmLoading={saving} okButtonProps={{ disabled: !ready, danger: !!target }}
    cancelButtonProps={{ disabled: saving }} onCancel={() => { if (!saving) close(failed); }} onOk={() => void submit()}
    styles={{ body: { maxHeight: 'calc(100dvh - 180px)', overflowY: 'auto' } }}>
    <div className="tm-ar-form">
      <Alert showIcon type="warning" message={tr('仅登记到账凭据，不发起收款或退款。')} />
      <strong>{row.orderNo} · {tr('结算金额')} {money(gross.toString(), currency)}</strong>
      {kind === 'review' && <span>{tr('复核替换期初，保留已登记回款。')} {money(row.installmentsMinor, currency)}</span>}
      <Form layout="vertical" component="div" disabled={saving || failed}>
        {terms && row.refundMinor !== '0' && <Form.Item required label={`${tr('成功退款')} · ${money(row.refundMinor, currency)}`}>
          <Select aria-label={tr('退款口径')} value={treatment} placeholder={tr('退款口径')} onChange={(next) => { setTreatment(next); setConfirmed(false); }}
            options={[{ value: 'included', label: tr('结算金额已扣退款') }, { value: 'deduct', label: tr('结算金额未扣退款') }]} />
        </Form.Item>}
        {target ? <p>{tr('冲正原记录')} · {target.reference} · {money(minor!, currency)}</p> :
          <Form.Item required htmlFor="receipt-value" label={terms ? tr('期初已收金额') : tr('本次到账金额')}
            validateStatus={value && !valid ? 'error' : undefined}>
            <Input id="receipt-value" prefix={currency} inputMode="decimal" value={value} maxLength={22}
              onChange={(e) => { setValue(e.target.value); setConfirmed(false); }} />
          </Form.Item>}
        {terms && <Form.Item required htmlFor="receipt-due" label={tr('约定到期日（UTC）')}>
          <Input type="date" min="1900-01-01" max="9999-12-31" id="receipt-due" value={due}
            onChange={(e) => { setDue(e.target.value); setConfirmed(false); }} />
        </Form.Item>}
        {kind === 'receipt' && <Form.Item required htmlFor="receipt-occurred" label={tr('实际发生日（UTC）')}>
          <Input id="receipt-occurred" type="date" min="1900-01-01" max={today} value={occurredOn}
            onChange={(event) => { setConfirmed(false); setOccurredOn(event.target.value); }} />
        </Form.Item>}
        <Form.Item required htmlFor="receipt-ref" label={tr('凭据编号')} validateStatus={reference && !validRef ? 'error' : undefined}
          extra={tr('企业内唯一，仅填字母、数字或 . _ / -，不填银行账号。')}>
          <Input id="receipt-ref" value={reference} autoComplete="off" maxLength={64} onChange={(e) => { setReference(e.target.value); setConfirmed(false); }} />
        </Form.Item>
        {valid && received != null && (!terms || treatment) && <p><strong>{received > net ? tr('登记后多收') : tr('登记后待收')}
          {' '}{money((received > net ? received - net : net - received).toString(), currency)}</strong></p>}
        <Checkbox checked={confirmed} onChange={(e) => setConfirmed(e.target.checked)}>{terms ? tr('已核对期初及退款，未收时明确填 0。') : tr('已核对原始凭据及金额。')}</Checkbox>
      </Form>
      {failed && <Alert type="error" showIcon message={tr('登记结果未确认，请关闭后核对台账，勿重复登记。')} />}
    </div>
  </Modal>;
}
