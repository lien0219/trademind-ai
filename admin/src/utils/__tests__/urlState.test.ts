import { history } from '@umijs/max';
import { describe, expect, it, vi } from 'vitest';
import { appendSourceToUrl, parsePositiveInt, parseProductionCreatePrefill, readQueryState, writeQueryState } from '../urlState';

const historyMock = vi.mocked(history);

describe('urlState helpers', () => {
  it('parses positive integers and falls back for invalid values', () => {
    expect(parsePositiveInt('3.8')).toBe(3);
    expect(parsePositiveInt('0', 7)).toBe(7);
    expect(parsePositiveInt('abc', 2)).toBe(2);
  });

  it('reads only requested query keys', () => {
    expect(readQueryState('?page=2&tab=publish&empty=', ['page', 'tab', 'empty'] as const)).toEqual({
      page: '2',
      tab: 'publish',
      empty: undefined,
    });
  });

  it('appends default navigation source without overwriting existing source', () => {
    expect(appendSourceToUrl('/products/p1')).toBe('/products/p1?source=dashboard');
    expect(appendSourceToUrl('/products/p1?source=taskcenter', 'manual')).toBe('/products/p1?source=taskcenter');
  });

  it('keeps collection quality and draft step filters distinct from status', () => {
    historyMock.location.pathname = '/collect/tasks';
    historyMock.location.search = '?status=success';
    writeQueryState({ quality: 'partial', missingField: 'price' }, { replace: true });
    expect(historyMock.replace).toHaveBeenCalledWith('/collect/tasks?status=success&quality=partial&missingField=price');
    historyMock.location.pathname = '/product/drafts';
    historyMock.location.search = '?source=dashboard';
    writeQueryState({ operationStep: 'sku_review', productSource: '1688' }, { replace: true });
    expect(historyMock.replace).toHaveBeenCalledWith('/product/drafts?source=dashboard&operationStep=sku_review&productSource=1688');
  });

  it('keeps the operations queue filters when toggling zero-count tasks', () => {
    historyMock.location.pathname = '/dashboard/product-operations';
    historyMock.location.search = '?view=todos';
    writeQueryState({ queueDomain: 'product', queuePriority: 'improve', queueZero: '1' }, { replace: true });
    expect(historyMock.replace).toHaveBeenCalledWith(
      '/dashboard/product-operations?view=todos&queueDomain=product&queuePriority=improve&queueZero=1',
    );

    historyMock.location.search = '?view=todos&queueDomain=product&queuePriority=improve&queueZero=1';
    writeQueryState({ queueZero: undefined }, { replace: true });
    expect(historyMock.replace).toHaveBeenLastCalledWith(
      '/dashboard/product-operations?view=todos&queueDomain=product&queuePriority=improve',
    );
  });

  it('switches profit views without losing the shop or currency and resets pagination', () => {
    historyMock.location.pathname = '/finance/order-profits';
    historyMock.location.search = '?shopId=main&page=3';
    writeQueryState({ view: 'analysis', page: undefined });
    expect(historyMock.push).toHaveBeenCalledWith('/finance/order-profits?shopId=main&view=analysis');

    historyMock.location.search = '?shopId=main&view=analysis';
    writeQueryState({ currency: 'CNY', unsupported: 'ignored' }, { replace: true });
    expect(historyMock.replace).toHaveBeenCalledWith('/finance/order-profits?shopId=main&view=analysis&currency=CNY');

    historyMock.location.search = '?shopId=main&view=analysis&currency=CNY';
    writeQueryState({ view: undefined });
    expect(historyMock.push).toHaveBeenLastCalledWith('/finance/order-profits?shopId=main&currency=CNY');
  });

  it('persists the order and reconciliation status when opening an issue', () => {
    historyMock.location.pathname = '/orders/fulfillment-reconciliation';
    historyMock.location.search = '?warehouseId=main';
    writeQueryState({ orderNo: 'SO-100', reconciliationStatus: 'mismatch' }, { replace: true });
    expect(historyMock.replace).toHaveBeenCalledWith('/orders/fulfillment-reconciliation?warehouseId=main&orderNo=SO-100&reconciliationStatus=mismatch');
  });

  it('keeps the target warehouse while changing or disabling the stock window', () => {
    historyMock.location.pathname = '/procurement/replenishment-suggestions';
    historyMock.location.search = '?warehouseId=main';
    writeQueryState({ analysisDays: 90, risk: 'slow_moving' }, { replace: true });
    expect(historyMock.replace).toHaveBeenCalledWith('/procurement/replenishment-suggestions?warehouseId=main&analysisDays=90&risk=slow_moving');
    historyMock.location.search = '?warehouseId=main&analysisDays=90&risk=slow_moving';
    writeQueryState({ analysisDays: 'off', risk: undefined }, { replace: true });
    expect(historyMock.replace).toHaveBeenCalledWith('/procurement/replenishment-suggestions?warehouseId=main&analysisDays=off');
  });

  it('persists the warehouse and SKU scope when following open purchase orders', () => {
    historyMock.location.pathname = '/procurement/purchase-orders';
    historyMock.location.search = '?warehouseId=source&pendingSkuId=sku-a';
    writeQueryState({ supplierId: 'supplier-a', minWaitingDays: 7 }, { replace: true });
    expect(historyMock.replace).toHaveBeenCalledWith('/procurement/purchase-orders?warehouseId=source&pendingSkuId=sku-a&supplierId=supplier-a&minWaitingDays=7');
  });

  it('writes allowlisted inventory filters and drops unknown query keys', () => {
    historyMock.location.pathname = '/products';
    historyMock.location.search = '?page=1&keyword=old';

    writeQueryState({ page: 2, keyword: '', warehouseId: 'warehouse-main', dangerous: 'x' }, { replace: true });

    expect(historyMock.replace).toHaveBeenCalledWith('/products?page=2&warehouseId=warehouse-main');
    expect(historyMock.push).not.toHaveBeenCalled();
  });

  it('preserves operation-task return paths and cursor history', () => {
    historyMock.location.pathname = '/ops/task-center/operation-tasks/task-1';
    historyMock.location.search = '?tab=events';

    writeQueryState({
      from: '/ops/task-center/operation-tasks?status=execution_failed',
      cursorHistory: '["","cursor-1"]',
    }, { replace: true });

    const written = new URL(historyMock.replace.mock.calls.at(-1)?.[0] as string, 'https://admin.example');
    expect(written.searchParams.get('from')).toBe('/ops/task-center/operation-tasks?status=execution_failed');
    expect(written.searchParams.get('cursorHistory')).toBe('["","cursor-1"]');
  });

  it('accepts safe production create prefill values and rejects unsafe links', () => {
    expect(parseProductionCreatePrefill({
      create: 'production', productId: 'product-123', shopId: 'shop_456',
    })).toEqual({ productId: 'product-123', shopId: 'shop_456' });
    expect(parseProductionCreatePrefill({ create: 'local', productId: 'product-123' })).toBeUndefined();
    expect(parseProductionCreatePrefill({ create: 'production', productId: '../product' })).toBeUndefined();
    expect(parseProductionCreatePrefill({ create: 'production', productId: 'p'.repeat(65) })).toBeUndefined();
  });
});
