import { useLanguage } from '@/i18n/useLanguage';
import { tr } from '@/i18n';
import {
  FileSearchOutlined,
  HistoryOutlined,
  ReloadOutlined,
  SafetyCertificateOutlined,
  SettingOutlined,
} from '@ant-design/icons';
import { history } from '@umijs/max';
import { Alert, Button, Col, List, Result, Row, Skeleton, Space, Tag, Typography, message } from 'antd';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { PAGE_COPY, commonStatusLabel } from '@/constants/copywriting';
import { layoutTokens } from '@/constants/layoutTokens';
import { EmptyState, OperationToolbar, SectionCard, TmPageContainer } from '@/components/ui';
import { CustomCollectModal } from '@/pages/Collect/components/CustomCollectModal';
import { CollectResultQualityTag } from '@/pages/Collect/components/CollectResultQualityTag';
import { PinduoduoCollectModal } from '@/pages/Collect/components/PinduoduoCollectModal';
import { TaobaoTmallCollectModal } from '@/pages/Collect/components/TaobaoTmallCollectModal';
import type { CollectProviderRow } from '@/services/collectProviders';
import { queryCollectProviders } from '@/services/collectProviders';
import { queryCollectRules } from '@/services/collectRules';
import { usePermission } from '@/hooks/usePermission';
import { mayReadGlobalSettings } from '@/utils/globalSettingsAccess';
import { PERMISSIONS } from '@/utils/permission';
import { fetchCollectTasks, type CollectTaskRow } from '@/services/collectTasks';
import { queryBrowserProfiles, type BrowserProfileRow } from '@/services/collectBrowserProfiles';
import { formatDateTime } from '@/utils/formatTime';
import { CUSTOM_BATCH_DISABLED_TOOLTIP } from '@/utils/customCollectPlatform';
import {
  COLLECT_FEATURE_LABEL,
  CUSTOM_COLLECT_DISPLAY_FEATURES,
  hasFallbackCollectCatalog,
  isCollectProviderVisible,
  NO_COLLECT_RULE_MESSAGE,
} from '@/utils/collectProviderStatus';
import { collectSettingsPath } from '@/utils/collectSettingsProvider';
import CollectSourceCard, {
  type CollectSourceCardCopy,
  type CollectSourceCardFeature,
} from './components/CollectSourceCard';
import './index.less';

const { Text } = Typography;

const SOURCE_ORDER = ['1688', 'pinduoduo', 'pdd', 'taobao_tmall', 'taobao', 'aliexpress', 'shein_temu', 'custom'];

type LoadState<T> = {
  loading: boolean;
  error?: string;
  data: T;
};

function batchButtonTooltipForProvider(p: CollectProviderRow): string | undefined {
  if (!p.batchSupported) {
    if (p.source === 'custom') return tr(CUSTOM_BATCH_DISABLED_TOOLTIP);
    if (p.source === 'pinduoduo' || p.source === 'pdd') {
      return tr("拼多多批量采集会自动限速，建议先少量测试。部分页面可能需要登录或触发验证。");
    }
    if (p.source === 'taobao_tmall' || p.source === 'taobao') {
      return tr("淘宝/天猫批量采集会逐条打开商品页面，建议每批不要超过 20 条。遇到登录或安全验证时，请先完成验证后重试。");
    }
    return tr("该平台暂不支持批量采集");
  }
  return undefined;
}

function providerCardFeatures(p: CollectProviderRow): string[] {
  if (p.source === 'custom') {
    const fromApi = (p.features ?? []).filter((f) => f !== 'skus');
    if (fromApi.length > 0) return fromApi;
    return [...CUSTOM_COLLECT_DISPLAY_FEATURES];
  }
  if (p.source === 'pinduoduo' || p.source === 'pdd') {
    const fromApi = p.features ?? [];
    if (fromApi.length > 0) return fromApi;
    return ['title', 'price', 'mainImages', 'descriptionImages', 'attributes', 'skus'];
  }
  if (p.source === 'taobao_tmall' || p.source === 'taobao') {
    const fromApi = p.features ?? [];
    if (fromApi.length > 0) return fromApi;
    return ['title', 'price', 'mainImages', 'descriptionImages', 'attributes', 'skus'];
  }
  return p.features ?? [];
}

