import type { Receivable, ReceivableReport, ReceiptEntry } from '@/services/receivables';
import { currencyMinorExponent } from '@/services/profitability';
import { formatCash, moneyString, validPlan } from '@/utils/cashPlan';

export const amount = (value: unknown): value is string => moneyString(value) && BigInt(value) <= BigInt(Number.MAX_SAFE_INTEGER);
export function parseReceipt(value: string, currency: string) {
  const exponent = currencyMinorExponent(currency);
  if (!/^\d{1,16}(\.\d{1,4})?$/.test(value)) return;
  const [whole, fraction = ''] = value.split('.');
  if (fraction.length > exponent) return;
  const result = BigInt(whole + fraction.padEnd(exponent, '0')).toString();
  return amount(result) ? result : undefined;
}
export const money = (value: string | null, currency: string) => amount(value)
  ? formatCash(BigInt(value), currency, currencyMinorExponent(currency)) : '—';

const day = (value: string) => Date.parse(`${value}T00:00:00Z`) / 86400000;
const statuses = ['unconfirmed', 'review', 'blocked', 'pending', 'partial', 'overdue', 'due_today', 'settled', 'excess'] as const;
export function validReceivable(row: Receivable, date: string) {
  if (!row?.id || !row.shopId || !row.orderNo || !statuses.includes(row.state)) return false;
  const absent = row.outstandingMinor === null && row.netMinor === null && row.receivedMinor === null && row.excessMinor === null;
  if (row.state === 'blocked') return absent;
  if (row.status !== 'matched' || !row.orderId || !/^[A-Z]{3}$/.test(row.currency) || !amount(row.refundMinor) ||
      (row.refundMinor !== '0' && currencyMinorExponent(row.currency) !== 2) || !Number.isSafeInteger(row.settlementAmountMinor) ||
      !Number.isSafeInteger(row.orderGrossMinor) || !Number.isSafeInteger(row.platformFeeMinor) || row.orderAmountMinor !== row.orderGrossMinor ||
      row.orderGrossMinor! - row.platformFeeMinor! !== row.settlementAmountMinor || row.settlementAmountMinor! < 0) return false;
  if (BigInt(row.refundMinor) > BigInt(row.orderGrossMinor!)) return false;
  if (row.state === 'unconfirmed') return absent && row.openingMinor === null && row.installmentsMinor === null;
  if (!amount(row.openingMinor) || !amount(row.installmentsMinor)) return false;
  if (row.state === 'review') return absent;
  if (!row.dueDate || !/^\d{4}-\d{2}-\d{2}$/.test(row.dueDate) || !amount(row.netMinor) || !amount(row.outstandingMinor) || !amount(row.receivedMinor) || !amount(row.excessMinor)) return false;
  const received = BigInt(row.openingMinor) + BigInt(row.installmentsMinor);
  const net = BigInt(row.netMinor);
  const settlement = BigInt(row.settlementAmountMinor!);
  if ((net !== settlement && net !== settlement - BigInt(row.refundMinor)) || received !== BigInt(row.receivedMinor) ||
      BigInt(row.outstandingMinor) !== (net > received ? net - received : 0n) ||
      BigInt(row.excessMinor) !== (received > net ? received - net : 0n)) return false;
  const diff = day(date) - day(row.dueDate);
  if (!Number.isInteger(diff) || new Date(row.dueDate).toISOString().slice(0, 10) !== row.dueDate || !Number.isInteger(row.ageDays) || row.ageDays < 0 || row.overdueDays !== (net > received ? Math.max(diff, 0) : 0)) return false;
  return row.state === (received > net ? 'excess' : received === net ? 'settled' : diff > 0 ? 'overdue' : diff === 0 ? 'due_today' : received ? 'partial' : 'pending');
}

export function validHistory(row: Receivable) {
  if (row.state === 'blocked') return true;
  if (!row.version || !/^[a-f0-9]{64}$/.test(row.version)) return false;
  const payments: ReceiptEntry[] = [];
  let opening: ReceiptEntry | undefined;
  const seen = new Set<string>();
  for (const [i, entry] of (row.entries ?? []).entries()) {
    if (!entry.id || seen.has(entry.id) || !entry.actorId || !entry.reference || !amount(entry.netMinor) || entry.reconciliationId !== row.id || entry.currency !== row.currency || entry.sequence !== i + 1 || !amount(entry.amountMinor)) return false;
    seen.add(entry.id);
    if (entry.kind === (opening ? 'review' : 'confirm')) {
      if (!entry.dueDate || !entry.refundTreatment || !['none', 'included', 'deduct'].includes(entry.refundTreatment) || entry.reverses) return false;
      opening = entry;
      continue;
    }
    if (!opening || entry.netMinor !== opening.netMinor || entry.amountMinor === '0' || entry.dueDate || entry.refundTreatment) return false;
    if (entry.kind === 'receipt' && !entry.reverses) payments.push(entry);
    else if (entry.kind === 'reverse') {
      const last = payments.pop();
      if (!last || entry.reverses !== last.id || last.amountMinor !== entry.amountMinor) return false;
    } else return false;
  }
  if (!opening) return row.state === 'unconfirmed' && !row.lastReceipt;
  if (row.state === 'unconfirmed' || opening.amountMinor !== row.openingMinor) return false;
  if (row.state !== 'review') {
    if (opening.dueDate !== row.dueDate || opening.netMinor !== row.netMinor || !amount(row.refundMinor) ||
        (row.refundMinor === '0') !== (opening.refundTreatment === 'none')) return false;
    const deduction = opening.refundTreatment === 'deduct' ? BigInt(row.refundMinor) : 0n;
    if (BigInt(row.settlementAmountMinor!) - deduction !== BigInt(opening.netMinor)) return false;
  }
  return payments.at(-1)?.id === row.lastReceipt && payments.reduce((sum, entry) => sum + BigInt(entry.amountMinor), 0n).toString() === row.installmentsMinor;
}

export function validReport(data: ReceivableReport, scope: { shopId?: string; id?: string }) {
  if (!data?.asOf?.endsWith('Z') || !Number.isFinite(Date.parse(data.asOf)) || !validPlan(data.forecast) || !Array.isArray(data.rows) ||
      data.total !== data.rows.length || data.total > 5000 || new Set(data.rows.map((row) => row.id)).size !== data.total) return false;
  const counts: ReceivableReport['counts'] = { overdue: 0, dueToday: 0, review: 0, unconfirmed: 0, blocked: 0, excess: 0 };
  for (const { state } of data.rows) {
    if (state === 'due_today') counts.dueToday++;
    else if (state === 'overdue' || state === 'review' || state === 'unconfirmed' || state === 'blocked' || state === 'excess') counts[state]++;
  }
  if (!Object.entries(counts).every(([key, count]) => data.counts?.[key as keyof typeof counts] === count)) return false;
  return data.rows.every((row) => (!scope.shopId || row.shopId === scope.shopId) && validReceivable(row, data.asOf.slice(0, 10))) &&
    (!scope.id || (data.rows.length === 1 && data.rows[0].id === scope.id && validHistory(data.rows[0])));
}
