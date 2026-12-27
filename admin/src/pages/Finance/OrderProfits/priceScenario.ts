import { verifiedSkuBasis } from '@/utils/skuEvidence';

export const priceBasis = verifiedSkuBasis;
const safe = (value: unknown): value is number => Number.isSafeInteger(value);
export type PriceBasis = NonNullable<ReturnType<typeof priceBasis>>;

// Constant volume and constant historical expense per unit, not a fee schedule.
// Round only the final unit price upward, in the original currency's minor unit.
export function priceTarget(basis: PriceBasis, margin: number | null) {
  if (!safe(margin) || margin < 0 || margin >= 100 || basis.expenses === 0n) return;
  const divisor = basis.units * BigInt(100 - margin);
  const price = (basis.expenses * 100n + divisor - 1n) / divisor;
  const revenue = price * basis.units;
  if (!safe(Number(revenue))) return;
  return { price: Number(price), profit: Number(revenue - basis.expenses) };
}