function featureLabelForProvider(feature: string): string {
  return tr(COLLECT_FEATURE_LABEL[feature] ?? feature);
}

function providerCardCopy(p: CollectProviderRow): CollectSourceCardCopy {
  if (p.source === 'custom') {
    return { notes: '采集规则决定可提取字段，动态价格、规格与库存可能不完整。' };
  }
  if (p.source === 'pinduoduo' || p.source === 'pdd') {
    return { notes: '批量采集自动限速，建议先少量提交。' };
  }
  if (p.source === 'taobao_tmall' || p.source === 'taobao') {
    return { notes: '批量逐条打开商品页，每批建议不超过 20 条。' };
  }
  if (p.source === 'aliexpress') {
    return { notes: '页面结构或访问限制可能导致字段缺失；仅支持单条采集。' };
  }
  return { notes: p.notes?.trim() ?? '' };
}

function sourceOrderValue(source: string) {
  const index = SOURCE_ORDER.indexOf(source);
  return index === -1 ? SOURCE_ORDER.length : index;
}

function taskStatusTagColor(status: string) {
  const key = status.trim().toLowerCase();
  if (key === 'success') return 'success';
  if (key === 'failed') return 'error';
  if (key === 'running' || key === 'retrying') return 'processing';
  if (key === 'pending') return 'default';
  return 'default';
}

async function openCustomCollectModal(
  setCustomModalOpen: (open: boolean) => void,
): Promise<void> {
  try {
    const res = await queryCollectRules({ page: 1, pageSize: 1, status: 'enabled' });
    if (!res.list?.length) {
      message.warning(tr(NO_COLLECT_RULE_MESSAGE));
    }
  } catch {
    // 仍打开 Modal，由弹窗内引导创建规则
  }
  setCustomModalOpen(true);
}

function RecentTaskList({
  loading,
  error,
  tasks,
}: {
  loading: boolean;
  error?: string;
  tasks: CollectTaskRow[];
}) {
  useLanguage();
  if (loading) {
    return <Skeleton active paragraph={{ rows: 4 }} />;
  }
  if (error) {
    return (
      <Result
        status="warning"
        title={tr("最近任务加载失败")}
        subTitle={tr("可以进入采集任务列表查看任务状态，或稍后重新打开采集中心。")}
        extra={
          <Button onClick={() => history.push('/collect/tasks')}>
            {tr("查看采集任务")}</Button>
        }
      />
    );
  }
  if (!tasks.length) {
    return (
      <EmptyState
        compact
        title={tr("暂无最近采集任务")}
        description={tr("从上方选择采集来源并提交商品链接后，任务会出现在这里。")}
        actionLabel={tr("开始采集商品")}
        actionPath="/collect/hub"
      />
    );
  }

  return (
    <List
      className="tm-collect-hub-task-list"
      dataSource={tasks}
      renderItem={(task) => (
        <List.Item
          actions={[
            <Button key="view" type="link" onClick={() => history.push(`/collect/tasks?source=${encodeURIComponent(task.source)}`)}>
              {tr("查看")}</Button>,
          ]}
        >
          <List.Item.Meta
            title={
              <Space wrap size={8} className="tm-collect-hub-task-list__title">
                <Text strong>{task.source}</Text>
                <Tag color={taskStatusTagColor(task.status)}>
                  {task.status === 'success' ? tr("执行成功") : commonStatusLabel(task.status)}
                </Tag>
                <CollectResultQualityTag quality={task.resultQuality} />
              </Space>
            }
            description={
              <div className="tm-collect-hub-task-list__description">
                <Text
                  type="secondary"
                  ellipsis={{ tooltip: task.sourceUrl }}
                  className="tm-collect-hub-task-list__url"
                >
                  {task.sourceUrl}
                </Text>
                <Text type="secondary">{formatDateTime(task.createdAt)}</Text>
              </div>
            }
          />
        </List.Item>
      )}
    />
  );
}

