import { tr } from '@/i18n';
import type { McpTool } from '@/services/mcp';

export const toolName = (name: string) =>
  (
    ({
      search_products: tr('搜索商品'),
      get_product: tr('商品详情'),
      search_skus: tr('搜索 SKU'),
      batch_check_product_readiness: tr('批量发布前检查'),
      check_product_readiness: tr('发布前检查'),
      get_product_publications: tr('刊登记录'),
      list_warehouses: tr('仓库列表'),
      get_inventory: tr('库存查询'),
      list_inventory_alerts: tr('库存预警'),
      get_inventory_movements: tr('库存流水'),
      get_replenishment_suggestions: tr('补货建议'),
      get_inventory_turnover: tr('库存周转'),
      search_suppliers: tr('供应商列表'),
      search_purchase_orders: tr('采购单列表'),
      get_purchase_order: tr('采购单详情'),
      search_orders: tr('订单查询'),
      get_order: tr('订单详情'),
      list_order_exceptions: tr('订单异常'),
      list_after_sales: tr('销售售后'),
      get_task_status: tr('任务状态'),
      get_review_status: tr('确认进度'),
      get_profit_analysis: tr('利润分析'),
      get_cash_flow: tr('经营现金流'),
      run_operations_review: tr('经营联合分析'),
      create_product_draft: tr('创建商品草稿'),
      update_product_draft: tr('修改商品草稿'),
      create_purchase_draft: tr('创建采购草稿'),
      create_collection_task: tr('创建采集任务'),
      generate_product_title: tr('生成标题'),
      generate_product_description: tr('生成描述'),
      process_product_image: tr('图片处理'),
      list_shops: tr('店铺列表'),
      list_platform_capabilities: tr('平台能力'),
      analyze_order_profitability: tr('订单利润'),
      get_daily_business_report: tr('经营日报'),
      diagnose_product_listing: tr('刊登诊断'),
      analyze_inventory_health: tr('库存健康'),
      analyze_slow_moving_stock: tr('滞销分析'),
      generate_purchase_plan: tr('采购计划'),
      get_operation_priorities: tr('运营优先级'),
      analyze_product_performance: tr('商品表现'),
      compare_shop_performance: tr('店铺对比'),
      analyze_refund_reasons: tr('退款原因'),
      'client.rpm': tr('每分钟请求上限'),
      INVALID_ARGUMENTS: tr('参数无效'),
      REQUEST_CONFLICT: tr('请求冲突'),
      DATA_INCOMPLETE: tr('数据不完整'),
      UNAVAILABLE: tr('资源不可用'),
      WAREHOUSE_REQUIRED: tr('请选择仓库'),
      PENDING_LIMIT: tr('待确认申请已达上限'),
      RESULT_LIMIT: tr('请缩小查询范围'),
      QUOTA_EXCEEDED: tr('已限流'),
      RPM_LIMIT: tr('每分钟请求上限'),
      READ_FAILED: tr('加载失败'),
      TIMEOUT: tr('超时'),
      AUDIT_UNAVAILABLE: tr('审计不可用'),
      SERVICE_ERROR: tr('操作失败'),
      'client.edit': tr('编辑授权'),
      'client.rotate': tr('轮换令牌'),
      'client.pause': tr('暂停'),
      'client.resume': tr('恢复'),
      'oauth.refresh': tr('续期'),
      'policy.update': tr('服务配置'),
      'client.create': tr('新增授权'),
      'client.revoke': tr('撤销授权'),
      'oauth.consent': tr('确认授权'),
      'oauth.token': 'OAuth',
    }) as Record<string, string>
  )[name] || name;

export const statusName = (name: string) =>
  (
    ({
      active: tr('正常'),
      invalidated: tr('已失效'),
      reauthorize: tr('需重新授权'),
      restricted: tr('部分可用'),
      disabled: tr('未启用'),
      paused: tr('已暂停'),
      expired: tr('已过期'),
      limited: tr('已限流'),
      executing: tr('执行中'),
      completed: tr('已完成'),
      job_failed: tr('执行失败'),
      cancelled: tr('已取消'),
      partial: tr('部分成功'),
      pending: tr('待确认'),
      success: tr('成功'),
      failed: tr('失败'),
      revoked: tr('已撤销'),
      started: tr('已开始'),
      rejected: tr('已拒绝'),
      submitted: tr('已提交'),
      draft_created: tr('草稿已创建'),
      dispatching: tr('提交中'),
      unconfirmed: tr('结果待核实，请勿重复提交'),
    }) as Record<string, string>
  )[name] || name;

export function toolOptions(tools: McpTool[]) {
  return (['read', 'draft', 'job'] as const)
    .map((mode) => ({
      label: { read: tr('只读'), draft: tr('草稿需确认'), job: tr('任务需确认') }[mode],
      options: tools
        .filter((tool) => tool.mode === mode)
        .map(({ name }) => ({ value: name, label: toolName(name) })),
    }))
    .filter((group) => group.options.length > 0);
}
export function checkTools(names: string[] = [], tools: McpTool[] = []) {
  const missing = new Set(
    tools
      .filter((t) => names.includes(t.name))
      .flatMap((t) => (t.steps ?? []).filter((k) => !names.includes(k))),
  );
  if (missing.size)
    return Promise.reject(new Error(`${tr('依赖工具')}: ${Array.from(missing, toolName).join(' / ')}`));
  if (names.includes('batch_check_product_readiness') && !names.includes('check_product_readiness')) {
    return Promise.reject(new Error(tr('批量检查还需选择发布前检查')));
  }
  if (
    names.includes('run_operations_review') &&
    !['get_profit_analysis', 'list_order_exceptions', 'get_inventory_turnover'].every((name) =>
      names.includes(name),
    )
  ) {
    return Promise.reject(new Error(tr('经营联合分析还需选择利润分析、订单异常和库存周转')));
  }
  return Promise.resolve();
}

export const moduleName = (key: string) =>
  (
    ({
      products: tr('商品'),
      finance: tr('财务'),
      inventory: tr('库存'),
      purchase: tr('采购'),
      orders: tr('订单'),
      shops: tr('店铺'),
      tasks: tr('任务'),
      analytics: tr('经营分析'),
    }) as Record<string, string>
  )[key] || key;
export const riskName = (key: string) =>
  (
    ({
      read: tr('只读'),
      sensitive: tr('敏感只读'),
      draft: tr('草稿需确认'),
      job: tr('任务需确认'),
    }) as Record<string, string>
  )[key] || key;
export function cents(raw?: string | number) {
  if (raw == null || !/^-?\d+$/.test(String(raw))) return '—';
  const digits = String(raw).replace(/^-/, '').padStart(3, '0');
  return `${String(raw).startsWith('-') ? '-' : ''}${digits.slice(0, -2)}.${digits.slice(-2)}`;
}
