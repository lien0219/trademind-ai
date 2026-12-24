import { request } from '@umijs/max';
import { describe, expect, it, vi } from 'vitest';
import {
  createPurchaseOrderFromReplenishment,
  downloadReplenishmentSuggestions,
  queryReplenishmentSuggestions,
} from '../procurement';

const requestMock = vi.mocked(request);

describe('replenishment suggestions API service', () => {
  it('uses a required warehouse and keeps filters on a GET request', async () => {
    requestMock.mockResolvedValue({
      code: 0,
      message: 'ok',
      data: { warehouseId: 'warehouse-1', list: [], page: 1, pageSize: 20, total: 0, totalPages: 0 },
    });

    await queryReplenishmentSuggestions({
      warehouseId: 'warehouse-1',
      keyword: 'blue sku',
      status: 'actionable',
      page: 2,
      pageSize: 50,
    });

    expect(requestMock).toHaveBeenCalledWith('/api/v1/procurement/replenishment-suggestions', {
      method: 'GET',
      params: {
        warehouseId: 'warehouse-1',
        keyword: 'blue sku',
        status: 'actionable',
        page: 2,
        pageSize: 50,
      },
    });
  });

  it('preserves a verified zero and keeps missing metrics absent on the read-only analysis query', async () => {
    const list = [
      { analysis: { days: 7, risk: 'no_outbound', outbound: 0 } },
      { analysis: { days: 7, risk: 'short_history' } },
    ];
    requestMock.mockResolvedValue({ code: 0, message: 'ok', data: { list } });
    const params = { warehouseId: 'warehouse-1', analysisDays: 7 } as const;
    const result = await queryReplenishmentSuggestions(params);
    expect(requestMock).toHaveBeenLastCalledWith('/api/v1/procurement/replenishment-suggestions', {
      method: 'GET', params: expect.objectContaining(params),
    });
    await queryReplenishmentSuggestions({ ...params, health: true });
    expect(requestMock).toHaveBeenLastCalledWith('/api/v1/procurement/replenishment-suggestions', {
      method: 'GET', params: expect.objectContaining({ ...params, health: 1 }),
    });
    expect(result.list[0].analysis?.outbound).toBe(0);
    expect(result.list[1].analysis?.outbound).toBeUndefined();
    await queryReplenishmentSuggestions({ ...params, risk: 'short_history' });
    expect(requestMock).toHaveBeenLastCalledWith('/api/v1/procurement/replenishment-suggestions', {
      method: 'GET', params: expect.objectContaining({ ...params, risk: 'short_history' }),
    });
  });

  it('downloads CSV through the authenticated request client', async () => {
    requestMock.mockResolvedValue(new Blob(['仓库,商品']) as never);
    const createObjectURL = vi.fn(() => 'blob:replenishment');
    const revokeObjectURL = vi.fn();
    Object.defineProperty(URL, 'createObjectURL', { configurable: true, value: createObjectURL });
    Object.defineProperty(URL, 'revokeObjectURL', { configurable: true, value: revokeObjectURL });
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);

    await downloadReplenishmentSuggestions({ warehouseId: 'warehouse-1', keyword: 'blue sku', status: 'actionable' });

    expect(requestMock).toHaveBeenCalledWith(
      '/api/v1/procurement/replenishment-suggestions?warehouseId=warehouse-1&format=csv&keyword=blue+sku&status=actionable',
      { method: 'GET', responseType: 'blob' },
    );
    expect(createObjectURL).toHaveBeenCalledWith(expect.any(Blob));
    expect(click).toHaveBeenCalled();
    expect(revokeObjectURL).toHaveBeenCalledWith('blob:replenishment');
    await downloadReplenishmentSuggestions({ warehouseId: 'warehouse-1', analysisDays: 90, risk: 'slow_moving' });
    expect(requestMock).toHaveBeenLastCalledWith(
      '/api/v1/procurement/replenishment-suggestions?warehouseId=warehouse-1&format=csv&analysisDays=90&risk=slow_moving',
      { method: 'GET', responseType: 'blob' },
    );
    click.mockRestore();
  });

  it('creates one local draft from the confirmed suggestion snapshot', async () => {
    requestMock.mockResolvedValue({
      code: 0,
      message: 'ok',
      data: { id: 'purchase-order-1', status: 'draft' },
    });
    const body = {
      idempotencyKey: 'admin-replenishment-draft-1',
      warehouseId: 'warehouse-1',
      supplierId: 'supplier-1',
      remark: '补货建议人工确认',
      items: [{
        productSkuId: 'sku-1',
        supplierSkuId: 'supplier-sku-1',
        quantity: 8,
        suggestionHash: 'a'.repeat(64),
      }],
    };

    await createPurchaseOrderFromReplenishment(body);

    expect(requestMock).toHaveBeenCalledWith('/api/v1/purchase-orders/from-replenishment', {
      method: 'POST',
      data: body,
    });
  });
});
