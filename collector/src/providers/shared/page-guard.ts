import type { Page } from "playwright";

const VERIFICATION_TITLE_RE =
  /captcha|verify|verification|security\s+(?:check|verification)|access\s+denied|sign\s+in|log\s+in|\u9a8c\u8bc1\u7801|\u5b89\u5168\u9a8c\u8bc1|\u6ed1\u5757|\u4eba\u673a\u9a8c\u8bc1|\u8bbf\u95ee\u53d7\u9650|\u8bf7\u767b\u5f55|\u6b22\u8fce\u767b\u5f55|\u767b\u5f55\u9875|\u8d26\u53f7\u767b\u5f55|\u7acb\u5373\u767b\u5f55/i;
const LOGIN_TEXT_RE =
  /sign\s+in|log\s+in|\u6b22\u8fce\u767b\u5f55|\u8bf7\u767b\u5f55|\u8d26\u53f7\u767b\u5f55|\u7acb\u5373\u767b\u5f55|\u626b\u7801\u767b\u5f55|\u5bc6\u7801\u767b\u5f55/i;

/** Generic verification and challenge routes shared across providers. */
export function isCaptchaRedirectUrl(href: string): boolean {
  try {
    const u = new URL(href);
    const pathWithoutQuery = (u.hostname + u.pathname).toLowerCase();
    return (
      /captcha|challenge|verification|verify/i.test(pathWithoutQuery) ||
      /(?:[?&](?:captcha|challenge|verification|verify)(?:=|&|$))/i.test(
        u.search,
      ) ||
      /captcha|challenge|verification|verify/i.test(u.hostname)
    );
  } catch {
    return false;
  }
}

export function isVerificationPlaceholderTitle(title: string): boolean {
  const normalized = title.trim();
  return normalized.length < 3 || VERIFICATION_TITLE_RE.test(normalized);
}

export function isLoginRedirectUrl(href: string): boolean {
  try {
    const u = new URL(href);
    const host = u.hostname.toLowerCase();
    const path = u.pathname.toLowerCase();
    if (/(^|\.)(?:passport|login|signin|sign-in|auth)(?:\.|$)/i.test(host))
      return true;
    return /(^|\/)login(?:[\/._-]|$)|(^|\/)passport(?:[\/._-]|$)|(^|\/)signin(?:[\/._-]|$)/i.test(
      path,
    );
  } catch {
    return false;
  }
}

/** Provider-neutral login and challenge check for generic product pages. */
export async function assertGenericPageCollectible(page: Page): Promise<void> {
  const href = page.url();
  if (isLoginRedirectUrl(href) || isCaptchaRedirectUrl(href)) {
    throwBlocked("login_or_verification_redirect");
  }
  const snapshot = await page.evaluate(() => {
    const title = document.title?.trim() ?? "";
    const body = document.body?.innerText?.slice(0, 4000) ?? "";
    const hasPrice = !!document.querySelector(
      '[class*="price"], [class*="Price"], [data-price]',
    );
    const hasGallery = !!document.querySelector(
      '[class*="gallery"], [class*="main-image"], [data-gallery]',
    );
    return { title, body, hasPrice, hasGallery };
  });
  if (isVerificationPlaceholderTitle(snapshot.title)) {
    throwBlocked("verification_page_title");
  }
  const loginWall =
    LOGIN_TEXT_RE.test(snapshot.body) &&
    snapshot.body.length < 2500 &&
    !snapshot.hasPrice &&
    !snapshot.hasGallery;
  if (loginWall) throwBlocked("login_wall_detected");
}

export function throwBlocked(reason: string): never {
  throw new Error("PAGE_BLOCKED_OR_VERIFY_REQUIRED:" + reason);
}
