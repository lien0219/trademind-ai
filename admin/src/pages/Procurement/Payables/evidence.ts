import type { PurchasePayable, SupplierStatement } from '@/services/payables';

export const validMinor = (n: unknown): n is string => typeof n === 'string' && /^(0|[1-9]\d{0,18})$/.test(n) && BigInt(n) <= 9223372036854775807n;

// Procurement uses hundredths for every currency, unlike order profitability.
export function minorUnits(value: string) {
  if (!/^\d{1,17}(?:\.\d{1,2})?$/.test(value)) return;
  const [whole, fraction = ''] = value.split('.');
  const minor = BigInt(whole + fraction.padEnd(2, '0')).toString();
  return validMinor(minor) ? minor : undefined;
}

export function validBalance(row: PurchasePayable) {
  const { receivedMinor, returnedMinor, paidMinor, outstandingMinor, creditMinor, status } = row;
  const unknown = paidMinor === null && outstandingMinor === null && creditMinor === null;
  if (status === 'blocked') return unknown && receivedMinor === null && returnedMinor === null;
  if (!/^[A-Z]{3}$/.test(row.currency) || !validMinor(receivedMinor) || !validMinor(returnedMinor) || BigInt(returnedMinor) > BigInt(receivedMinor)) return false;
  if (status === 'unconfirmed') return unknown;
  if (!validMinor(paidMinor) || !validMinor(outstandingMinor) || !validMinor(creditMinor) || !row.dueDate ||
      !Number.isSafeInteger(row.ageDays) || row.ageDays < 0 || !Number.isSafeInteger(row.overdueDays) || row.overdueDays < 0) return false;
  const net = BigInt(receivedMinor) - BigInt(returnedMinor) - BigInt(paidMinor);
  if (BigInt(outstandingMinor) !== (net > 0n ? net : 0n) || BigInt(creditMinor) !== (net < 0n ? -net : 0n)) return false;
  if (row.overdueDays > 0) return status === 'overdue' && net > 0n;
  return net > 0n ? status === 'open' || status === 'due_today' : status === (net < 0n ? 'credit' : 'settled');
}

export function validPayable(row: PurchasePayable, id: string, supplierId: string, currency: string) {
  if (row?.purchaseOrderId !== id || row.supplierId !== supplierId || row.currency !== currency || !validBalance(row)) return false;
  if (row.status === 'blocked') return true;
  if (!row.version || !/^[a-f0-9]{64}$/.test(row.version) || !row.receipts?.length) return false;
  for (const [items, total] of [[row.receipts, row.receivedMinor], [row.returns ?? [], row.returnedMinor]] as const) {
    if (items.some((item) => !item.id || !validMinor(item.amountMinor)) ||
        items.reduce((sum, item) => sum + BigInt(item.amountMinor), 0n).toString() !== total) return false;
  }
  const active = [] as NonNullable<PurchasePayable['entries']>;
  for (const [index, entry] of (row.entries ?? []).entries()) {
    if (entry.sequence !== index + 1 || !entry.id || entry.purchaseOrderId !== id || entry.currency !== currency || !validMinor(entry.amountMinor)) return false;
    if (entry.kind === 'reverse') {
      const last = active.pop();
      if (!last || entry.reverses !== last.id || entry.amountMinor !== last.amountMinor) return false;
    } else if (entry.kind === (active.length ? 'payment' : 'confirm')) active.push(entry);
    else return false;
  }
  return active.at(-1)?.id === row.reversibleId && (!active.length ? row.status === 'unconfirmed' :
    active[0].dueDate === row.dueDate && active.reduce((sum, item) => sum + BigInt(item.amountMinor), 0n).toString() === row.paidMinor);
}

export function validStatement(data: SupplierStatement, id: string) {
  if (data?.supplierId !== id || !Array.isArray(data.orders) || !Array.isArray(data.currencies) ||
      data.orders.some((row) => row.supplierId !== id || !row.purchaseOrderId || !validBalance(row)) ||
      new Set(data.orders.map((row) => row.purchaseOrderId)).size !== data.orders.length ||
      data.orders.filter((row) => row.status === 'unconfirmed').length !== data.unconfirmed ||
      data.orders.filter((row) => row.status === 'blocked').length !== data.blocked) return false;
  const totals = new Map<string, { count: number; outstanding: bigint; credit: bigint; overdue: bigint }>();
  for (const row of data.orders) {
    if (row.outstandingMinor === null || row.creditMinor === null) continue;
    const total = totals.get(row.currency) ?? { count: 0, outstanding: 0n, credit: 0n, overdue: 0n };
    total.count++;
    total.outstanding += BigInt(row.outstandingMinor);
    total.credit += BigInt(row.creditMinor);
    if (row.overdueDays > 0) total.overdue += BigInt(row.outstandingMinor);
    totals.set(row.currency, total);
  }
  return data.currencies.every((row) => {
    const total = totals.get(row.currency);
    return !!total && totals.delete(row.currency) && total.count === row.count && total.outstanding.toString() === row.outstandingMinor &&
      total.credit.toString() === row.creditMinor && total.overdue.toString() === row.overdueMinor;
  }) && !totals.size;
}
