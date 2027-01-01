import { permissionScopeKey } from '@/utils/shopActionAccess';
import { usePermission } from '@/hooks/usePermission';
import { PERMISSIONS } from '@/utils/permission';
import { useLanguage } from '@/i18n/useLanguage';
import { tr, trFormat } from '@/i18n';
import {
  ArrowRightOutlined,
  CheckCircleOutlined,
  CloseCircleOutlined,
  CloudUploadOutlined,
  DatabaseOutlined,
  FileTextOutlined,
  NotificationOutlined,
  PictureOutlined,
  ReloadOutlined,
  RobotOutlined,
  SafetyCertificateOutlined,
  SettingOutlined,
  ShopOutlined,
  UnorderedListOutlined,
  WarningOutlined,
} from '@ant-design/icons';
import { ProCard } from '@ant-design/pro-components';
import { ErrorAlert, MetricCard, OperationToolbar, TmPageContainer, type MetricCardIntent } from '@/components/ui';
import { useListEmptyLocale } from '@/hooks/useListEmptyLocale';
import { formatDateTime } from '@/utils/formatTime';
import { history } from '@umijs/max';
import {
  Button,
  Col,
  DatePicker,
  Result,
  Row,
  Select,
  Skeleton,
  Space,
  Tag,
  Typography,
} from 'antd';
import dayjs, { type Dayjs } from 'dayjs';
import { createTenantReadGuard } from '@/utils/tenantAsync';
import type { ReactNode } from 'react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { PAGE_COPY } from '@/constants/copywriting';
import { layoutTokens } from '@/constants/layoutTokens';
import { PLATFORM_OPTIONS } from '@/constants/userFriendly';
import {
  DEFAULT_QUICK_LINKS,
  EMPTY_SUMMARY,
  mergeExceptions,
  mergeFunnel,
  mergeTodos,
} from '@/constants/dashboardDefaults';
import {
  formatRecentItem,
  recentStatusColor,
  recentStatusLabel,
  recentTranslateWarningSubtitle,
} from '@/constants/dashboardRecent';
import {
  queryProductOperationDashboard,
  type DashboardException,
  type DashboardFunnelStep,
  type DashboardRecentItem,
  type DashboardSummary,
  type MetricIssue,
  type MetricIssues,
  type DashboardTodo,
  type ProductOperationDashboard,
} from '@/services/dashboard';
import { useUrlQueryState } from '@/hooks/useUrlState';
import { appendSourceToUrl, isNavSourceValue, resolveProductSourceFromQuery } from '@/utils/urlState';

import { readShops, useDashboardRead } from './useDashboardRead';
import { canAccessPath } from '@/utils/menuAccess';
import { bindCard, issueLabel, metricIssue } from './metricStatus';
import MetricWarning from './MetricWarning';
import PeriodReport from './PeriodReport';
import OperationsQueue from './OperationsQueue';
import './index.less';

const { RangePicker } = DatePicker;

const SOURCE_OPTIONS = [
  { label: '1688', value: '1688' },
  { get label() { return tr("拼多多"); }, value: 'pinduoduo' },
  { get label() { return tr("自定义链接"); }, value: 'custom' },
  { get label() { return tr("速卖通"); }, value: 'aliexpress' },
  { get label() { return tr("手动创建"); }, value: 'manual' },
];

const RECENT_TYPE_META: Record<string, { icon: ReactNode; color: string; bg: string }> = {
  collect: { icon: <CloudUploadOutlined />, color: 'var(--ant-color-primary)', bg: 'var(--ant-color-primary-bg)' },
  ai_text: { icon: <RobotOutlined />, color: 'var(--tm-ai-accent)', bg: 'var(--ant-color-primary-bg)' },
  ai_batch: { icon: <FileTextOutlined />, color: 'var(--tm-ai-accent)', bg: 'var(--ant-color-primary-bg)' },
  ai_image: { icon: <PictureOutlined />, color: 'var(--ant-color-info)', bg: 'var(--ant-color-info-bg)' },
  publish: { icon: <ShopOutlined />, color: 'var(--ant-color-success)', bg: 'var(--ant-color-success-bg)' },
  inventory: { icon: <WarningOutlined />, color: 'var(--ant-color-warning)', bg: 'var(--ant-color-warning-bg)' },
  publish_failed: { icon: <ShopOutlined />, color: 'var(--ant-color-error)', bg: 'var(--ant-color-error-bg)' },
  inventory_sync_failed: { icon: <WarningOutlined />, color: 'var(--ant-color-error)', bg: 'var(--ant-color-error-bg)' },
  collect_failed: { icon: <CloudUploadOutlined />, color: 'var(--ant-color-error)', bg: 'var(--ant-color-error-bg)' },
  alert: { icon: <NotificationOutlined />, color: 'var(--ant-color-warning)', bg: 'var(--ant-color-warning-bg)' },
  failed: { icon: <WarningOutlined />, color: 'var(--ant-color-error)', bg: 'var(--ant-color-error-bg)' },
};

const ellipsizedText: React.CSSProperties = {
  overflow: 'hidden',
  textOverflow: 'ellipsis',
  whiteSpace: 'nowrap',
  display: 'block',
  maxWidth: '100%',
};