function BrowserProfileSummary({
  loading,
  error,
  profiles,
}: {
  loading: boolean;
  error?: string;
  profiles: BrowserProfileRow[];
}) {
  useLanguage();
  if (loading) {
    return <Skeleton active paragraph={{ rows: 3 }} />;
  }
  if (error) {
    return (
      <Alert
        type="warning"
        showIcon
        message={tr("登录状态加载失败")}
        description={tr("需要登录或验证码的平台，请到采集浏览器登录状态页面重新检测后再采集。")}
        action={<Button size="small" onClick={() => history.push('/collect/browser-profiles')}>{tr("去处理")}</Button>}
      />
    );
  }
  if (!profiles.length) {
    return (
      <EmptyState
        compact
        title={tr("暂无已保存登录状态")}
        description={tr("淘宝/天猫、拼多多或部分自定义网站可能需要登录后采集。")}
        actionLabel={tr("管理登录状态")}
        actionPath="/collect/browser-profiles"
      />
    );
  }
  return (
    <Space direction="vertical" size={10} className="tm-collect-hub-profile-list">
      {profiles.map((profile) => (
        <div className="tm-collect-hub-profile" key={profile.id}>
          <div className="tm-collect-hub-profile__main">
            <Text strong className="tm-collect-hub-profile__name">
              {profile.name}
            </Text>
            <Text type="secondary" className="tm-collect-hub-profile__domain">
              {profile.domain}
            </Text>
          </div>
          <Tag color={profile.lastCheckStatus === 'public' ? 'success' : 'warning'}>
            {profile.lastCheckStatus || profile.status}
          </Tag>
        </div>
      ))}
    </Space>
  );
}

