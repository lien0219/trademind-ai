import { CollectQualityFilters, readCollectQualityFilter } from '@/components/CollectQualityFilters';
import { useLanguage } from '@/i18n/useLanguage';
import { tr, trFormat } from '@/i18n';
import type { ActionType, ProColumns, ProFormInstance } from '@ant-design/pro-components';
import { TmPageContainer, TmProTable as ProTable } from '@/components/ui';
import { formatDateTime } from '@/utils/formatTime';
import { ProCard } from '@ant-design/pro-components';
import { Link } from '@umijs/renderer-react';
import {
  Alert,
  Button,
  Col,
  Form,
  Input,
  Row,
  Select,
  Space,
  Switch,
  Tag,
  Typography,
  message,
} from 'antd';
import { useEffect, useMemo, useRef, useState, type MouseEvent } from 'react';
import { COLLECT_TASK_STATUS } from '@/constants/status';
import { COLLECT_SUCCESS_SHOP_HINT, commonStatusLabel } from '@/constants/copywriting';
import { useListEmptyLocale } from '@/hooks/useListEmptyLocale';
import { useUrlQueryState } from '@/hooks/useUrlState';
import { useKeywordSearchField } from '@/hooks/useKeywordSearchField';
import KeywordSafetyHint from '@/components/common/KeywordSafetyHint';
import {
  parsePositiveInt,
  resolveCollectPlatformFromQuery,
} from '@/utils/urlState';
import { CollectTaskEventDrawer } from '@/pages/Collect/components/CollectTaskEventDrawer';
import { CollectResultQualityTag } from '@/pages/Collect/components/CollectResultQualityTag';
import type { CollectProviderRow } from '@/services/collectProviders';
import { queryCollectProviders } from '@/services/collectProviders';
import { hasFallbackCollectCatalog, isCollectProviderVisible } from '@/utils/collectProviderStatus';
import {
  createCollectTask,
  fetchCollectTasks,
  retryCollectTask,
  type CollectTaskRow,
} from '@/services/collectTasks';
import type { CollectRuleRow } from '@/services/collectRules';
import { queryCollectRules } from '@/services/collectRules';
import { usePermission } from '@/hooks/usePermission';
import { mayReadGlobalSettings } from '@/utils/globalSettingsAccess';
import { PERMISSIONS } from '@/utils/permission';
import {
  mapCollectErrorMessage,
  mapCollectorErrorCodeDetail,
  mapCollectorErrorCodeLabel,
} from '@/constants/collectErrors';
import {
  formatRuleDomainMismatchMessage,
  ruleMatchesURL,
  suggestRuleDomainForHost,
} from '@/utils/collectRuleMatch';
import { PinduoduoLoginPanel } from '@/pages/Collect/components/PinduoduoLoginPanel';
import { fetch1688AuthStatus } from '@/services/collectAuth';
import { is1688CollectSupportedUrl } from '@/utils/collectProviderUrl';
import { TaobaoTmallLoginPanel } from '@/pages/Collect/components/TaobaoTmallLoginPanel';
import type { ProviderPinduoduoAuthStatus, ProviderTaobaoTmallAuthStatus } from '@/services/collectAuth';
import {
  classifyPinduoduoUrl,
  isPinduoduoCollectSupportedUrl,
  pinduoduoUrlHint,
} from '@/utils/pinduoduoUrl';

const COLLECT_TASK_QUERY_KEYS = [
  'page',
  'pageSize',
  'keyword',
  'status',
  'sourcePlatform',
  'quality',
  'missingField',
  'batchId',
  'drawer',
  'id',
  'source',
] as const;