function RecentActivityRow({
  item,
  bucket,
}: {
  item: DashboardRecentItem;
  bucket: string;
}) {
  const meta = RECENT_TYPE_META[bucket] ?? RECENT_TYPE_META['AI 图片'];
  const { title, subtitle } = formatRecentItem(item);
  const statusLabel = item.type === 'inventory_alert' ? tr('低库存') : recentStatusLabel(item.status);
  const statusColor = recentStatusColor(item.status);
  const displaySubtitle =
    item.type === 'inventory_alert' ? undefined :
      item.type === 'image_task' ? recentTranslateWarningSubtitle(subtitle) ?? subtitle : subtitle;

  return (
    <div
      role="button"
      tabIndex={0}
      onClick={() => history.push(appendSourceToUrl(item.link))}
      onKeyDown={(e) => {
        if (e.key === 'Enter' || e.key === ' ') history.push(appendSourceToUrl(item.link));
      }}
      style={{
        display: 'flex',
        alignItems: 'center',
        gap: 14,
        padding: '14px 16px',
        borderRadius: 10,
        border: '1px solid var(--ant-color-border-secondary)',
        background: 'var(--ant-color-bg-container)',
        cursor: 'pointer',
        transition: 'border-color 0.2s, box-shadow 0.2s',
      }}
      onMouseEnter={(e) => {
        e.currentTarget.style.borderColor = meta.color;
        e.currentTarget.style.boxShadow = 'var(--tm-shadow-card)';
      }}
      onMouseLeave={(e) => {
        e.currentTarget.style.borderColor = 'var(--ant-color-border-secondary)';
        e.currentTarget.style.boxShadow = 'none';
      }}
    >
      <div
        style={{
          width: 40,
          height: 40,
          borderRadius: 12,
          background: meta.bg,
          color: meta.color,
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          fontSize: 18,
          flexShrink: 0,
        }}
      >
        {meta.icon}
      </div>
      <div style={{ flex: 1, minWidth: 0 }}>
        <Space wrap size={6} style={{ marginBottom: 6 }}>
          <Tag
            bordered={false}
            style={{ margin: 0, background: meta.bg, color: meta.color, fontSize: 12 }}
          >
            {recentTypeLabel(bucket)}
          </Tag>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {formatDateTime(item.occurredAt)}
          </Typography.Text>
          {item.status ? <Tag color={statusColor}>{statusLabel}</Tag> : null}
        </Space>
        <Typography.Text strong style={{ ...ellipsizedText, fontSize: 14 }} title={title}>
          {title}
        </Typography.Text>
        {displaySubtitle ? (
          <Typography.Text
            type="secondary"
            style={{ ...ellipsizedText, fontSize: 12, marginTop: 4 }}
            title={displaySubtitle}
          >
            {displaySubtitle}
          </Typography.Text>
        ) : null}
      </div>
      <Button
        type="link"
        size="small"
        icon={<ArrowRightOutlined />}
        onClick={(e) => {
          e.stopPropagation();
          history.push(appendSourceToUrl(item.link));
        }}
      >
        {tr('查看')}
      </Button>
    </div>
  );
}

const RECENT_TYPE_KEY: Record<string, string> = {
  collect: 'collect',
  ai_task: 'ai_text',
  ai_batch: 'ai_batch',
  image_task: 'ai_image',
  product_publish: 'publish',
  inventory_alert: 'inventory',
  failed_publish: 'publish_failed',
  failed_inventory_sync: 'inventory_sync_failed',
  failed_collect: 'collect_failed',
  task_alert: 'alert',
};

function recentTypeLabel(bucket: string): string {
  switch (bucket) {
    case 'collect': return tr('采集');
    case 'ai_text': return tr('AI 文本');
    case 'ai_batch': return tr('AI 批次');
    case 'ai_image': return tr('AI 图片');
    case 'publish': return tr('刊登');
    case 'inventory': return tr('库存');
    case 'publish_failed': return tr('刊登失败');
    case 'inventory_sync_failed': return tr('库存同步失败');
    case 'collect_failed': return tr('采集失败');
    case 'alert': return tr('告警');
    case 'failed': return tr('失败');
    default: return tr('AI 图片');
  }
}

const TODO_ACTION_LABEL: Record<string, string> = {
  missing_ai_title: '去优化',
  missing_ai_description: '去生成',
  readiness_blocked: '去检查',
  publishable: '去刊登',
  inventory_alerts: '去处理',
  ai_image_failed: '去查看',
  collect_failed: '去重试',
  publish_failed: '去处理',
  order_exceptions: '去处理',
  failures: '去查看',
};

type FilterState = {
  range?: [Dayjs, Dayjs];
  platform?: string;
  shopId?: string;
  source?: string;
};

const DASHBOARD_QUERY_KEYS = ['start', 'end', 'platform', 'shopId', 'productSource', 'source'] as const;

function buildDashboardFiltersFromUrl(
  urlState: Record<(typeof DASHBOARD_QUERY_KEYS)[number], string | undefined>,
): FilterState {
  return {
    range: parseRange(urlState.start, urlState.end),
    platform: urlState.platform,
    shopId: urlState.shopId,
    source: resolveProductSourceFromQuery(urlState.productSource, urlState.source),
  };
}

function parseRange(start?: string, end?: string): [Dayjs, Dayjs] | undefined {
  if (!start || !end) return undefined;
  const s = dayjs(start);
  const e = dayjs(end);
  if (!s.isValid() || !e.isValid()) return undefined;
  return [s, e];
}

