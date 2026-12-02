import { tr } from '@/i18n';
export type CustomCollectPlatformBlocked = {
  kind: 'blocked';
  source: string;
  platformLabel: string;
  message: string;
  actionLabel: string;
};

export type CustomCollectPlatformPlanned = {
  kind: 'planned';
  platformLabel: string;
  message: string;
  actionLabel: string;
};

export type CustomCollectPlatformHint = CustomCollectPlatformBlocked | CustomCollectPlatformPlanned;

function hostnameFromUrl(urlStr: string): string {
  try {
    return new URL(urlStr.trim()).hostname.toLowerCase();
  } catch {
    return '';
  }
}

function hostMatches1688(host: string): boolean {
  return host === '1688.com' || host.endsWith('.1688.com');
}

function hostMatchesAliExpress(host: string): boolean {
  return host.includes('aliexpress');
}

function hostMatchesTaobaoTmall(host: string): boolean {
  if (
    host === 'item.taobao.com' ||
    host === 'detail.tmall.com' ||
    host === 'detail.tmall.hk' ||
    host === 'world.taobao.com' ||
    host === 'chaoshi.tmall.com' ||
    host === 'ju.taobao.com'
  ) {
    return true;
  }
  if (host === 'taobao.com' || host.endsWith('.taobao.com')) return true;
  if (host === 'tmall.com' || host.endsWith('.tmall.com')) return true;
  return false;
}

function hostMatchesPdd(host: string): boolean {
  if (
    host === 'pinduoduo.com' ||
    host === 'yangkeduo.com' ||
    host === 'mobile.yangkeduo.com' ||
    host === 'pifa.pinduoduo.com'
  ) {
    return true;
  }
  return (
    host.endsWith('.pinduoduo.com') ||
    host.endsWith('.yangkeduo.com') ||
    host.endsWith('.pifa.pinduoduo.com')
  );
}

function hostMatchesSheinTemu(host: string): boolean {
  if (host === 'shein.com' || host.endsWith('.shein.com')) return true;
  return host === 'temu.com' || host.endsWith('.temu.com');
}

/** Detect whether a URL belongs to a known dedicated platform (for custom collect UX). */
export function detectCustomCollectPlatform(urlStr: string): CustomCollectPlatformHint | null {
  const host = hostnameFromUrl(urlStr);
  if (!host) return null;

  if (hostMatches1688(host)) {
    return {
      kind: 'blocked',
      source: '1688',
      platformLabel: '1688',
      get message() {
        return tr('该链接属于 1688 平台，请使用「1688 采集器」。1688 采集器已针对商品标题、主图、详情图、商品参数、商品规格做专门适配，识别更稳定。');
      },
      get actionLabel() { return tr('去使用 1688 采集器'); },
    };
  }

  if (hostMatchesAliExpress(host)) {
    return {
      kind: 'blocked',
      source: 'aliexpress',
      platformLabel: 'AliExpress',
      get message() { return tr('该链接属于 AliExpress 平台，请使用「速卖通采集器」。专用采集器字段识别更稳定。'); },
      get actionLabel() { return tr('去使用速卖通采集器'); },
    };
  }

  if (hostMatchesTaobaoTmall(host)) {
    return {
      kind: 'blocked',
      source: 'taobao_tmall',
      get platformLabel() { return tr('淘宝 / 天猫'); },
      get message() {
        return tr('该链接属于淘宝/天猫平台，请使用「淘宝/天猫采集器」。专用采集器字段识别更稳定，请勿使用自定义链接采集器。');
      },
      get actionLabel() { return tr('去使用淘宝/天猫采集器'); },
    };
  }

  if (hostMatchesPdd(host)) {
    return {
      kind: 'blocked',
      source: 'pinduoduo',
      get platformLabel() { return tr('拼多多'); },
      get message() { return tr('该链接属于拼多多平台，请使用「拼多多采集器」。专用采集器字段识别更稳定。'); },
      get actionLabel() { return tr('去使用拼多多采集器'); },
    };
  }

  if (hostMatchesSheinTemu(host)) {
    return {
      kind: 'planned',
      platformLabel: 'SHEIN / Temu',
      get message() { return tr('该链接属于暂未开放专用采集器的平台。请先创建采集规则并测试采集效果，再开始采集。'); },
      get actionLabel() { return tr('我知道了'); },
    };
  }

  return null;
}


export const CUSTOM_BATCH_DISABLED_TOOLTIP =
  '自定义采集规则按网站单独配置，暂不支持批量。';
