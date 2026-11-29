import type { ProductSku } from "../../types/product.js";

export type RetailPlatform = "shein" | "temu";

export type RetailPagePayload = {
  finalUrl: string;
  documentTitle: string;
  heading: string;
  bodyText: string;
  jsonLd: string[];
  openGraphTitle: string;
  openGraphImage: string;
  microdataTitle: string;
  microdataImages: string[];
  microdataPrice: string;
  microdataCurrency: string;
  visiblePrice: string;
};

export type RetailProductResult = {
  title: string;
  currency: string;
  price?: number;
  priceText: string;
  mainImages: string[];
  attributes: Record<string, string>;
  skus: ProductSku[];
  mainDescription?: string;
  collectStatus: "success" | "partial_success";
  missingFields: string[];
  qualityWarnings: string[];
  structuredDataSource: "jsonld" | "microdata" | "dom" | "open_graph";
};

type RecordValue = Record<string, unknown>;

type OfferValue = {
  price?: unknown;
  lowPrice?: unknown;
  priceCurrency?: unknown;
  availability?: unknown;
};

function asRecord(value: unknown): RecordValue | undefined {
  if (!value || typeof value !== "object" || Array.isArray(value))
    return undefined;
  return value as RecordValue;
}

function asText(value: unknown): string {
  if (typeof value === "string") return value.replace(/\s+/g, " ").trim();
  if (typeof value === "number" && Number.isFinite(value)) return String(value);
  return "";
}

function asStringList(value: unknown): string[] {
  if (typeof value === "string") return [value];
  if (!Array.isArray(value)) return [];
  return value.flatMap((entry) => {
    if (typeof entry === "string") return [entry];
    const record = asRecord(entry);
    return record
      ? [asText(record.url ?? record.contentUrl)].filter(Boolean)
      : [];
  });
}

function hasProductType(value: unknown): boolean {
  const types = Array.isArray(value) ? value : [value];
  return types.some((item) => /(?:^|\/)product$/i.test(asText(item)));
}

function collectProductNodes(
  value: unknown,
  out: RecordValue[],
  depth = 0,
): void {
  if (depth > 12 || out.length >= 30 || !value) return;
  if (Array.isArray(value)) {
    for (const item of value) collectProductNodes(item, out, depth + 1);
    return;
  }
  const record = asRecord(value);
  if (!record) return;
  if (hasProductType(record["@type"])) out.push(record);
  for (const [key, child] of Object.entries(record)) {
    if (key === "@context") continue;
    collectProductNodes(child, out, depth + 1);
  }
}

function parseProductRoots(jsonLd: string[]): RecordValue[] {
  const products: RecordValue[] = [];
  for (const source of jsonLd.slice(0, 10)) {
    const text = source.trim();
    if (!text || text.length > 200_000) continue;
    try {
      collectProductNodes(JSON.parse(text) as unknown, products);
    } catch {
      // Malformed public structured-data blocks are ignored; no page code is executed.
    }
    if (products.length >= 30) break;
  }
  return products;
}

function comparablePublicTitle(value: string): string {
  return value
    .trim()
    .toLocaleLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, "");
}

function titlesMatch(left: string, right: string): boolean {
  const a = comparablePublicTitle(left);
  const b = comparablePublicTitle(right);
  if (!a || !b) return false;
  return (
    a === b ||
    (Math.min(a.length, b.length) >= 14 && (a.includes(b) || b.includes(a)))
  );
}

export function hasPublicProductSchemaEvidence(
  payload: RetailPagePayload,
): boolean {
  const pageTitles = [payload.heading, payload.openGraphTitle].filter(Boolean);
  return parseProductRoots(payload.jsonLd).some((product) => {
    const name = asText(product.name);
    const offer = asRecord(product.offers);
    const hasCurrencyCodedPrice = Boolean(
      positivePrice(offer?.price ?? offer?.lowPrice) &&
      isoCurrency(offer?.priceCurrency),
    );
    const hasImage = asStringList(product.image).some((value) =>
      Boolean(imageUrl(value)),
    );
    return (
      pageTitles.some((title) => titlesMatch(name, title)) &&
      (hasImage || hasCurrencyCodedPrice)
    );
  });
}

function firstOffer(product: RecordValue | undefined): OfferValue | undefined {
  const offers = product?.offers;
  const candidate = Array.isArray(offers)
    ? offers.map(asRecord).find(Boolean)
    : asRecord(offers);
  return candidate as OfferValue | undefined;
}

function positivePrice(value: unknown): number | undefined {
  const text = asText(value);
  if (!text || !/^\d+(?:\.\d{1,4})?$/.test(text)) return undefined;
  const price = Number(text);
  return Number.isFinite(price) && price > 0 ? price : undefined;
}

function isoCurrency(value: unknown): string {
  const currency = asText(value).toUpperCase();
  return /^[A-Z]{3}$/.test(currency) ? currency : "";
}

function imageUrl(value: string): string | undefined {
  try {
    const parsed = new URL(value.trim());
    if (parsed.protocol !== "https:" && parsed.protocol !== "http:")
      return undefined;
    if (parsed.username || parsed.password) return undefined;
    return parsed.href;
  } catch {
    return undefined;
  }
}

