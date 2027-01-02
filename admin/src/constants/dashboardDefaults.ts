import { tr } from '@/i18n';
import type {
  DashboardException,
  DashboardFunnelStep,
  DashboardQuickLink,
  DashboardSummary,
  DashboardTodo,
} from '@/services/dashboard';

/** 快捷入口：不依赖接口，保证看板始终可导航 */
export const DEFAULT_QUICK_LINKS: DashboardQuickLink[] = [
  { get title() { return tr('采集中心'); }, link: '/collect/hub', get description() { return tr('输入商品链接开始采集'); } },
  { get title() { return tr('商品草稿'); }, link: '/product/drafts', get description() { return tr('查看和编辑商品草稿'); } },
  { get title() { return tr('批量 AI 优化'); }, link: '/ai/text-batches', get description() { return tr('批量生成并复核标题与描述'); } },
  { get title() { return tr('AI 图片任务'); }, link: '/ai/image-tasks', get description() { return tr('去水印、营销图等图片处理'); } },
  { get title() { return tr('发布检查'); }, link: '/product/drafts?readiness=blocked', get description() { return tr('查看基础资料待完善的商品'); } },
  { get title() { return tr('商品刊登任务'); }, link: '/product/publish-tasks', get description() { return tr('管理刊登到平台的任务'); } },
  { get title() { return tr('库存预警'); }, link: '/inventory/alerts', get description() { return tr('低库存与缺货提醒'); } },
  { get title() { return tr('失败任务中心'); }, link: '/ops/task-center/failures', get description() { return tr('统一查看各类失败任务'); } },
  { get title() { return tr('订单异常工作台'); }, link: '/orders/exceptions', get description() { return tr('处理规格未匹配等订单问题'); } },
  { get title() { return tr('客服中心'); }, link: '/customer/hub', get description() { return tr('查看待回复会话与 AI 建议'); } },
  { get title() { return tr('配置状态中心'); }, link: '/settings/config-status', get description() { return tr('检查 AI、存储、平台等配置是否就绪'); } },
  { get title() { return tr('AI 设置'); }, link: '/settings/ai', get description() { return tr('配置 AI 模型与接口'); } },
  { get title() { return tr('图片 AI 设置'); }, link: '/settings/image', get description() { return tr('配置图片处理服务'); } },
  { get title() { return tr('存储设置'); }, link: '/settings/storage', get description() { return tr('配置图片与文件存储'); } },
];

export const DEFAULT_FUNNEL: DashboardFunnelStep[] = [
  { key: 'collected', get title() { return tr('采集商品'); }, count: 0, link: '/collect/hub', get description() { return tr('已从链接采集并生成草稿的商品'); } },
  { key: 'draft', get title() { return tr('商品草稿'); }, count: 0, link: '/product/drafts', get description() { return tr('草稿与就绪状态的商品'); } },
  { key: 'ai_text', get title() { return tr('AI 标题 / 描述'); }, count: 0, link: '/product/drafts', get description() { return tr('已完成 AI 标题与描述的商品'); } },
  { key: 'ai_image', get title() { return tr('AI 图片处理'); }, count: 0, link: '/ai/image-tasks', get description() { return tr('已有 AI 处理图片的商品'); } },
  { key: 'readiness_pass', get title() { return tr('基础资料完整'); }, count: 0, link: '/product/drafts?publishable=1', get description() { return tr('平台要求需另行检查'); } },
  { key: 'published', get title() { return tr('已刊登'); }, count: 0, link: '/product/drafts?status=published', get description() { return tr('已刊登到平台的商品'); } },
];

export const DEFAULT_TODOS: DashboardTodo[] = [
  {
    id: 'missing_ai_title',
    key: 'missing_ai_title',
    get title() { return tr('待补 AI 标题'); },
    count: 0,
    severity: 'medium',
    level: 'warning',
    get description() { return tr('这些商品还没有 AI 标题'); },
    link: '/product/drafts?missingAiTitle=1',
  },
  {
    id: 'missing_ai_description',
    key: 'missing_ai_description',
    get title() { return tr('待补 AI 描述'); },
    count: 0,
    severity: 'medium',
    level: 'warning',
    get description() { return tr('这些商品还没有 AI 描述'); },
    link: '/product/drafts?missingAiDescription=1',
  },
  {
    id: 'readiness_blocked',
    key: 'readiness_blocked',
    get title() { return tr('基础资料待完善'); },
    count: 0,
    severity: 'high',
    level: 'danger',
    get description() { return tr('缺标题、主图、规格或价格等，需先补齐'); },
    link: '/product/drafts?readiness=blocked',
  },
  {
    id: 'inventory_alerts',
    key: 'inventory_alerts',
    get title() { return tr('库存预警'); },
    count: 0,
    severity: 'high',
    level: 'danger',
    get description() { return tr('低库存或缺货，建议尽快补货或调整'); },
    link: '/inventory/alerts?alertType=low_or_out',
  },
  {
    id: 'ai_image_failed',
    key: 'ai_image_failed',
    get title() { return tr('AI 图片任务失败'); },
    count: 0,
    severity: 'high',
    level: 'danger',
    get description() { return tr('图片处理失败，可在任务页重试'); },
    link: '/ai/image-tasks?status=failed',
  },
  {
    id: 'collect_failed',
    key: 'collect_failed',
    get title() { return tr('采集失败'); },
    count: 0,
    severity: 'high',
    level: 'danger',
    get description() { return tr('商品链接采集未成功，可重试'); },
    link: '/collect/tasks?status=failed',
  },
  {
    id: 'publish_failed',
    key: 'publish_failed',
    get title() { return tr('刊登失败'); },
    count: 0,
    severity: 'high',
    level: 'danger',
    get description() { return tr('刊登到平台时出错，请查看详情后重试'); },
    link: '/product/publish-tasks?status=failed',
  },
  {
    id: 'customer_pending',
    key: 'customer_pending',
    get title() { return tr('客服待回复'); },
    count: 0,
    severity: 'high',
    level: 'danger',
    get description() { return tr('买家消息等待人工处理'); },
    link: '/customer/conversations?status=pending_reply',
  },
  {
    id: 'failed_tasks',
    key: 'failed_tasks',
    get title() { return tr('失败任务'); },
    count: 0,
    severity: 'high',
    level: 'danger',
    get description() { return tr('统一失败任务中心有待处理项'); },
    link: '/ops/task-center/failures',
  },
  {
    id: 'config_incomplete',
    key: 'config_incomplete',
    get title() { return tr('配置未完成'); },
    count: 0,
    severity: 'medium',
    level: 'warning',
    get description() { return tr('系统配置存在未完成或异常项'); },
    link: '/settings/config-status',
  },
  {
    id: 'order_exceptions',
    key: 'order_exceptions',
    get title() { return tr('订单异常'); },
    count: 0,
    severity: 'high',
    level: 'danger',
    get description() { return tr('含未匹配规格等需人工处理的订单问题'); },
    link: '/orders/exceptions',
  },
];

