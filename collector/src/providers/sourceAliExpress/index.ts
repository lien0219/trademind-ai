import type { BrowserManager } from '../../browser/manager.js';
import type { CollectorProvider } from '../collector-provider.js';
import type { CollectInput } from '../collector-provider.js';
import type { NormalizedProduct } from '../../types/product.js';
import type { CollectFeature } from '../../types/provider-meta.js';
import { getDefaultNavigationTimeoutMs } from '../../config/env.js';
import { assembleAeProduct, extractBrowserPayload } from './parser.js';
import { isCaptchaRedirectUrl, isLoginRedirectUrl } from '../shared/page-guard.js';
import { throwIfUpstreamRateLimited } from '../shared/http-status.js';
import { assessAliExpressQuality } from './quality.js';

function isAllowedAliExpressHostname(hostname: string): boolean {
  const host = hostname.trim().toLowerCase().replace(/\.$/, '');
  return host === 'aliexpress.com' || host.endsWith('.aliexpress.com');
}

export function aeCanHandlePublicURL(urlStr: string): boolean {
  try {
    const u = new URL(urlStr);
    if (u.protocol !== 'http:' && u.protocol !== 'https:') return false;
    if (u.username || u.password) return false;
    if (!isAllowedAliExpressHostname(u.hostname)) return false;
    if (!/^\/item\/\d+\.html?$/i.test(u.pathname)) return false;
    const itemId = u.pathname.match(/^\/item\/(\d+)\.html?$/i)?.[1];
    if (!itemId || !/[1-9]/.test(itemId)) return false;
    return true;
  } catch {
    return false;
  }
}

export const aliExpressCollectorProvider: CollectorProvider = new (class AE implements CollectorProvider {
  readonly sourceId = 'aliexpress';
  readonly meta = {
    name: '速卖通采集器',
    description: '采集 AliExpress 商品详情页，提取标题、图片、属性、SKU 等信息',
    status: 'beta' as const,
    batchSupported: false,
    urlPatterns: [
      'https://aliexpress.com/item/*.html',
      'https://aliexpress.com/item/*.htm',
      'https://*.aliexpress.com/item/*.html',
      'https://*.aliexpress.com/item/*.htm',
    ],
    features: ['title', 'mainImages', 'descriptionImages', 'attributes', 'skus'] satisfies CollectFeature[],
    notes: '部分页面受风控影响，SKU/详情图抽取可能不完整；批量采集暂不开放。',
  };

  canHandle(url: string): boolean {
    return aeCanHandlePublicURL(url);
  }

  async collect(browser: BrowserManager, input: CollectInput): Promise<NormalizedProduct> {
    if (!this.canHandle(input.url)) {
      throw new Error('INVALID_URL:not_an_aliexpress_item_product_url');
    }

    return browser.withPage(async (page) => {
      const gotoTimeout = getDefaultNavigationTimeoutMs();
      let response;
      try {
        response = await page.goto(input.url, { waitUntil: 'domcontentloaded', timeout: gotoTimeout });
      } catch (e) {
        const err = e instanceof Error ? e.message : String(e);
        if (/timeout|timed out/i.test(err)) throw new Error(`TIMEOUT:navigation_${err}`);
        throw new Error(`NAVIGATION_FAILED:${err}`);
      }

      await page.waitForLoadState('networkidle', { timeout: Math.min(gotoTimeout, 12_000) }).catch(() => undefined);

      try {
        await page.waitForSelector('body', { timeout: 8000 }).catch(() => undefined);
      } catch {
        /** ignore */
      }

      const status = response?.status();
      if (status === 404 || status === 410) {
        throw new Error('PRODUCT_NOT_FOUND:aliexpress_product_page_unavailable');
      }
      throwIfUpstreamRateLimited(status, 'aliexpress');
      if (status === 401 || status === 403) {
        throw new Error('ACCESS_DENIED:aliexpress_product_page_restricted');
      }
      if (status && status >= 400) {
        throw new Error(`NAVIGATION_FAILED:upstream_http_${status}`);
      }

      if (isCaptchaRedirectUrl(page.url()) || isLoginRedirectUrl(page.url())) {
        throw new Error('PAGE_BLOCKED_OR_VERIFY_REQUIRED:login_or_verification_redirect');
      }
      if (!aeCanHandlePublicURL(page.url())) {
        throw new Error('INVALID_URL:redirected_off_supported_item_detail');
      }

      const payload = await extractBrowserPayload(page);
      const assembled = assembleAeProduct(input.url, payload);
      const title = assembled.title.trim();

      /** 优先级：人机验证且无标题先于「结构化失败」分类 */
      if (assembled.blocked) {
        throw new Error('PAGE_BLOCKED_OR_VERIFY_REQUIRED:verification_or_login_challenge');
      }
      if (!title.length) {
        throw new Error('COLLECT_FAILED:missing_product_title');
      }

      const quality = assessAliExpressQuality(assembled);
      const raw: Record<string, unknown> = {
        ...assembled.rawShell,
        collectStatus: quality.collectStatus,
        qualityWarnings: quality.warnings,
        stateDigest: assembled.stateDigest,
      };

      const product: NormalizedProduct = {
        source: this.sourceId,
        sourceUrl: input.url,
        title,
        currency: assembled.currency,
        mainImages: assembled.mainImages,
        descriptionImages: assembled.descriptionImages,
        attributes: assembled.attributes,
        skus: assembled.skus,
        raw,
      };

      return product;
    });
  }
})();
