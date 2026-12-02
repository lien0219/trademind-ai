import type { BrowserManager } from "../../browser/manager.js";
import { getDefaultNavigationTimeoutMs } from "../../config/env.js";
import { throwIfUpstreamRateLimited } from '../shared/http-status.js';
import {
  isCaptchaRedirectUrl,
  isLoginRedirectUrl,
  isVerificationPlaceholderTitle,
} from "../shared/page-guard.js";
import type { CollectInput, CollectorProvider } from "../collector-provider.js";
import type { CollectFeature } from "../../types/provider-meta.js";
import type { NormalizedProduct } from "../../types/product.js";
import {
  assemblePublicRetailProduct,
  hasPublicProductSchemaEvidence,
  type RetailPagePayload,
  type RetailPlatform,
} from "./public-product.js";

type SupportedRetailURL = { platform: RetailPlatform; url: URL };

function normalizeHost(hostname: string): string {
  return hostname.trim().toLowerCase().replace(/\.$/, "");
}

function platformForHost(hostname: string): RetailPlatform | undefined {
  const host = normalizeHost(hostname);
  if (host === "shein.com" || host.endsWith(".shein.com")) return "shein";
  if (host === "temu.com" || host.endsWith(".temu.com")) return "temu";
  return undefined;
}

function isPositiveIdentifier(value: string | null): boolean {
  return Boolean(value && /^\d{3,128}$/.test(value) && /[1-9]/.test(value));
}

function classifySupportedURL(raw: string): SupportedRetailURL | undefined {
  try {
    const url = new URL(raw.trim());
    if (
      (url.protocol !== "https:" && url.protocol !== "http:") ||
      url.username ||
      url.password
    )
      return undefined;
    if (url.port && url.port !== "80" && url.port !== "443") return undefined;
    const platform = platformForHost(url.hostname);
    if (!platform) return undefined;

    if (
      platform === "shein" &&
      /-p-(\d+)(?:-[^/]*)?\.html?$/i.test(url.pathname) &&
      isPositiveIdentifier(url.pathname.match(/-p-(\d+)/i)?.[1] ?? null)
    ) {
      return { platform, url };
    }
    if (
      platform === "temu" &&
      /^\/goods\.html$/i.test(url.pathname) &&
      isPositiveIdentifier(url.searchParams.get("goods_id"))
    ) {
      return { platform, url };
    }
    return undefined;
  } catch {
    return undefined;
  }
}

async function extractPublicPage(
  page: import("playwright").Page,
): Promise<RetailPagePayload> {
  return page.evaluate(() => {
    const meta = (selector: string) =>
      document.querySelector<HTMLMetaElement>(selector)?.content?.trim() ?? "";
    const text = (selector: string) =>
      document
        .querySelector(selector)
        ?.textContent?.replace(/\s+/g, " ")
        .trim() ?? "";
    const jsonLd = Array.from(
      document.querySelectorAll<HTMLScriptElement>(
        'script[type="application/ld+json"]',
      ),
    )
      .slice(0, 10)
      .map((element) => element.textContent?.slice(0, 200_000) ?? "")
      .filter(Boolean);
    return {
      finalUrl: location.href,
      documentTitle: document.title?.trim() ?? "",
      heading: text("h1"),
      bodyText: document.body?.innerText?.slice(0, 5000) ?? "",
      jsonLd,
      openGraphTitle: meta('meta[property="og:title"]'),
      openGraphImage:
        meta('meta[property="og:image"]') || meta('meta[name="twitter:image"]'),
      microdataTitle:
        text('[itemprop="name"]') || meta('meta[itemprop="name"]'),
      microdataImages: Array.from(
        document.querySelectorAll<HTMLImageElement>('[itemprop="image"]'),
      )
        .map(
          (image) =>
            image.currentSrc ||
            image.src ||
            image.getAttribute("content") ||
            "",
        )
        .filter(Boolean)
        .slice(0, 10),
      microdataPrice:
        text('[itemprop="price"]') ||
        meta('meta[itemprop="price"]') ||
        meta('meta[property="product:price:amount"]'),
      microdataCurrency:
        meta('meta[itemprop="priceCurrency"]') ||
        meta('meta[property="product:price:currency"]'),
      visiblePrice: text('[itemprop="price"]'),
    };
  });
}

function hasChallengeSignal(payload: RetailPagePayload): boolean {
  return /captcha|verify you(?:'|’)re human|security check|unusual traffic|access denied|robot check|验证码|安全验证|人机验证|访问受限|访问过于频繁/i.test(
    payload.bodyText,
  );
}

function titlesMatchPayload(payload: RetailPagePayload): boolean {
  const normalize = (value: string) =>
    value
      .trim()
      .toLocaleLowerCase()
      .replace(/[^\p{L}\p{N}]+/gu, "");
  const microdataTitle = normalize(payload.microdataTitle);
  if (!microdataTitle) return false;
  return [payload.heading, payload.openGraphTitle].some((value) => {
    const title = normalize(value);
    return (
      title &&
      (title === microdataTitle ||
        (Math.min(title.length, microdataTitle.length) >= 14 &&
          (title.includes(microdataTitle) || microdataTitle.includes(title))))
    );
  });
}

