import { tr, trFormat } from '@/i18n';
import type { DashboardSummary, MetricIssue, MetricIssues } from '@/services/dashboard';
import type { ReceivableReport } from '@/services/receivables';
import type { PayableRegister } from '@/services/payables';
import type { PurchaseFollowUp } from '@/services/procurement';
import type { CurrencyOverview } from '@/types/profitAnalysis';
import { metricIssue } from './metricStatus';

export type Priority = 'urgent' | 'follow' | 'improve';
export type OperatingTask = { issue?: MetricIssue; priority: Priority; title: () => string; count: number; link: string };
export const priorityLabels = {
  urgent: () => tr('优先处理'), follow: () => tr('及时跟进'), improve: () => tr('商品完善'),
};

function task(priority: Priority, count: number, title: () => string, link: string): OperatingTask {
  if (!Number.isSafeInteger(count) || count < 0) throw new Error('Invalid operating task count');
  return { priority, title, count, link };
}

// Use only the live summary. Default cards are navigation samples, not counts.
export function dashboardTasks(summary: DashboardSummary, allowed: (path: string) => boolean, issues: MetricIssues = {}) {
  const defs: [Priority, Exclude<keyof DashboardSummary, 'configRiskCount' | 'customerSendFailedCount'>, () => string, string][] = [
    ['urgent', 'orderExceptionTotal', () => tr('订单异常'), '/orders/exceptions?status=open'],
    ['urgent', 'outOfStockSkus', () => tr('可用库存为零'), '/inventory/alerts?alertType=out_of_stock'],
    ['urgent', 'publishFailedTasks', () => tr('刊登失败'), '/product/publish-tasks?status=failed'],
    ['urgent', 'failedTaskTotal', () => tr('失败任务待处理'), '/ops/task-center/failures?normalizedStatus=failed'],
    ['follow', 'lowStockSkus', () => tr('低库存'), '/inventory/alerts?alertType=low_stock'],
    ['follow', 'inventorySyncFailedCount', () => tr('库存同步失败'), '/inventory/alerts?alertType=inventory_sync_failed'],
    ['follow', 'customerPendingReplyCount', () => tr('客服待回复'), '/customer/conversations?status=pending_reply'],
    ['follow', 'collectFailedCount', () => tr('采集失败'), '/collect/tasks?status=failed'],
    ['follow', 'imageTaskFailed', () => tr('AI 图片任务失败'), '/ai/image-tasks?status=failed'],
    ['improve', 'readinessBlocked', () => tr('基础资料待完善'), '/product/drafts?readiness=blocked'],
    ['improve', 'missingAiTitleCount', () => tr('待补 AI 标题'), '/product/drafts?missingAiTitle=1'],
    ['improve', 'missingAiDescriptionCount', () => tr('待补 AI 描述'), '/product/drafts?missingAiDescription=1'],
  ];
  const tasks: OperatingTask[] = defs.filter(([, , , link]) => allowed(link.split('?')[0])).map(([priority, key, title, link]) =>
    ({ ...task(priority, summary[key], title, link), issue: metricIssue(issues, key) }));
  // Older servers do not have the conversation-level failure count.
  if (allowed('/customer/conversations') && summary.customerSendFailedCount !== undefined) {
    tasks.push({ ...task('urgent', summary.customerSendFailedCount, () => tr('客服发送失败'), '/customer/conversations?sendFailed=1'),
      issue: issues.customerSendFailedCount });
  }
  return tasks;
}

export function purchaseTasks(data: PurchaseFollowUp) {
  // Waiting seven days overlaps approved and partially received orders.
  return [
    task('follow', data.waitingSevenDays, () => trFormat('待收满 {count} 天', { count: 7 }), '/procurement/purchase-orders?minWaitingDays=7'),
    task('follow', data.pendingApproval, () => tr('采购待审批'), '/procurement/purchase-orders?status=pending_approval'),
  ];
}

