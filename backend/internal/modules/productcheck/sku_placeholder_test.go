package productcheck

import (
	"testing"

	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"gorm.io/datatypes"
)

func TestCheckSKUBasicsBlocksCompatibilityPlaceholderSKU(t *testing.T) {
	price := 19.5
	checks := checkSKUBasics(product.Product{SKUs: []product.ProductSKU{{
		SKUName: "默认规格",
		Price:   &price,
		RawData: datatypes.JSON(`{"compatibilityPlaceholder":true,"sourceObserved":false,"origin":"compatibility_fallback"}`),
	}}})

	for _, check := range checks {
		if check.Code == "sku.compatibility_placeholder" {
			if check.Level != levelError {
				t.Fatalf("placeholder SKU level=%q, want %q", check.Level, levelError)
			}
			return
		}
	}
	t.Fatal("expected compatibility placeholder to block readiness")
}

func TestCheckSKUBasicsAllowsSourceObservedSKU(t *testing.T) {
	price := 19.5
	checks := checkSKUBasics(product.Product{SKUs: []product.ProductSKU{{
		SKUCode: "SOURCE-1",
		SKUName: "Blue / M",
		Price:   &price,
		RawData: datatypes.JSON(`{"properties":{"color":"Blue","size":"M"}}`),
	}}})
	if hasCheckCode(checks, "sku.compatibility_placeholder") {
		t.Fatalf("source-observed SKU was misclassified: %+v", checks)
	}
}