function TodoCardItem({ item }: { item: DashboardTodo }) {
  const actionLabel = tr(TODO_ACTION_LABEL[item.key] ?? '去处理');
  const hasCount = !item.issue && item.count > 0;
  return (
    <ProCard
      variant="outlined"
      bodyStyle={{ padding: '16px', height: '100%' }}
      style={hasCount ? { borderColor: 'var(--ant-color-warning)' } : undefined}
    >
      <Space direction="vertical" size={8} style={{ width: '100%' }}>
        <Space align="center" style={{ justifyContent: 'space-between', width: '100%' }}>
          <Typography.Text strong>{tr(item.title)}</Typography.Text>
          <Typography.Title level={3} style={{ margin: 0 }}>
            {item.issue ? '—' : item.count}
          </Typography.Title>
        </Space>
        {item.issue && <Typography.Text type="warning">{issueLabel(item.issue)}</Typography.Text>}
        <Button type="primary" block disabled={item.issue === 'restricted'} onClick={() => history.push(appendSourceToUrl(item.link))}>
          {actionLabel}
        </Button>
      </Space>
    </ProCard>
  );
}

function ExceptionRow({ item }: { item: DashboardException }) {
  return (
    <ProCard
      variant="outlined"
      bodyStyle={{ padding: '16px 18px' }}
      style={{ margin: 0 }}
      hoverable={item.issue !== 'restricted'}
      onClick={item.issue === 'restricted' ? undefined : () => history.push(appendSourceToUrl(item.link))}
    >
      <Row align="middle" gutter={16} wrap={false}>
        <Col flex="auto">
          <Space direction="vertical" size={6}>
            <Space wrap>
              <Typography.Text strong>{tr(item.title)}</Typography.Text>
              <Tag style={{ whiteSpace: 'normal', overflowWrap: 'anywhere' }} color={item.issue ? 'warning' : item.count > 0 ? 'error' : 'default'}>{item.issue ? issueLabel(item.issue) : item.count}</Tag>
            </Space>
            {item.lastOccurredAt ? (
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                {trFormat('最近：{value0}', { value0: formatDateTime(item.lastOccurredAt) })}
              </Typography.Text>
            ) : null}
          </Space>
        </Col>
        <Col>
          <Button type="link" disabled={item.issue === 'restricted'} icon={<ArrowRightOutlined />}>
            {tr('去处理')}
          </Button>
        </Col>
      </Row>
    </ProCard>
  );
}

const QUICK_LINK_META: Record<string, { icon: ReactNode; color: string; bg: string }> = {
  '/collect/hub': { icon: <CloudUploadOutlined />, color: 'var(--ant-color-primary)', bg: 'var(--ant-color-primary-bg)' },
  '/product/drafts': { icon: <FileTextOutlined />, color: 'var(--ant-color-primary)', bg: 'var(--ant-color-primary-bg)' },
  '/ai/text-batches': { icon: <RobotOutlined />, color: 'var(--tm-ai-accent)', bg: 'var(--ant-color-primary-bg)' },
  '/ai/image-tasks': { icon: <PictureOutlined />, color: 'var(--ant-color-info)', bg: 'var(--ant-color-info-bg)' },
  '/product/drafts?readiness=blocked': { icon: <SafetyCertificateOutlined />, color: 'var(--ant-color-warning)', bg: 'var(--ant-color-warning-bg)' },
  '/product/publish-tasks': { icon: <ShopOutlined />, color: 'var(--ant-color-success)', bg: 'var(--ant-color-success-bg)' },
  '/inventory/alerts': { icon: <WarningOutlined />, color: 'var(--ant-color-error)', bg: 'var(--ant-color-error-bg)' },
  '/ops/task-center/failures': { icon: <CloseCircleOutlined />, color: 'var(--ant-color-error)', bg: 'var(--ant-color-error-bg)' },
  '/orders/exceptions': { icon: <UnorderedListOutlined />, color: 'var(--ant-color-warning)', bg: 'var(--ant-color-warning-bg)' },
  '/settings/ai': { icon: <SettingOutlined />, color: 'var(--tm-ai-accent)', bg: 'var(--ant-color-primary-bg)' },
  '/settings/image': { icon: <PictureOutlined />, color: 'var(--ant-color-info)', bg: 'var(--ant-color-info-bg)' },
  '/settings/storage': { icon: <DatabaseOutlined />, color: 'var(--ant-color-text-secondary)', bg: 'var(--ant-color-fill-quaternary)' },
};

const QUICK_LINK_GROUPS: { label: string; links: string[] }[] = [
  {
    get label() { return tr("商品运营"); },
    links: [
      '/collect/hub',
      '/product/drafts',
      '/product/drafts?readiness=blocked',
      '/product/publish-tasks',
      '/inventory/alerts',
    ],
  },
  {
    get label() { return tr('AI 工具'); },
    links: ['/ai/text-batches', '/ai/image-tasks'],
  },
  {
    get label() { return tr("运维与设置"); },
    links: [
      '/ops/task-center/failures',
      '/orders/exceptions',
      '/settings/ai',
      '/settings/image',
      '/settings/storage',
    ],
  },
];

