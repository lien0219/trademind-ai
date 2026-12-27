import { ok } from './envelope';

export const E2E_WAREHOUSE_ID = 'e2e-warehouse-main';
export const E2E_SUPPLIER_ID = 'e2e-supplier-primary';
export const E2E_SUPPLIER_SKU_ID = 'e2e-supplier-sku-blue';
export const E2E_PRODUCT_SKU_ID = 'e2e-product-sku-blue';
export const E2E_PURCHASE_ORDER_ID = 'e2e-purchase-order-approved';
export const E2E_REPLENISHMENT_DRAFT_ID = 'e2e-purchase-order-replenishment-draft';
export const E2E_PURCHASE_ORDER_ITEM_ID = 'e2e-purchase-order-item-blue';
export const E2E_GOODS_RECEIPT_ITEM_ID = 'e2e-goods-receipt-item-blue';
export const E2E_PURCHASE_RETURN_ID = 'e2e-purchase-return-approved';

export const e2eWarehouse = {
  id: E2E_WAREHOUSE_ID,
  code: 'MAIN',
  name: 'E2E 华东主仓',
  status: 'active',
  isDefault: true,
  createdAt: '2026-08-20T01:00:00Z',
  updatedAt: '2026-08-20T01:00:00Z',
};

export const e2eSupplier = {
  id: E2E_SUPPLIER_ID,
  code: 'SUP-001',
  name: 'E2E 核心供应商',
  status: 'active',
  contactName: '测试联系人',
  phone: '138****5678',
  email: 'te***@example.test',
  createdAt: '2026-08-20T01:00:00Z',
  updatedAt: '2026-08-20T01:00:00Z',
};

export const e2eSupplierSKU = {
  id: E2E_SUPPLIER_SKU_ID,
  supplierId: E2E_SUPPLIER_ID,
  productSkuId: E2E_PRODUCT_SKU_ID,
  productTitle: 'E2E 蓝牙耳机',
  skuCode: 'BLUE-01',
  skuName: '蓝色',
  supplierSkuCode: 'VENDOR-BLUE',
  unitCostMinor: 2599,
  currency: 'CNY',
  minOrderQty: 2,
  leadTimeDays: 7,
};

export const e2ePurchaseOrder = {
  id: E2E_PURCHASE_ORDER_ID,
  purchaseOrderNo: 'PO-E2E-0001',
  supplierId: E2E_SUPPLIER_ID,
  warehouseId: E2E_WAREHOUSE_ID,
  status: 'approved',
  currency: 'CNY',
  totalAmountMinor: 12995,
  revision: 3,
  remark: 'E2E 分批收货测试',
  approvedAt: '2026-08-20T02:00:00Z',
  createdAt: '2026-08-20T01:00:00Z',
  updatedAt: '2026-08-20T02:00:00Z',
  items: [
    {
      id: E2E_PURCHASE_ORDER_ITEM_ID,
      purchaseOrderId: E2E_PURCHASE_ORDER_ID,
      productSkuId: E2E_PRODUCT_SKU_ID,
      supplierSkuId: E2E_SUPPLIER_SKU_ID,
      productTitle: 'E2E 蓝牙耳机',
      skuCode: 'BLUE-01',
      skuName: '蓝色',
      quantity: 5,
      receivedQuantity: 0,
      unitCostMinor: 2599,
      lineAmountMinor: 12995,
    },
  ],
};

export const e2eReplenishmentDraft = {
  ...e2ePurchaseOrder,
  id: E2E_REPLENISHMENT_DRAFT_ID,
  purchaseOrderNo: 'PO-E2E-REPLENISHMENT',
  status: 'draft',
  revision: 1,
  totalAmountMinor: 20792,
  remark: '补货建议人工确认',
  approvedAt: undefined,
  items: [{
    ...e2ePurchaseOrder.items[0],
    purchaseOrderId: E2E_REPLENISHMENT_DRAFT_ID,
    quantity: 8,
    lineAmountMinor: 20792,
  }],
};

export const e2eReceivedPurchaseOrder = {
  ...e2ePurchaseOrder,
  status: 'received',
  revision: 4,
  items: [{ ...e2ePurchaseOrder.items[0], receivedQuantity: 5 }],
};

