import { describe, expect, it } from 'vitest';
import { EMPTY_SUMMARY } from '@/constants/dashboardDefaults';
import { dashboardTasks, groupTasks, payableTasks, purchaseTasks, receivableTasks } from './operatingTasks';

const data = { ...EMPTY_SUMMARY, lowStockSkus: 10, outOfStockSkus: 4, orderExceptionTotal: 7, readinessBlocked: 1 };

describe('current operating queue', () => {
  it('keeps receivable alerts disjoint and links to the scoped ledger', () => {
    const summary = { asOf: '2026-12-26T00:00:00Z', total: 6, rows: [], allStores: false, forecast: {},
      counts: { excess: 1, overdue: 1, dueToday: 1, review: 1, unconfirmed: 1, blocked: 1 } };
    expect(receivableTasks(summary).map((item) => item.link)).toEqual(
      ['overdue', 'review', 'blocked', 'excess', 'due_today', 'unconfirmed'].map((status) => `/finance/receivables?status=${status}`),
    );
    expect(() => receivableTasks({ ...summary, total: 5 })).toThrow();
  });

  it('links payment reminders to the same disjoint counts and rejects a broken summary', () => {
    const summary = { asOf: '2026-12-26T00:00:00Z', total: 6, orders: [],
      counts: { credit: 1, overdue: 1, dueToday: 1, nextSeven: 1, unconfirmed: 1, blocked: 1 } };
    const rows = payableTasks(summary);
    expect(rows.map((item) => item.link.split('=')[1])).toEqual(['overdue', 'due_today', 'blocked', 'next7', 'credit', 'unconfirmed']);
    expect(() => payableTasks({ ...summary, total: 5 })).toThrow();
  });

  it('orders priorities and counts without summing overlapping domains', () => {
    const tasks = dashboardTasks(data, () => true);
    const groups = groupTasks(tasks, false);
    expect(groups.map(({ priority }) => priority)).toEqual(['urgent', 'follow', 'improve']);
    expect(groups[0].entries.map(({ count }) => count)).toEqual([7, 4]);
    expect(groups[1].entries[0].link).toBe('/inventory/alerts?alertType=low_stock');
    expect(groupTasks(tasks, true).flatMap((list) => list.entries)).toHaveLength(tasks.length);
  });

  it('excludes unauthorized tasks even when zero counts are visible and rejects invalid totals', () => {
    const tasks = dashboardTasks(data, (path) => path.startsWith('/product/'));
    expect(tasks.every(({ link }) => link.startsWith('/product/'))).toBe(true);
    expect(groupTasks(tasks, false)).toHaveLength(1);
    expect(() => dashboardTasks({ ...data, orderExceptionTotal: NaN }, () => true)).toThrow();
    expect(() => purchaseTasks({ approved: 1, partial: 0, waitingSevenDays: -1, pendingApproval: 0 })).toThrow();
  });

  it('separates long waits from approval and links to the existing purchase filters', () => {
    const tasks = purchaseTasks({ approved: 4, partial: 2, waitingSevenDays: 3, pendingApproval: 5 });
    expect(tasks.map(({ count, link }) => [count, link])).toEqual([
      [3, '/procurement/purchase-orders?minWaitingDays=7'], [5, '/procurement/purchase-orders?status=pending_approval'],
    ]);
  });
});
