import { describe, expect, it } from 'vitest';

import { supportedLanguages, hasTranslation } from '@/i18n/dictionaries';
import { ACCESS_STATUS_LABELS, accessStatusHint, accessStatusLabel } from '@/constants/collectAccess';
import { COLLECT_FIELD_LABELS, mapCollectFieldLabel, mapCollectorErrorCodeDetail, mapCollectorErrorCodeLabel } from '@/constants/collectErrors';
import { COLLECT_FEATURE_LABEL, isCollectProviderVisible, NO_COLLECT_RULE_MESSAGE } from '@/utils/collectProviderStatus';
import {
  COLLECT_SETTINGS_PROVIDER_OPTIONS,
} from '@/utils/collectSettingsProvider';

function expectCatalogKey(source: string) {
  for (const language of supportedLanguages) {
    if (language === 'zh-CN') continue;
    expect(hasTranslation(language, source), `${language}: ${source}`).toBe(true);
  }
}

describe('shared collector labels', () => {
  it('keeps shared collector source keys covered by the six-language catalog', () => {
    const errorCodes = [
      'LOGIN_REQUIRED', 'PAGE_BLOCKED_OR_VERIFY_REQUIRED', 'CUSTOM_RULE_MISSING', 'CUSTOM_RULE_INVALID',
      'PARSE_FAILED_TITLE_MISSING', 'PARSE_FAILED_IMAGE_MISSING', 'PARSE_FAILED', 'NAVIGATION_FAILED',
      'TIMEOUT', 'RATE_LIMITED', 'PROFILE_NOT_FOUND', 'PROFILE_LOGIN_REQUIRED', 'HEADED_BROWSER_REQUIRED', 'AI_RULE_INVALID',
      'PRODUCT_NOT_FOUND', 'MAIN_IMAGES_EMPTY', 'ACCESS_DENIED', 'PRICE_NOT_FOUND', 'SKU_INCOMPLETE',
      'DETAIL_IMAGES_INCOMPLETE', 'UNKNOWN_COLLECT_ERROR', 'INVALID_URL', 'UNSUPPORTED_PINDUODUO_URL',
      'UNSUPPORTED_TAOBAO_URL', 'TITLE_NOT_FOUND', 'ATTRIBUTES_EMPTY', 'STOCK_UNKNOWN', 'WECHAT_AUTH_REQUIRED',
      'APP_REDIRECT',
    ] as const;
    const keys = [
      ...Object.values(ACCESS_STATUS_LABELS).map((label) => label.text),
      accessStatusLabel('unknown').text,
      accessStatusHint('login_required'),
      accessStatusHint('verify_required'),
      ...Object.values(COLLECT_FIELD_LABELS),
      mapCollectFieldLabel('title'),
      '执行成功',
      '字段待核对',
      '部分采集结果字段待核对',
      '缺失字段：{fields}',
      '质量提醒：{count}',
      ...errorCodes.map((code) => mapCollectorErrorCodeLabel(code)),
      ...errorCodes.flatMap((code) => [
        mapCollectorErrorCodeDetail(code),
        mapCollectorErrorCodeDetail(code, 'pinduoduo'),
        mapCollectorErrorCodeDetail(code, 'taobao_tmall'),
      ]),
      ...Object.values(COLLECT_FEATURE_LABEL),
      '支持链接',
      '可采集字段',
      '暂无字段信息',
      '自定义采集规则按网站单独配置，暂不支持批量。',
      '采集规则决定可提取字段，动态价格、规格与库存可能不完整。',
      '批量采集自动限速，建议先少量提交。',
      '批量逐条打开商品页，每批建议不超过 20 条。',
      '页面结构或访问限制可能导致字段缺失；仅支持单条采集。',
      '单条采集与重试策略',
      '部分字段可能受页面结构或访问限制影响。',
      '速卖通当前仅支持单条采集，导入前请核对所需字段。',
      '采集结果可能不完整，导入或发布前请核对关键字段。',
      NO_COLLECT_RULE_MESSAGE,
      ...COLLECT_SETTINGS_PROVIDER_OPTIONS.map((option) => option.label),
    ];

    for (const key of keys) {
      if (key) expectCatalogKey(key);
    }
  });

  it('keeps non-operational providers out of collection entry points', () => {
    expect(isCollectProviderVisible('available')).toBe(true);
    expect(isCollectProviderVisible('beta')).toBe(true);
    expect(isCollectProviderVisible('planned')).toBe(false);
    expect(isCollectProviderVisible('disabled')).toBe(false);
  });

  it('uses concise capability labels instead of repeated product prefixes', () => {
    expect(COLLECT_FEATURE_LABEL).toEqual({
      title: '标题',
      price: '价格',
      mainImages: '主图',
      descriptionImages: '详情图',
      attributes: '属性',
      skus: '规格',
      stock: '库存（尽力识别）',
    });
    for (const label of Object.values(COLLECT_FEATURE_LABEL)) {
      expectCatalogKey(label);
    }
  });

  it('keeps result-quality field labels concise and covered by the six-language catalog', () => {
    expect(COLLECT_FIELD_LABELS).toMatchObject({
      title: '标题',
      price: '价格',
      mainImages: '主图',
      descriptionImages: '详情图',
      attributes: '属性',
      skus: '规格',
      stock: '库存',
    });
    for (const label of Object.values(COLLECT_FIELD_LABELS)) expectCatalogKey(label);
  });
});