function QuickLinkCard(props: { title: string; link: string }) {
  const meta = QUICK_LINK_META[props.link] ?? {
    icon: <ArrowRightOutlined />,
    color: 'var(--ant-color-text-secondary)',
    bg: 'var(--ant-color-fill-quaternary)',
  };

  return (
    <div
      role="button"
      tabIndex={0}
      onClick={() => history.push(appendSourceToUrl(props.link))}
      onKeyDown={(e) => {
        if (e.key === 'Enter' || e.key === ' ') history.push(appendSourceToUrl(props.link));
      }}
      style={{
        display: 'flex',
        alignItems: 'center',
        gap: 12,
        height: '100%',
        minHeight: 56,
        padding: '12px 14px',
        borderRadius: 10,
        border: '1px solid var(--ant-color-border-secondary)',
        background: 'var(--ant-color-bg-container)',
        cursor: 'pointer',
        transition: 'border-color 0.2s, box-shadow 0.2s, transform 0.15s',
      }}
      onMouseEnter={(e) => {
        e.currentTarget.style.borderColor = meta.color;
        e.currentTarget.style.boxShadow = 'var(--tm-shadow-elevated)';
        e.currentTarget.style.transform = 'translateY(-1px)';
      }}
      onMouseLeave={(e) => {
        e.currentTarget.style.borderColor = 'var(--ant-color-border-secondary)';
        e.currentTarget.style.boxShadow = 'none';
        e.currentTarget.style.transform = 'none';
      }}
    >
      <div
        style={{
          width: 36,
          height: 36,
          borderRadius: 10,
          background: meta.bg,
          color: meta.color,
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          fontSize: 17,
          flexShrink: 0,
        }}
      >
        {meta.icon}
      </div>
      <Typography.Text strong style={{ flex: 1, fontSize: 13, lineHeight: 1.4 }}>
        {props.title}
      </Typography.Text>
      <ArrowRightOutlined style={{ color: 'var(--ant-color-text-quaternary)', fontSize: 12, flexShrink: 0 }} />
    </div>
  );
}

function QuickLinkGroups({ links }: { links: { title: string; link: string }[] }) {
  const byLink = new Map(links.map((item) => [item.link, item]));

  return (
    <Space direction="vertical" size={20} style={{ width: '100%' }}>
      {QUICK_LINK_GROUPS.map((group) => {
        const items = group.links.map((link) => byLink.get(link)).filter(Boolean) as {
          title: string;
          link: string;
        }[];
        if (!items.length) return null;

        return (
          <div key={group.label}>
            <Typography.Text
              type="secondary"
              style={{ display: 'block', fontSize: 12, marginBottom: 10, fontWeight: 500 }}
            >
              {group.label}
            </Typography.Text>
            <Row gutter={[12, 12]}>
              {items.map((item) => (
                <Col xs={24} sm={12} md={8} lg={8} xl={8} key={item.link}>
                  <QuickLinkCard title={item.title} link={item.link} />
                </Col>
              ))}
            </Row>
          </div>
        );
      })}
    </Space>
  );
}

function buildKpiCards(summary: DashboardSummary, issues: MetricIssues = {}): {
  issue?: MetricIssue;
  title: string;
  value: number;
  link: string;
  intent?: MetricCardIntent;
  emptyHint?: string;
}[] {
  return [
    {
      title: tr('采集失败'),
      issue: metricIssue(issues, 'collectFailedCount'),
      value: summary.collectFailedCount ?? 0,
      link: '/collect/tasks?status=failed',
      intent: 'warning',
      emptyHint: tr('暂无采集失败'),
    },
    {
      title: tr("商品草稿"),
      issue: metricIssue(issues, 'draftTotal', 'draftProducts', 'readyProducts'),
      value: summary.draftTotal ?? summary.draftProducts + summary.readyProducts,
      link: '/product/drafts',
      emptyHint: tr('还没有商品草稿'),
    },
    {
      title: tr("AI 待复核"),
      issue: metricIssue(issues, 'aiPendingProducts', 'aiReplySuggestionPendingCount'),
      value: (summary.aiPendingProducts ?? 0) + (summary.aiReplySuggestionPendingCount ?? 0),
      link: '/ai/operation-workbench',
      intent: 'ai',
      emptyHint: tr('暂无待复核项'),
    },
    {
      title: tr("基础资料异常"),
      issue: metricIssue(issues, 'readinessBlocked', 'readinessBlockedProducts'),
      value: summary.readinessBlocked ?? summary.readinessBlockedProducts ?? 0,
      link: '/product/drafts?readiness=blocked',
      intent: 'warning',
      emptyHint: tr('暂无基础资料缺失'),
    },
    {
      title: tr("刊登任务异常"),
      issue: metricIssue(issues, 'publishFailedTasks'),
      value: summary.publishFailedTasks ?? 0,
      link: '/product/publish-tasks?status=failed',
      intent: 'danger',
      emptyHint: tr('暂无刊登异常'),
    },
    {
      title: tr("订单异常"),
      issue: metricIssue(issues, 'orderExceptions', 'orderExceptionTotal'),
      value: summary.orderExceptions ?? summary.orderExceptionTotal ?? 0,
      link: '/orders/exceptions',
      intent: 'danger',
      emptyHint: tr('暂无订单异常'),
    },
    {
      title: tr("库存异常"),
      issue: metricIssue(issues, 'inventoryAlerts', 'lowStockSkus', 'outOfStockSkus', 'inventorySyncFailedCount'),
      value:
        (summary.inventoryAlerts ?? summary.lowStockSkus + summary.outOfStockSkus) +
        (summary.inventorySyncFailedCount ?? 0),
      link: '/inventory/alerts',
      intent: 'danger',
      emptyHint: tr('库存状态正常'),
    },
    {
      title: tr("客服待回复"),
      issue: metricIssue(issues, 'customerPendingReplyCount'),
      value: summary.customerPendingReplyCount ?? summary.customerPendingConversations ?? 0,
      link: '/customer/conversations?status=pending_reply',
      intent: 'data',
      emptyHint: tr('暂无待回复会话'),
    },
    {
      title: tr("失败任务"),
      issue: metricIssue(issues, 'failedTaskTotal', 'failedTasks'),
      value: summary.failedTaskTotal ?? summary.failedTasks ?? 0,
      link: '/ops/task-center/failures',
      intent: 'danger',
      emptyHint: tr('暂无失败任务'),
    },
    {
      title: tr("配置风险"),
      issue: summary.configRiskCount == null ? 'unavailable' : metricIssue(issues, 'configRiskCount'),
      value: summary.configRiskCount ?? 0,
      link: '/settings/config-status',
      intent: 'warning',
      emptyHint: tr('核心配置已完成'),
    },
  ];
}

