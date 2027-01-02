package product

import (
	"encoding/json"
	"fmt"
	"strings"

	"gorm.io/gorm"
)

// IsCompatibilityPlaceholderSKU also recognizes the legacy price-only import.
func IsCompatibilityPlaceholderSKU(sku ProductSKU) bool {
	if len(sku.RawData) == 0 {
		return false
	}
	var metadata struct {
		CompatibilityPlaceholder bool   `json:"compatibilityPlaceholder"`
		Source                   string `json:"source"`
	}
	if err := json.Unmarshal(sku.RawData, &metadata); err != nil {
		return false
	}
	return metadata.CompatibilityPlaceholder || strings.EqualFold(strings.TrimSpace(metadata.Source), "product-level-price")
}

// OperationStepSKUReview is a filter, not an extra mandatory progress step.
const OperationStepSKUReview ProductOperationStep = "sku_review"

// FilterDraftStep applies to an already scoped products query, before counting
// or pagination. These are local content checks, never platform authorization.
func FilterDraftStep(tx *gorm.DB, step ProductOperationStep) *gorm.DB {
	predicate := draftStepPredicate(step)
	if predicate == "" {
		return tx
	}
	return tx.Where(predicate)
}

// DraftPublishBlockedSQL is the same local check used by draft drill-down.
// The dashboard projects it on its already scoped product rows.
func DraftPublishBlockedSQL() string { return draftStepPredicate(OperationStepPublishCheck) }

func draftStepPredicate(step ProductOperationStep) string {
	title := preferredDraftTextExpr("products.title", "products.original_title")
	desc := preferredDraftTextExpr("products.description", "products.ai_description")
	titleOK := "(LENGTH(" + title + ") BETWEEN 4 AND 180 AND " + title + " NOT LIKE '%未命名%')"
	descOK := "LENGTH(" + desc + ") >= 20"
	const imageOK = progressImageExists
	const sourceOK = "TRIM(COALESCE(products.source,'')) <> ''"
	const hasSKU = `EXISTS (SELECT 1 FROM product_skus ps WHERE ps.product_id = products.id)`
	const hasPrice = `EXISTS (SELECT 1 FROM product_skus ps WHERE ps.product_id = products.id AND (ps.price > 0 OR ps.cost_price > 0))`
	const validPrices = `TRIM(COALESCE(products.currency,'')) <> '' AND ` + hasSKU + ` AND NOT EXISTS (
        SELECT 1 FROM product_skus ps WHERE ps.product_id = products.id AND (ps.price IS NULL OR ps.price <= 0))`
	// Both PostgreSQL JSONB and SQLite JSON return scalar text via ->>;
	// SQLite represents a JSON boolean as 1. NULL raw_data is a normal manual SKU.
	const placeholderCondition = `
        CAST(ps.raw_data ->> 'compatibilityPlaceholder' AS TEXT) IN ('true', '1')
        OR LOWER(TRIM(ps.raw_data ->> 'source')) = 'product-level-price'`
	const placeholder = "EXISTS (SELECT 1 FROM product_skus ps WHERE ps.product_id = products.id AND (" + placeholderCondition + "))"
	// One correlated SKU aggregate handles existence, pricing and placeholder
	// detection without joining images to SKUs or revisiting the SKU range.
	switch step {
	case OperationStepTitle:
		return "NOT (" + titleOK + ")"
	case OperationStepDescription:
		return "NOT (" + descOK + ")"
	case OperationStepImages:
		return "NOT " + imageOK
	case OperationStepPricing:
		return "NOT (" + validPrices + ")"
	case OperationStepSKUReview:
		return placeholder
	case OperationStepCollectReview:
		return "(NOT (" + sourceOK + " AND " + titleOK + " AND " + imageOK + " AND " + hasPrice + ") OR " + placeholder + ")"
	case OperationStepPublishCheck, OperationStepReady:
		skuOK := "TRIM(COALESCE(products.currency,'')) <> '' AND (SELECT COUNT(*) > 0 AND COUNT(CASE WHEN ps.price IS NULL OR ps.price <= 0 OR (" + placeholderCondition + ") THEN 1 END)=0 FROM product_skus ps WHERE ps.product_id=products.id)"
		complete := strings.Join([]string{sourceOK, titleOK, descOK, imageOK, skuOK}, " AND ")
		if step == OperationStepPublishCheck {
			return "products.status <> '" + StatusArchived + "' AND NOT (" + complete + ")"
		}
		return "products.status IN ('" + StatusDraft + "','" + StatusReady + "') AND " + complete
	default:
		return ""
	}
}

func preferredDraftTextExpr(primary, fallback string) string {
	return fmt.Sprintf("COALESCE(NULLIF(TRIM(%s), ''), NULLIF(TRIM(%s), ''), '')", primary, fallback)
}

// Product progress accepts a usable non-SKU cover as a fallback to a main image.
const progressImageExists = `EXISTS (
    SELECT 1 FROM product_images pi WHERE pi.product_id = products.id
    AND LOWER(TRIM(COALESCE(pi.image_type,''))) <> '` + ImageTypeSKU + `'
    AND (TRIM(COALESCE(pi.public_url,'')) <> '' OR TRIM(COALESCE(pi.origin_url,'')) <> ''
      OR TRIM(COALESCE(pi.object_key,'')) <> '' OR TRIM(COALESCE(pi.storage_key,'')) <> '')
)`
