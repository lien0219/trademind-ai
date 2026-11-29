import { describe, expect, it } from "vitest";
import { is1688CollectSupportedUrl } from "../collectProviderUrl";

describe("1688 product URL boundary", () => {
  it("accepts only numeric detail offer URLs", () => {
    expect(
      is1688CollectSupportedUrl(
        "https://detail.1688.com/offer/1048021652334.html",
      ),
    ).toBe(true);
    expect(
      is1688CollectSupportedUrl("https://detail.1688.com/offer/0.html"),
    ).toBe(false);
    expect(
      is1688CollectSupportedUrl("https://detail.1688.com/offer/not-an-id.html"),
    ).toBe(false);
    expect(
      is1688CollectSupportedUrl("https://detail.1688.com/page/index.html"),
    ).toBe(false);
    expect(
      is1688CollectSupportedUrl(
        "https://detail.1688.com.evil.example/offer/123.html",
      ),
    ).toBe(false);
    expect(
      is1688CollectSupportedUrl("javascript://detail.1688.com/offer/123.html"),
    ).toBe(false);
  });
});
