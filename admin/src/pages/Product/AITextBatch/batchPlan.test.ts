import { describe, expect, it } from 'vitest';
import { buildBatchPlan, checkMatchesPlan, parseProductIds, withPreset } from './batchPlan';

const plan = buildBatchPlan(['a'], 'both', { language: 'ja', keywords: ' 軽量,旅行，軽量 ', forbiddenWords: 'free，, sale' });
const item = { productId: 'a', productTitle: 'Test product', operationLabel: 'test', statusLabel: 'ready', issues: [] };
const valid = {
  summary: { productCount: 1, itemCount: 2, readyCount: 1, warningCount: 1, blockedCount: 0 },
  items: [
    { ...item, operationType: 'description', status: 'warning' },
    { ...item, operationType: 'title', status: 'ready' },
  ],
};

describe('AI text batch plans', () => {
  it('freezes the selected products and normalizes input exactly once for check and create', () => {
    const ids = parseProductIds('?productIds=a%2Ca%2C%20b%20');
    expect(ids).toEqual(['a', 'b']);
    const single = buildBatchPlan(ids, 'title', {});
    ids.pop();
    expect(single.productIds).toEqual(['a', 'b']);
    expect(single.options.keywords).toEqual([]);
    expect(plan.options).toEqual({ language: 'ja', keywords: ['軽量', '旅行'], forbiddenWords: ['free', 'sale'] });
    expect(plan.operationTypes).toEqual(['title', 'description']);
  });

  it('preserves operator constraints and does not set a hidden title limit for description-only work', () => {
    const original = { platform: 'Shopee', maxLength: 150, forbiddenWords: 'sale', remark: 'internal' };
    expect(withPreset(original, 'compact', 'description')).toEqual({ ...original, language: 'en', tone: 'concise' });
    expect(withPreset(original, 'compact', 'title')).toMatchObject({ ...original, maxLength: 80 });
    expect(original.maxLength).toBe(150);
  });

  it('accepts reordered results, not duplicate, stale, unknown, blocked or inconsistent checks', () => {
    expect(checkMatchesPlan(plan, valid)).toBe(true);
    expect(checkMatchesPlan(plan, { ...valid, items: [valid.items[0], valid.items[0]] })).toBe(false);
    expect(checkMatchesPlan(plan, { ...valid, items: [valid.items[0], { ...valid.items[1], productId: 'b' }] })).toBe(false);
    for (const status of ['blocked', 'missing']) {
      expect(checkMatchesPlan(plan, { ...valid, items: [valid.items[0], { ...valid.items[1], status }] })).toBe(false);
    }
    expect(checkMatchesPlan(plan, { ...valid, summary: { ...valid.summary, blockedCount: 1 } })).toBe(false);
    expect(checkMatchesPlan(plan, null)).toBe(false);
  });
});
