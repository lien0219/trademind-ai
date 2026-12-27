import type { PayableCounts, PayableRegister, RegisterOrder, RegisterScope } from '@/services/payables';
import { validBalance, validMinor } from './evidence';

export const planKeys = ['overdue', 'due_today', 'next7', 'next30', 'later'] as const;
export const ageKeys = ['age0', 'age31', 'age61', 'age91'] as const;
export const statusKeys = ['outstanding', 'overdue', 'due_today', 'next7', 'credit', 'unconfirmed', 'blocked', 'settled'] as const;
export const groups = ['month', 'supplier', 'warehouse', 'product'] as const;
export type Group = typeof groups[number];
export type Bucket = typeof planKeys[number] | typeof ageKeys[number] | typeof statusKeys[number];

function daysToDue(row: RegisterOrder, asOf: string) {
  return (Date.parse(`${row.dueDate}T00:00:00Z`) - Date.parse(`${asOf.slice(0, 10)}T00:00:00Z`)) / 86400000;
}

export function matches(row: RegisterOrder, key: Bucket, asOf: string) {
  const open = row.outstandingMinor != null && row.outstandingMinor !== '0';
  switch (key) {
    case 'outstanding': return open;
    case 'next7': return row.status === 'open' && daysToDue(row, asOf) <= 7;
    case 'next30': return row.status === 'open' && daysToDue(row, asOf) <= 30;
    case 'later': return row.status === 'open' && daysToDue(row, asOf) > 30;
    case 'age0': return open && row.ageDays <= 30;
    case 'age31': return open && row.ageDays > 30 && row.ageDays <= 60;
    case 'age61': return open && row.ageDays > 60 && row.ageDays <= 90;
    case 'age91': return open && row.ageDays > 90;
    default: return row.status === key;
  }
}

function validRow(row: RegisterOrder, scope: RegisterScope, asOf: string) {
  if (!row?.warehouseId || !row.supplierId || !row.purchaseOrderId || !row.purchaseOrderNo ||
      (scope.supplierId && scope.supplierId !== row.supplierId) || (scope.warehouseId && scope.warehouseId !== row.warehouseId) ||
      !validBalance(row) || !row.payments || typeof row.payments !== 'object' || Array.isArray(row.payments)) return false;
  if (row.paidMinor == null) return row.openingMinor === null && Object.keys(row.payments).length === 0;
  if (!validMinor(row.openingMinor) || !row.receivedMinor || BigInt(row.paidMinor) > BigInt(row.receivedMinor)) return false;
  let paid = BigInt(row.openingMinor);
  for (const [month, amount] of Object.entries(row.payments)) {
    if (!/^\d{4}-(0[1-9]|1[0-2])$/.test(month) || month > asOf.slice(0, 7) || !validMinor(amount) || amount === '0') return false;
    paid += BigInt(amount);
  }
  if (paid.toString() !== row.paidMinor || !row.dueDate || !/^\d{4}-\d{2}-\d{2}$/.test(row.dueDate) ||
      !Number.isFinite(Date.parse(row.dueDate)) || new Date(row.dueDate).toISOString().slice(0, 10) !== row.dueDate) return false;
  const days = daysToDue(row, asOf);
  if (row.status === 'overdue') return days === -row.overdueDays;
  if (row.status === 'open') return days > 0;
  return row.status !== 'due_today' || days === 0;
}

const countBuckets: Record<keyof PayableCounts, Bucket> = {
  credit: 'credit', overdue: 'overdue', dueToday: 'due_today', nextSeven: 'next7', unconfirmed: 'unconfirmed', blocked: 'blocked',
};

export function validRegister(data: PayableRegister, scope: RegisterScope) {
  if (!data?.asOf?.endsWith('Z') || !Number.isFinite(Date.parse(data.asOf)) || !data.counts || !Array.isArray(data.orders) ||
      data.orders.length !== data.total || data.total > 2000 || !data.orders.every((row) => validRow(row, scope, data.asOf)) ||
      new Set(data.orders.map((row) => row.purchaseOrderId)).size !== data.total) return false;
  return (Object.keys(countBuckets) as (keyof PayableCounts)[]).every((key) =>
    data.orders.filter((row) => matches(row, countBuckets[key], data.asOf)).length === data.counts[key]);
}

// Keep money in integer hundredths even when sums exceed the JS safe integer range.
export function totalsByCurrency(rows: RegisterOrder[]) {
  const totals = new Map<string, { currency: string; outstanding: bigint; overdue: bigint; credit: bigint; count: number }>();
  for (const row of rows) {
    if (row.outstandingMinor == null || row.creditMinor == null) continue;
    const currency = row.currency;
    const total = totals.get(currency) ?? { currency, outstanding: 0n, overdue: 0n, credit: 0n, count: 0 };
    total.count++;
    total.outstanding += BigInt(row.outstandingMinor);
    total.credit += BigInt(row.creditMinor);
    if (row.status === 'overdue') total.overdue += BigInt(row.outstandingMinor);
    totals.set(currency, total);
  }
  return [...totals.values()].sort((a, b) => a.currency.localeCompare(b.currency));
}

export type SpendGroup = { key: string; name?: string; currency: string; amount: bigint; orders: RegisterOrder[] };
export function spending(rows: RegisterOrder[], group: Group, month?: string) {
  const results = new Map<string, SpendGroup>();
  for (const row of rows) {
    const entries = Object.entries(row.payments).filter(([date]) => !month || date === month);
    if (!entries.length) continue;
    const add = (value: bigint, id?: string, name?: string) => {
      const key = `${row.currency}:${id ?? ''}`;
      const item = results.get(key) ?? { key, name: name || id, currency: row.currency, amount: 0n, orders: [] as RegisterOrder[] };
      item.amount += value;
      item.orders.push(row);
      results.set(key, item);
    };
    if (group === 'month') {
      for (const [date, amount] of entries) add(BigInt(amount), date);
    } else {
      const value = entries.reduce((sum, [, amount]) => sum + BigInt(amount), 0n);
      if (group === 'supplier') add(value, row.supplierId, row.supplierName);
      if (group === 'warehouse') add(value, row.warehouseId, row.warehouseName);
      if (group === 'product') add(value, row.productId, row.productTitle);
    }
  }
  return [...results.values()].sort((a, b) => a.currency.localeCompare(b.currency) ||
    (group === 'month' ? b.key.localeCompare(a.key) : a.amount > b.amount ? -1 : a.amount < b.amount ? 1 : 0));
}
