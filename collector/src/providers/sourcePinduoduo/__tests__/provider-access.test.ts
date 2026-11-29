import { describe, expect, it, vi } from "vitest";
import type { Page } from "playwright";
import type { BrowserManager } from "../../../browser/manager.js";
import { pinduoduoCollectorProvider } from "../index.js";

describe("Pinduoduo provider HTTP access boundary", () => {
  it("classifies a forbidden product response before page parsing", async () => {
    const page = {
      goto: vi.fn().mockResolvedValue({ status: () => 403 }),
    };
    const browser = {
      withUnprofiledPage: vi.fn(async (run: (page: Page) => Promise<unknown>) =>
        run(page as unknown as Page),
      ),
    };

    await expect(
      pinduoduoCollectorProvider.collect(browser as unknown as BrowserManager, {
        url: "https://pifa.pinduoduo.com/goods/detail/?gid=123",
      }),
    ).rejects.toThrow("ACCESS_DENIED:pinduoduo_product_page_restricted");
  });
});
