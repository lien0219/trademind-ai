import { ok } from './envelope';

export const E2E_ORDER_PROFIT_ORDER_ID = 'e2e-order-profit-1';
export const E2E_ORDER_PROFIT_FORMULA_VERSION = 'order_profit_estimate_v6';

const available = (amountMinor: number, source: string, sourceAt: string) => ({
  amountMinor,
  knownAmountMinor: amountMinor,
  currency: 'CNY',
  status: 'available',
  source,
  sourceAt,
});

export const e2eOrderProfit = {
  orderId: E2E_ORDER_PROFIT_ORDER_ID,
  orderNo: 'SO-E2E-PROFIT-0001',
  platform: 'douyin_shop',
  shopId: 'e2e-shop-douyin',
  shopName: 'E2E 抖店旗舰店',
  warehouseId: 'e2e-warehouse-main',
  warehouseCode: 'WH-EAST',
  warehouseName: 'E2E 华东主仓',
  currency: 'CNY',
  status: 'complete',
  orderStatus: 'shipped',
  paymentStatus: 'paid',
  fulfillmentStatus: 'fulfilled',
  knownContributionMinor: 3010,
  estimatedProfitMinor: 3010,
  estimatedMarginBps: 3010,
  components: {
    revenue: available(10000, 'order_total', '2026-09-05T02:00:00Z'),
    productCost: available(4000, 'fulfillment_cost_snapshot', '2026-09-05T03:05:00Z'),
    freight: available(1000, 'carrier_freight_ledger', '2026-09-05T03:00:00Z'),
    refund: available(500, 'refund_execution_ledger', '2026-09-05T04:00:00Z'),
    platformFee: available(1000, 'platform_settlement_ledger', '2026-09-05T05:00:00Z'),
    advertisingFee: available(300, 'advertising_fee_ledger', '2026-09-08T02:00:00Z'),
    warehouseFee: available(190, 'warehouse_fee_ledger', '2026-09-08T01:10:00Z'),
  },
  issues: [],
  related: {
    fulfillmentWaveId: 'e2e-wave-profit-1',
    supplierIds: ['e2e-supplier-primary'],
    productCostSnapshotIds: ['e2e-cost-snapshot-1'],
    refundExecutionIds: ['e2e-refund-profit-1'],
    settlementReconciliationId: 'e2e-settlement-reconciliation-1',
    settlementTransactionIds: ['e2e-settlement-transaction-1'],
    advertisingFeeImportId: 'e2e-advertising-fee-import-1',
    advertisingFeeSpendId: 'e2e-advertising-fee-spend-1',
    advertisingFeeAllocationId: 'e2e-advertising-fee-allocation-1',
    advertisingFeeAdjustmentIds: ['e2e-advertising-fee-adjustment-1'],
    warehouseFeeSnapshotId: 'e2e-warehouse-fee-snapshot-1',
    warehouseFeeAdjustmentIds: ['e2e-warehouse-fee-adjustment-1'],
    freightFeeChargeIds: ['e2e-freight-fee-charge-1'],
    freightFeeImportIds: ['e2e-freight-fee-import-1'],
    freightFeeAdjustmentIds: [],
    freightShipmentCount: 1,
    freightBilledShipmentCount: 1,
  },
  orderedAt: '2026-09-05T01:00:00Z',
  calculatedAt: '2026-09-06T01:00:00Z',
  formulaVersion: E2E_ORDER_PROFIT_FORMULA_VERSION,
};

export const e2eOrderProfitDetail = {
  ...e2eOrderProfit,
  productCostLines: [
    {
      orderItemId: 'e2e-order-profit-item-1',
      productId: 'e2e-product-headphones',
      productSkuId: 'e2e-product-sku-blue',
      productTitle: 'E2E 蓝牙耳机',
      skuCode: 'BLUE-01',
      quantity: 2,
      unitCostMinor: 2000,
      lineCostMinor: 4000,
      currency: 'CNY',
      status: 'available',
      source: 'fulfillment_cost_snapshot',
      costBasis: 'snapshot',
      sourceAt: '2026-09-04T02:00:00Z',
      snapshotId: 'e2e-cost-snapshot-1',
      resolutionStatus: 'resolved',
      capturedAt: '2026-09-05T03:05:00Z',
      supplierId: 'e2e-supplier-primary',
      supplierSkuId: 'e2e-supplier-sku-primary',
      supplierName: 'E2E 核心供应商',
      supplierSkuCode: 'E2E-BLUE-01',
      candidateCount: 1,
    },
  ],
};

