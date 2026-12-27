import { request } from '@umijs/max';
import { describe, expect, it, vi } from 'vitest';
import {
  downloadOrderProfits,
  formatMarginBps,
  formatProfitAmount,
  getOrderProfit,
  queryOrderProfits,
  queryProfitAnalysis,
  isLossProduct,
  isLowGrossMargin,
} from '../profitability';

const requestMock = vi.mocked(request);

describe('order profitability API service', () => {
  it('analyzes all scoped orders regardless of the estimates page', async () => {
    requestMock.mockResolvedValue({ code: 0, message: 'ok', data: { orders: [], groups: {} } });
    await queryProfitAnalysis({ shopId: 's1', currency: 'JPY', page: 3, pageSize: 20 });
    expect(requestMock).toHaveBeenCalledWith('/api/v1/finance/profit-analysis', {
      method: 'GET', params: { shopId: 's1', currency: 'JPY' },
    });
  });

  it('requests a named projection only on the selected report scope', async () => {
    requestMock.mockResolvedValue({ code: 0, message: 'ok', data: { orders: [], groups: {} } });
    for (const params of [{ mode: 'overview' }, { allocation: 'sales_units_v1' }] as const) {
      await queryProfitAnalysis({ ...params, shopId: 's1', page: 3 });
      expect(requestMock).toHaveBeenLastCalledWith('/api/v1/finance/profit-analysis', {
        method: 'GET', params: { ...params, shopId: 's1' },
      });
    }
  });

  it('keeps missing amounts, incomplete groups and threshold equality out of exception lists', () => {
    const money = { currency: 'CNY', verifiedRevenueMinor: 100, verifiedProfitMinor: -5, marginBps: -500 };
    const group = { ...money, key: 'p', label: 'Product', verifiedCount: 1, pendingCount: 0, orderIds: ['o'], unattributedOrderIds: [] };
    expect(isLossProduct(group)).toBe(true);
    expect(isLossProduct({ ...group, pendingCount: 1 })).toBe(false);
    expect(isLossProduct({ ...group, verifiedProfitMinor: null })).toBe(false);
    expect(isLossProduct({ ...group, verifiedProfitMinor: 0 })).toBe(false);
    const order = { ...money, orderId: 'o', orderNo: 'O1', grossMarginBps: 999 };
    expect(isLowGrossMargin(order, 10)).toBe(true);
    expect(isLowGrossMargin({ ...order, grossMarginBps: 1000 }, 10)).toBe(false);
    expect(isLowGrossMargin({ ...order, grossMarginBps: null }, 10)).toBe(false);
    expect(isLowGrossMargin({ ...order, verifiedProfitMinor: null }, 10)).toBe(false);
  });

  it('keeps list filters on the read-only endpoint', async () => {
    requestMock.mockResolvedValue({
      code: 0,
      message: 'ok',
      data: { list: [], page: 2, pageSize: 50, total: 0, totalPages: 0 },
    });

    await queryOrderProfits({
      page: 2,
      pageSize: 50,
      orderNo: 'TM-1',
      platform: 'douyin_shop',
      shopId: 'shop-1',
      warehouseId: 'warehouse-1',
      currency: 'CNY',
      status: 'mismatch',
      start: '2026-09-01T00:00:00.000Z',
      end: '2026-09-02T23:59:59.999Z',
    });

    expect(requestMock).toHaveBeenCalledWith('/api/v1/order-profits', {
      method: 'GET',
      params: {
        page: 2,
        pageSize: 50,
        orderNo: 'TM-1',
        platform: 'douyin_shop',
        shopId: 'shop-1',
        warehouseId: 'warehouse-1',
        currency: 'CNY',
        status: 'mismatch',
        start: '2026-09-01T00:00:00.000Z',
        end: '2026-09-02T23:59:59.999Z',
      },
    });
  });

  it('encodes the order id on detail reads', async () => {
    requestMock.mockResolvedValue({ code: 0, message: 'ok', data: { orderId: 'order/1' } });
    await getOrderProfit('order/1');
    expect(requestMock).toHaveBeenCalledWith('/api/v1/order-profits/order%2F1', { method: 'GET' });
  });

  it('downloads bounded CSV through the authenticated request client', async () => {
    requestMock.mockResolvedValue(new Blob(['订单号']) as never);
    const createObjectURL = vi.fn(() => 'blob:profits');
    const revokeObjectURL = vi.fn();
    Object.defineProperty(URL, 'createObjectURL', { configurable: true, value: createObjectURL });
    Object.defineProperty(URL, 'revokeObjectURL', { configurable: true, value: revokeObjectURL });
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);

    expect(await downloadOrderProfits({ orderNo: ' TM-1 ', currency: 'cny', status: 'pending' }, () => true)).toBe(true);

    expect(requestMock).toHaveBeenCalledWith(
      '/api/v1/order-profits?format=csv&orderNo=TM-1&currency=CNY&status=pending',
      { method: 'GET', responseType: 'blob' },
    );
    expect(createObjectURL).toHaveBeenCalledWith(expect.any(Blob));
    expect(click).toHaveBeenCalled();
    expect(revokeObjectURL).toHaveBeenCalledWith('blob:profits');
    click.mockRestore();
  });

  it('formats currency exponents and margins without lossy values', () => {
    expect(formatProfitAmount(1234, 'CNY')).toBe('CNY 12.34');
    expect(formatProfitAmount(1234, 'JPY')).toBe('JPY 1234');
    expect(formatProfitAmount(-1234, 'KWD')).toBe('KWD -1.234');
    expect(formatProfitAmount(Number.MAX_SAFE_INTEGER + 1, 'CNY')).toBe('—');
    expect(formatMarginBps(1250)).toBe('12.50%');
    expect(formatMarginBps(null)).toBe('—');
  });
});
