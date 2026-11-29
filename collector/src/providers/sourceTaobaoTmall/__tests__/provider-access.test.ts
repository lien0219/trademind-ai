import { describe, expect, it, vi } from "vitest";
import type { Page } from "playwright";
import type { BrowserManager } from "../../../browser/manager.js";
import { taobaoTmallCollectorProvider } from "../index.js";

describe("Taobao/Tmall provider HTTP access boundary", () => {
  it("classifies a forbidden product response before access parsing", async () => {
    const page = {
      goto: vi.fn().mockResolvedValue({ status: () => 403 }),
    };
    const browser = {
      withUnprofiledPage: vi.fn(async (run: (page: Page) => Promise<unknown>) =>
        run(page as unknown as Page),
      ),
    };

    await expect(
      taobaoTmallCollectorProvider.collect(
        browser as unknown as BrowserManager,
        {
          url: "https://item.taobao.com/item.htm?id=123",
        },
      ),
    ).rejects.toThrow("ACCESS_DENIED:taobao_tmall_product_page_restricted");
  });
});