export const e2ePayable = {
  purchaseOrderId: E2E_PURCHASE_ORDER_ID, supplierId: E2E_SUPPLIER_ID, purchaseOrderNo: e2eReceivedPurchaseOrder.purchaseOrderNo,
  currency: 'CNY', status: 'unconfirmed', version: 'a'.repeat(64), ageDays: 0, overdueDays: 0,
  receivedMinor: '12995', returnedMinor: '2599', paidMinor: null, outstandingMinor: null, creditMinor: null,
  receipts: [{ id: 'e2e-goods-receipt-one', number: 'GR-E2E-0001', amountMinor: '12995', at: '2026-08-21T00:00:00Z' }],
  returns: [{ id: E2E_PURCHASE_RETURN_ID, number: 'PR-E2E-0001', amountMinor: '2599', at: '2026-08-22T00:00:00Z' }],
};
export const e2eConfirmedPayable = {
  ...e2ePayable, status: 'overdue', version: 'b'.repeat(64), dueDate: '2026-08-31', ageDays: 15, overdueDays: 5,
  paidMinor: '1000', outstandingMinor: '9396', creditMinor: '0', reversibleId: 'opening',
  entries: [{ id: 'opening', sequence: 1, purchaseOrderId: E2E_PURCHASE_ORDER_ID, actorId: 'e2e-user', currency: 'CNY',
    reference: 'BOOK-001', kind: 'confirm', dueDate: '2026-08-31', createdAt: '2026-08-22T00:00:00Z', amountMinor: '1000', returnedMinor: '2599' }],
};
export const e2eStatement = {
  supplierId: E2E_SUPPLIER_ID, asOf: '2026-09-05T00:00:00Z', orders: [e2eConfirmedPayable], unconfirmed: 0, blocked: 0,
  currencies: [{ currency: 'CNY', count: 1, outstandingMinor: '9396', creditMinor: '0', overdueMinor: '9396' }],
};

const registerOrder = {
  purchaseOrderId: E2E_PURCHASE_ORDER_ID, purchaseOrderNo: e2ePurchaseOrder.purchaseOrderNo,
  supplierId: E2E_SUPPLIER_ID, warehouseId: E2E_WAREHOUSE_ID, supplierName: e2eSupplier.name, warehouseName: e2eWarehouse.name,
  status: 'overdue', dueDate: '2026-08-31', ageDays: 15, overdueDays: 5, currency: 'CNY', receivedMinor: '12995',
  returnedMinor: '2599', paidMinor: '1000', outstandingMinor: '9396', creditMinor: '0', openingMinor: '1000', payments: {},
};
export const e2ePayableRegister = {
  asOf: e2eStatement.asOf, total: 5,
  counts: { overdue: 1, dueToday: 1, nextSeven: 1, unconfirmed: 1, blocked: 0, credit: 1 },
  orders: [registerOrder,
    { ...registerOrder, purchaseOrderId: 'ap-next', purchaseOrderNo: 'PO-NEXT', status: 'open', dueDate: '2026-09-12',
      ageDays: 31, overdueDays: 0, openingMinor: '0', payments: { '2026-08': '1000' }, productId: 'headphones', productTitle: 'E2E 蓝牙耳机' },
    { ...registerOrder, purchaseOrderId: 'ap-today', purchaseOrderNo: 'PO-TODAY', status: 'due_today', dueDate: '2026-09-05',
      currency: 'USD', ageDays: 61, overdueDays: 0, openingMinor: '500', payments: { '2026-09': '500' } },
    { ...registerOrder, purchaseOrderId: 'ap-credit', purchaseOrderNo: 'PO-CREDIT', status: 'credit', dueDate: '2026-09-01',
      ageDays: 0, overdueDays: 0, openingMinor: '12000', paidMinor: '12000', outstandingMinor: '0', creditMinor: '1604' },
    { ...registerOrder, purchaseOrderId: 'ap-unknown', purchaseOrderNo: 'PO-UNKNOWN', status: 'unconfirmed', dueDate: undefined,
      ageDays: 0, overdueDays: 0, openingMinor: null, paidMinor: null, outstandingMinor: null, creditMinor: null },
  ],
};

