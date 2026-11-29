import { describe, expect, it } from "vitest";
import { assessAliExpressQuality } from "../quality.js";

describe("AliExpress result quality", () => {
  it("marks observed missing advertised fields as a partial result", () => {
    const result = assessAliExpressQuality({
      mainImages: [],
      descriptionImages: [],
      attributes: {},
      skus: [],
    });
    expect(result.collectStatus).toBe("partial_success");
    expect(result.warnings).toEqual([
      "main_images_missing",
      "description_images_missing",
      "attributes_missing",
      "skus_missing",
    ]);
  });

  it("does not claim partial results when all advertised fields are present", () => {
    const result = assessAliExpressQuality({
      mainImages: ["https://ae01.alicdn.com/main.jpg"],
      descriptionImages: ["https://ae01.alicdn.com/detail.jpg"],
      attributes: { Material: "Cotton" },
      skus: [{ price: 10, properties: { Color: "Blue" } }],
    });
    expect(result).toEqual({ collectStatus: "success", warnings: [] });
  });
});
