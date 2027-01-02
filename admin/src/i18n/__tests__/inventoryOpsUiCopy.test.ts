import { renderToStaticMarkup } from 'react-dom/server';
import { inventoryDiagnostics, inventoryDispatchWarning, inventorySkipSummary, inventorySyncError, isUnconfirmed } from '../../utils/inventorySyncResult';
import { describe, expect, it } from 'vitest';
import { execFileSync } from 'node:child_process';
import { hasTranslation, supportedLanguages, translateMessage } from '../dictionaries';
import { trFormat } from '../index';

describe('Inventory and Ops UI copy', () => {
  it('has no untranslated user-facing Chinese candidates in either module', () => {
    const result = JSON.parse(execFileSync(
      process.execPath,
      ['scripts/i18n-audit.mjs', '--details'],
      { encoding: 'utf8' },
    )) as { candidates: Array<{ file: string; line: number; sample: string }> };
    const candidates = result.candidates.filter(({ file }) =>
      /^pages\/(?:Inventory|Ops)\//.test(file),
    );

    expect(candidates).toEqual([]);
  });

  it('keeps only bounded inventory diagnostics from historical task bodies', () => {
    const id = 'b3fd9217-e5eb-405f-a429-da1bc846b0ed';
    expect(inventoryDiagnostics({ batchId: id, shopId: 'private', previousVersion: 2, appliedStock: -1,
      options: { internal: true }, providerSummary: 'private', success: { private: true } }))
      .toEqual({ batchId: id, previousVersion: 2 });
    expect(inventorySkipSummary('shop_not_eligible:private; private')).not.toContain('private');
    expect(inventorySyncError('private error')).not.toContain('private');
    const blocked = 'INVENTORY_SYNC_RESULT_UNKNOWN: not sent, previous result unresolved';
    expect(isUnconfirmed(blocked)).toBe(true);
    expect(inventorySyncError(blocked + ': inventory task ' + id + ' committed, refresh task list')).toBe(inventorySyncError(blocked));
    expect(inventorySyncError(blocked)).not.toBe(inventorySyncError('INVENTORY_SYNC_RESULT_UNKNOWN: timeout'));
    expect(inventorySyncError('inventory provider rejected request: private')).not.toContain('private');
    const unknown = 'INVENTORY_SYNC_RESULT_UNKNOWN: provider accepted, local persistence unconfirmed';
    expect(inventorySyncError(unknown)).not.toBe(inventorySyncError('inventory dispatch not confirmed'));
    const warning = renderToStaticMarkup(inventoryDispatchWarning(
      'INVENTORY_SYNC_RESULT_UNKNOWN: inventory batch ' + id + ' committed, dispatched 1/2, private',
    ));
    expect(warning).toContain('batchId=' + id);
    expect(warning).toContain('1/2');
    expect(warning).toContain(inventorySyncError('INVENTORY_SYNC_RESULT_UNKNOWN'));
    expect(warning).not.toContain('private');
  });

  it('keeps migrated fallback labels available in all target locales', () => {
    const sources = [
      '预警线批量修改确认阈值',
      '刊登缺少商品或规格绑定',
      '店铺授权或平台能力不可用',
      '该刊登已有待处理或运行中的任务',
      '未匹配所选预警条件',
      '同步失败',
      '超过 {value0} 个规格，确认批量修改',
      '更新结果未确认，请先刷新并核对预警线。',
      '批次已提交，已确认调度 {value0}/{value1} 项。请先核对任务结果。',
      '请先核对同步任务，部分任务可能已提交。',
      '筛选范围按提交时的数据确定，匹配的规格可能变化。',
      '已更新 {value0} 个规格的预警线',
      '结果未知，请先核对外部系统',
      '本次未发送，请核对此前的刊登任务和平台库存',
      '任务未执行，请核对队列状态',
      '平台已拒绝库存同步',
      '刊登规格 ID',
      '请核对店铺授权和库存同步配置',
      '标记只影响工作台视图，不会更改订单或任务状态。',
      '核对订单状态、仓库可用库存和库存流水',
      '查看同步任务中的失败页',
      '绑定结果未确认，请先核对订单明细',
      '调整库存',
      '预警线',
      '计算中…',
      '每次最多迁移 100 个尚未建立仓库余额的规格。优先使用启用的默认仓；没有默认仓时写入“待分配仓”。该操作不调用平台接口，也不创建后台任务进程。',
      '盘点详情',
      '详情',
      '未命名商品',
      '编辑 SKU 绑定',
      '新增 SKU 绑定',
      '调拨详情',
      '正在加载绑定历史',
      '暂无校准说明',
      '确认人工绑定',
      '拒绝人工绑定',
      '确认绑定',
      '确认拒绝',
      '正在加载库存同步运行',
      '未知',
      '内部端点已保护',
      '端点未限制内部访问',
      '未配置路径',
      '未配置协议',
      '店铺授权异常',
      '等待状态数据',
      '尚未完成健康检查',
      '已开启',
      '已关闭',
      '最近检查：{value0}',
      '数据暂不可用',
      '当前仓库尚无 SKU 绑定',
      '{value0}：{value1} 件，已收 {value2}',
    ];

    for (const language of supportedLanguages) {
      for (const source of sources) {
        expect(hasTranslation(language, source), `${language}: ${source}`).toBe(true);
        // Shared Japanese/Chinese glyphs can be valid localized text.
        if (['en-US', 'ko-KR', 'th-TH'].includes(language)) {
          expect(translateMessage(language, source), `${language}: ${source}`).not.toBe(source);
        }
      }
    }
  });

  it('preserves the checked-at value when formatting the localized label', () => {
    const checkedAt = '2026-10-28 09:00';
    for (const language of supportedLanguages) {
      const result = trFormat('最近检查：{value0}', { value0: checkedAt }, language);
      expect(result).toContain(checkedAt);
      expect(result).not.toContain('{value0}');
    }
  });
});