export const e2eReturnableReceiptItem = {
  goodsReceiptItemId: E2E_GOODS_RECEIPT_ITEM_ID,
  goodsReceiptId: 'e2e-goods-receipt-one',
  receiptNo: 'GR-E2E-0001',
  purchaseOrderItemId: E2E_PURCHASE_ORDER_ITEM_ID,
  productSkuId: E2E_PRODUCT_SKU_ID,
  productTitle: 'E2E 蓝牙耳机',
  skuCode: 'BLUE-01',
  skuName: '蓝色',
  receivedQuantity: 5,
  allocatedReturnQuantity: 1,
  remainingQuantity: 4,
};

export const e2ePurchaseReturn = {
  id: E2E_PURCHASE_RETURN_ID,
  returnNo: 'PR-E2E-0001',
  purchaseOrderId: E2E_PURCHASE_ORDER_ID,
  purchaseOrderNo: 'PO-E2E-0001',
  supplierId: E2E_SUPPLIER_ID,
  supplierName: 'E2E 核心供应商',
  warehouseId: E2E_WAREHOUSE_ID,
  warehouseName: 'E2E 华东主仓',
  status: 'approved',
  revision: 3,
  reason: '到货质量异常',
  remark: 'E2E 采购退货',
  approvedBy: 'e2e-reviewer',
  approvedAt: '2026-08-22T02:00:00Z',
  itemCount: 1,
  createdAt: '2026-08-22T01:00:00Z',
  updatedAt: '2026-08-22T02:00:00Z',
  items: [{
    id: 'e2e-purchase-return-item-blue',
    purchaseReturnId: E2E_PURCHASE_RETURN_ID,
    goodsReceiptItemId: E2E_GOODS_RECEIPT_ITEM_ID,
    purchaseOrderItemId: E2E_PURCHASE_ORDER_ITEM_ID,
    productSkuId: E2E_PRODUCT_SKU_ID,
    quantity: 1,
    receiptNo: 'GR-E2E-0001',
    receiptQuantity: 5,
    productTitle: 'E2E 蓝牙耳机',
    skuCode: 'BLUE-01',
    skuName: '蓝色',
  }],
};

export const e2eProductSkuHit = {
  productId: 'e2e-product-blue',
  productTitle: 'E2E 蓝牙耳机',
  productSkuId: E2E_PRODUCT_SKU_ID,
  skuCode: 'BLUE-01',
  skuName: '蓝色',
  stock: 10,
};

