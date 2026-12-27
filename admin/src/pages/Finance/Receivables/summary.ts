import { tr } from '@/i18n';
import { currencyMinorExponent } from '@/services/profitability';
import type { Receivable } from '@/services/receivables';
import { formatCash } from '@/utils/cashPlan';

export function summarize(rows: Receivable[], asOf: string) {
  const today = Date.parse(asOf.slice(0, 10));
  let excluded = 0;
  const currencies = new Map<string, { net: bigint; received: bigint; due: bigint; overdue: bigint; excess: bigint; today: bigint; week: bigint; month: bigint }>();
  for (const row of rows) {
    if (row.netMinor == null || row.outstandingMinor == null || row.receivedMinor == null || row.excessMinor == null) {
      excluded++;
      continue;
    }
    const group = currencies.get(row.currency) ?? { net: 0n, received: 0n, due: 0n, overdue: 0n, excess: 0n, today: 0n, week: 0n, month: 0n };
    group.net += BigInt(row.netMinor);
    group.received += BigInt(row.receivedMinor);
    const outstanding = BigInt(row.outstandingMinor);
    group.due += outstanding;
    if (outstanding > 0n && row.dueDate) {
      const days = (Date.parse(row.dueDate) - today) / 86400000;
      if (days === 0) group.today += outstanding;
      if (days >= 0 && days <= 7) group.week += outstanding;
      if (days >= 0 && days <= 30) group.month += outstanding;
    }
    group.excess += BigInt(row.excessMinor);
    if (row.overdueDays > 0) group.overdue += BigInt(row.outstandingMinor);
    currencies.set(row.currency, group);
  }
  const totals = [...currencies].map(([currency, group]) => {
    const show = (value: bigint) => formatCash(value, currency, currencyMinorExponent(currency));
    return { currency, values: [
      [tr('确认应收'), show(group.net)], [tr('已收合计'), show(group.received)], [tr('未收余额'), show(group.due)],
      [tr('多收金额'), show(group.excess)],
      [tr('其中逾期'), show(group.overdue)], [tr('今日到期'), show(group.today)],
      [tr('截至第 7 天'), show(group.week)], [tr('截至第 30 天'), show(group.month)],
    ] };
  });
  return { totals, excluded };
}
