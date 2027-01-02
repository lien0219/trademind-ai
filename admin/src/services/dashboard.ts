import { getWithParams } from './request';

export type DashboardSummary = {
  totalProducts: number;
  draftProducts: number;
  readyProducts: number;
  publishedProducts: number;
  archivedProducts: number;
  aiPendingProducts: number;
  readinessBlockedProducts: number;
  publishFailedTasks: number;
  lowStockSkus: number;
  customerPendingConversations: number;
  failedTasks: number;
  missingAiTitleCount: number;
  missingAiDescriptionCount: number;
  aiTaskFailedCount: number;
  aiBatchRunningCount: number;
  aiBatchFailedCount: number;
  readinessWarningProducts: number;
  readinessReadyProducts: number;
  publishPendingTasks: number;
  publishRunningTasks: number;
  publishedPublicationCount: number;
  outOfStockSkus: number;
  platformStockMismatchCount: number;
  inventorySyncFailedCount: number;
  customerOpenConversations: number;
  customerPendingReplyCount: number;
  customerSendFailedCount?: number;
  aiReplySuggestionPendingCount: number;
  failedTaskTotal: number;
  criticalAlertCount: number;
  openAlertCount: number;
  orderExceptionTotal: number;
  skuUnmatchedOrderItems: number;
  inventoryDeductFailedOrders: number;
  /** Workbench compact KPI aliases */
  draftTotal: number;
  todayNewProducts: number;
  missingAiTitle: number;
  missingAiDescription: number;
  imageTaskPending: number;
  imageTaskFailed: number;
  readinessBlocked: number;
  publishable: number;
  published: number;
  imageProcessedProducts: number;
  inventoryAlerts: number;
  orderExceptions: number;
  collectFailedCount: number;
  configRiskCount?: number;
  aiTitleCompletedCount: number;
  aiDescriptionCompletedCount: number;
  collectedProductsCount: number;
  aiTextCompletedCount: number;
  readinessPassedCount: number;
};

export type MetricIssue = 'unavailable' | 'partial' | 'restricted';
export type MetricIssues = Partial<Record<keyof DashboardSummary, MetricIssue>>;

export type DashboardTodo = {
  issue?: MetricIssue;
  id: string;
  key: string;
  title: string;
  count: number;
  severity: string;
  level: string;
  description: string;
  link: string;
};

export type DashboardFunnelStep = {
  issue?: MetricIssue;
  key: string;
  title: string;
  count: number;
  link: string;
  description?: string;
};

export type DashboardException = {
  issue?: MetricIssue;
  key: string;
  title: string;
  count: number;
  lastOccurredAt?: string;
  link: string;
  description: string;
};

export type DashboardQuickLink = {
  title: string;
  link: string;
  description?: string;
  icon?: string;
};

export type DashboardRecentItem = {
  type: string;
  title: string;
  subtitle?: string;
  status?: string;
  occurredAt: string;
  link: string;
};

export type ProductOperationDashboard = {
  recentIssue?: MetricIssue;
  summary: DashboardSummary;
  metricIssues?: MetricIssues;
  todos: DashboardTodo[];
  funnel: DashboardFunnelStep[];
  exceptions: DashboardException[];
  charts: Record<string, unknown>;
  quickLinks: DashboardQuickLink[];
  recent: {
    products?: DashboardRecentItem[];
    collectedProducts?: DashboardRecentItem[];
    aiTasks?: DashboardRecentItem[];
    aiBatches?: DashboardRecentItem[];
    imageTasks?: DashboardRecentItem[];
    publishTasks?: DashboardRecentItem[];
    inventoryAlerts?: DashboardRecentItem[];
    customerConversations?: DashboardRecentItem[];
    failedTasks?: DashboardRecentItem[];
    alerts?: DashboardRecentItem[];
  };
  filters?: Record<string, unknown>;
};

export async function queryDashboardOverview(params?: Record<string, string | undefined>) {
  return getWithParams('/api/v1/dashboard/overview', params);
}

export async function queryDashboardTodos(params?: Record<string, string | undefined>) {
  return getWithParams('/api/v1/dashboard/todos', params);
}

export async function queryDashboardHealth(params?: Record<string, string | undefined>) {
  return getWithParams('/api/v1/dashboard/health', params);
}

type DashboardRead = Pick<ProductOperationDashboard, 'summary' | 'metricIssues'>;
const dashboardPath = '/api/v1/dashboard/product-operations';

export async function queryOperationSummary() {
  return validateDashboard(await getWithParams<DashboardRead>(dashboardPath, { view: 'summary' }));
}

export async function queryProductOperationDashboard(params?: {
  start?: string;
  end?: string;
  platform?: string;
  shopId?: string;
  source?: string;
}, signal?: AbortSignal) {
  return validateDashboard(await getWithParams<ProductOperationDashboard>(dashboardPath, {
    start: params?.start,
    end: params?.end,
    platform: params?.platform,
    shopId: params?.shopId,
    source: params?.source,
  }, signal));
}

export function validateDashboard<T extends DashboardRead>(data: T): Omit<T, 'metricIssues'> & { metricIssues: MetricIssues } {
  const issues = data?.metricIssues;
  if (!data?.summary || typeof data.summary !== 'object' || Array.isArray(data.summary) ||
      Object.values(data.summary).some((count) => !Number.isSafeInteger(count) || count < 0) ||
      (issues !== undefined && (!issues || typeof issues !== 'object' || Array.isArray(issues) ||
        Object.values(issues).some((v) => v !== 'partial' && v !== 'unavailable' && v !== 'restricted')))) {
    throw new Error('Invalid dashboard summary');
  }
  // Earlier responses cannot attest to the completeness of even a zero count.
  const safe: MetricIssues = issues ? { ...issues } :
    Object.fromEntries(Object.keys(data.summary).map((key) => [key, 'unavailable']));
  const full: Partial<ProductOperationDashboard> = data;
  if (full.recentIssue !== undefined && !['partial', 'unavailable', 'restricted'].includes(full.recentIssue)) {
    throw new Error('Invalid dashboard recent status');
  }
  for (const items of [full.todos, full.exceptions, full.funnel]) {
    if (items == null) continue;
    if (!Array.isArray(items) || items.some((item) => !item || typeof item.key !== 'string' ||
        typeof item.link !== 'string' || !/^\/[a-z]/.test(item.link) ||
        !Number.isSafeInteger(item.count) || item.count < 0 ||
        (item.issue !== undefined && !['partial', 'unavailable', 'restricted'].includes(item.issue)))) {
      throw new Error('Invalid dashboard items');
    }
  }
  return { ...data, metricIssues: safe };
}