function mergeRecentItems(
  recent: ProductOperationDashboard['recent'] | undefined,
): (DashboardRecentItem & { bucket: string })[] {
  if (!recent) return [];
  const buckets: { items: DashboardRecentItem[]; label: string }[] = [
    { items: recent.collectedProducts ?? [], label: 'collect' },
    { items: recent.aiTasks ?? [], label: 'ai_text' },
    { items: recent.imageTasks ?? [], label: 'ai_image' },
    { items: recent.publishTasks ?? [], label: 'publish' },
    { items: recent.inventoryAlerts ?? [], label: 'inventory' },
    { items: recent.failedTasks ?? [], label: 'failed' },
  ];
  return buckets
    .flatMap(({ items, label }) =>
      (Array.isArray(items) ? items : []).filter((x) => typeof x?.link === 'string' && typeof x.title === 'string').map((x) => ({
        ...x,
        bucket: RECENT_TYPE_KEY[x.type] ?? label,
      })),
    )
    .sort((a, b) => dayjs(b.occurredAt).valueOf() - dayjs(a.occurredAt).valueOf())
    .slice(0, 10);
}

const FUNNEL_STEP_META: Record<string, { icon: ReactNode; color: string; bg: string }> = {
  collected: { icon: <CloudUploadOutlined />, color: 'var(--ant-color-primary)', bg: 'var(--ant-color-primary-bg)' },
  draft: { icon: <FileTextOutlined />, color: 'var(--ant-color-primary)', bg: 'var(--ant-color-primary-bg)' },
  ai_text: { icon: <RobotOutlined />, color: 'var(--tm-ai-accent)', bg: 'var(--ant-color-primary-bg)' },
  ai_image: { icon: <PictureOutlined />, color: 'var(--ant-color-info)', bg: 'var(--ant-color-info-bg)' },
  readiness_pass: { icon: <SafetyCertificateOutlined />, color: 'var(--ant-color-success)', bg: 'var(--ant-color-success-bg)' },
  published: { icon: <CheckCircleOutlined />, color: 'var(--ant-color-success)', bg: 'var(--ant-color-success-bg)' },
};

function FunnelSteps({ steps }: { steps: DashboardFunnelStep[] }) {
  const list = steps;
  const topCount = list[0]?.issue ? 0 : list[0]?.count ?? 0;
  const max = Math.max(...list.map((s) => s.issue ? 0 : s.count ?? 0), 1);

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
      {list.map((step, index) => {
        const count = step.issue ? 0 : step.count ?? 0;
        const meta = FUNNEL_STEP_META[step.key] ?? FUNNEL_STEP_META.collected;
        const barPct = count > 0 ? Math.max(8, Math.round((count / max) * 100)) : 0;
        const convPct = topCount > 0 ? Math.round((count / topCount) * 100) : 0;
        const isLast = index === list.length - 1;

        return (
          <div key={step.key} style={{ display: 'flex', gap: 14 }}>
            <div
              style={{
                display: 'flex',
                flexDirection: 'column',
                alignItems: 'center',
                width: 40,
                flexShrink: 0,
              }}
            >
              <div
                style={{
                  width: 40,
                  height: 40,
                  borderRadius: 12,
                  background: meta.bg,
                  color: meta.color,
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  fontSize: 18,
                  boxShadow: '0 0 0 1px var(--ant-color-border-secondary)',
                }}
              >
                {meta.icon}
              </div>
              {!isLast ? (
                <div
                  style={{
                    width: 2,
                    flex: 1,
                    minHeight: 20,
                    margin: '6px 0',
                    borderRadius: 1,
                    background: `linear-gradient(180deg, ${meta.color}, var(--ant-color-border-secondary))`,
                  }}
                />
              ) : null}
            </div>

            <div
              role="button"
              tabIndex={0}
              onClick={() => history.push(appendSourceToUrl(step.link))}
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') history.push(appendSourceToUrl(step.link));
              }}
              style={{
                flex: 1,
                marginBottom: isLast ? 0 : 6,
                padding: '14px 16px',
                borderRadius: 10,
                border: '1px solid var(--ant-color-border-secondary)',
                background: count > 0 ? 'var(--ant-color-fill-quaternary)' : 'var(--ant-color-bg-container)',
                cursor: 'pointer',
                transition: 'border-color 0.2s, box-shadow 0.2s',
              }}
              onMouseEnter={(e) => {
                e.currentTarget.style.borderColor = meta.color;
                e.currentTarget.style.boxShadow = 'var(--tm-shadow-card)';
              }}
              onMouseLeave={(e) => {
                e.currentTarget.style.borderColor = 'var(--ant-color-border-secondary)';
                e.currentTarget.style.boxShadow = 'none';
              }}
            >
              <div
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  gap: 12,
                  marginBottom: 10,
                }}
              >
                <Typography.Text strong style={{ fontSize: 14 }}>
                  {step.title}
                </Typography.Text>
                <Space size={8} align="center">
                  <Typography.Text
                    strong
                    style={{ fontSize: 18, color: count > 0 ? meta.color : undefined, lineHeight: 1 }}
                  >
                    {step.issue ? '—' : count}
                  </Typography.Text>
                  {!step.issue && index > 0 && topCount > 0 ? (
                    <Tag
                      bordered={false}
                      style={{
                        margin: 0,
                        background: meta.bg,
                        color: meta.color,
                        fontSize: 12,
                      }}
                    >
                      {convPct}%
                    </Tag>
                  ) : null}
                  <ArrowRightOutlined style={{ color: 'var(--ant-color-text-tertiary)', fontSize: 12 }} />
                </Space>
              </div>
              <div
                style={{
                  height: 10,
                  borderRadius: 999,
                  background: 'var(--ant-color-fill-secondary)',
                  overflow: 'hidden',
                }}
              >
                <div
                  style={{
                    height: '100%',
                    width: `${barPct}%`,
                    background: meta.color,
                    borderRadius: 999,
                    transition: 'width 0.45s ease',
                  }}
                />
              </div>
            </div>
          </div>
        );
      })}
    </div>
  );
}

