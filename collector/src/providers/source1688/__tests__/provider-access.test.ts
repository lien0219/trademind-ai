import { describe, expect, it, vi } from "vitest";
import type { Page } from "playwright";
import type { BrowserManager } from "../../../browser/manager.js";
import { alibaba1688Provider } from "../alibaba-1688.js";

describe("1688 provider HTTP access boundary", () => {
  it("classifies a forbidden offer response before extraction", async () => {
    const page = {
      goto: vi.fn().mockResolvedValue({ status: () => 403 }),
    };
    const browser = {
      withUnprofiledPage: vi.fn(async (run: (page: Page) => Promise<unknown>) =>
        run(page as unknown as Page),
      ),
    };

    await expect(
      alibaba1688Provider.collect(browser as unknown as BrowserManager, {
        url: "https://detail.1688.com/offer/123.html",
      }),
    ).rejects.toThrow("ACCESS_DENIED:1688_offer_page_restricted");
  });
});
