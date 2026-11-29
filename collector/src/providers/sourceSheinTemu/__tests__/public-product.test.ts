import { describe, expect, it } from "vitest";
import { assemblePublicRetailProduct } from "../public-product.js";
import type { RetailPagePayload } from "../public-product.js";
import { hasLoginWall } from "../index.js";

describe("public retail structured-data extraction", () => {
  it("extracts only declared Product fields and exact currency-coded public prices", () => {
    const result = assemblePublicRetailProduct({
      finalUrl: "https://www.shein.com/product-p-123.html",
      documentTitle: "Public product",
      heading: "Cotton bedding set",
      microdataTitle: "",
      microdataImages: [],
      bodyText: "Cotton bedding set",
      jsonLd: [
        JSON.stringify({
          "@context": "https://schema.org",
          "@type": "Product",
          name: "Cotton bedding set",
          image: ["https://img.shein.com/main.jpg"],
          additionalProperty: [
            { "@type": "PropertyValue", name: "Material", value: "Cotton" },
          ],
          offers: { "@type": "Offer", price: "19.99", priceCurrency: "USD" },
          hasVariant: [
            {
              "@type": "Product",
              name: "Cotton bedding set default",
              sku: "SKU-1",
              offers: { price: "19.99", priceCurrency: "USD" },
            },
          ],
        }),
      ],
      openGraphTitle: "",
      openGraphImage: "",
      microdataPrice: "",
      microdataCurrency: "",
      visiblePrice: "",
    });

    expect(result).toMatchObject({
      title: "Cotton bedding set",
      currency: "USD",
      price: 19.99,
      mainImages: ["https://img.shein.com/main.jpg"],
      attributes: { Material: "Cotton" },
      collectStatus: "success",
      structuredDataSource: "jsonld",
    });
    expect(result.skus).toHaveLength(1);
  });

  it("does not invent a default currency or price when public data omits currency", () => {
    const result = assemblePublicRetailProduct({
      finalUrl: "https://www.temu.com/goods.html?goods_id=123",
      documentTitle: "Public product",
      heading: "Storage basket",
      microdataTitle: "",
      microdataImages: [],
      bodyText: "Storage basket",
      jsonLd: [
        JSON.stringify({
          "@type": "Product",
          name: "Storage basket",
          offers: { price: "7.99" },
        }),
      ],
      openGraphTitle: "",
      openGraphImage: "",
      microdataPrice: "",
      microdataCurrency: "",
      visiblePrice: "$7.99",
    });

    expect(result.currency).toBe("");
    expect(result.price).toBeUndefined();
    expect(result.qualityWarnings).toContain("price_currency_unconfirmed");
  });
});

describe("SHEIN/Temu login-wall evidence", () => {
  const payload = (
    overrides: Partial<RetailPagePayload>,
  ): RetailPagePayload => ({
    finalUrl: "https://www.temu.com/goods.html?goods_id=123456",
    documentTitle: "Temu",
    heading: "",
    bodyText: "Please sign in to continue",
    jsonLd: [],
    openGraphTitle: "Temu",
    openGraphImage: "",
    microdataTitle: "",
    microdataImages: [],
    microdataPrice: "",
    microdataCurrency: "",
    visiblePrice: "",
    ...overrides,
  });

  it("does not let generic JSON-LD or Open Graph shell metadata mask a login page", () => {
    expect(
      hasLoginWall(
        payload({
          jsonLd: [
            JSON.stringify([
              { "@type": "Organization", name: "Temu" },
              {
                "@type": "Product",
                name: "Featured basket",
                image: ["https://cdn.example.com/recommendation.jpg"],
              },
            ]),
          ],
        }),
      ),
    ).toBe(true);
  });

  it("recognizes a Product schema with a real offer as product evidence", () => {
    const product = {
      "@type": "Product",
      name: "Basket",
      offers: { price: "8.00", priceCurrency: "USD" },
    };
    expect(
      hasLoginWall(
        payload({ heading: "Basket", jsonLd: [JSON.stringify(product)] }),
      ),
    ).toBe(false);
  });
});