export function orderProfitResponse(path: string, query?: URLSearchParams) {
  if (path === '/api/v1/finance/profit-analysis') {
    const fees = { productCost: 4000, freight: 1000, refund: 500, platformFee: 1000, advertisingFee: 300, warehouseFee: 190 };
    const verified = {
      fees,
      orderId: E2E_ORDER_PROFIT_ORDER_ID, orderNo: e2eOrderProfit.orderNo, currency: 'CNY',
      verifiedRevenueMinor: 10000, verifiedProfitMinor: 3010, marginBps: 3010, grossMarginBps: 5789,
    };
    const loss = {
      fees: { ...fees, productCost: 9200 },
      orderId: 'e2e-profit-loss', orderNo: 'SO-LOSS', currency: 'CNY',
      verifiedRevenueMinor: 10000, verifiedProfitMinor: -2190, marginBps: -2190, grossMarginBps: 315,
    };
    const pending = {
      orderId: 'e2e-profit-pending', orderNo: 'SO-PENDING', currency: 'CNY',
      verifiedRevenueMinor: null, verifiedProfitMinor: null, marginBps: null, grossMarginBps: null,
      pendingReason: 'historical_cost_snapshot_missing', gaps: ['productCost'],
    };
    const summary = {
      currency: 'CNY', verifiedCount: 2, pendingCount: 1, verifiedRevenueMinor: 20000,
      verifiedProfitMinor: 820, marginBps: 410, orderIds: [verified.orderId, loss.orderId, pending.orderId],
      verifiedUnits: 4, unattributedOrderIds: [],
    };
    const single = (order: typeof verified | typeof pending, key: string, label: string) => ({
      ...order, key, label, verifiedUnits: order.verifiedProfitMinor == null ? 0 : 2, verifiedCount: order.verifiedProfitMinor === null ? 0 : 1,
      pendingCount: order.verifiedProfitMinor === null ? 1 : 0, orderIds: [order.orderId], unattributedOrderIds: [],
    });
    if (query?.get('mode') === 'overview') {
      const period = { verifiedRevenueMinor: 20000, verifiedProfitMinor: 820, marginBps: 410, grossMarginBps: 3052,
        verifiedCount: 2, pendingCount: 1, fees: { productCost: 13200, freight: 2000, refund: 1000, platformFee: 2000, advertisingFee: 600, warehouseFee: 380 } };
      return ok({ mode: 'overview', orders: [], groups: { shop: [], platform: [], product: [], sku: [] },
        calculatedAt: e2eOrderProfit.calculatedAt, formulaVersion: E2E_ORDER_PROFIT_FORMULA_VERSION,
        overview: [{ ...period, currency: 'CNY', knownPendingRevenueMinor: 10000, unknownRevenueCount: 0, gapCounts: { productCost: 1 },
          completeBps: 6666, days: [{ ...period, date: query.get('end')?.slice(0, 10) || '2026-09-05' }] }],
      });
    }
    if (query?.get('allocation') === 'sales_units_v1') {
      const allocation = ['BLUE', 'GREEN'].map((skuCode) => ({ skuCode, orderItemId: `item-${skuCode}`, productId: 'headphones',
        productSkuId: `id-${skuCode}`, quantity: 1, revenueMinor: 5000, profitMinor: 1505,
        fees: { productCost: 2000, freight: 500, refund: 250, platformFee: 500, advertisingFee: 150, warehouseFee: 95 } }));
      return ok({ allocationVersion: 'sales_units_v1', calculatedAt: e2eOrderProfit.calculatedAt, formulaVersion: E2E_ORDER_PROFIT_FORMULA_VERSION,
        orders: [{ ...verified, gaps: ['attribution'], allocation }, loss, pending],
        groups: { shop: [{ ...summary, key: e2eOrderProfit.shopId, label: e2eOrderProfit.shopName }],
          platform: [{ ...summary, key: e2eOrderProfit.platform, label: e2eOrderProfit.platform }],
          product: [single(verified, 'headphones', 'E2E 蓝牙耳机'), single(loss, 'e2e-loss', 'E2E 亏损耳机'), single(pending, 'e2e-gap', 'E2E 待核算耳机')],
          sku: [...allocation.map((line) => ({ ...single(pending, line.productSkuId, line.skuCode), orderIds: [verified.orderId],
            unattributedOrderIds: [verified.orderId], allocatedCount: 1, allocatedProfitMinor: line.profitMinor })),
            single(loss, 'e2e-red', 'RED-01'), single(pending, 'e2e-gap-sku', 'BLACK-01')] },
      });
    }
    return ok({
      orders: [verified, loss, pending], calculatedAt: e2eOrderProfit.calculatedAt,
      formulaVersion: E2E_ORDER_PROFIT_FORMULA_VERSION,
      groups: {
        shop: [{ ...summary, key: e2eOrderProfit.shopId, label: e2eOrderProfit.shopName }],
        platform: [{ ...summary, key: e2eOrderProfit.platform, label: e2eOrderProfit.platform }],
        product: [single(loss, 'e2e-loss', 'E2E 亏损耳机'), single(verified, 'e2e-product-headphones', 'E2E 蓝牙耳机'), single(pending, 'e2e-gap', 'E2E 待核算耳机')],
        sku: [single(loss, 'e2e-red', 'RED-01'), single(verified, 'e2e-product-sku-blue', 'BLUE-01'), single(pending, 'e2e-gap-sku', 'BLACK-01')],
      },
    });
  }
  if (path === '/api/v1/order-profits/e2e-profit-pending') {
    return ok({
      ...e2eOrderProfitDetail, orderId: 'e2e-profit-pending', orderNo: 'SO-PENDING', status: 'pending',
      knownContributionMinor: 7010, estimatedProfitMinor: null, estimatedMarginBps: null,
      components: { ...e2eOrderProfit.components, productCost: { ...e2eOrderProfit.components.productCost, status: 'missing', amountMinor: null, knownAmountMinor: 0 } },
      issues: [{ component: 'productCost', code: 'historical_cost_snapshot_missing', message: 'E2E 缺少履约成本快照' }],
      productCostLines: [{ orderItemId: 'e2e-missing-item', productTitle: 'E2E 待核算耳机', skuCode: 'BLACK-01', quantity: 1, currency: 'CNY', status: 'missing', unitCostMinor: null, lineCostMinor: null, source: 'fulfillment_cost_snapshot' }],
      related: { ...e2eOrderProfit.related, productCostSnapshotIds: [], supplierIds: [] },
    });
  }
  if (path === '/api/v1/order-profits/e2e-profit-loss') {
    return ok({
      ...e2eOrderProfitDetail, orderId: 'e2e-profit-loss', orderNo: 'SO-LOSS',
      knownContributionMinor: -2190, estimatedProfitMinor: -2190, estimatedMarginBps: -2190,
      components: { ...e2eOrderProfit.components, productCost: { ...e2eOrderProfit.components.productCost, amountMinor: 9200, knownAmountMinor: 9200 } },
      productCostLines: [{ ...e2eOrderProfitDetail.productCostLines[0], productTitle: 'E2E 亏损耳机', productId: 'e2e-loss', productSkuId: 'e2e-red', skuCode: 'RED-01', unitCostMinor: 4600, lineCostMinor: 9200 }],
    });
  }
  if (path === '/api/v1/order-profits') {
    return ok({
      list: [e2eOrderProfit],
      page: 1,
      pageSize: 20,
      total: 1,
      totalPages: 1,
      calculatedAt: e2eOrderProfit.calculatedAt,
      formula: {
        version: E2E_ORDER_PROFIT_FORMULA_VERSION,
        revenueSource: 'orders.total_amount converted exactly to the currency minor unit',
        productCostSource: 'immutable fulfillment cost snapshots for fulfilled orders; current active supplier catalog estimates for unfulfilled orders only',
        freightSource: 'latest confirmed local freight quote unless a complete, currency-consistent carrier bill covers every current shipment',
        freightActualSource: 'confirmed carrier invoice facts with full shipment coverage; partial, mismatched, or invalid facts do not replace the local estimate',
        refundSource: 'succeeded local refund execution facts',
        platformFeeSource: 'matched immutable platform settlement transactions',
        advertisingFeeSource: 'confirmed shop-local-day equal paid-order allocations plus append-only adjustments',
        warehouseFeeSource: 'confirmed immutable warehouse operation fee snapshots plus append-only adjustments',
        missingFeeBehavior: 'unmatched platform fees and missing, settlement-covered, or invalid advertising and warehouse fees remain null; incomplete carrier bills leave the local freight estimate marked pending',
      },
    });
  }
  if (path === `/api/v1/order-profits/${E2E_ORDER_PROFIT_ORDER_ID}`) {
    return ok(e2eOrderProfitDetail);
  }
  return null;
}
