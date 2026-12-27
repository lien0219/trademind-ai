import type { ReplenishmentSuggestion } from '@/services/procurement';

type StockInput = Pick<ReplenishmentSuggestion, 'analysis' | 'status' | 'availableStock' | 'safetyStock' |
  'inTransitTransfer' | 'pendingPurchase' | 'supplierOptions'>;
const inRange = (n: unknown, min: number, max: number): n is number =>
  typeof n === 'number' && Number.isSafeInteger(n) && n >= min && n <= max;
const ceil = (n: bigint, d: bigint) => (n + d - 1n) / d;
const maxQuantity = 1_000_000; // procurement.maxQuantity

// Match the server's unrounded outbound/lead/MOQ calculation at 0% + 0 days.
// Only extrapolate a validated baseline. No change to the purchase suggestion.
export function stockScenario(row: StockInput, asOf: string | undefined, growth: number | null, buffer: number | null) {
  const { analysis: a, availableStock, safetyStock, inTransitTransfer, pendingPurchase, supplierOptions } = row;
  const supplier = supplierOptions?.length === 1 ? supplierOptions[0] : undefined;
  if (!a || !['actionable', 'not_needed'].includes(row.status) || ![7, 30, 90].includes(a.days) ||
      !['out_of_stock', 'lead_shortfall', 'inbound_dependent', 'covered', 'high_cover'].includes(a.risk) ||
      !inRange(a.outbound, 1, Number.MAX_SAFE_INTEGER) || !inRange(a.leadTimeDays, 1, 3650) ||
      !supplier?.supplierId || !supplier.supplierSkuId || a.leadTimeDays !== supplier.leadTimeDays ||
      !inRange(supplier.minOrderQty, 1, maxQuantity) || !inRange(a.referenceQuantity, 0, maxQuantity) ||
      ![availableStock, safetyStock, inTransitTransfer, pendingPurchase].every((n) => inRange(n, 0, 10_000_000_000)) ||
      !inRange(growth, -90, 200) || !inRange(buffer, 0, 90)) return;
  const lead = BigInt(a.leadTimeDays);
  const lot = BigInt(supplier.minOrderQty);
  const incoming = BigInt(inTransitTransfer + pendingPurchase);
  const days = BigInt(a.days);
  const quantity = (need: bigint, arrivals: bigint) => {
    const gap = need - BigInt(availableStock) - arrivals;
    return gap <= 0n ? 0n : ceil(gap, lot) * lot;
  };
  const baseline = ceil(BigInt(a.outbound) * lead, days);
  const initialNeed = baseline + BigInt(safetyStock);
  const initialGap = initialNeed - BigInt(availableStock) - incoming;
  if (Number(baseline) !== a.leadDemand || Number(initialGap > 0n ? initialGap : 0n) !== a.leadGap ||
      quantity(initialNeed, incoming) !== BigInt(a.referenceQuantity)) return;

  const demand = BigInt(a.outbound) * BigInt(100 + growth);
  const period = days * 100n;
  const bufferUnits = ceil(demand * BigInt(buffer), period);
  const safety = bufferUnits > BigInt(safetyStock) ? bufferUnits : BigInt(safetyStock);
  const need = ceil(demand * lead, period) + safety;
  const withArrivals = quantity(need, incoming);
  const withoutArrivals = quantity(need, 0n);
  if (withoutArrivals > BigInt(maxQuantity)) return;
  const snapshot = asOf ? Date.parse(asOf) : NaN;
  const depletion = snapshot + Number(BigInt(availableStock) * period * 86400000n / demand);
  return {
    safety: Number(safety), withArrivals: Number(withArrivals), withoutArrivals: Number(withoutArrivals),
    depletion: Number.isFinite(depletion) && depletion <= 8640000000000000 ? depletion : undefined,
  };
}