export default function CollectTasksPage() {
  const language = useLanguage();
  const { user, can } = usePermission();
  const mayManagePlatform = mayReadGlobalSettings(user);
  const canCollect = can(PERMISSIONS.PRODUCT_WRITE);
  const { state: urlState, setState: setUrlState, clearState: clearUrlState } =
    useUrlQueryState<Record<(typeof COLLECT_TASK_QUERY_KEYS)[number], string | undefined>>(
      COLLECT_TASK_QUERY_KEYS,
    );
  const batchIdFromQuery = urlState.batchId;
  const collectPlatformFromQuery = resolveCollectPlatformFromQuery(
    urlState.sourcePlatform,
    urlState.source,
  );
  const statusFromQuery = urlState.status;
  const { quality, missingField } = readCollectQualityFilter(urlState);
  const eventTaskIdFromUrl = urlState.drawer === 'events' ? urlState.id : undefined;

  const actionRef = useRef<ActionType>();
  const emptyLocale = useListEmptyLocale('collectTasks');
  const formRef = useRef<ProFormInstance>();
  const [tablePage, setTablePage] = useState(1);
  const [tablePageSize, setTablePageSize] = useState(20);
  const [form] = Form.useForm<{ source: string; url: string; ruleId?: string }>();
  const [submitting, setSubmitting] = useState(false);
  const [polling, setPolling] = useState<number | undefined>(4000);
  const [eventDrawerOpen, setEventDrawerOpen] = useState(false);
  const [eventDrawerTaskId, setEventDrawerTaskId] = useState<string | null>(null);
  const {
    fieldProps: keywordFieldProps,
    prepareKeyword,
    showSensitiveHint,
  } = useKeywordSearchField({
    setUrlState,
    formRef,
    actionRef,
    setTablePage,
  });

  const [providers, setProviders] = useState<CollectProviderRow[]>([]);
  const [enabledRules, setEnabledRules] = useState<CollectRuleRow[]>([]);
  const formSource = Form.useWatch('source', form);
  const formUrl = Form.useWatch('url', form);
  const [pddUseBrowserProfile, setPddUseBrowserProfile] = useState(false);
  const [pddAuthStatus, setPddAuthStatus] = useState<ProviderPinduoduoAuthStatus | null>(null);
  const [taobaoUseBrowserProfile, setTaobaoUseBrowserProfile] = useState(false);
  const [taobaoAuthStatus, setTaobaoAuthStatus] = useState<ProviderTaobaoTmallAuthStatus | null>(null);
  const [use1688BrowserProfile, setUse1688BrowserProfile] = useState(false);
  const is1688Source = formSource === '1688';
  const isTaobaoSource = formSource === 'taobao_tmall' || formSource === 'taobao';
  const isPddSource = formSource === 'pinduoduo' || formSource === 'pdd';
  const pddUrlHint = useMemo(() => {
    const u = formUrl?.trim();
    if (!u || !isPddSource) return null;
    return pinduoduoUrlHint(u);
  }, [formUrl, isPddSource]);
  const pddUrlType = useMemo(
    () => (isPddSource ? classifyPinduoduoUrl(formUrl?.trim() ?? '') : 'unknown'),
    [formUrl, isPddSource],
  );
  const pddUrlSupported =
    !isPddSource || isPinduoduoCollectSupportedUrl(formUrl?.trim() ?? '');

  useEffect(() => {
    setPddUseBrowserProfile(false);
    setPddAuthStatus(null);
    setTaobaoUseBrowserProfile(false);
    setTaobaoAuthStatus(null);
    setUse1688BrowserProfile(false);
  }, [formSource]);

  useEffect(() => {
    const sync = () => setPolling(document.visibilityState === 'hidden' ? undefined : 4000);
    sync();
    document.addEventListener('visibilitychange', sync);
    return () => document.removeEventListener('visibilitychange', sync);
  }, []);

  useEffect(() => {
    setTablePage(parsePositiveInt(urlState.page, 1));
    setTablePageSize(parsePositiveInt(urlState.pageSize, 20));
    formRef.current?.setFieldsValue?.({
      status: statusFromQuery,
      source: collectPlatformFromQuery,
      keyword: urlState.keyword,
    });
  }, [collectPlatformFromQuery, statusFromQuery, urlState.keyword, urlState.page, urlState.pageSize]);

  useEffect(() => {
    if (!statusFromQuery && !collectPlatformFromQuery && !urlState.keyword) return;
    actionRef.current?.reload?.();
  }, [collectPlatformFromQuery, statusFromQuery, urlState.keyword]);

  useEffect(() => {
    if (!eventTaskIdFromUrl) return;
    setEventDrawerTaskId(eventTaskIdFromUrl);
    setEventDrawerOpen(true);
  }, [eventTaskIdFromUrl]);

  useEffect(() => {
    void (async () => {
      try {
        const rows = await queryCollectProviders();
        setProviders(Array.isArray(rows) ? rows : []);
      } catch {
        setProviders([]);
      }
    })();
  }, []);

  useEffect(() => {
    if (formSource !== 'custom' || !mayManagePlatform) {
      setEnabledRules([]);
      return;
    }
    void (async () => {
      try {
        const res = await queryCollectRules({ page: 1, pageSize: 500, status: 'enabled' });
        setEnabledRules(res.list ?? []);
      } catch {
        setEnabledRules([]);
      }
    })();
  }, [formSource, mayManagePlatform]);

  const rulesForUrl = useMemo(() => {
    const url = formUrl?.trim();
    if (!url || formSource !== 'custom') return enabledRules;
    return enabledRules.filter((r) => ruleMatchesURL(r, url));
  }, [enabledRules, formSource, formUrl]);

  useEffect(() => {
    actionRef.current?.reload();
  }, [batchIdFromQuery]);

  useEffect(() => {
    if (!providers.length) return;
    const fromQs = collectPlatformFromQuery;
    const picked =
      fromQs && providers.some((p) => p.source === fromQs && (mayManagePlatform || p.source !== 'custom') && isCollectProviderVisible(p.status))
        ? fromQs
        : providers.find((p) => p.source === '1688' && isCollectProviderVisible(p.status))?.source ??
          providers.find((p) => (mayManagePlatform || p.source !== 'custom') && isCollectProviderVisible(p.status))?.source;
    if (!picked) return;
    form.setFieldsValue({
      source: picked,
      url: form.getFieldValue('url') ?? '',
      ...(picked !== 'custom' ? { ruleId: undefined } : {}),
    });
  }, [providers, collectPlatformFromQuery, form, mayManagePlatform]);

  const placeholderUrl = useMemo(() => {
    const p = providers.find((x) => x.source === formSource);
    const pat = p?.urlPatterns?.[0];
    return pat && pat.length > 0 ? pat : 'https://detail.1688.com/offer/...';
  }, [providers, formSource]);

  const catalogOffline = hasFallbackCollectCatalog(providers);
  const selectedProvider = providers.find((p) => p.source === formSource);
  const sourceCanCollect = !catalogOffline && selectedProvider != null && isCollectProviderVisible(selectedProvider.status);
  const providerSelectOptions = providers.filter((p) => mayManagePlatform || p.source !== 'custom').map((p) => ({
    label: `${p.name}（${p.source}）`,
    value: p.source,
    disabled: catalogOffline || !isCollectProviderVisible(p.status),
  }));

  const tableSourceEnum = useMemo(() => {
    const rec: Record<string, { text: string }> = {};
    providers.forEach((p) => {
      rec[p.source] = { text: `${p.name}` };
    });
    return Object.keys(rec).length ? rec : { '1688': { text: tr("1688采集器") } };
  }, [providers, language]);

  const columns: ProColumns<CollectTaskRow>[] = [
    {
      title: tr("采集服务"),
      dataIndex: 'source',
      width: 132,
      valueType: 'select',
      valueEnum: tableSourceEnum,
      renderText: (_, row) =>
        `${providers.find((p) => p.source === row.source)?.name ?? row.source}`,
    },
    {
      title: tr("链接关键词"),
      dataIndex: 'keyword',
      hideInTable: true,
      fieldProps: { placeholder: tr("匹配 source_url"), ...keywordFieldProps },
      search: {
        transform: (v) => ({ keyword: prepareKeyword(v) }),
      },
    },
    {
      title: tr("来源链接"),
      dataIndex: 'sourceUrl',
      width: 240,
      search: false,
      responsive: ['md'],
      render: (_, row) => {
        const url = row.sourceUrl?.trim();
        if (!url) return '—';
        return (
          <div style={{ display: 'flex', alignItems: 'center', gap: 4, width: '100%', maxWidth: 220 }}>
            <Typography.Text ellipsis style={{ flex: 1, minWidth: 0 }}>
              {url}
            </Typography.Text>
            <Typography.Text
              copyable={{ text: url, tooltips: false }}
              style={{ flexShrink: 0, margin: 0 }}
            />
          </div>
        );
      },
    },
    {
      title: tr("状态"),
      dataIndex: 'status',
      width: 176,
      valueType: 'select',
      valueEnum: {
        ...Object.fromEntries(
          Object.entries(COLLECT_TASK_STATUS).map(([k, v]) => [k, { text: v.text }]),
        ),
        pending: { text: tr("等待处理（排队）") },
        running: { text: tr("处理中") },
        success: { text: tr("执行成功") },
      },
      render: (_, row) => {
        const m = COLLECT_TASK_STATUS[row.status as keyof typeof COLLECT_TASK_STATUS];
        const statusLabel = row.status === 'success' ? tr("执行成功") : m?.text ?? commonStatusLabel(row.status);
        return (
          <Space wrap size={4}>
            <Tag color={m?.color}>{statusLabel}</Tag>
            <CollectResultQualityTag quality={row.resultQuality} />
          </Space>
        );
      },
    },
    {
      title: tr("重试"),
      search: false,
      width: 100,
      responsive: ['lg'],
      render: (_, row) => (
        <span>
          {row.retryCount ?? 0}/{row.maxRetries ?? '—'}
        </span>
      ),
    },
    {
      title: tr("下次自动重试"),
      dataIndex: 'nextRetryAt',
      width: 172,
      search: false,
      responsive: ['lg'],
      render: (_, row) => formatDateTime(row.nextRetryAt),
    },
    {
      title: tr("商品草稿"),
      dataIndex: 'resultProductId',
      width: 200,
      search: false,
      ellipsis: true,
      responsive: ['md'],
      render: (_, row) =>
        row.resultProductId ? (
          <Link to={`/product/drafts/${encodeURIComponent(row.resultProductId)}?source=collect`}>{row.resultProductId}</Link>
        ) : (
          '—'
        ),
    },
    {
      title: tr("失败原因"),
      dataIndex: 'collectorErrorCode',
      width: 140,
      search: false,
      responsive: ['md'],
      render: (_, row) => {
        if (row.status !== 'failed' && row.status !== 'retrying') return '—';
        return (
          tr(mapCollectorErrorCodeLabel(row.collectorErrorCode)) ||
          row.failureHint ||
          '—'
        );
      },
    },
    {
      title: tr("处理建议"),
      dataIndex: 'failureHint',
      ellipsis: true,
      search: false,
      responsive: ['xl'],
      render: (_, row) => {
        if (row.status !== 'failed' && row.status !== 'retrying') return '—';
        const hint =
          row.failureHint ||
          tr(mapCollectorErrorCodeDetail(row.collectorErrorCode, row.source)) ||
          (row.errorMessage ? tr(mapCollectErrorMessage(row.errorMessage, row.source)) : '');
        return hint || '—';
      },
    },
    {
      title: tr("开始时间"),
      dataIndex: 'startedAt',
      width: 168,
      search: false,
      responsive: ['xl'],
      render: (_, row) => formatDateTime(row.startedAt),
    },
    {
      title: tr("结束时间"),
      dataIndex: 'finishedAt',
      width: 168,
      search: false,
      responsive: ['xxl'],
      render: (_, row) => formatDateTime(row.finishedAt),
    },
    {
      title: tr("创建时间"),
      dataIndex: 'createdAt',
      width: 168,
      search: false,
      responsive: ['lg'],
      render: (_, row) => formatDateTime(row.createdAt),
    },
    {
      title: tr("操作"),
      valueType: 'option',
      width: 176,
      search: false,
      render: (_, row) => {
        const actions = [
          <a
            key="events"
            onClick={() => {
              setEventDrawerTaskId(row.id);
              setEventDrawerOpen(true);
              setUrlState({ drawer: 'events', id: row.id });
            }}
          >
            {tr("事件")}</a>,
        ];
        if (row.resultProductId && row.resultQuality?.status === 'partial') {
          actions.push(
            <Link key="review" to={`/product/drafts/${encodeURIComponent(row.resultProductId)}?source=collect&tab=basic&section=collect-review`}>
              {tr('检查采集结果')}
            </Link>,
          );
        }
        if (row.status === 'failed' && canCollect) {
          actions.push(
            <a
              key="retry"
              onClick={async () => {
                try {
                  await retryCollectTask(row.id);
                  message.success(tr("已重新入队"));
                  actionRef.current?.reload();
                } catch (e) {
                  message.error(e instanceof Error ? e.message : tr("重试失败"));
                }
              }}
            >
              {tr("重试")}</a>,
          );
        }
        return actions;
      },
    },
  ];

  return (
    <TmPageContainer
      title={tr("采集任务")}
      subTitle={
        batchIdFromQuery ? (
          <span>
            <Tag color="processing" style={{ marginRight: 8 }}>
              {tr("批次筛选")}</Tag>
            <Link
              to="/collect/tasks"
              onClick={(e: MouseEvent<HTMLAnchorElement>) => {
                e.preventDefault();
                clearUrlState(['batchId'], { replace: true });
              }}
            >
              {tr("清除筛选")}</Link>
          </span>
        ) : (
          undefined
        )
      }
    >
      <KeywordSafetyHint visible={showSensitiveHint} />
      <ProCard variant="outlined" style={{ marginBottom: 16 }} bodyStyle={{ paddingBottom: 8 }}>
        {catalogOffline ? <Alert type="warning" showIcon style={{ marginBottom: 12 }} message={tr("采集来源加载失败")} /> : null}
        {formSource === 'custom' && !catalogOffline ? (
          <Alert
            type="info"
            showIcon
            style={{ marginBottom: 12 }}
            message={tr("未选择规则时，系统会尝试按域名匹配启用规则。")}
            description={tr("已支持专用采集服务的平台链接无法通过自定义采集提交，请在采集中心使用对应采集方式。")}
          />
        ) : null}
        <Form
          form={form}
          layout="vertical"
          className="tm-collect-task-form"
          initialValues={{ source: '1688', url: '' }}
          onFinish={async (vals) => {
            if (!canCollect || catalogOffline) return;
            if (isPddSource && pddUseBrowserProfile && !pddAuthStatus?.loggedIn) return;
            if (isTaobaoSource && taobaoUseBrowserProfile && !taobaoAuthStatus?.loggedIn) return;
            const url = vals.url?.trim();
            const src = vals.source?.trim() || '';
            const p = providers.find((x) => x.source === src);
            if (!p || !isCollectProviderVisible(p.status)) {
              message.warning(tr("请先选择一个可用的采集平台"));
              return;
            }
            if (!url) {
              message.warning(tr("请填写商品链接"));
              return;
            }
            if (is1688Source && !is1688CollectSupportedUrl(url)) {
              message.warning(tr("请输入有效的商品详情页链接。"));
              return;
            }
            if (is1688Source && use1688BrowserProfile) {
              setSubmitting(true);
              try {
                const auth = await fetch1688AuthStatus();
                if (auth.needVerification || auth.status === 'verification_required') {
                  message.error(auth.message);
                  return;
                }
                if (!auth.loggedIn || auth.status !== 'ok') {
                  message.error(auth.message);
                  return;
                }
              } catch (e) {
                message.error(e instanceof Error ? e.message : tr("登录状态检测失败"));
                return;
              } finally {
                setSubmitting(false);
              }
            }

            if (isPddSource && !isPinduoduoCollectSupportedUrl(url)) {
              message.warning(
                pinduoduoUrlHint(url) ??
                  tr("请输入拼多多批发商品详情链接（pifa.pinduoduo.com/goods/detail/?gid=）。"),
              );
              return;
            }
            if (src === 'custom') {
              if (!mayManagePlatform) {
                message.error(tr("当前账号无权使用平台级自定义采集规则"));
                return;
              }
              const rid = vals.ruleId?.trim();
              if (rid) {
                const rule = enabledRules.find((r) => r.id === rid);
                if (rule && !ruleMatchesURL(rule, url)) {
                  message.error(formatRuleDomainMismatchMessage(url, rule.domain));
                  return;
                }
              } else if (rulesForUrl.length === 0 && enabledRules.length > 0) {
                try {
                  const host = new URL(url).hostname.toLowerCase();
                  const suggested = suggestRuleDomainForHost(host);
                  message.error(
                    trFormat("当前链接与已启用规则均不匹配。链接主机名为 {host}，请在「采集规则」将域名设为 {suggested}", { host: host, suggested: suggested }),
                  );
                } catch {
                  message.error(tr("当前链接与已启用规则均不匹配，请检查链接或规则域名"));
                }
                return;
              }
            }
            setSubmitting(true);
            try {
              const rid = vals.ruleId?.trim();
              await createCollectTask({
                source: src,
                url,
                ...(src === 'custom' ? { ruleId: rid || undefined } : {}),
                ...((is1688Source || isPddSource || isTaobaoSource)
                  ? {
                      useBrowserProfile: isPddSource
                        ? pddUseBrowserProfile
                        : isTaobaoSource
                          ? taobaoUseBrowserProfile
                          : use1688BrowserProfile,
                    }
                  : {}),
              });
              message.success(COLLECT_SUCCESS_SHOP_HINT, 6);
              actionRef.current?.reload();
            } catch (e) {
              message.error(tr(mapCollectErrorMessage(e, vals.source)));
            } finally {
              setSubmitting(false);
            }
          }}
        >
          <Row gutter={[16, 0]} align="bottom">
            <Col xs={24} sm={12} md={8} lg={6}>
              <Form.Item
                label={tr("采集平台")}
                name="source"
                rules={[{ required: true, message: tr("请选择采集平台") }]}
              >
                <Select options={providerSelectOptions} placeholder={tr("选择采集服务")} />
              </Form.Item>
            </Col>
            {formSource === 'custom' ? (
              <Col xs={24} sm={12} md={8} lg={8}>
                <Form.Item label={tr("规则")} name="ruleId">
                  <Select
                    allowClear
                    placeholder={
                      formUrl?.trim()
                        ? rulesForUrl.length
                          ? tr("可选：指定规则（已按链接过滤）")
                          : tr("无匹配规则，请检查链接或规则域名")
                        : tr("可选：指定 ruleId")
                    }
                    options={(formUrl?.trim() ? rulesForUrl : enabledRules).map((r) => ({
                      label: `${r.name}（${r.domain} · p${r.priority}）`,
                      value: r.id,
                    }))}
                  />
                </Form.Item>
              </Col>
            ) : null}
            <Col xs={24} md={16} lg={10} xl={12}>
              <Form.Item label={tr("链接")} name="url" rules={[{ required: true, message: tr("必填") }]}>
                <Input placeholder={placeholderUrl} />
              </Form.Item>
            </Col>
            <Col xs={24} sm="auto" style={{ marginInlineStart: 'auto' }}>
              <Form.Item className="tm-form-actions" label=" ">
                <Button type="primary" htmlType="submit" loading={submitting} disabled={!canCollect || !sourceCanCollect || (is1688Source && Boolean(formUrl?.trim()) && !is1688CollectSupportedUrl(formUrl)) || (isPddSource && !pddUrlSupported) || (isPddSource && pddUseBrowserProfile && !pddAuthStatus?.loggedIn) || (isTaobaoSource && taobaoUseBrowserProfile && !taobaoAuthStatus?.loggedIn)}>
                  {tr("提交")}</Button>
              </Form.Item>
            </Col>
          </Row>
          {isPddSource && pddUrlHint ? (
            <Alert
              type={
                pddUrlType === 'wholesale_detail' ? 'warning' : 'info'
              }
              showIcon
              message={pddUrlHint}
              style={{ marginTop: 4, marginBottom: 0 }}
            />
          ) : null}
          {is1688Source || isPddSource || isTaobaoSource ? (
            <div style={{ marginTop: 16, marginBottom: 12 }}>
              {isPddSource && pddUseBrowserProfile ? (
                <PinduoduoLoginPanel loginUrl={formUrl?.trim() || undefined} compact onAuthChange={setPddAuthStatus} />
              ) : null}
              {isTaobaoSource && taobaoUseBrowserProfile ? (
                <TaobaoTmallLoginPanel loginUrl={formUrl?.trim() || undefined} compact onAuthChange={setTaobaoAuthStatus} />
              ) : null}
              {is1688Source ? <Link to="/settings/collector">{tr("管理登录状态")}</Link> : null}
              <Space wrap>
                <Switch
                  aria-label={tr("使用已登录的采集浏览器（可选）")}
                  checked={isPddSource ? pddUseBrowserProfile : isTaobaoSource ? taobaoUseBrowserProfile : use1688BrowserProfile}
                  onChange={(checked) => {
                    if (isPddSource) {
                      setPddUseBrowserProfile(checked);
                      if (!checked) setPddAuthStatus(null);
                    } else if (isTaobaoSource) {
                      setTaobaoUseBrowserProfile(checked);
                      if (!checked) setTaobaoAuthStatus(null);
                    } else {
                      setUse1688BrowserProfile(checked);
                    }
                  }}
                />
                <Typography.Text>{tr("使用已登录的采集浏览器（可选）")}</Typography.Text>
              </Space>
            </div>
          ) : null}
        </Form>
      </ProCard>

      <ProTable<CollectTaskRow>
        rowKey="id"
        actionRef={actionRef}
        formRef={formRef}
        params={{ quality, missingField, batchId: batchIdFromQuery }}
        filterBar={
          <CollectQualityFilters
            quality={quality}
            missingField={missingField}
            onChange={(next) => {
              setTablePage(1);
              setUrlState({ ...next, page: undefined });
            }}
          />
        }
        columns={columns}
        search={{ labelWidth: 'auto' }}
        onReset={() => {
          setTablePage(1);
          setTablePageSize(20);
          setEventDrawerOpen(false);
          setEventDrawerTaskId(null);
          clearUrlState(COLLECT_TASK_QUERY_KEYS, { replace: true });
        }}
        pagination={{
          current: tablePage,
          pageSize: tablePageSize,
          showSizeChanger: true,
          onChange: (page, pageSize) => {
            setTablePage(page);
            setTablePageSize(pageSize);
            setUrlState({
              page: page > 1 ? page : undefined,
              pageSize: pageSize !== 20 ? pageSize : undefined,
            });
          },
        }}
        options={{ reload: true, density: true, setting: true }}
        polling={polling}
        headerTitle={false}
        toolBarRender={() => []}
        locale={emptyLocale}
        request={async (params) => {
          const qp = {
            page: params.current ?? tablePage,
            pageSize: params.pageSize ?? tablePageSize,
            status: (params.status as string | undefined) || statusFromQuery,
            source:
              (params.source as string | undefined)?.trim() || collectPlatformFromQuery,
            keyword: prepareKeyword(params.keyword as string | undefined) || urlState.keyword,
            batchId: batchIdFromQuery,
            quality,
            missingField,
          } as const;
          setUrlState(
            {
              page: Number(qp.page) > 1 ? qp.page : undefined,
              pageSize: Number(qp.pageSize) !== 20 ? qp.pageSize : undefined,
              status: qp.status,
              sourcePlatform: qp.source,
              keyword: qp.keyword,
              batchId: qp.batchId,
              source: urlState.source,
              drawer: urlState.drawer,
              id: urlState.id,
            },
            { replace: true },
          );
          const res = await fetchCollectTasks(qp);
          return {
            data: res.list,
            success: true,
            total: res.pagination.total,
          };
        }}
      />
      <CollectTaskEventDrawer
        taskId={eventDrawerTaskId}
        open={eventDrawerOpen}
        onClose={() => {
          setEventDrawerOpen(false);
          setEventDrawerTaskId(null);
          setUrlState({ drawer: undefined, id: undefined }, { replace: true });
        }}
      />
    </TmPageContainer>
  );
}
