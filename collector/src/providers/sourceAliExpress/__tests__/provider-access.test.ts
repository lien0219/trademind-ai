import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { BrowserManager } from '../../../browser/manager.js';
import type { Page } from 'playwright';

const parserMocks = vi.hoisted(() => ({
  extractBrowserPayload: vi.fn(),
  assembleAeProduct: vi.fn(),
}));

vi.mock('../parser.js', () => parserMocks);

import { aeCanHandlePublicURL, aliExpressCollectorProvider } from '../index.js';

describe('AliExpress provider access gate', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    parserMocks.extractBrowserPayload.mockResolvedValue({
      finalUrl: 'https://www.aliexpress.com/item/100500123.html',
      docTitle: 'Verification',
      meta: {},
      headingText: '',
      galleryUrls: [],
      detailUrls: [],
      paramPairs: [],
      scriptSnippets: [],
      __blocked__: 1,
    });
    parserMocks.assembleAeProduct.mockReturnValue({
      title: 'Verification',
      currency: 'USD',
      mainImages: [],
      descriptionImages: [],
      attributes: {},
      skus: [],
      rawShell: {},
      blocked: true,
      stateDigest: {},
    });
  });

  it('rejects a flagged challenge even when the document title is non-empty', async () => {
    const page = {
      goto: vi.fn().mockResolvedValue(undefined),
      waitForLoadState: vi.fn().mockResolvedValue(undefined),
      waitForSelector: vi.fn().mockResolvedValue(undefined),
      url: vi.fn(() => 'https://www.aliexpress.com/item/100500123.html'),
    };
    const browser = {
      withPage: vi.fn(async (run: (page: Page) => Promise<unknown>) => run(page as unknown as Page)),
    };

    await expect(aliExpressCollectorProvider.collect(browser as unknown as BrowserManager, {
      url: 'https://www.aliexpress.com/item/100500123.html',
    })).rejects.toThrow('PAGE_BLOCKED_OR_VERIFY_REQUIRED:verification_or_login_challenge');
  });
});

describe('AliExpress URL boundary', () => {
  it('accepts only exact AliExpress product hosts and item detail paths', () => {
    expect(aeCanHandlePublicURL('https://www.aliexpress.com/item/100500123.html')).toBe(true);
    expect(aeCanHandlePublicURL('https://aliexpress.com/item/100500123.html')).toBe(true);
    expect(aeCanHandlePublicURL('https://shop.aliexpress.com/item/100500123.html')).toBe(true);
    expect(aeCanHandlePublicURL('https://www.aliexpress.example/item/100500123.html')).toBe(false);
    expect(aeCanHandlePublicURL('https://aliexpress-attacker.example/item/100500123.html')).toBe(false);
    expect(aeCanHandlePublicURL('https://www.aliexpress.com/store/123.html')).toBe(false);
    expect(aeCanHandlePublicURL('https://www.aliexpress.com/store/item/100500123.html')).toBe(false);
    expect(aeCanHandlePublicURL('https://www.aliexpress.com/item/0.html')).toBe(false);
    expect(aeCanHandlePublicURL('https://user:pass@www.aliexpress.com/item/100500123.html')).toBe(false);
  });
});

describe('AliExpress provider failure and partial-result boundaries', () => {
  it('classifies a login redirect before extracting a product', async () => {
    const page = {
      goto: vi.fn().mockResolvedValue(undefined),
      waitForLoadState: vi.fn().mockResolvedValue(undefined),
      waitForSelector: vi.fn().mockResolvedValue(undefined),
      url: vi.fn(() => 'https://login.aliexpress.com/signin'),
    };
    const browser = {
      withPage: vi.fn(async (run: (page: Page) => Promise<unknown>) => run(page as unknown as Page)),
    };

    await expect(aliExpressCollectorProvider.collect(browser as unknown as BrowserManager, {
      url: 'https://www.aliexpress.com/item/100500123.html',
    })).rejects.toThrow('PAGE_BLOCKED_OR_VERIFY_REQUIRED:login_or_verification_redirect');
    expect(parserMocks.extractBrowserPayload).not.toHaveBeenCalled();
  });

  it('classifies an HTTP access refusal before extracting a product', async () => {
    const page = {
      goto: vi.fn().mockResolvedValue({ status: () => 403 }),
      waitForLoadState: vi.fn().mockResolvedValue(undefined),
      waitForSelector: vi.fn().mockResolvedValue(undefined),
      url: vi.fn(() => 'https://www.aliexpress.com/item/100500123.html'),
    };
    const browser = {
      withPage: vi.fn(async (run: (page: Page) => Promise<unknown>) => run(page as unknown as Page)),
    };

    await expect(aliExpressCollectorProvider.collect(browser as unknown as BrowserManager, {
      url: 'https://www.aliexpress.com/item/100500123.html',
    })).rejects.toThrow('ACCESS_DENIED:aliexpress_product_page_restricted');
    expect(parserMocks.extractBrowserPayload).not.toHaveBeenCalled();
  });

  it('returns an explicit partial status when a public product page omits advertised fields', async () => {
    parserMocks.extractBrowserPayload.mockResolvedValue({
      finalUrl: 'https://www.aliexpress.com/item/100500123.html',
      docTitle: 'Product detail',
      meta: {},
      headingText: '',
      galleryUrls: [],
      detailUrls: [],
      paramPairs: [],
      scriptSnippets: [],
    });
    parserMocks.assembleAeProduct.mockReturnValue({
      title: 'Cotton bedding set',
      currency: 'USD',
      mainImages: [],
      descriptionImages: [],
      attributes: {},
      skus: [],
      rawShell: {},
      blocked: false,
      stateDigest: {},
    });
    const page = {
      goto: vi.fn().mockResolvedValue(undefined),
      waitForLoadState: vi.fn().mockResolvedValue(undefined),
      waitForSelector: vi.fn().mockResolvedValue(undefined),
      url: vi.fn(() => 'https://www.aliexpress.com/item/100500123.html'),
    };
    const browser = {
      withPage: vi.fn(async (run: (page: Page) => Promise<unknown>) => run(page as unknown as Page)),
    };

    const product = await aliExpressCollectorProvider.collect(browser as unknown as BrowserManager, {
      url: 'https://www.aliexpress.com/item/100500123.html',
    });
    expect(product.raw).toMatchObject({
      collectStatus: 'partial_success',
      qualityWarnings: ['main_images_missing', 'description_images_missing', 'attributes_missing', 'skus_missing'],
    });
  });
});
