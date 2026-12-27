import { ok } from './envelope';

export const E2E_SETTLEMENT_ID = '11111111-2222-3333-4444-555555555555';

export const e2eSettlementReconciliation = {
  id: E2E_SETTLEMENT_ID,
  shopId: 'e2e-shop-douyin',
  shopName: 'E2E 抖店旗舰店',
  platform: 'douyin_shop',
  orderId: 'e2e-order-profit-1',
  orderNo: 'SO-E2E-PROFIT-0001',
  currency: 'CNY',
  orderAmountMinor: 10000,
  orderGrossMinor: 10000,
  platformFeeMinor: 1000,
  settlementAmountMinor: 9000,
  transactionCount: 1,
  status: 'matched',
  issues: [],
  firstSettledAt: '2026-09-05T05:00:00Z',
  lastSettledAt: '2026-09-05T05:00:00Z',
  lastImportedAt: '2026-09-06T01:00:00Z',
};

export const e2eSettlementDetail = {
  ...e2eSettlementReconciliation,
  transactions: [
    {
      id: 'e2e-settlement-transaction-1',
      importId: 'e2e-settlement-import-1',
      externalTransactionId: 'SETTLEMENT-E2E-0001',
      orderNo: e2eSettlementReconciliation.orderNo,
      currency: 'CNY',
      orderGrossMinor: 10000,
      platformFeeMinor: 1000,
      settlementAmountMinor: 9000,
      settledAt: '2026-09-05T05:00:00Z',
      createdAt: '2026-09-06T01:00:00Z',
    },
  ],
};

export const e2eOpening = {
  id: 'opening-001', sequence: 1, reconciliationId: E2E_SETTLEMENT_ID, actorId: 'e2e-user', createdAt: '2026-09-05T07:00:00Z',
  kind: 'confirm', amountMinor: '1000', currency: 'CNY', reference: 'OPEN-001', dueDate: '2026-09-11', refundTreatment: 'none', netMinor: '9000',
};
export const e2eReceivable = {
  ...e2eSettlementReconciliation, state: 'partial', refundMinor: '0', netMinor: '9000', openingMinor: '1000', installmentsMinor: '0',
  receivedMinor: '1000', outstandingMinor: '8000', excessMinor: '0', dueDate: '2026-09-11', ageDays: 0, overdueDays: 0,
  canRecord: true, version: 'a'.repeat(64), entries: [e2eOpening],
};
export const e2eReceivableReport = {
  asOf: '2026-09-05T09:00:00Z', allStores: true, total: 1,
  counts: { overdue: 0, dueToday: 0, review: 0, unconfirmed: 0, blocked: 0, excess: 0 },
  forecast: { CNY: { today: '0', overdue: '0', nextSeven: '8000', nextThirty: '8000' } },
  rows: [e2eReceivable],
};

export function settlementResponse(path: string, query?: URLSearchParams) {
  if (path === '/api/v1/settlement-receivables') {
    const detail = query?.has('id');
    const row = detail ? e2eReceivable : { ...e2eReceivable, entries: undefined, version: undefined };
    return ok({ ...e2eReceivableReport, allStores: !detail && !query?.has('shopId'), rows: query?.get('mode') === 'summary' ? [] : [row] });
  }
  if (path === '/api/v1/settlement-reconciliation') {
    return ok({ list: [e2eSettlementReconciliation], page: 1, pageSize: 20, total: 1, totalPages: 1 });
  }
  if (path === `/api/v1/settlement-reconciliation/${E2E_SETTLEMENT_ID}`) {
    return ok(e2eSettlementDetail);
  }
  return null;
}
