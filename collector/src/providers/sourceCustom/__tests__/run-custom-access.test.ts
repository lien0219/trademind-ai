import type { Page } from 'playwright';
import { describe, expect, it, vi } from 'vitest';
import type { BrowserManager } from '../../../browser/manager.js';
import { runCustomCollect } from '../run-custom.js';

function rateLimitedPage() {
  const page = { goto: vi.fn().mockResolvedValue({ status: () => 429 }), waitForLoadState: vi.fn() };
  const browser = { withPage: (run: (page: Page) => unknown) => run(page as unknown as Page) } as unknown as BrowserManager;
  return { browser, page };
}

const options = { domain: 'example.test', rule: { title: { selectors: ['h1'] } } };

describe('custom collection HTTP 429', () => {
  it('does not parse or navigate again after the source rate limits a task', async () => {
    const { browser, page } = rateLimitedPage();
    await expect(runCustomCollect(browser, 'https://example.test/item', options, 'task')).rejects.toMatchObject({ code: 'RATE_LIMITED' });
    expect(page.goto).toHaveBeenCalledTimes(1);
    expect(page.waitForLoadState).not.toHaveBeenCalled();
  });

  it('keeps the rule preview structured without returning an inferred product', async () => {
    const { browser, page } = rateLimitedPage();
    const result = await runCustomCollect(browser, 'https://example.test/item', options, 'rule_test');
    expect(result.product).toBeUndefined();
    expect(result.report).toMatchObject({ errorCode: 'RATE_LIMITED', httpStatus: 429 });
    expect(page.waitForLoadState).not.toHaveBeenCalled();
  });
});