export function hasLoginWall(payload: RetailPagePayload): boolean {
  const hasProductEvidence =
    hasPublicProductSchemaEvidence(payload) ||
    Boolean(
      titlesMatchPayload(payload) &&
      (payload.microdataImages.length ||
        (payload.microdataPrice && payload.microdataCurrency)),
    );
  return (
    !hasProductEvidence &&
    payload.bodyText.length < 3000 &&
    /please sign in|sign in to continue|log in to continue|登录后继续|请先登录|请登录后/i.test(
      payload.bodyText,
    )
  );
}

export function isSupportedSheinTemuURL(raw: string): boolean {
  return classifySupportedURL(raw) !== undefined;
}

export const sourceSheinTemuProvider: CollectorProvider = {
  sourceId: "shein_temu",
  meta: {
    name: "SHEIN/Temu采集器",
    description: "公开结构化数据解析候选，待分别完成平台预生产验收。",
    status: "planned",
    batchSupported: false,
    urlPatterns: [],
    features: [] satisfies CollectFeature[],
    notes: "当前不接受采集任务，需逐平台完成隔离预生产验收后再启用。",
  },

  canHandle(raw: string): boolean {
    return isSupportedSheinTemuURL(raw);
  },

  async collect(
    browser: BrowserManager,
    input: CollectInput,
  ): Promise<NormalizedProduct> {
    const supported = classifySupportedURL(input.url);
    if (!supported)
      throw new Error("INVALID_URL:unsupported_shein_temu_product_url");

    return browser.withPage(async (page) => {
      const timeout = getDefaultNavigationTimeoutMs();
      let response;
      try {
        response = await page.goto(supported.url.href, {
          waitUntil: "domcontentloaded",
          timeout,
        });
      } catch (error) {
        const message = error instanceof Error ? error.message : String(error);
        if (/timeout|timed out/i.test(message))
          throw new Error(`TIMEOUT:navigation_${message}`);
        throw new Error(`NAVIGATION_FAILED:${message}`);
      }
      const status = response?.status();
      if (status === 404 || status === 410)
        throw new Error("PRODUCT_NOT_FOUND:public_product_page_unavailable");
      throwIfUpstreamRateLimited(status, "shein_temu");
      if (status === 401 || status === 403)
        throw new Error("ACCESS_DENIED:public_product_page_restricted");
      if (status && status >= 400)
        throw new Error(`NAVIGATION_FAILED:upstream_http_${status}`);

      await page
        .waitForLoadState("networkidle", { timeout: Math.min(timeout, 12_000) })
        .catch(() => undefined);
      const finalURL = page.url();
      if (isCaptchaRedirectUrl(finalURL) || isLoginRedirectUrl(finalURL)) {
        throw new Error(
          "PAGE_BLOCKED_OR_VERIFY_REQUIRED:login_or_verification_redirect",
        );
      }
      const final = classifySupportedURL(finalURL);
      if (!final || final.platform !== supported.platform) {
        throw new Error("INVALID_URL:redirected_off_supported_product_detail");
      }

      const payload = await extractPublicPage(page);
      if (hasChallengeSignal(payload)) {
        throw new Error(
          "PAGE_BLOCKED_OR_VERIFY_REQUIRED:public_page_challenge_detected",
        );
      }
      if (hasLoginWall(payload))
        throw new Error("LOGIN_REQUIRED:public_page_login_wall");
      if (
        payload.documentTitle &&
        isVerificationPlaceholderTitle(payload.documentTitle)
      ) {
        throw new Error(
          "PAGE_BLOCKED_OR_VERIFY_REQUIRED:verification_page_title",
        );
      }

      const assembled = assemblePublicRetailProduct(payload);
      if (!assembled.title || isVerificationPlaceholderTitle(assembled.title)) {
        throw new Error(
          "PARSE_FAILED_TITLE_MISSING:public_product_title_unavailable",
        );
      }

      return {
        source: this.sourceId,
        sourceUrl: input.url.trim(),
        title: assembled.title,
        currency: assembled.currency,
        mainDescription: assembled.mainDescription,
        mainImages: assembled.mainImages,
        descriptionImages: [],
        attributes: assembled.attributes,
        skus: assembled.skus,
        raw: {
          platform: supported.platform,
          productPrice: assembled.price,
          priceText: assembled.priceText,
          collectStatus: assembled.collectStatus,
          missingFields: assembled.missingFields,
          qualityWarnings: assembled.qualityWarnings,
          structuredDataSource: assembled.structuredDataSource,
          finalUrl: finalURL,
        },
      };
    });
  },
};
