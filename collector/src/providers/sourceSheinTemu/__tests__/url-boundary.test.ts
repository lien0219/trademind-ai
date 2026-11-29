import { describe, expect, it } from "vitest";
import { isSupportedSheinTemuURL } from "../index.js";

describe("SHEIN/Temu public product URL boundary", () => {
  it("accepts only the supported public product-detail URL shapes", () => {
    expect(
      isSupportedSheinTemuURL("https://www.shein.com/cotton-set-p-123456.html"),
    ).toBe(true);
    expect(
      isSupportedSheinTemuURL(
        "https://www.shein.com/cotton-set-p-123456-cat-100.html",
      ),
    ).toBe(true);
    expect(
      isSupportedSheinTemuURL("https://www.shein.com/cotton-set-p-0.html"),
    ).toBe(false);
    expect(
      isSupportedSheinTemuURL(
        "https://www.temu.com/goods.html?goods_id=123456",
      ),
    ).toBe(true);
    expect(isSupportedSheinTemuURL("https://www.shein.com/")).toBe(false);
    expect(
      isSupportedSheinTemuURL("https://www.shein.com/search?keyword=set"),
    ).toBe(false);
    expect(isSupportedSheinTemuURL("https://www.temu.com/goods.html")).toBe(
      false,
    );
    expect(
      isSupportedSheinTemuURL("https://www.temu.com/goods.html?goods_id=0"),
    ).toBe(false);
    expect(
      isSupportedSheinTemuURL(
        "https://temu-attacker.example/goods.html?goods_id=123456",
      ),
    ).toBe(false);
    expect(
      isSupportedSheinTemuURL(
        "javascript://www.temu.com/goods.html?goods_id=123456",
      ),
    ).toBe(false);
  });
});