export function payableTasks(summary: PayableRegister) {
  if (!summary?.counts || !Array.isArray(summary.orders) || summary.orders.length !== 0 ||
      !Number.isSafeInteger(summary.total) || summary.total < 0 || !Number.isFinite(Date.parse(summary.asOf))) {
    throw new Error('Invalid payable summary');
  }
  const { overdue, dueToday, nextSeven, credit, unconfirmed, blocked } = summary.counts;
  const tasks = [
    task('urgent', overdue, () => tr('采购付款逾期'), '/finance/payables?status=overdue'),
    task('urgent', dueToday, () => tr('采购今日到期'), '/finance/payables?status=due_today'),
    task('urgent', blocked, () => tr('应付凭据异常'), '/finance/payables?status=blocked'),
    task('follow', nextSeven, () => tr('采购七天内到期'), '/finance/payables?status=next7'),
    task('follow', credit, () => tr('多付待核对'), '/finance/payables?status=credit'),
    task('follow', unconfirmed, () => tr('待确认期初'), '/finance/payables?status=unconfirmed'),
  ];
  if (tasks.reduce((sum, item) => sum + item.count, 0) > summary.total) throw new Error('Invalid payable counts');
  return tasks;
}

export function financeTasks(currencies: CurrencyOverview[], window: { start: string; end: string }) {
  return currencies.map(({ currency, pendingCount }) => {
    const params = new URLSearchParams({ ...window, currency, view: 'analysis', profitFocus: 'pending' });
    return task('follow', pendingCount, () => `${tr('今日待核算')} · ${currency}`, `/finance/order-profits?${params}`);
  });
}

export function receivableTasks(data: ReceivableReport) {
  if (!data?.counts || !Array.isArray(data.rows) || data.rows.length || !Number.isSafeInteger(data.total) || data.total < 0 ||
      !Number.isFinite(Date.parse(data.asOf))) throw new Error('Invalid receipt summary');
  const tasks = [
    task('urgent', data.counts.overdue, () => tr('回款逾期'), '/finance/receivables?status=overdue'),
    task('urgent', data.counts.review, () => tr('应收待复核'), '/finance/receivables?status=review'),
    task('urgent', data.counts.blocked, () => tr('应收凭据异常'), '/finance/receivables?status=blocked'),
    task('follow', data.counts.excess, () => tr('多收待核对'), '/finance/receivables?status=excess'),
    task('follow', data.counts.dueToday, () => tr('回款今日到期'), '/finance/receivables?status=due_today'),
    task('follow', data.counts.unconfirmed, () => tr('应收期初待确认'), '/finance/receivables?status=unconfirmed'),
  ];
  if (tasks.reduce((sum, item) => sum + item.count, 0) > data.total) throw new Error('Invalid receipt counts');
  return tasks;
}

export const domainLabels = {
  product: () => tr('商品运营'), orders: () => tr('订单'), inventory: () => tr('库存'),
  procurement: () => tr('采购'), finance: () => tr('财务'), customer: () => tr('客服'), ops: () => tr('失败任务中心'),
};
export type Domain = keyof typeof domainLabels;

export function taskDomain(link: string): Domain {
  const segment = link.split('/')[1];
  if (segment === 'collect' || segment === 'ai') return 'product';
  return Object.hasOwn(domainLabels, segment) ? segment as Domain : 'ops';
}

export function groupTasks(tasks: OperatingTask[], showEmpty: boolean, domain?: Domain, selected?: Priority) {
  return (Object.keys(priorityLabels) as Priority[]).map((priority) => ({
    priority,
    entries: tasks.filter((item) => item.priority === priority && (!selected || selected === priority) &&
      (!domain || taskDomain(item.link) === domain) && (item.issue || showEmpty || item.count > 0))
      .sort((left, right) => Number(!!right.issue) - Number(!!left.issue) || right.count - left.count),
  })).filter((group) => group.entries.length > 0);
}
