import type { NormalizedProduct } from "../../types/product.js";

export type AliExpressQuality = {
  collectStatus: "success" | "partial_success";
  warnings: string[];
};

/** Report only observable omissions; this is not a live-accuracy or completeness score. */
export function assessAliExpressQuality(
  product: Pick<
    NormalizedProduct,
    "mainImages" | "descriptionImages" | "attributes" | "skus"
  >,
): AliExpressQuality {
  const warnings: string[] = [];
  if (product.mainImages.length === 0) warnings.push("main_images_missing");
  if (product.descriptionImages.length === 0)
    warnings.push("description_images_missing");
  if (Object.keys(product.attributes).length === 0)
    warnings.push("attributes_missing");
  if (product.skus.length === 0) warnings.push("skus_missing");

  return {
    collectStatus: warnings.length > 0 ? "partial_success" : "success",
    warnings,
  };
}
