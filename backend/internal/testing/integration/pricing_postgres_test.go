//go:build integration || inventorypostgres

package integration

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/modules/pricing"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/pkg/security"
	"github.com/trademind-ai/trademind/backend/internal/testing/postgrestest"
)

func TestConcurrentPricingConfirmationUsesReviewedSKUPrices(t *testing.T) {
	db := postgrestest.Require(t).DB
	require.NoError(t, db.AutoMigrate(&product.Product{}, &product.ProductSKU{}))
	draft := product.Product{TenantID: 72039, Source: "manual", Status: product.StatusDraft, Title: "Pricing fixture", Currency: "CNY"}
	require.NoError(t, db.Create(&draft).Error)
	price := 50.0
	items := []product.ProductSKU{{ProductID: draft.ID, SKUCode: "E2E-A", Price: &price}, {ProductID: draft.ID, SKUCode: "E2E-B", Price: &price}}
	require.NoError(t, db.Create(&items).Error)
	svc := &pricing.Service{DB: db}
	ctx := security.WithTenantContext(t.Context(), &security.TenantContext{TenantID: draft.TenantID, AuthSource: security.AuthSourceWorker})
	req := pricing.BatchApplyBody{Filters: pricing.BatchApplyFilters{Source: "manual"}, Rule: pricing.Rule{MarkupPercent: 20, RoundingMode: "none"}}
	trial, err := svc.BatchPreview(ctx, req)
	require.NoError(t, err)
	require.Len(t, trial.Preview, 2)
	require.NotEmpty(t, trial.PreviewRevision)
	req.Confirm = true
	req.PreviewRevision = trial.PreviewRevision
	start := make(chan struct{})
	done := make(chan error, 2)
	for range 2 {
		go func() { <-start; _, err := svc.BatchApply(ctx, req, nil); done <- err }()
	}
	close(start)
	first, second := <-done, <-done
	if first != nil {
		first, second = second, first
	}
	require.NoError(t, first)
	require.EqualError(t, second, "pricing preview changed")
	var n int64
	require.NoError(t, db.Model(&product.ProductSKU{}).Where("product_id = ? AND price = ?", draft.ID, 60).Count(&n).Error)
	require.Equal(t, int64(2), n)
}