export function procurementResponse(path: string, query?: URLSearchParams) {
  if (path === '/api/v1/warehouses') return ok({ list: [e2eWarehouse] });
  if (path === '/api/v1/suppliers') return ok({ list: [e2eSupplier] });
  if (path === `/api/v1/suppliers/${E2E_SUPPLIER_ID}/skus`) return ok({ list: [e2eSupplierSKU] });
  if (path === '/api/v1/product-skus/search') return ok({ list: [e2eProductSkuHit] });
  if (path === '/api/v1/purchase-orders') {
    return ok({
      list: [{ ...e2ePurchaseOrder, items: undefined, progress: { ordered: 5, received: 0, outstanding: 5, waitingDays: 8 } }],
      page: 1, pageSize: 20, total: 1, totalPages: 1,
      followUp: { pendingApproval: 0, approved: 1, partial: 0, waitingSevenDays: 1 },
    });
  }
  if (path === `/api/v1/purchase-orders/${E2E_PURCHASE_ORDER_ID}/payable`) return ok(e2eConfirmedPayable);
  if (path === '/api/v1/procurement/payables' && query?.get('mode') === 'forecast') return ok({
    ...e2ePayableRegister, orders: [], forecast: {
      CNY: { overdue: '9396', today: '0', nextSeven: '9396', nextThirty: '9396' },
      USD: { overdue: '0', today: '9396', nextSeven: '0', nextThirty: '0' },
    },
  });
  if (path === '/api/v1/procurement/payables') return ok(query?.get('mode') === 'summary'
    ? { ...e2ePayableRegister, orders: [] } : e2ePayableRegister);
  if (path === '/api/v1/procurement/supplier-statement') return ok(e2eStatement);
  if (path === '/api/v1/procurement/supplier-performance') {
    return ok({
      supplierId: E2E_SUPPLIER_ID, sampleSize: 3, hasMore: false, excluded: [],
      currencies: [
        { currency: 'CNY', orderCount: 2, amountMinor: '24995', ordered: 10, received: 5, outstanding: 5, returned: 1, returnRateBps: 2000, fullyReceived: 1, averageReceiptHours: 48 },
        { currency: 'USD', orderCount: 1, amountMinor: '3000', ordered: 2, received: 0, outstanding: 2, returned: 0, fullyReceived: 0 },
      ],
      priceChanges: [{ productSkuId: E2E_PRODUCT_SKU_ID, skuCode: 'BLUE-01', currency: 'CNY',
        orderId: E2E_PURCHASE_ORDER_ID, orderNo: e2ePurchaseOrder.purchaseOrderNo, unitCostMinor: 2599,
        previousOrderId: 'e2e-older-order', previousOrderNo: 'PO-E2E-0000', previousUnitCostMinor: 2400 }],
    });
  }
  if (path === '/api/v1/procurement/replenishment-suggestions') {
    const days = Number(query?.get('analysisDays'));
    const analysis = days === 90 ? { days, risk: 'short_history' } : days ? {
      days, risk: 'lead_shortfall', outbound: days * 2, salesReturns: 2, refundRestores: 1,
      dailyOutbound: 2, averageOnHand: 12, turnover: Number((days / 6).toFixed(3)), coverageDays: 1,
      projectedCoverageDays: 1.5, leadTimeDays: 7, leadDemand: 14, leadGap: 15, referenceQuantity: 16,
    } : undefined;
    return ok({
      health: query?.get('health') === '1' && analysis ? { total: 1, counts: { [analysis.risk]: 1 }, excessUnits: 0, quoteMinor: {}, unpriced: 0 } : undefined,
      analysisAsOf: days ? '2026-12-24T00:00:00Z' : undefined,
      warehouseId: E2E_WAREHOUSE_ID,
      warehouseCode: e2eWarehouse.code,
      warehouseName: e2eWarehouse.name,
      list: [{
        warehouseId: E2E_WAREHOUSE_ID,
        warehouseCode: e2eWarehouse.code,
        warehouseName: e2eWarehouse.name,
        productId: 'e2e-product-blue',
        productTitle: 'E2E 补货耳机',
        analysis,
        productSkuId: E2E_PRODUCT_SKU_ID,
        skuCode: 'BLUE-01',
        skuName: '蓝色',
        availableStock: 2,
        inTransitTransfer: 1,
        pendingPurchase: 0,
        warningStock: 10,
        safetyStock: 4,
        deficit: 7,
        suggestedQuantity: 8,
        minOrderQty: 4,
        unitCostMinor: 2599,
        currency: 'CNY',
        leadTimeDays: 7,
        supplierId: E2E_SUPPLIER_ID,
        supplierSkuId: E2E_SUPPLIER_SKU_ID,
        supplierName: e2eSupplier.name,
        supplierOptions: [{
          supplierId: E2E_SUPPLIER_ID,
          supplierSkuId: E2E_SUPPLIER_SKU_ID,
          supplierName: e2eSupplier.name,
          unitCostMinor: 2599,
          currency: 'CNY',
          minOrderQty: 4,
          leadTimeDays: 7,
        }],
        suggestionHash: 'a'.repeat(64),
        status: 'actionable',
        inventoryOnHandTotal: 2,
        inventorySellableTotal: 2,
        inventoryBalanceCount: 1,
      }],
      page: 1,
      pageSize: 20,
      total: 1,
      totalPages: 1,
    });
  }
  if (path === `/api/v1/purchase-orders/${E2E_PURCHASE_ORDER_ID}`) return ok(e2ePurchaseOrder);
  if (path === `/api/v1/purchase-orders/${E2E_REPLENISHMENT_DRAFT_ID}`) return ok(e2eReplenishmentDraft);
  if (path === `/api/v1/purchase-orders/${E2E_PURCHASE_ORDER_ID}/returnable-receipt-items`) return ok({ list: [e2eReturnableReceiptItem] });
  if (path === '/api/v1/purchase-returns') {
    return ok({ list: [{ ...e2ePurchaseReturn, items: undefined }], page: 1, pageSize: 20, total: 1, totalPages: 1 });
  }
  if (path === `/api/v1/purchase-returns/${E2E_PURCHASE_RETURN_ID}`) return ok(e2ePurchaseReturn);
  return null;
}
