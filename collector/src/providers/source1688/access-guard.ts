import type { Page } from "playwright";
import { evaluateAuthPage } from "./auth-detect.js";
import {
  isCaptchaRedirectUrl,
  isVerificationPlaceholderTitle,
  throwBlocked,
} from "../shared/page-guard.js";

export function is1688CollectHost(host: string): boolean {
  const normalized = host.trim().toLowerCase();
  return normalized === "1688.com" || normalized.endsWith(".1688.com");
}

export function is1688ChallengeUrl(href: string): boolean {
  try {
    const url = new URL(href);
    const host = url.hostname.toLowerCase();
    const path = (url.pathname + url.search).toLowerCase();
    return (
      /punish|x5secdata|captcha|_____tmd_____|sec\.1688\.com.*(?:verify|captcha)/i.test(
        host + path,
      ) || /^(?:passport|login)\.1688\.com$/i.test(host)
    );
  } catch {
    return false;
  }
}

function is1688VerificationTitle(title: string): boolean {
  return /\u0031\u0036\u0038\u0038\u9996\u9875|\u9a8c\u8bc1\u6d4b\u8bd5/i.test(
    title.trim(),
  );
}

/** 1688-specific auth/challenge signals stay inside the 1688 Provider boundary. */
export async function assert1688PageCollectible(page: Page): Promise<void> {
  if (isCaptchaRedirectUrl(page.url()) || is1688ChallengeUrl(page.url())) {
    throwBlocked("verification_or_login_redirect");
  }
  const signals = await evaluateAuthPage(page);
  if (signals.verificationHit) throwBlocked("verification_required");
  if (signals.pageAnomaly) throwBlocked("1688_page_anomaly");
  if (signals.notLoggedInHit) {
    const hasPublicProductEvidence = await page
      .evaluate(() => {
        const title =
          document
            .querySelector('h1, [class*="title"], [class*="Title"]')
            ?.textContent?.trim() ?? "";
        const hasPrice = !!document.querySelector(
          '[class*="price"], [class*="Price"], [data-price]',
        );
        const hasImage = !!document.querySelector(
          '[class*="gallery"], [class*="offer-img"], img[src*="alicdn"]',
        );
        return title.length >= 4 && (hasPrice || hasImage);
      })
      .catch(() => false);
    if (!hasPublicProductEvidence)
      throw new Error("LOGIN_REQUIRED:1688_login_required");
  }
  if (
    isVerificationPlaceholderTitle(signals.pageTitle) ||
    is1688VerificationTitle(signals.pageTitle)
  ) {
    throwBlocked("verification_page_title");
  }
}
