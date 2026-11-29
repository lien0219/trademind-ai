import { describe, expect, it } from "vitest";
import type { BrowserManager } from "../../browser/manager.js";
import { runCollectTask } from "../collect-task.js";

describe("planned provider collection gate", () => {
  it("does not resolve or open a SHEIN/Temu target before the provider is accepted", async () => {
    const result = await runCollectTask(
      {
        source: "shein_temu",
        url: "https://www.temu.com/goods.html?goods_id=123456",
      },
      {} as BrowserManager,
    );

    expect(result).toMatchObject({
      status: "failed",
      error: { code: "PROVIDER_NOT_AVAILABLE" },
    });
  });
});
