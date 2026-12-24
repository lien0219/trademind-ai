import { request } from '@umijs/max';
import { describe, expect, it, vi } from 'vitest';
import { getSupplierPerformance, listPurchaseOrders, createProcurementIdempotencyKey, extractProcurementAPIError, procurementErrorMessage } from './procurement';
import { ApiRequestError } from './request';
import { supportedLanguages, translateMessage } from '@/i18n/dictionaries';

describe('procurement service helpers', () => {
  it('reads the purchase follow-up and supplier sample without changing any documents', async () => {
    const mock = vi.mocked(request);
    mock.mockResolvedValueOnce({ code: 0, message: 'ok', data: { list: [], total: 0 } });
    const filters = { page: 2, pageSize: 20, orderNo: 'PO-2', warehouseId: 'wh', supplierId: 'supplier-a', status: 'approved', minWaitingDays: 7 };
    await listPurchaseOrders(filters);
    expect(mock).toHaveBeenCalledWith('/api/v1/purchase-orders', { method: 'GET', params: filters });
    mock.mockResolvedValueOnce({ code: 0, message: 'ok', data: { supplierId: 'supplier-a', sampleSize: 0, currencies: [], excluded: [], priceChanges: [] } });
    await getSupplierPerformance('supplier-a');
    expect(mock).toHaveBeenCalledWith('/api/v1/procurement/supplier-performance', { method: 'GET', params: { supplierId: 'supplier-a' } });
  });

  it('creates bounded action-scoped idempotency keys', () => {
    const first = createProcurementIdempotencyKey('goods-receipt');
    const second = createProcurementIdempotencyKey('goods-receipt');

    expect(first).toMatch(/^admin-goods-receipt-/);
    expect(first.length).toBeLessThanOrEqual(128);
    expect(second).not.toBe(first);
  });

  it('maps backend business codes and concurrency messages to actionable copy', () => {
    expect(procurementErrorMessage({ code: 40301, message: 'supplier permission denied' })).toBe(
      '当前账号没有执行此操作的权限。',
    );
    expect(procurementErrorMessage({ code: 40901, message: 'purchase order revision conflict' })).toContain(
      '已被其他人更新',
    );
    expect(procurementErrorMessage({ code: 40901, message: 'purchase return revision conflict' })).toContain(
      '采购退货单',
    );
    expect(procurementErrorMessage({ code: 40901, message: 'purchase return approver cannot complete the return' })).toBe(
      '审批人与退货执行人必须为不同账号。',
    );
  });

  it('classifies raw API errors before display translation and preserves unknown upstream text', () => {
    const error = new ApiRequestError({
      code: 40901,
      message: 'Purchase Return Revision Conflict',
      data: null,
      traceId: 'trace-test',
    });
    const extracted = extractProcurementAPIError(error);
    expect(extracted.message).toBe('Purchase Return Revision Conflict');

    const source = procurementErrorMessage(extracted);
    expect(source).toContain('采购退货单');
    for (const language of supportedLanguages.slice(1)) {
      expect(translateMessage(language, source)).not.toContain('采购退货单');
    }

    const unknown = { code: 40901, message: 'Vendor-private conflict detail' };
    expect(procurementErrorMessage(unknown, 'Custom fallback')).toBe('Custom fallback');
  });
});
