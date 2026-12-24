//go:build integration || inventorypostgres

package integration

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/pkg/collectquality"
	"github.com/trademind-ai/trademind/backend/internal/testing/postgrestest"
	"gorm.io/datatypes"
)

func TestDraftSourceEvidenceAndCurrentQualityPostgres(t *testing.T) {
	db := postgrestest.Require(t).DB
	require.NoError(t, db.AutoMigrate(&product.Product{}, &product.ProductImage{}, &product.ProductSKU{}))
	const tenantID int64 = 72018
	price := 9.5
	for _, raw := range []string{`{"raw":{"collectStatus":"success"}}`, `{"raw":{"accessReport":{"missingFields":["SKU"]}}}`, `{"raw":{"completeness":"invalid"}}`, `{"raw":{"qualityWarnings":["warning"]}}`, `{"raw":{"missingFields":["sku",7]}}`, `{}`} {
		draft := product.Product{TenantID: tenantID, Source: "custom", Status: product.StatusDraft, Title: "Travel grinder", Description: "Portable hand grinder for travel", Currency: "USD", RawData: datatypes.JSON(raw)}
		require.NoError(t, db.Create(&draft).Error)
		query, err := collectquality.FilterDraftSources(db.Model(&product.Product{}).Where("id = ? AND tenant_id = ?", draft.ID, tenantID), collectquality.Derive(json.RawMessage(raw)).Status, "")
		require.NoError(t, err)
		var count int64
		require.NoError(t, query.Count(&count).Error)
		require.Equal(t, int64(1), count, raw)
	}
	source, err := collectquality.FilterDraftSources(db.Model(&product.Product{}).Where("tenant_id = ?", tenantID), "partial", "skus")
	require.NoError(t, err)
	var drafts []product.Product
	require.NoError(t, source.Find(&drafts).Error)
	require.Len(t, drafts, 1)
	id := drafts[0].ID
	require.NoError(t, db.Create(&product.ProductImage{ProductID: id, ImageType: product.ImageTypeMain, PublicURL: "https://example.test/item.jpg"}).Error)
	sku := product.ProductSKU{ProductID: id, SKUName: "Imported", Price: &price, RawData: datatypes.JSON(`{"compatibilityPlaceholder":true}`)}
	require.NoError(t, db.Create(&sku).Error)
	countReady := func() int64 {
		var n int64
		query := product.FilterDraftStep(db.Model(&product.Product{}).Where("tenant_id = ?", tenantID), product.OperationStepReady)
		require.NoError(t, query.Count(&n).Error)
		return n
	}
	require.Zero(t, countReady())
	require.NoError(t, db.Delete(&sku).Error)
	require.NoError(t, db.Create(&product.ProductSKU{ProductID: id, SKUName: "Verified", Price: &price}).Error)
	require.Equal(t, int64(1), countReady())
}
