import { describe, expect, it } from 'vitest';
import { formatSupplierAmount, formatReturnRate, canReceivePurchaseOrder, formatMinorAmount, parseMajorAmountToMinor, remainingQuantity } from './helpers';

describe('procurement helpers', () => {
  it('converts decimal major amounts without floating point arithmetic', () => {
    expect(parseMajorAmountToMinor('12.34')).toBe(1234);
    expect(parseMajorAmountToMinor('12.3')).toBe(1230);
    expect(parseMajorAmountToMinor(12)).toBe(1200);
    expect(() => parseMajorAmountToMinor('12.345')).toThrow('金额最多保留两位小数');
  });

  it('formats minor amounts and protects remaining quantity', () => {
    expect(formatMinorAmount(1234, 'cny')).toBe('CNY 12.34');
    expect(formatMinorAmount(-5, 'usd')).toBe('USD -0.05');
    expect(remainingQuantity(5, 2)).toBe(3);
    expect(remainingQuantity(2, 5)).toBe(0);
  });

  it('keeps large currency totals exact and unavailable return rates distinct from zero', () => {
    expect(formatSupplierAmount('123456789012345678901', 'CNY')).toBe('CNY 1234567890123456789.01');
    expect(formatSupplierAmount('5', 'USD')).toBe('USD 0.05');
    expect(formatSupplierAmount('0', 'CNY')).toBe('CNY 0.00');
    expect(formatSupplierAmount('123', '')).toBe('—');
    expect(formatSupplierAmount('1e5', 'CNY')).toBe('—');
    expect(formatReturnRate(0)).toBe('0.00%');
    expect(formatReturnRate(3333)).toBe('33.33%');
    expect(formatReturnRate()).toBe('—');
    expect(formatReturnRate(10001)).toBe('—');
  });

  it('allows receipts only for approved states', () => {
    expect(canReceivePurchaseOrder('approved')).toBe(true);
    expect(canReceivePurchaseOrder('partially_received')).toBe(true);
    expect(canReceivePurchaseOrder('received')).toBe(false);
  });
});
