import { tr, trFormat } from '@/i18n';
import { useLanguage } from '@/i18n/useLanguage';
import TechnicalDetails from '@/components/ui/TechnicalDetails';
import { TmPageContainer } from '@/components/ui';
import {
  AI_TEXT_BATCH_MAX_PRODUCTS,
  AI_TEXT_OPERATION_OPTIONS,
} from '@/constants/aiProductText';
import {
  AI_LANGUAGE_OPTIONS,
  AI_TARGET_PLATFORM_OPTIONS,
  AI_TONE_OPTIONS,
} from '@/constants/aiPrompts';
import { usePermission } from '@/hooks/usePermission';
import { PERMISSIONS } from '@/utils/permission';
import { createTenantReadGuard } from '@/utils/tenantAsync';
import { buildBatchPlan, checkMatchesPlan, parseProductIds, withPreset, type BatchPlan, type GenerationFields, type OperationChoice } from './batchPlan';
import { PRODUCT_STATUS } from '@/constants/status';
import { productSourceLabel } from '@/constants/userFriendly';
import {
  checkAiProductTextBatch,
  createAiProductTextBatch,
  type CheckBatchItem,
  type CheckBatchResponse,
} from '@/services/aiProductText';
import { fetchProductDetail, type ProductDetail } from '@/services/products';
import { history, useLocation } from '@umijs/max';
import {
  Alert,
  Button,
  Card,
  Checkbox,
  Col,
  Descriptions,
  Form,
  Input,
  InputNumber,
  Radio,
  Row,
  Select,
  Space,
  Spin,
  Steps,
  Table,
  Tag,
  Typography,
  message,
} from 'antd';
import { useEffect, useMemo, useRef, useState } from 'react';

type SelectedProduct = Pick<ProductDetail, 'id' | 'source' | 'status' | 'title' | 'aiTitle' | 'aiDescription'>;

const defaults: GenerationFields = {
  language: 'zh', platform: '跨境通用', tone: 'professional', maxLength: 120,
  highlightSelling: true, keepBrandWords: true, keepSpecWords: true,
  removeCollectNoise: true, generateBullets: true, keepOriginalParams: true, crossBorderReady: true,
};

function checkStatusColor(status: string) {
  if (status === 'ready') return 'green';
  if (status === 'warning') return 'orange';
  if (status === 'blocked') return 'red';
  return 'default';
}

export default function AITextBatchWizardPage() {
  const location = useLocation();
  const initialIds = useMemo(() => parseProductIds(location.search), [location.search]);
  return <BatchWizard key={initialIds.join(',')} initialIds={initialIds} />;
}

