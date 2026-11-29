import { request } from "@umijs/max";
import { describe, expect, it, vi } from "vitest";
import { createCollectBatch } from "./collectBatches";

const requestMock = vi.mocked(request);

describe("collection batch profile options", () => {
  it("sends anonymous-by-default and explicit-profile choices to the backend", async () => {
    requestMock.mockResolvedValue({
      code: 0,
      message: "ok",
      data: { batch: { id: "batch-1" }, taskCount: 1 },
    } as never);

    await createCollectBatch({
      source: "1688",
      urls: ["https://detail.1688.com/offer/123.html"],
      useBrowserProfile: false,
    });
    await createCollectBatch({
      source: "pinduoduo",
      urls: ["https://pifa.pinduoduo.com/goods/detail/?gid=123"],
      useBrowserProfile: true,
    });

    expect(requestMock).toHaveBeenNthCalledWith(1, "/api/v1/collect/batches", {
      method: "POST",
      data: {
        source: "1688",
        urls: ["https://detail.1688.com/offer/123.html"],
        useBrowserProfile: false,
      },
    });
    expect(requestMock).toHaveBeenNthCalledWith(2, "/api/v1/collect/batches", {
      method: "POST",
      data: {
        source: "pinduoduo",
        urls: ["https://pifa.pinduoduo.com/goods/detail/?gid=123"],
        useBrowserProfile: true,
      },
    });
  });
});