export default function CollectHubPage() {
  useLanguage();
  const { user, can } = usePermission();
  const mayManagePlatform = mayReadGlobalSettings(user);
  const canCollect = can(PERMISSIONS.PRODUCT_WRITE);
  const [providerState, setProviderState] = useState<LoadState<CollectProviderRow[]>>({
    loading: true,
    data: [],
  });
  const [recentState, setRecentState] = useState<LoadState<CollectTaskRow[]>>({
    loading: true,
    data: [],
  });
  const [failedTotal, setFailedTotal] = useState<number | undefined>();
  const [profileState, setProfileState] = useState<LoadState<BrowserProfileRow[]>>({
    loading: true,
    data: [],
  });
  const [customModalOpen, setCustomModalOpen] = useState(false);
  const [pddModalOpen, setPddModalOpen] = useState(false);
  const [tbModalOpen, setTbModalOpen] = useState(false);

  const loadProviders = useCallback(async (isActive: () => boolean = () => true) => {
    setProviderState((state) => ({ ...state, loading: true, error: undefined }));
    try {
      const rows = await queryCollectProviders();
      if (isActive()) {
        const data = Array.isArray(rows) ? rows : [];
        setProviderState(hasFallbackCollectCatalog(data)
          ? { loading: false, data: [], error: tr("采集来源加载失败") }
          : { loading: false, data });
      }
    } catch (error) {
      if (isActive()) {
        setProviderState({
          loading: false,
          data: [],
          error: error instanceof Error ? error.message : tr("采集来源加载失败"),
        });
      }
    }
  }, []);

  useEffect(() => {
    let active = true;
    void loadProviders(() => active);
    return () => {
      active = false;
    };
  }, [loadProviders]);

  useEffect(() => {
    let cancelled = false;
    void (async () => {
      setRecentState((state) => ({ ...state, loading: true, error: undefined }));
      try {
        const [recent, failed] = await Promise.all([
          fetchCollectTasks({ page: 1, pageSize: 5 }),
          fetchCollectTasks({ page: 1, pageSize: 1, status: 'failed' }),
        ]);
        if (!cancelled) {
          setRecentState({ loading: false, data: recent.list ?? [] });
          setFailedTotal(failed.pagination?.total ?? 0);
        }
      } catch (error) {
        if (!cancelled) {
          setRecentState({
            loading: false,
            data: [],
            error: error instanceof Error ? error.message : tr("最近采集任务加载失败"),
          });
          setFailedTotal(undefined);
        }
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    let cancelled = false;
    void (async () => {
      setProfileState((state) => ({ ...state, loading: true, error: undefined }));
      try {
        const res = await queryBrowserProfiles({ page: 1, pageSize: 4, status: 'active' });
        if (!cancelled) {
          setProfileState({ loading: false, data: res.list ?? [] });
        }
      } catch (error) {
        if (!cancelled) {
          setProfileState({
            loading: false,
            data: [],
            error: error instanceof Error ? error.message : tr("登录状态加载失败"),
          });
        }
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  const sortedProviders = useMemo(
    () =>
      providerState.data
        .filter((provider) => mayManagePlatform || provider.source !== 'custom')
        .filter((provider) => isCollectProviderVisible(provider.status))
        .sort(
        (a, b) => sourceOrderValue(a.source) - sourceOrderValue(b.source) || a.name.localeCompare(b.name),
      ),
    [providerState.data, mayManagePlatform],
  );


  const openSingleCollect = (provider: CollectProviderRow) => {
    if (provider.source === 'custom') {
      void openCustomCollectModal(setCustomModalOpen);
    } else if (provider.source === 'pinduoduo' || provider.source === 'pdd') {
      setPddModalOpen(true);
    } else if (provider.source === 'taobao_tmall' || provider.source === 'taobao') {
      setTbModalOpen(true);
    } else {
      history.push(`/collect/tasks?source=${encodeURIComponent(provider.source)}`);
    }
  };

  const pageExtra = (
    <OperationToolbar>
      <Button icon={<HistoryOutlined />} onClick={() => history.push('/collect/tasks')}>
        {tr("采集任务")}</Button>
      <Button icon={<FileSearchOutlined />} disabled={!canCollect} onClick={() => history.push('/collect/batches')}>
        {tr("批量采集")}</Button>
      {mayManagePlatform ? <Button onClick={() => history.push('/collect/rules')}>
        {tr("采集规则")}</Button> : null}
      {mayManagePlatform ? <Button icon={<SettingOutlined />} onClick={() => history.push('/settings/collector')}>
        {tr("采集设置")}</Button> : null}
    </OperationToolbar>
  );

  return (
    <TmPageContainer
      title={PAGE_COPY.collectHub.title}
      contentMaxWidth={layoutTokens.dashboardMaxWidth}
      extra={pageExtra}
    >
      <div className="tm-collect-hub">
        <Row gutter={[16, 16]}>
          <Col xs={24}>
            <SectionCard
              title={tr("采集来源")}
              headerExtra={
                <Button
                  icon={<ReloadOutlined />}
                  loading={providerState.loading}
                  onClick={() => void loadProviders()}
                >
                  {tr("重新加载")}
                </Button>
              }
            >
              {providerState.loading ? (
                <Row gutter={[16, 16]}>
                  {Array.from({ length: 3 }).map((_, index) => (
                    <Col xs={24} md={12} xl={8} key={index}>
                      <Skeleton active paragraph={{ rows: 5 }} />
                    </Col>
                  ))}
                </Row>
              ) : providerState.error ? (
                <Result
                  status="warning"
                  title={tr("采集来源加载失败")}
                  subTitle={tr("请检查采集服务配置或稍后重试。已有任务可继续在采集任务页面查看。")}
                  extra={
                    <Space wrap>
                      <Button type="primary" onClick={() => history.push('/settings/collector')}>
                        {tr("检查采集设置")}
                      </Button>
                      <Button onClick={() => history.push('/collect/tasks')}>
                        {tr("查看采集任务")}
                      </Button>
                    </Space>
                  }
                />
              ) : sortedProviders.length === 0 ? (
                <EmptyState
                  title={tr("暂无可用采集来源")}
                  description={tr("请先到采集设置中检查采集服务配置，或确认后端已返回采集器列表。")}
                  actionLabel={tr("检查采集设置")}
                  actionPath="/settings/collector"
                />
              ) : (
                <Row gutter={[16, 16]}>
                  {sortedProviders.map((provider) => {
                    const copy = providerCardCopy(provider);
                    const features: CollectSourceCardFeature[] = providerCardFeatures(provider).map((feature) => ({
                      key: feature,
                      label: featureLabelForProvider(feature),
                    }));
                    return (
                      <Col xs={24} md={12} xl={8} key={provider.source}>
                        <CollectSourceCard
                          provider={provider}
                          copy={copy}
                          features={features}
                          singleDisabled={!canCollect}
                          batchDisabled={!canCollect || !provider.batchSupported}
                          batchTooltip={(() => {
                            const tooltip = batchButtonTooltipForProvider(provider);
                            return tooltip ? tr(tooltip) : undefined;
                          })()}
                          onSingleCollect={() => openSingleCollect(provider)}
                          onBatchCollect={() => history.push('/collect/batches?source=' + encodeURIComponent(provider.source))}
                          onSettings={() => history.push(collectSettingsPath(provider.source))}
                          showSettings={mayManagePlatform}
                          settingsLabel={tr("采集设置")}
                        />
                      </Col>
                    );
                  })}
                </Row>
              )}
            </SectionCard>
          </Col>
        </Row>

        <Row gutter={[16, 16]}>
          <Col xs={24} lg={16}>
            <SectionCard
              title={tr("最近采集任务")}
              headerExtra={
                <Button type="link" onClick={() => history.push('/collect/tasks')}>
                  {tr("查看全部")}
                </Button>
              }
            >
              <RecentTaskList
                loading={recentState.loading}
                error={recentState.error}
                tasks={recentState.data}
              />
            </SectionCard>
          </Col>
          <Col xs={24} lg={8}>
            <Space direction="vertical" size={16} className="tm-collect-hub__side-stack">
              <SectionCard
                title={tr("浏览器登录状态")}
                headerExtra={
                  <Button type="link" onClick={() => history.push('/collect/browser-profiles')}>
                    {tr("管理")}
                  </Button>
                }
                compact
              >
                <BrowserProfileSummary
                  loading={profileState.loading}
                  error={profileState.error}
                  profiles={profileState.data}
                />
              </SectionCard>

              <SectionCard title={tr("失败恢复")} compact>
                <div className="tm-collect-hub-recovery">
                  <SafetyCertificateOutlined />
                  <div>
                    <Text strong>{failedTotal ?? '—'} {tr("个失败任务")}</Text>
                  </div>
                  <Button onClick={() => history.push('/collect/tasks?status=failed')}>
                    {tr("去处理")}
                  </Button>
                </div>
              </SectionCard>
            </Space>
          </Col>
        </Row>
      </div>

      {mayManagePlatform ? <CustomCollectModal open={customModalOpen} onClose={() => setCustomModalOpen(false)} /> : null}
      <PinduoduoCollectModal open={pddModalOpen} onClose={() => setPddModalOpen(false)} />
      <TaobaoTmallCollectModal open={tbModalOpen} onClose={() => setTbModalOpen(false)} />
    </TmPageContainer>
  );
}
