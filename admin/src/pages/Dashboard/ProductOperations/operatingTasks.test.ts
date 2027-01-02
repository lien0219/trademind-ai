import { describe, expect, it } from 'vitest';
import { validateDashboard } from '@/services/dashboard';
import { bindCard, metricIssue } from './metricStatus';
import { EMPTY_SUMMARY } from '@/constants/dashboardDefaults';
import { dashboardTasks, groupTasks, payableTasks, purchaseTasks, receivableTasks } from './operatingTasks';

const data = { ...EMPTY_SUMMARY, lowStockSkus: 10, outOfStockSkus: 4, orderExceptionTotal: 7, readinessBlocked: 1 };

describe('current operating queue', () => {
  it('validates metric status and propagates partial stock to combined indicators', () => {
    const payload = { summary: data, metricIssues: { lowStockSkus: 'partial', orderExceptionTotal: 'unavailable' } } as const;
    const { metricIssues } = validateDashboard(payload);
    expect(metricIssue(metricIssues, 'inventoryAlerts', 'lowStockSkus')).toBe('partial');
    expect(metricIssue(metricIssues, 'lowStockSkus', 'orderExceptionTotal')).toBe('unavailable');
    expect(metricIssue(metricIssues, 'aiTaskFailedCount')).toBeUndefined();
    expect(() => validateDashboard({ summary: { ...data, orderExceptionTotal: -1 } })).toThrow();
    expect(() => validateDashboard({ summary: data, metricIssues: JSON.parse('{"lowStockSkus":"wrong"}') })).toThrow();
  });

  it('distinguishes missing metadata, a verified zero and a restricted source', () => {
    const legacy = validateDashboard({ summary: data, metricIssues: undefined });
    expect(() => validateDashboard({ summary: data, recentIssue: 'unknown' })).toThrow();
    expect(dashboardTasks(data, () => true, { orderExceptions: 'partial' }).find((item) => item.link.startsWith('/orders/'))?.issue).toBe('partial');
    expect(legacy.metricIssues).toMatchObject({ lowStockSkus: 'unavailable', imageTaskFailed: 'unavailable' });
    expect(validateDashboard({ summary: data, metricIssues: {} }).metricIssues).toEqual({});
    const template = { key: 'inventory_alerts', count: 0, issue: 'partial' as const };
    expect(bindCard(template, { ...data, inventoryAlerts: 14 }, { outOfStockSkus: 'restricted' }))
      .toMatchObject({ count: 14, issue: 'restricted' });
    expect(bindCard({ key: 'draft', count: 0 }, data, { readyProducts: 'unavailable' }))
      .toMatchObject({ issue: 'unavailable' });
    expect(() => validateDashboard({ summary: data, metricIssues: {}, todos: [{ key: 'draft', count: -1, link: '/product/drafts' }] })).toThrow();
    expect(() => validateDashboard({ summary: data, metricIssues: {}, exceptions: [{ key: 'draft', count: 1, issue: 'unknown', link: '/product/drafts' }] })).toThrow();
  });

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

  it('links unresolved customer sends to the matching filter only when visible', () => {
    const summary = { ...EMPTY_SUMMARY, customerSendFailedCount: 3 };
    const entries = groupTasks(dashboardTasks(summary, () => true), false, 'customer');
    expect(entries[0].entries[0]).toMatchObject({ count: 3, link: '/customer/conversations?sendFailed=1' });
    expect(groupTasks(dashboardTasks(summary, () => false), false)).toEqual([]);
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

  it('keeps failed or incomplete metrics visible without exposing unauthorized tasks', () => {
    const tasks = dashboardTasks(data, (path) => path.startsWith('/inventory/'), {
      lowStockSkus: 'partial', inventorySyncFailedCount: 'unavailable', orderExceptionTotal: 'unavailable',
    });
    const groups = groupTasks(tasks, false, 'inventory', 'follow');
    expect(groups).toHaveLength(1);
    expect(groups[0].entries.map((item) => [item.issue, item.count])).toEqual([['partial', 10], ['unavailable', 0]]);
    expect(groupTasks(tasks, true, 'orders')).toEqual([]);
    expect(groupTasks(tasks, false, 'inventory', 'urgent')[0].entries[0].count).toBe(4);
    const restricted = dashboardTasks(EMPTY_SUMMARY, () => true, { orderExceptionTotal: 'restricted' });
    expect(groupTasks(restricted, false)[0].entries[0].issue).toBe('restricted');
  });

  it('separates long waits from approval and links to the existing purchase filters', () => {
    const tasks = purchaseTasks({ approved: 4, partial: 2, waitingSevenDays: 3, pendingApproval: 5 });
    expect(tasks.map(({ count, link }) => [count, link])).toEqual([
      [3, '/procurement/purchase-orders?minWaitingDays=7'], [5, '/procurement/purchase-orders?status=pending_approval'],
    ]);
  });
});