function DashboardSkeleton() {
  return (
    <Space direction="vertical" size={16} style={{ width: '100%' }}>
      <Skeleton active paragraph={{ rows: 2 }} />
      <Row gutter={[16, 16]}>
        {Array.from({ length: 6 }).map((_, i) => (
          <Col xs={24} sm={12} md={8} lg={8} xl={4} key={i}>
            <Skeleton active />
          </Col>
        ))}
      </Row>
      <Skeleton active paragraph={{ rows: 6 }} />
    </Space>
  );
}

export default function ProductOperationsDashboardPage() {
  useLanguage();
  const { can, user } = usePermission();
  const [autoRefresh, setAutoRefresh] = useState(true);
  const session = permissionScopeKey(user);
  const { state, setState } = useUrlQueryState<{ view?: string }>(['view']);
  const canUseBoard = can(PERMISSIONS.PRODUCT_VIEW) && user?.tenantId !== 0;
  const canReport = canUseBoard && can(PERMISSIONS.ORDER_PROFIT_VIEW);
  const report = canReport && (state.view === 'day' || state.view === 'week') ? state.view : undefined;
  const view = report ?? (canUseBoard && state.view === 'todos' ? 'todos' : 'products');
  const tabs = canUseBoard && <nav className="tm-operations-views" aria-label={tr('运营总览')}>
    {[
      ['products', tr('商品运营')],
      ...(canReport ? [['day', tr('经营日报')], ['week', tr('经营周报')]] : []),
      ['todos', tr('运营待办')],
    ].map(([key, label]) => <Button key={key} type={view === key ? 'primary' : 'default'} aria-pressed={view === key}
      onClick={() => setState({ view: key === 'products' ? undefined : key })}>{label}</Button>)}
  </nav>;
  if (view === 'products') return <ProductBoard key={session} tabs={tabs} autoRefresh={autoRefresh}
    onToggleRefresh={() => setAutoRefresh((value) => !value)} />;
  return <TmPageContainer title={PAGE_COPY.dashboard.title} contentMaxWidth={layoutTokens.dashboardMaxWidth}>
    {tabs}
    {report ? <PeriodReport key={`${session}:${report}`} period={report} /> : <OperationsQueue key={session} />}
  </TmPageContainer>;
}

