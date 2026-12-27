export type ProfitDimension = 'shop' | 'platform' | 'product' | 'sku';

type VerifiedAmounts = {
  verifiedRevenueMinor: number | null;
  verifiedProfitMinor: number | null;
  marginBps: number | null;
  currency: string;
};

export type ProfitFees = Record<'productCost' | 'freight' | 'refund' | 'platformFee' | 'advertisingFee' | 'warehouseFee', number>;
export type ProfitGap = keyof ProfitFees | 'currency' | 'attribution' | 'payment' | 'revenue' | 'blocked' | 'mismatch' | 'incomplete';
export type AllocationLine = {
  orderItemId: string;
  productId: string;
  productSkuId: string;
  skuCode: string;
  quantity: number;
  revenueMinor: number;
  fees: ProfitFees;
  profitMinor: number;
};
export type ProfitPeriod = Omit<VerifiedAmounts, 'currency'> & {
  date?: string;
  verifiedCount: number;
  pendingCount: number;
  grossMarginBps: number | null;
  fees?: ProfitFees;
};
export type CurrencyOverview = ProfitPeriod & {
  currency: string;
  knownPendingRevenueMinor: number | null;
  unknownRevenueCount: number;
  gapCounts: Partial<Record<ProfitGap, number>>;
  completeBps: number;
  days: ProfitPeriod[];
};
export type AnalysisOrder = VerifiedAmounts & {
  gaps?: ProfitGap[];
  fees?: ProfitFees;
  allocation?: AllocationLine[];
  allocationIssue?: ProfitGap;
  orderId: string;
  orderNo: string;
  grossMarginBps: number | null;
  pendingReason?: string;
};

export type ProfitGroup = VerifiedAmounts & {
  verifiedUnits?: number;
  allocatedCount?: number;
  allocatedProfitMinor?: number | null;
  key: string;
  label: string;
  verifiedCount: number;
  pendingCount: number;
  orderIds: string[];
  unattributedOrderIds: string[];
};

export type ProfitAnalysis = {
  mode?: 'overview';
  overview?: CurrencyOverview[];
  allocationVersion?: 'sales_units_v1';
  orders: AnalysisOrder[];
  groups: Record<ProfitDimension, ProfitGroup[]>;
  calculatedAt: string;
  formulaVersion: string;
};
