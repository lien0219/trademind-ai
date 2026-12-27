import type { CashPlan } from '@/types/cashPlan';
import { getWithParams, postJSON } from './request';
import type { SettlementReconciliation } from './settlement';

export type ReceiptKind = 'confirm' | 'review' | 'receipt' | 'reverse';
export type ReceiptCommand = {
  shopId: string; kind: ReceiptKind; amountMinor: string; currency: string; reference: string;
  expectedVersion: string; idempotencyKey: string; occurredOn?: string; dueDate?: string;
  refundTreatment?: 'none' | 'included' | 'deduct'; reverses?: string;
};
export type ReceiptEntry = Omit<ReceiptCommand, 'shopId' | 'expectedVersion' | 'idempotencyKey'> & {
  id: string; reconciliationId: string; sequence: number; actorId: string; createdAt: string; netMinor: string;
};
export type ReceiptState = 'unconfirmed' | 'blocked' | 'review' | 'pending' | 'partial' | 'due_today' | 'overdue' | 'settled' | 'excess';
export type Receivable = SettlementReconciliation & {
  state: ReceiptState; version?: string; canRecord: boolean; dueDate?: string; ageDays: number; overdueDays: number;
  refundMinor: string | null; netMinor: string | null; receivedMinor: string | null;
  outstandingMinor: string | null; excessMinor: string | null; openingMinor: string | null; installmentsMinor: string | null;
  entries?: ReceiptEntry[]; lastReceipt?: string;
};
export type ReceivableReport = {
  asOf: string; total: number; allStores: boolean; rows: Receivable[];
  counts: Record<'overdue' | 'dueToday' | 'unconfirmed' | 'review' | 'excess' | 'blocked', number>;
  forecast: CashPlan;
};
export function getReceivables(params: { shopId?: string; id?: string; mode?: 'summary' } = {}) {
  return getWithParams<ReceivableReport>('/api/v1/settlement-receivables', params);
}
export function recordReceipt(id: string, body: ReceiptCommand) {
  return postJSON<ReceiptEntry>(`/api/v1/settlement-receivables/${encodeURIComponent(id)}/entries`, body);
}