function BatchWizard({ initialIds }: { initialIds: string[] }) {
  useLanguage();
  const { can, readonly } = usePermission();
  const canCreate = !readonly && can(PERMISSIONS.AI_TEXT_APPLY);
  const guard = useMemo(createTenantReadGuard, []);
  const createLock = useRef(false);
  const checkLock = useRef(false);
  const [step, setStep] = useState(0);
  const [products, setProducts] = useState<SelectedProduct[]>([]);
  const [loadingProducts, setLoadingProducts] = useState(true);
  const [reload, setReload] = useState(0);
  const [opChoice, setOpChoice] = useState<OperationChoice>('title');
  const [fields, setFields] = useState<GenerationFields>(defaults);
  const [plan, setPlan] = useState<BatchPlan>();
  const [checkResult, setCheckResult] = useState<CheckBatchResponse | null>(null);
  const [checking, setChecking] = useState(false);
  const [creating, setCreating] = useState(false);
  const [form] = Form.useForm<GenerationFields>();
  const tooMany = initialIds.length > AI_TEXT_BATCH_MAX_PRODUCTS;
  const completeSelection = !loadingProducts && products.length === initialIds.length && products.length > 0;
  const canSubmit = plan && canCreate && completeSelection && !checking && checkMatchesPlan(plan, checkResult);

  useEffect(() => {
    if (!initialIds.length || tooMany) {
      setLoadingProducts(false);
      return;
    }
    const current = guard.begin();
    setLoadingProducts(true);
    void (async () => {
      const rows: SelectedProduct[] = [];
      for (let start = 0; start < initialIds.length; start += 4) {
        if (!current()) return;
        const group = initialIds.slice(start, start + 4);
        const results = await Promise.allSettled(group.map((id) => fetchProductDetail(id)));
        results.forEach((result, index) => {
          if (result.status !== 'fulfilled' || result.value?.id !== group[index]) return;
          const { id, source, status, title, aiTitle, aiDescription } = result.value;
          rows.push({ id, source, status, title, aiTitle, aiDescription });
        });
      }
      if (current()) {
        setProducts(rows);
        setLoadingProducts(false);
      }
    })();
    return () => guard.invalidate();
  }, [initialIds, tooMany, reload, guard]);

  const runCheck = async (snapshot: BatchPlan) => {
    if (!canCreate || !completeSelection || creating || checkLock.current) return;
    checkLock.current = true;
    const current = guard.begin();
    setChecking(true);
    setCheckResult(null);
    try {
      const result = await checkAiProductTextBatch(snapshot);
      if (!current()) return;
      if (!result?.summary || !Array.isArray(result.items) || result.items.some((item) => !item)) {
        throw new Error(tr('检查失败'));
      }
      setCheckResult(result);
    } catch (error) {
      if (current()) message.error(error instanceof Error ? error.message : tr('检查失败'));
    } finally {
      checkLock.current = false;
      if (current()) setChecking(false);
    }
  };

  const preparePlan = (values: GenerationFields) => {
    if (!canCreate || !completeSelection || checkLock.current) return;
    const snapshot = buildBatchPlan(initialIds, opChoice, values);
    setFields(values);
    setPlan(snapshot);
    setStep(3);
    void runCheck(snapshot);
  };

  const onCreate = async () => {
    if (!plan || !canSubmit || createLock.current) return;
    const current = guard.begin();
    createLock.current = true;
    setCreating(true);
    try {
      const batch = await createAiProductTextBatch(plan);
      if (!current()) return;
      if (!batch?.id) throw new Error(tr('创建失败'));
      message.success(tr('批量 AI 任务已创建，请前往复核工作台'));
      history.push(`/product/ai-text-batches/${encodeURIComponent(batch.id)}`);
    } catch (error) {
      if (!current()) return;
      createLock.current = false;
      setCreating(false);
      message.error(error instanceof Error ? error.message : tr('创建失败'));
    }
  };

  const stepItems = [
    { title: tr("选择商品") },
    { title: tr("选择优化内容") },
    { title: tr("设置生成要求") },
    { title: tr("确认并开始") },
  ];

  if (!initialIds.length) {
    return (
      <TmPageContainer title={tr("批量 AI 优化")} subTitle={tr("请从商品草稿列表勾选商品后发起")}>
        <Alert type="info" showIcon message={tr("请返回商品草稿列表，勾选商品后点击「批量 AI 优化」。")} />
        <Button type="link" onClick={() => history.push('/product/drafts')}>
          {tr("返回商品草稿")}
        </Button>
      </TmPageContainer>
    );
  }

  return (
    <TmPageContainer title={tr("批量 AI 优化")}>
      <Steps current={step} items={stepItems} style={{ marginBottom: 24 }} />

      {step === 0 && (
        <Card title={trFormat("已选商品（{value0}）", { value0: String(products.length) })}>
          {loadingProducts ? (
            <Spin />
          ) : (
            <Table
              rowKey="id"
              size="small"
              pagination={false}
              scroll={{ x: 960 }}
              dataSource={products}
              columns={[
                { title: tr("商品标题"), dataIndex: 'title', ellipsis: true },
                {
                  title: tr("来源"),
                  dataIndex: 'source',
                  width: 100,
                  render: (v) => productSourceLabel(String(v || '')),
                },
                {
                  title: tr("状态"),
                  dataIndex: 'status',
                  width: 100,
                  render: (v) =>
                    PRODUCT_STATUS[v as keyof typeof PRODUCT_STATUS]?.text || String(v ?? ''),
                },
                {
                  title: tr("AI 标题"),
                  dataIndex: 'aiTitle',
                  width: 120,
                  ellipsis: true,
                  render: (v) => (v ? tr("已有") : tr("缺失")),
                },
                {
                  title: tr("AI 描述"),
                  dataIndex: 'aiDescription',
                  width: 120,
                  ellipsis: true,
                  render: (v) => (v ? tr("已有") : tr("缺失")),
                },
              ]}
            />
          )}
          {!loadingProducts && !completeSelection && (
            <Alert
              showIcon
              type="error"
              message={tooMany ? trFormat('单次最多选择 {count} 个商品', { count: AI_TEXT_BATCH_MAX_PRODUCTS })
                : trFormat('有 {count} 个商品未能加载，请重试或返回列表重新选择。', { count: initialIds.length - products.length })}
              action={tooMany ? undefined : <Button onClick={() => setReload((n) => n + 1)}>{tr('重试')}</Button>}
            />
          )}
          {readonly && <Alert type="info" message={tr('当前账号为只读模式')} showIcon />}
          <Space wrap className="tm-action-space" style={{ marginTop: 16 }}>
            <Button onClick={() => history.push('/product/drafts')}>{tr("返回列表")}</Button>
            <Button type="primary" disabled={!completeSelection || !canCreate} onClick={() => setStep(1)}>
              {tr("下一步")}
            </Button>
          </Space>
        </Card>
      )}

      {step === 1 && (
        <Card title={tr("选择优化内容")}>
          <Radio.Group
            value={opChoice}
            onChange={(e) => setOpChoice(e.target.value)}
            style={{ display: 'flex', flexDirection: 'column', gap: 12 }}
          >
            {AI_TEXT_OPERATION_OPTIONS.map((opt) => (
              <Radio key={opt.value} value={opt.value}>
                {opt.label}
              </Radio>
            ))}
          </Radio.Group>
          <Space wrap className="tm-action-space" style={{ marginTop: 24 }}>
            <Button onClick={() => setStep(0)}>{tr("上一步")}</Button>
            <Button type="primary" onClick={() => setStep(2)}>
              {tr("下一步")}
            </Button>
          </Space>
        </Card>
      )}

      {step === 2 && (
        <Card title={tr("设置生成要求")}>
          <Space wrap style={{ marginBottom: 16 }}>
            <Typography.Text strong>{tr('生成方案')}</Typography.Text>
            {(['professional', 'compact', 'friendly'] as const).map((preset) => (
              <Button key={preset} onClick={() => form.setFieldsValue(withPreset(form.getFieldsValue(), preset, opChoice))}>
                {preset === 'professional' ? tr('中文 · 专业') : preset === 'compact' ? tr('英语 · 简洁') : tr('日语 · 亲切')}
              </Button>
            ))}
          </Space>
          <Form form={form} layout="vertical" initialValues={fields} onFinish={preparePlan}>
            <Row gutter={16}>
              <Col xs={24} md={8}>
                <Form.Item name="language" label={tr("目标语言")}>
                  <Select options={AI_LANGUAGE_OPTIONS} placeholder={tr("请选择生成语言")} />
                </Form.Item>
              </Col>
              <Col xs={24} md={8}>
                <Form.Item name="platform" label={tr("目标平台")}>
                  <Select
                    options={AI_TARGET_PLATFORM_OPTIONS}
                    placeholder={tr("请选择目标平台")}
                    showSearch
                    optionFilterProp="label"
                  />
                </Form.Item>
              </Col>
              <Col xs={24} md={8}>
                <Form.Item name="tone" label={tr("语气风格")}>
                  <Select options={AI_TONE_OPTIONS} placeholder={tr("请选择文案语气")} />
                </Form.Item>
              </Col>
              <Col xs={24} md={12}>
                <Form.Item name="keywords" label={tr("关键词（逗号分隔）")}>
                  <Input placeholder={tr("可选")} />
                </Form.Item>
              </Col>
              <Col xs={24} md={12}>
                <Form.Item name="forbiddenWords" label={tr("禁用词（逗号分隔）")}>
                  <Input placeholder={tr("可选")} />
                </Form.Item>
              </Col>
              <Col xs={24} md={24}>
                <Form.Item name="remark" label={tr("备注")}>
                  <Input.TextArea rows={2} placeholder={tr("可选，不会写入 Prompt 日志")} />
                </Form.Item>
              </Col>
            </Row>
            <Row gutter={24}>
              <Col xs={24} md={opChoice === 'both' ? 12 : 24} style={{ display: opChoice === 'description' ? 'none' : undefined }}>
                <Typography.Title level={5}>{tr("标题配置")}</Typography.Title>
                <Form.Item name="titleStyle" label={tr("标题风格")}>
                  <Input placeholder={tr("如：简洁专业、突出卖点")} />
                </Form.Item>
                <Form.Item name="maxLength" label={tr("标题长度上限")} rules={opChoice === 'description' ? [] : [{ required: true, type: 'integer', min: 20, max: 200 }]}>
                  <InputNumber min={20} max={200} style={{ width: '100%' }} />
                </Form.Item>
                <Form.Item name="highlightSelling" valuePropName="checked">
                  <Checkbox>{tr("是否突出卖点")}</Checkbox>
                </Form.Item>
                <Form.Item name="keepBrandWords" valuePropName="checked">
                  <Checkbox>{tr("是否保留品牌词")}</Checkbox>
                </Form.Item>
                <Form.Item name="keepSpecWords" valuePropName="checked">
                  <Checkbox>{tr("是否保留规格词")}</Checkbox>
                </Form.Item>
                <Form.Item name="removeCollectNoise" valuePropName="checked">
                  <Checkbox>{tr("是否去除采集噪声")}</Checkbox>
                </Form.Item>
              </Col>
              <Col xs={24} md={opChoice === 'both' ? 12 : 24} style={{ display: opChoice === 'title' ? 'none' : undefined }}>
                <Typography.Title level={5}>{tr("描述配置")}</Typography.Title>
                <Form.Item name="descStyle" label={tr("描述风格")}>
                  <Input placeholder={tr("如：场景化、专业说明")} />
                </Form.Item>
                <Form.Item name="descStructure" label={tr("描述结构")}>
                  <Input placeholder={tr("如：卖点列表 + 规格参数")} />
                </Form.Item>
                <Form.Item name="highlightScenarios" valuePropName="checked">
                  <Checkbox>{tr("是否突出使用场景")}</Checkbox>
                </Form.Item>
                <Form.Item name="generateBullets" valuePropName="checked">
                  <Checkbox>{tr("是否生成卖点列表")}</Checkbox>
                </Form.Item>
                <Form.Item name="keepOriginalParams" valuePropName="checked">
                  <Checkbox>{tr("是否保留原参数")}</Checkbox>
                </Form.Item>
                <Form.Item name="crossBorderReady" valuePropName="checked">
                  <Checkbox>{tr("是否适合跨境平台")}</Checkbox>
                </Form.Item>
              </Col>
            </Row>
            <Space wrap className="tm-action-space">
              <Button onClick={() => { setFields(form.getFieldsValue()); setStep(1); }}>{tr('上一步')}</Button>
              <Button type="primary" htmlType="submit" disabled={!canCreate}>{tr('下一步')}</Button>
            </Space>
          </Form>
        </Card>
      )}

      {step === 3 && plan && (
        <Card title={tr("确认并开始")}>
          <Alert
            type="info"
            showIcon
            style={{ marginBottom: 16 }}
            message={tr("AI 结果生成后不会自动覆盖商品内容，需要人工复核后再应用。")}
          />
          <Descriptions column={{ xs: 1, sm: 2, lg: 3 }} bordered size="small" style={{ marginBottom: 16 }}>
            <Descriptions.Item label={tr('已选商品')}>{plan.productIds.length}</Descriptions.Item>
            <Descriptions.Item label={tr('选择优化内容')}>{AI_TEXT_OPERATION_OPTIONS.find((op) => op.value === opChoice)?.label}</Descriptions.Item>
            <Descriptions.Item label={tr('预计结果数')}>{plan.productIds.length * plan.operationTypes.length}</Descriptions.Item>
            <Descriptions.Item label={tr('目标语言')}>{AI_LANGUAGE_OPTIONS.find((o) => o.value === plan.options.language)?.label}</Descriptions.Item>
            <Descriptions.Item label={tr('目标平台')}>{AI_TARGET_PLATFORM_OPTIONS.find((o) => o.value === plan.options.platform)?.label}</Descriptions.Item>
            <Descriptions.Item label={tr('语气风格')}>{AI_TONE_OPTIONS.find((o) => o.value === plan.options.tone)?.label}</Descriptions.Item>
            {opChoice !== 'description' && <Descriptions.Item label={tr('标题长度上限')}>{plan.options.maxLength}</Descriptions.Item>}
            {plan.options.keywords.length > 0 && <Descriptions.Item label={tr('关键词')}>{plan.options.keywords.join(', ')}</Descriptions.Item>}
            {plan.options.forbiddenWords.length > 0 && <Descriptions.Item label={tr('禁用词')}>{plan.options.forbiddenWords.join(', ')}</Descriptions.Item>}
          </Descriptions>

          {checking ? (
            <Space><Spin />{tr('正在检查…')}</Space>
          ) : checkResult ? (
            <>
              <Descriptions size="small" column={{ xs: 1, sm: 3 }} style={{ marginBottom: 12 }}>
                <Descriptions.Item label={tr("可生成")}>{checkResult.summary.readyCount}</Descriptions.Item>
                <Descriptions.Item label={tr("有提醒")}>{checkResult.summary.warningCount}</Descriptions.Item>
                <Descriptions.Item label={tr("不可生成")}>{checkResult.summary.blockedCount}</Descriptions.Item>
              </Descriptions>
              <Table<CheckBatchItem>
                rowKey={(r) => `${r.productId}-${r.operationType}`}
                size="small"
                pagination={false}
                scroll={{ x: 900, y: 320 }}
                dataSource={checkResult.items}
                columns={[
                  {
                    title: tr('商品'), dataIndex: 'productTitle', ellipsis: true,
                    render: (_, row) => (
                      <Typography.Link target="_blank" rel="noopener noreferrer" href={`/product/drafts/${encodeURIComponent(row.productId)}?tab=basic&section=${row.operationType === 'title' ? 'title' : 'description'}`}>
                        {row.productTitle || row.productId}
                      </Typography.Link>
                    ),
                  },
                  { title: tr("类型"), dataIndex: 'operationLabel', width: 100 },
                  {
                    title: tr("状态"),
                    dataIndex: 'statusLabel',
                    width: 120,
                    render: (_, row) => (
                      <Tag color={checkStatusColor(row.status)}>{row.statusLabel}</Tag>
                    ),
                  },
                  {
                    title: tr("说明"),
                    dataIndex: 'issues',
                    render: (issues: string[]) =>
                      issues?.length ? issues.join('；') : '—',
                  },
                ]}
              />
              <TechnicalDetails label={tr("技术详情")}>
                <pre style={{ fontSize: 12, margin: 0 }}>
                  {JSON.stringify(
                    {
                      productCount: checkResult.summary.productCount,
                      itemCount: checkResult.summary.itemCount,
                    },
                    null,
                    2,
                  )}
                </pre>
              </TechnicalDetails>
            </>
          ) : null}

          {!checking && !canSubmit && (
            <Alert showIcon type="warning" message={checkResult?.summary.blockedCount
              ? tr('有不可生成项，请修正商品资料或重新选择商品。') : tr('未取得完整检查结果，请重新检查。')} />
          )}
          <Space wrap className="tm-action-space" style={{ marginTop: 16 }}>
            <Button disabled={creating || checking} onClick={() => setStep(2)}>{tr('上一步')}</Button>
            <Button disabled={creating || !canCreate} onClick={() => void runCheck(plan)} loading={checking}>
              {tr("重新检查")}
            </Button>
            <Button
              type="primary"
              loading={creating}
              disabled={!canSubmit}
              onClick={() => void onCreate()}
            >
              {tr("开始生成")}
            </Button>
          </Space>
        </Card>
      )}
    </TmPageContainer>
  );
}