function productImages(
  product: RecordValue | undefined,
  microdataImages: string[],
  openGraphImage: string,
): string[] {
  const values = [
    ...asStringList(product?.image),
    ...microdataImages,
    openGraphImage,
  ].filter(Boolean);
  const seen = new Set<string>();
  const images: string[] = [];
  for (const value of values) {
    const normalized = imageUrl(value);
    if (!normalized) continue;
    const key = normalized.split("?")[0].toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    images.push(normalized);
    if (images.length >= 10) break;
  }
  return images;
}

function productAttributes(
  product: RecordValue | undefined,
): Record<string, string> {
  const output: Record<string, string> = {};
  const additional = product?.additionalProperty;
  const properties = Array.isArray(additional)
    ? additional
    : additional
      ? [additional]
      : [];
  for (const item of properties) {
    const property = asRecord(item);
    if (!property) continue;
    const name = asText(property.name);
    const value = asText(property.value ?? property.valueReference);
    if (name && value && !output[name]) output[name] = value;
  }
  return output;
}

function cleanDescription(value: unknown): string | undefined {
  const text = asText(value)
    .replace(/<[^>]*>/g, " ")
    .replace(/\s+/g, " ")
    .trim();
  return text ? text.slice(0, 4000) : undefined;
}

function variantsFor(
  product: RecordValue | undefined,
  currency: string,
): ProductSku[] {
  const rawVariants = product?.hasVariant;
  const variants = Array.isArray(rawVariants)
    ? rawVariants
    : rawVariants
      ? [rawVariants]
      : [];
  const output: ProductSku[] = [];
  for (const value of variants.slice(0, 100)) {
    const variant = asRecord(value);
    if (!variant) continue;
    const offer = firstOffer(variant);
    const variantCurrency = isoCurrency(offer?.priceCurrency);
    const price = positivePrice(offer?.price ?? offer?.lowPrice);
    const name = asText(variant.name);
    const sku: ProductSku = {
      id: asText(variant.sku) || undefined,
      properties: name ? { Variant: name } : undefined,
      skuCode: asText(variant.sku) || undefined,
      raw: { schemaType: "Product" },
    };
    if (price && variantCurrency && variantCurrency === currency)
      sku.price = price;
    output.push(sku);
  }
  return output;
}

export function assemblePublicRetailProduct(
  payload: RetailPagePayload,
): RetailProductResult {
  const products = parseProductRoots(payload.jsonLd);
  const product = products[0];
  const offer = firstOffer(product);
  const offerCurrency = isoCurrency(offer?.priceCurrency);
  const microdataCurrency = isoCurrency(payload.microdataCurrency);
  const offerPrice = positivePrice(offer?.price ?? offer?.lowPrice);
  const microdataPrice = positivePrice(payload.microdataPrice);
  const variantNodes = Array.isArray(product?.hasVariant)
    ? product.hasVariant
        .map(asRecord)
        .filter((value): value is RecordValue => Boolean(value))
    : product?.hasVariant
      ? [asRecord(product.hasVariant)].filter((value): value is RecordValue =>
          Boolean(value),
        )
      : [];
  const variantOfferCurrency = isoCurrency(
    firstOffer(variantNodes[0])?.priceCurrency,
  );
  const pagePrice =
    offerPrice && offerCurrency
      ? offerPrice
      : microdataPrice && microdataCurrency
        ? microdataPrice
        : undefined;
  const currency =
    (offerPrice ? offerCurrency : "") ||
    (microdataPrice ? microdataCurrency : "") ||
    offerCurrency ||
    microdataCurrency ||
    variantOfferCurrency;
  const title =
    asText(product?.name) ||
    payload.microdataTitle ||
    asText(payload.heading) ||
    asText(payload.openGraphTitle);
  const images = productImages(
    product,
    payload.microdataImages,
    payload.openGraphImage,
  );
  const attributes = productAttributes(product);
  const skus = variantsFor(product, currency);

  const missingFields: string[] = [];
  const qualityWarnings: string[] = [];
  const hasSkuPrice = skus.some(
    (sku) => typeof sku.price === "number" && sku.price > 0,
  );
  if ((!pagePrice && !hasSkuPrice) || !currency) {
    missingFields.push("price");
    qualityWarnings.push(
      currency ? "price_missing" : "price_currency_unconfirmed",
    );
  }
  if (!images.length) {
    missingFields.push("mainImages");
    qualityWarnings.push("main_images_missing");
  }
  if (!Object.keys(attributes).length) {
    missingFields.push("attributes");
    qualityWarnings.push("attributes_missing");
  }
  if (!skus.length) {
    missingFields.push("skus");
    qualityWarnings.push("skus_missing");
  }
  if (!products.length) qualityWarnings.push("public_product_schema_missing");

  const structuredDataSource = products.length
    ? "jsonld"
    : payload.microdataPrice || payload.microdataCurrency
      ? "microdata"
      : payload.heading
        ? "dom"
        : "open_graph";

  return {
    title,
    currency,
    price: pagePrice && currency ? pagePrice : undefined,
    priceText: payload.visiblePrice,
    mainImages: images,
    attributes,
    skus,
    mainDescription: cleanDescription(product?.description),
    collectStatus: missingFields.length ? "partial_success" : "success",
    missingFields,
    qualityWarnings: [...new Set(qualityWarnings)],
    structuredDataSource,
  };
}
