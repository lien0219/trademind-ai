package pricing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/security"
	"gorm.io/gorm"
)

func pricingFixture(t *testing.T) (*Service, context.Context, product.Product, []product.ProductSKU) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&product.Product{}, &product.ProductSKU{}))
	draft := product.Product{TenantID: 41, Source: "manual", Title: "Sample", Currency: "CNY", Status: product.StatusDraft}
	require.NoError(t, db.Create(&draft).Error)
	price, cost := 50.0, 30.0
	skus := []product.ProductSKU{{ProductID: draft.ID, SKUCode: "A", Price: &price, CostPrice: &cost}, {ProductID: draft.ID, SKUCode: "B", Price: &price}}
	require.NoError(t, db.Create(&skus).Error)
	ctx := security.WithTenantContext(t.Context(), &security.TenantContext{TenantID: 41, AuthSource: security.AuthSourceWorker})
	return &Service{DB: db}, ctx, draft, skus
}

func TestPricingPreviewUsesActualCostBasisAndRechecksBeforeWrite(t *testing.T) {
	svc, ctx, draft, skus := pricingFixture(t)
	req := ProductApplyBody{Rule: Rule{ShippingCost: 5, MarkupPercent: 30}}
	preview, err := svc.PreviewProduct(ctx, draft.ID, req)
	require.NoError(t, err)
	require.Len(t, preview.Preview, 2)
	require.NotEmpty(t, preview.PreviewRevision)
	for _, line := range preview.Preview {
		require.Equal(t, "CNY", line.Currency)
		require.Equal(t, 5.0, line.ShippingCost)
		if line.SKUCode == "A" {
			require.Equal(t, "sku_cost", line.CostBasis)
			require.Equal(t, 30.0, line.BasePrice)
		} else {
			require.Equal(t, "current_price", line.CostBasis)
		}
	}
	req.Confirm = true
	req.PreviewRevision = preview.PreviewRevision
	require.NoError(t, svc.DB.Model(&skus[1]).Update("cost_price", 40).Error)
	_, err = svc.ApplyProduct(ctx, draft.ID, req, nil)
	require.ErrorIs(t, err, errStalePricing)
	var unchanged int64
	require.NoError(t, svc.DB.Model(&product.ProductSKU{}).Where("price = ?", 50).Count(&unchanged).Error)
	require.Equal(t, int64(2), unchanged)
	preview, err = svc.PreviewProduct(ctx, draft.ID, req)
	require.NoError(t, err)
	req.PreviewRevision = preview.PreviewRevision
	result, err := svc.ApplyProduct(ctx, draft.ID, req, nil)
	require.NoError(t, err)
	require.Equal(t, 2, result.Updated)
	_, err = svc.ApplyProduct(ctx, draft.ID, req, nil)
	require.ErrorIs(t, err, errStalePricing)
}

func TestPricingBatchLocksReviewedScopeAndManualCost(t *testing.T) {
	svc, ctx, draft, _ := pricingFixture(t)
	manual := 28.0
	req := BatchApplyBody{Filters: BatchApplyFilters{Source: "manual"}, Rule: Rule{CostSource: "manual", ManualCostPrice: &manual, MarkupPercent: 20}}
	other := product.Product{TenantID: 42, Source: "manual", Status: product.StatusDraft}
	require.NoError(t, svc.DB.Create(&other).Error)
	preview, err := svc.BatchPreview(ctx, req)
	require.NoError(t, err)
	require.Equal(t, 1, preview.ProductCount)
	require.Equal(t, "manual", preview.Preview[0].CostBasis)
	require.Equal(t, manual, preview.Preview[0].BasePrice)
	req.PreviewRevision = preview.PreviewRevision
	req.Confirm = true
	require.NoError(t, svc.DB.Create(&product.ProductSKU{ProductID: draft.ID, SKUCode: "C"}).Error)
	_, err = svc.BatchApply(ctx, req, nil)
	require.ErrorIs(t, err, errStalePricing)
	req.ProductIDs = []uuid.UUID{draft.ID, other.ID}
	_, err = svc.BatchPreview(ctx, req)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	_, err = svc.BatchPreview(ctx, BatchApplyBody{})
	require.Error(t, err)
}

func TestVersionedPriceApplyBlocksRoundedBelowFloorAndMissingBasis(t *testing.T) {
	svc, ctx, draft, skus := pricingFixture(t)
	min := 30.4
	req := ProductApplyBody{SKUIDs: []uuid.UUID{skus[0].ID}, Rule: Rule{MarkupType: MarkupNone, RoundingMode: "integer", MinPublishPrice: &min}}
	preview, err := svc.PreviewProduct(ctx, draft.ID, req)
	require.NoError(t, err)
	require.Len(t, preview.Preview, 1)
	require.True(t, preview.Preview[0].BelowProtection)
	req.PreviewRevision = preview.PreviewRevision
	req.Confirm = true
	_, err = svc.ApplyProduct(ctx, draft.ID, req, nil)
	require.ErrorIs(t, err, errPricingScope)
	require.NoError(t, svc.DB.Model(&skus[1]).Update("price", nil).Error)
	req = ProductApplyBody{SKUIDs: []uuid.UUID{skus[1].ID}}
	preview, err = svc.PreviewProduct(ctx, draft.ID, req)
	require.NoError(t, err)
	require.Equal(t, "missing", preview.Preview[0].CostBasis)
	req.PreviewRevision = preview.PreviewRevision
	req.Confirm = true
	_, err = svc.ApplyProduct(ctx, draft.ID, req, nil)
	require.ErrorIs(t, err, errPricingScope)
	restricted := security.WithTenantContext(ctx, &security.TenantContext{TenantID: 41, ShopScope: []uuid.UUID{}})
	_, err = svc.PreviewProduct(restricted, draft.ID, req)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

func TestPricingHandlerReportsRevisionConflictAndRejectsReadonlyApply(t *testing.T) {
	svc, ctx, draft, _ := pricingFixture(t)
	h := &Handler{Svc: svc}
	call := func(role, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("adminperm.principal", &adminperm.Principal{Role: role, Permissions: adminperm.PermissionsForRole(role)})
		c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/", strings.NewReader(body))
		c.Params = gin.Params{{Key: "id", Value: draft.ID.String()}}
		h.ApplyProduct(c)
		return w
	}
	response := call(adminperm.RoleAdmin, `{"confirm":false}`)
	require.Equal(t, 200, response.Code)
	var envelope struct {
		Data ApplySummary `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &envelope))
	require.NotEmpty(t, envelope.Data.PreviewRevision)
	require.Equal(t, 2, envelope.Data.SKUCount)
	response = call(adminperm.RoleAdmin, `{"confirm":true,"previewRevision":"stale"}`)
	require.Equal(t, 409, response.Code)
	require.Contains(t, response.Body.String(), "PRICING_PREVIEW_CHANGED")
	require.Equal(t, 403, call(adminperm.RoleReadonly, `{"confirm":true}`).Code)
	var n int64
	require.NoError(t, svc.DB.Model(&product.ProductSKU{}).Where("price = ?", 50).Count(&n).Error)
	require.Equal(t, int64(2), n)
}
