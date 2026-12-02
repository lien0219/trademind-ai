import {
  chromium,
  type Browser,
  type BrowserContextOptions,
  type Page,
} from "playwright";
import { checkCollectAttempt, runCollectPage } from "./collect-attempt.js";
import { CustomProfileSessionManager } from "./profile-sessions.js";
import { BrowserSessionManager } from "./session-manager.js";
import { PAGE_EVALUATE_POLYFILL } from "./evaluate-in-page.js";
import {
  getBrowserHeadless,
  getDefaultNavigationTimeoutMs,
} from "../config/env.js";
import { installPublicNetworkGuard } from "../security/public-url.js";

/**
 * 统一管理 Chromium 实例，避免各 Provider 自行 newBrowser 导致泄漏。
 * 1688 采集使用 BrowserSessionManager 持久化 Profile（collector 包根目录下的 data/browser-profiles/1688）。
 */
export class BrowserManager {
  private browser: Browser | null = null;
  private launching: Promise<Browser> | null = null;
  readonly sessions = new BrowserSessionManager();
  readonly customProfiles = new CustomProfileSessionManager();

  /** @deprecated 使用 sessions */
  get profile1688() {
    return this.sessions;
  }

  async ensureBrowser(): Promise<Browser> {
    if (this.browser?.isConnected()) return this.browser;
    this.launching ??= chromium.launch({
      headless: getBrowserHeadless(),
      args: ["--disable-blink-features=AutomationControlled"],
    }).then((browser) => {
      this.browser = browser;
      return browser;
    }).finally(() => {
      this.launching = null;
    });
    return this.launching;
  }

  async with1688Page<T>(fn: (page: Page) => Promise<T>): Promise<T> {
    checkCollectAttempt();
    return this.sessions.withProviderPage("1688", (page) => runCollectPage(page, fn));
  }

  async withPinduoduoPage<T>(fn: (page: Page) => Promise<T>): Promise<T> {
    checkCollectAttempt();
    return this.sessions.withProviderPage("pinduoduo", (page) => runCollectPage(page, fn));
  }

  async withTaobaoTmallPage<T>(fn: (page: Page) => Promise<T>): Promise<T> {
    checkCollectAttempt();
    return this.sessions.withProviderPage("taobao_tmall", (page) => runCollectPage(page, fn));
  }

  async withCustomProfilePage<T>(
    profileKey: string,
    fn: (page: Page) => Promise<T>,
  ): Promise<T> {
    checkCollectAttempt();
    return this.customProfiles.withProfilePage(profileKey, (page) => runCollectPage(page, fn));
  }

  async withUnprofiledPage<T>(
    fn: (page: Page) => Promise<T>,
    options: BrowserContextOptions & { timeoutMs?: number } = {},
  ): Promise<T> {
    checkCollectAttempt();
    const browser = await this.ensureBrowser();
    checkCollectAttempt();
    const { timeoutMs, ...contextOptions } = options;
    const context = await browser.newContext({
      ...contextOptions,
      userAgent:
        contextOptions.userAgent ??
        process.env.COLLECTOR_USER_AGENT ??
        "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36",
      locale: contextOptions.locale ?? "zh-CN",
      serviceWorkers: "block",
    });
    let page: Page | undefined;
    try {
      await context.addInitScript(PAGE_EVALUATE_POLYFILL);
      await installPublicNetworkGuard(context);
      page = await context.newPage();
      const timeout = timeoutMs ?? getDefaultNavigationTimeoutMs();
      page.setDefaultNavigationTimeout(timeout);
      page.setDefaultTimeout(timeout);
      return await runCollectPage(page, fn);
    } finally {
      await page?.close().catch(() => undefined);
      await context.close().catch(() => undefined);
    }
  }

  async withPage<T>(fn: (page: Page) => Promise<T>): Promise<T> {
    return this.withUnprofiledPage(fn);
  }

  async close(): Promise<void> {
    await this.customProfiles.close();
    await this.sessions.close();
    await this.launching?.catch(() => undefined);
    const browser = this.browser;
    this.browser = null;
    await browser?.close();
  }
}
