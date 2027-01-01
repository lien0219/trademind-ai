import type { InventoryAlertRow } from '@/services/inventory';

export function alertRowKey(row: InventoryAlertRow) {
  return row.productSkuId + ':' + (row.platformStocks?.[0]?.shopId ?? '');
}

// A tenant-wide SKU can contain many shops. Keep only bindings returned
// for the rows the operator actually selected, including repeated listings.
export function alertSelection(rows: InventoryAlertRow[]) {
  const bindings = rows.flatMap((row) => row.platformStocks ?? []);
  return {
    productSkuIds: [...new Set(rows.map((row) => row.productSkuId))],
    publicationSkuIds: [...new Set(bindings.map((line) => line.publicationSkuId).filter(Boolean))],
  };
}
