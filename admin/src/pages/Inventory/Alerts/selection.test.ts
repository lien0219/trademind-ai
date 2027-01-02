import { describe, expect, it } from 'vitest';
import type { InventoryAlertRow } from '@/services/inventory';
import { alertRowKey, alertSelection } from './selection';

describe('inventory alert selection', () => {
  const row = (shopId: string, ...ids: string[]) => ({
    productSkuId: 'shared',
    platformStocks: ids.map((publicationSkuId) => ({ shopId, publicationSkuId })),
  }) as InventoryAlertRow;
  it('keeps only the selected shop bindings, even for a shared SKU', () => {
    const first = row('one', 'a', 'b');
    const second = row('two', 'c');
    expect(alertRowKey(first)).not.toBe(alertRowKey(second));
    expect(alertSelection([first, first])).toEqual({ productSkuIds: ['shared'], publicationSkuIds: ['a', 'b'] });
    expect(alertSelection([first, second]).publicationSkuIds).toEqual(['a', 'b', 'c']);
    expect(alertSelection([row('none')]).publicationSkuIds).toEqual([]);
  });
});
