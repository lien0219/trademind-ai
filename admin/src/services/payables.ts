import type { CashPlan } from '@/types/cashPlan';
import { getJSON, getWithParams, postJSON } from './request';

export type EntryKind = 'confirm' | 'payment' | 'reverse';
export type PayableStatus = 'unconfirmed' | 'blocked' | 'open' | 'settled' | 'credit' | 'due_today' | 'overdue';
export type PayableCommand = {
  kind: EntryKind;
  currency: string;
  amountMinor: string;
  reference: string;
  occurredOn?: string; dueDate?: string;
  reverses?: string;
  expectedVersion: string;
  idempotencyKey: string;
};
export type PayableEntry = Pick<PayableCommand, 'kind' | 'currency' | 'amountMinor' | 'reference' | 'dueDate' | 'occurredOn' | 'reverses'> & {
  id: string;
  sequence: number;
  purchaseOrderId: string;
  returnedMinor: string;
  actorId: string;
  createdAt: string;
};
export type PayableSource = { id: string; number: string; amountMinor: string; at: string };
export type PurchasePayable = {
  purchaseOrderId: string;
  purchaseOrderNo: string;
  supplierId: string;
  currency: string;
  status: PayableStatus;
  version?: string;
  receivedMinor: string | null;
  returnedMinor: string | null;
  paidMinor: string | null;
  outstandingMinor: string | null;
  creditMinor: string | null;
  dueDate?: string;
  ageDays: number;
  overdueDays: number;
  reversibleId?: string;
  entries?: PayableEntry[];
  receipts?: PayableSource[];
  returns?: PayableSource[];
};
export type SupplierStatement = {
  supplierId: string;
  asOf: string;
  unconfirmed: number;
  blocked: number;
  orders: PurchasePayable[];
  currencies: { currency: string; count: number; outstandingMinor: string; overdueMinor: string; creditMinor: string }[];
};

export function getPurchasePayable(id: string) {
  return getJSON<PurchasePayable>(`/api/v1/purchase-orders/${encodeURIComponent(id)}/payable`);
}
export function recordPayable(id: string, body: PayableCommand) {
  return postJSON<PayableEntry>(`/api/v1/purchase-orders/${encodeURIComponent(id)}/payable-entries`, body);
}
export function getSupplierStatement(supplierId: string) {
  return getWithParams<SupplierStatement>('/api/v1/procurement/supplier-statement', { supplierId });
}

export type PayableCounts = Record<'overdue' | 'dueToday' | 'nextSeven' | 'credit' | 'unconfirmed' | 'blocked', number>;
export type RegisterOrder = PurchasePayable & {
  warehouseId: string;
  supplierName?: string;
  warehouseName?: string;
  productId?: string;
  productTitle?: string;
  openingMinor: string | null;
  payments: Record<string, string>;
};
export type PayableRegister = { forecast?: CashPlan; asOf: string; total: number; counts: PayableCounts; orders: RegisterOrder[] };
export type RegisterScope = { supplierId?: string; warehouseId?: string };
export function getPayableRegister(params: RegisterScope & { mode?: 'summary' | 'forecast' } = {}) {
  return getWithParams<PayableRegister>('/api/v1/procurement/payables', params);
}