function ProductBoard({ tabs, autoRefresh, onToggleRefresh }: {
  tabs: ReactNode; autoRefresh: boolean; onToggleRefresh: () => void;
}) {
  useLanguage();
  const dashboardEmptyLocale = useListEmptyLocale('dashboard');
  const { state: urlState, setState: setUrlState, clearState: clearUrlState } =
    useUrlQueryState<Record<(typeof DASHBOARD_QUERY_KEYS)[number], string | undefined>>(
      DASHBOARD_QUERY_KEYS,
    );
  const { can, user } = usePermission();
  const filters = useMemo(() => buildDashboardFiltersFromUrl(urlState), [urlState]);
  const shops = useDashboardRead(readShops, can(PERMISSIONS.STORE_VIEW));
  const [loaded, setLoaded] = useState<{ key: string; data: ProductOperationDashboard }>();
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<Error | null>(null);

  const queryParams = useMemo(() => {
    const [start, end] = filters.range ?? [];
    return {
      start: start ? start.startOf('day').toISOString() : undefined,
      end: end ? end.endOf('day').toISOString() : undefined,
      platform: filters.platform || undefined,
      shopId: filters.shopId || undefined,
      source: filters.source || undefined,
    };
  }, [filters]);

  const queryKey = JSON.stringify(queryParams);
  const board = loaded?.key === queryKey ? loaded.data : null;
  const boardGuard = useMemo(createTenantReadGuard, []);
  const pending = useRef<AbortController | null>(null);
  const loadBoard = useCallback(async () => {
    if (pending.current) return;
    const controller = new AbortController();
    pending.current = controller;
    const current = boardGuard.begin();
    setLoading(true);
    setError(null);
    try {
      const res = await queryProductOperationDashboard(queryParams, controller.signal);
      if (!current()) return;
      if ((Object.keys(EMPTY_SUMMARY) as (keyof DashboardSummary)[]).some((key) =>
        key !== 'configRiskCount' && !Number.isSafeInteger(res.summary[key]))) {
        throw new Error('Missing dashboard metric');
      }
      setLoaded({ key: queryKey, data: res });
    } catch (e) {
      if (!current()) return;
      setLoaded(undefined);
      setError(e instanceof Error ? e : new Error(String(e ?? 'load_failed')));
    } finally {
      if (pending.current === controller) pending.current = null;
      if (current()) setLoading(false);
    }
  }, [queryParams, queryKey, boardGuard]);

  useEffect(() => {
    setLoaded(undefined);
    void loadBoard();
    return () => {
      boardGuard.invalidate();
      pending.current?.abort();
      pending.current = null;
    };
  }, [loadBoard, boardGuard]);

  const accessible = ({ link, issue }: { link: string; issue?: MetricIssue }) =>
    issue !== 'restricted' && /^\/[a-z]/.test(link) && canAccessPath(link.split('?')[0], user?.role,
      user?.permissions, user?.platformOperator, user?.tenantId, user?.isRoot);
  const scopeLink = <T extends { link: string },>(item: T): T => {
    const [path, search] = item.link.split('?');
    const params = new URLSearchParams(search);
    if (path === '/product/drafts') {
      if (queryParams.source) params.set('productSource', queryParams.source);
      if (queryParams.start) params.set('updatedFrom', queryParams.start);
      if (queryParams.end) params.set('updatedTo', queryParams.end);
    }
    const timed = ['/customer/conversations', '/product/publish-tasks', '/ops/task-center/failures', '/orders/exceptions'];
    if (timed.includes(path) || ['/inventory/alerts', '/inventory/sync-tasks'].includes(path)) {
      if (queryParams.shopId) params.set('shopId', queryParams.shopId);
      if (queryParams.platform) params.set('platform', queryParams.platform);
    }
    if (timed.includes(path)) {
      if (queryParams.start) params.set('start', queryParams.start);
      if (queryParams.end) params.set('end', queryParams.end);
    }
    if (path === '/ops/task-center/failures') params.set('normalizedStatus', 'failed');
    if (path === '/orders/exceptions') params.set('status', 'open');
    return { ...item, link: params.size ? `${path}?${params}` : path };
  };
  const summary = board?.summary ?? EMPTY_SUMMARY;
  const bind = <T extends { key: string; count: number; link: string },>(item: T) =>
    scopeLink(bindCard(item, summary, board?.metricIssues));
  const todos = mergeTodos(board?.todos).map(bind).filter(accessible);
  const funnelSteps = mergeFunnel(board?.funnel).map(bind).filter(accessible);
  const exceptions = mergeExceptions(board?.exceptions).map(bind).filter(accessible);
  const quickLinks = DEFAULT_QUICK_LINKS.filter(accessible);
  const recentFlat = mergeRecentItems(board?.recent).filter(accessible).map(scopeLink);
  const kpiCards = buildKpiCards(summary, board?.metricIssues).map(scopeLink).filter(accessible);

  const doRefresh = useCallback(() => {
    void loadBoard();
  }, [loadBoard]);

  useEffect(() => {
    if (!autoRefresh) return;
    const tick = () => {
      if (document.hidden) return;
      void loadBoard();
    };
    const id = window.setInterval(tick, 60_000);
    return () => window.clearInterval(id);
  }, [autoRefresh, loadBoard]);

  const welcomeActions: { label: string; icon: ReactNode; link: string }[] = [
    { label: tr("采集商品"), icon: <CloudUploadOutlined />, link: '/collect/hub' },
    { label: tr("批量 AI 优化"), icon: <RobotOutlined />, link: '/ai/text-batches' },
    { label: tr("AI 图片任务"), icon: <PictureOutlined />, link: '/ai/image-tasks' },
    { label: tr("查看发布检查"), icon: <SafetyCertificateOutlined />, link: '/product/drafts?readiness=blocked' },
  ];

  return (
    <TmPageContainer
      title={PAGE_COPY.dashboard.title}
      contentMaxWidth={layoutTokens.dashboardMaxWidth}
      extra={
        <OperationToolbar>
          <Button
            type={autoRefresh ? 'primary' : 'default'}
            ghost={autoRefresh}
            size="small"
            onClick={onToggleRefresh}
          >
            {autoRefresh ? tr('自动刷新中') : tr('已暂停自动刷新')}
          </Button>
          <Button icon={<ReloadOutlined />} onClick={doRefresh} loading={loading}>
            {tr('重新加载')}
          </Button>
        </OperationToolbar>
      }
    >
      {tabs}
      {/* 筛选 */}
      <ProCard variant="outlined" style={{ marginBottom: 16 }} bodyStyle={{ padding: '12px 16px' }}>
        <Space wrap className="tm-filter-fields">
          <RangePicker
            value={filters.range}
            onChange={(v) => setUrlState({
              start: v?.[0]?.startOf('day').toISOString(), end: v?.[1]?.endOf('day').toISOString(),
            }, { replace: true })}
            allowClear
            placeholder={[tr('开始日期'), tr('结束日期')]}
          />
          <Select
            allowClear
            placeholder={tr("平台")}
            options={PLATFORM_OPTIONS}
            value={filters.platform}
            onChange={(platform) => setUrlState({ platform }, { replace: true })}
          />
          {(can(PERMISSIONS.STORE_VIEW) || filters.shopId) && <Select
            allowClear
            placeholder={tr("店铺")}
            showSearch
            optionFilterProp="label"
            loading={shops.loading}
            options={shops.data?.list?.map((s) => ({
              label: s.shopName || s.id,
              value: s.id,
            }))}
            value={filters.shopId}
            onChange={(shopId) => setUrlState({ shopId }, { replace: true })}
          />}
          <Select
            allowClear
            placeholder={tr("商品来源")}
            options={SOURCE_OPTIONS}
            value={filters.source}
            onChange={(productSource) => setUrlState({
              productSource, source: isNavSourceValue(urlState.source) ? urlState.source : undefined,
            }, { replace: true })}
          />
          <Button
            onClick={() => {
              clearUrlState(DASHBOARD_QUERY_KEYS, { replace: true });
            }}
          >
            {tr('重置筛选')}
          </Button>
        </Space>
      </ProCard>

      {shops.failed && <ErrorAlert title={tr('店铺列表加载失败')} actionHint={<Button onClick={shops.retry}>{tr('重试')}</Button>} />}
      {error ? (
        <Result
          status="error"
          title={tr("看板数据加载失败，请稍后重试")}
          subTitle={tr('网络或服务异常')}
          extra={
            <Button type="primary" onClick={doRefresh}>
              {tr('重新加载')}
            </Button>
          }
        />
      ) : !board ? (
        <DashboardSkeleton />
      ) : (
        <>
          {([board.recentIssue, ...Object.values(board.metricIssues ?? {})].some((v) => v && v !== 'restricted')) && (
            <MetricWarning loading={loading} retry={doRefresh} />
          )}
          {/* 1. 顶部欢迎区 + KPI */}
          <ProCard variant="outlined" style={{ marginBottom: 16 }} bodyStyle={{ padding: '20px 24px' }}>
            <Row align="middle" gutter={[16, 16]} wrap style={{ marginBottom: 20 }}>
              <Col flex="auto">
                <Typography.Title level={4} style={{ margin: 0 }}>
                  {tr('商品运营概览')}
                </Typography.Title>
              </Col>
              <Col>
                <OperationToolbar>
                  {welcomeActions.filter(accessible).map((a) => (
                    <Button key={a.link} icon={a.icon} onClick={() => history.push(appendSourceToUrl(scopeLink(a).link))}>
                      {a.label}
                    </Button>
                  ))}
                </OperationToolbar>
              </Col>
            </Row>
            <Row gutter={[12, 12]}>
              {kpiCards.map((card) => (
                <Col xs={12} sm={8} md={6} lg={4} xl={4} key={card.title}>
                  <MetricCard
                    title={card.title}
                    value={card.issue ? '—' : card.value}
                    description={card.issue ? issueLabel(card.issue) : card.value > 0 ? undefined : card.emptyHint}
                    intent={card.intent}
                    onClick={card.issue === 'restricted' ? undefined : () => history.push(appendSourceToUrl(card.link))}
                  />
                </Col>
              ))}
            </Row>
          </ProCard>

          {/* 2. 待办事项 */}
          <ProCard title={tr("待办事项")} variant="outlined" style={{ marginBottom: 16 }}>
            <Row gutter={[16, 16]}>
              {todos.map((item) => (
                <Col xs={24} sm={12} md={8} lg={6} xl={6} key={item.key || item.id}>
                  <TodoCardItem item={item} />
                </Col>
              ))}
            </Row>
          </ProCard>

          <Row gutter={[16, 16]} style={{ marginBottom: 16 }}>
            {/* 4. AI 商品运营进度漏斗 */}
            <Col xs={24} lg={10}>
              <ProCard title={tr("AI 商品运营进度")} variant="outlined" bodyStyle={{ padding: '16px 20px 12px' }}>
                <FunnelSteps steps={funnelSteps} />
              </ProCard>
            </Col>

            {/* 5. 异常与失败提醒 */}
            <Col xs={24} lg={14}>
              <ProCard title={tr("异常与失败提醒")} variant="outlined">
                <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                  {exceptions.map((item) => (
                    <ExceptionRow key={item.key} item={item} />
                  ))}
                </div>
              </ProCard>
            </Col>
          </Row>

          {/* 最近动态 */}
          <ProCard title={tr("最近动态")} variant="outlined" style={{ marginBottom: 16 }} bodyStyle={{ padding: '12px 16px 16px' }}>
            {recentFlat.length ? (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                {recentFlat.map((item, idx) => (
                  <RecentActivityRow
                    key={`${item.type}-${item.occurredAt}-${idx}`}
                    item={item}
                    bucket={item.bucket}
                  />
                ))}
              </div>
            ) : (
              board.recentIssue ? <Typography.Text type="secondary">
                {board.recentIssue === 'restricted' ? tr('无可见店铺') : tr('数据暂不可用')}
              </Typography.Text> : dashboardEmptyLocale.emptyText
            )}
          </ProCard>

          {/* 快捷入口 */}
          <ProCard title={tr("快捷入口")} variant="outlined" bodyStyle={{ padding: '16px 20px 20px' }}>
            <QuickLinkGroups links={quickLinks} />
          </ProCard>
        </>
      )}
    </TmPageContainer>
  );
}