export const DEFAULT_EXCEPTIONS: DashboardException[] = [
  {
    key: 'collect_failed',
    get title() { return tr('采集失败'); },
    count: 0,
    link: '/collect/tasks?status=failed',
    get description() { return tr('商品链接采集未成功，可重试或检查登录状态'); },
  },
  {
    key: 'ai_text_failed',
    get title() { return tr('AI 文本任务失败'); },
    count: 0,
    link: '/ai/tasks?status=failed',
    get description() { return tr('标题优化或描述生成失败，可在 AI 任务页重试'); },
  },
  {
    key: 'ai_image_failed',
    get title() { return tr('AI 图片任务失败'); },
    count: 0,
    link: '/ai/image-tasks?status=failed',
    get description() { return tr('去水印、去背景等图片处理失败，可重试任务'); },
  },
  {
    key: 'publish_failed',
    get title() { return tr('商品刊登失败'); },
    count: 0,
    link: '/product/publish-tasks?status=failed',
    get description() { return tr('刊登到平台时出错，请查看错误详情后重试'); },
  },
  {
    key: 'inventory_sync_failed',
    get title() { return tr('库存同步失败'); },
    count: 0,
    link: '/inventory/alerts?alertType=inventory_sync_failed',
    get description() { return tr('平台库存同步未成功，可在同步任务页重试'); },
  },
  {
    key: 'order_exceptions',
    get title() { return tr('订单异常 / 规格未匹配'); },
    count: 0,
    link: '/orders/exceptions',
    get description() { return tr('平台订单行尚未绑定本地 SKU，需人工处理'); },
  },
];

export const EMPTY_SUMMARY: DashboardSummary = {
  totalProducts: 0,
  draftProducts: 0,
  readyProducts: 0,
  publishedProducts: 0,
  archivedProducts: 0,
  aiPendingProducts: 0,
  readinessBlockedProducts: 0,
  publishFailedTasks: 0,
  lowStockSkus: 0,
  customerPendingConversations: 0,
  failedTasks: 0,
  missingAiTitleCount: 0,
  missingAiDescriptionCount: 0,
  aiTaskFailedCount: 0,
  aiBatchRunningCount: 0,
  aiBatchFailedCount: 0,
  readinessWarningProducts: 0,
  readinessReadyProducts: 0,
  publishPendingTasks: 0,
  publishRunningTasks: 0,
  publishedPublicationCount: 0,
  outOfStockSkus: 0,
  platformStockMismatchCount: 0,
  inventorySyncFailedCount: 0,
  customerOpenConversations: 0,
  customerPendingReplyCount: 0,
  aiReplySuggestionPendingCount: 0,
  failedTaskTotal: 0,
  criticalAlertCount: 0,
  openAlertCount: 0,
  orderExceptionTotal: 0,
  skuUnmatchedOrderItems: 0,
  inventoryDeductFailedOrders: 0,
  draftTotal: 0,
  todayNewProducts: 0,
  missingAiTitle: 0,
  missingAiDescription: 0,
  imageTaskPending: 0,
  imageTaskFailed: 0,
  readinessBlocked: 0,
  publishable: 0,
  published: 0,
  imageProcessedProducts: 0,
  inventoryAlerts: 0,
  orderExceptions: 0,
  collectFailedCount: 0,
  configRiskCount: 0,
  aiTitleCompletedCount: 0,
  aiDescriptionCompletedCount: 0,
  collectedProductsCount: 0,
  aiTextCompletedCount: 0,
  readinessPassedCount: 0,
};

export function mergeFunnel(apiSteps?: DashboardFunnelStep[]): DashboardFunnelStep[] {
  if (!apiSteps?.length) return DEFAULT_FUNNEL;
  const byKey = new Map(apiSteps.map((s) => [s.key, s]));
  return DEFAULT_FUNNEL.map((base) => ({ ...base, ...byKey.get(base.key) }));
}

export function mergeTodos(apiTodos?: DashboardTodo[]): DashboardTodo[] {
  const byKey = new Map((apiTodos ?? []).map((t) => [t.key || t.id, t]));
  return DEFAULT_TODOS.map((base) => ({ ...base, ...byKey.get(base.key) }));
}

export function mergeExceptions(apiExceptions?: DashboardException[]): DashboardException[] {
  const byKey = new Map((apiExceptions ?? []).map((e) => [e.key, e]));
  return DEFAULT_EXCEPTIONS.map((base) => ({ ...base, ...byKey.get(base.key) }));
}
