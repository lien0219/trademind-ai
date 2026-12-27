import { request } from '@umijs/max';
import { describe, expect, it, vi } from 'vitest';
import { fetchProducts } from '../products';
import { fetchCollectTasks } from '../collectTasks';
import { queryCollectBatchTasks } from '../collectBatches';
import { batchCheckProductReadiness, getProductReadiness } from '../productReadiness';

const requestMock = vi.mocked(request);

describe('product readiness service', () => {
  it('keeps the dashboard source and date range on paginated SKU review reads', async () => {
    const params = { page: 2, source: '1688', operationStep: 'sku_review', quality: 'partial', missingField: 'skus', updatedFrom: '2026-01-01T00:00:00Z', updatedTo: '2026-02-01T00:00:00Z' } as const;
    requestMock.mockResolvedValueOnce({ code: 0, message: 'ok', data: { list: [] } });
    await fetchProducts(params);
    expect(requestMock).toHaveBeenCalledWith('/api/v1/products', { method: 'GET', params: expect.objectContaining(params) });
  });

  it('sends quality independently from execution status on both task lists', async () => {
    const params = { page: 1, quality: 'partial', missingField: 'skus', status: 'success' } as const;
    const empty = { code: 0, message: 'ok', data: { list: [] } };
    requestMock.mockResolvedValueOnce(empty).mockResolvedValueOnce(empty);
    await fetchCollectTasks({ ...params, batchId: 'batch-a' });
    await queryCollectBatchTasks('batch-a', params);
    expect(requestMock).toHaveBeenCalledWith('/api/v1/collect/tasks', {
      method: 'GET', params: expect.objectContaining({ ...params, batchId: 'batch-a' }),
    });
    expect(requestMock).toHaveBeenCalledWith('/api/v1/collect/batches/batch-a/tasks', {
      method: 'GET', params: expect.objectContaining(params),
    });
  });

  it('defaults readiness mode to draft and encodes product IDs', async () => {
    requestMock.mockResolvedValueOnce({ code: 0, message: 'ok', data: { productId: 'p/1', status: 'ready', score: 100, canPublish: true, errorCount: 0, warningCount: 0, checks: [] } });

    await getProductReadiness('p/1', { platform: 'douyin_shop', shopId: 'shop-1' });

    expect(requestMock).toHaveBeenCalledWith('/api/v1/products/p%2F1/readiness', {
      method: 'GET',
      params: { platform: 'douyin_shop', shopId: 'shop-1', mode: 'draft' },
    });
  });

  it('posts batch readiness payloads to the shared contract endpoint', async () => {
    const payload = { productIds: ['p1', 'p2'], platform: 'douyin_shop', shopId: 'shop-1' };
    requestMock.mockResolvedValueOnce({ code: 0, message: 'ok', data: { list: [] } });

    await batchCheckProductReadiness(payload);

    expect(requestMock).toHaveBeenCalledWith('/api/v1/products/readiness/batch', { method: 'POST', data: payload });
  });
});
