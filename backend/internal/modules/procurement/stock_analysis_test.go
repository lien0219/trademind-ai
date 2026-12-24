package procurement

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/ctxkey"
	"github.com/trademind-ai/trademind/backend/internal/pkg/model"
)

func TestStockAnalysisDoesNotConfuseMissingHistoryAndNoOutbound(t *testing.T) {
	row := ReplenishmentSuggestion{AvailableStock: 10, SafetyStock: 2, Status: "not_needed", SupplierOptions: []ReplenishmentSupplierOption{{LeadTimeDays: 7, MinOrderQty: 4}}}
	for _, state := range []string{inventory.FlowShort, inventory.FlowMismatch, ""} {
		result := stockAnalysis(row, inventory.WarehouseFlow{State: state}, 30)
		require.Nil(t, result.Outbound)
		require.Nil(t, result.DailyOutbound)
		require.Nil(t, result.CoverageDays)
		require.Nil(t, result.LeadGap)
	}
	verified := inventory.WarehouseFlow{State: inventory.FlowVerified, AverageOnHand: 10, ContinuouslyStocked: true}
	result := stockAnalysis(row, verified, 30)
	require.Equal(t, "no_outbound", result.Risk)
	require.Zero(t, *result.Outbound)
	require.Nil(t, result.CoverageDays)
	require.Zero(t, *result.Turnover)
	require.Equal(t, "slow_moving", stockAnalysis(row, verified, 90).Risk)
	verified.ContinuouslyStocked = false
	require.Equal(t, "no_outbound", stockAnalysis(row, verified, 90).Risk)
	verified.Outbound = 60
	result = stockAnalysis(row, verified, 30)
	require.Equal(t, "lead_shortfall", result.Risk)
	require.Equal(t, 5.0, *result.CoverageDays)
	require.Equal(t, 6.0, *result.Turnover)
	require.Equal(t, int64(14), *result.LeadDemand)
	require.Equal(t, int64(6), *result.LeadGap)
	require.Equal(t, int64(8), *result.ReferenceQuantity)
	row.PendingPurchase = 4
	row.InTransitTransfer = 2
	result = stockAnalysis(row, verified, 30)
	require.Equal(t, "inbound_dependent", result.Risk)
	require.Zero(t, *result.LeadGap)
	require.Equal(t, 8.0, *result.ProjectedCoverageDays)
	require.Equal(t, 5.0, *result.CoverageDays)
	row.SupplierOptions = append(row.SupplierOptions, ReplenishmentSupplierOption{LeadTimeDays: 20})
	result = stockAnalysis(row, verified, 30)
	require.Equal(t, "lead_unknown", result.Risk)
	require.Nil(t, result.LeadGap)
	row.Status = "blocked_inventory_mismatch"
	require.Equal(t, "ledger_gap", stockAnalysis(row, verified, 30).Risk)
}

func TestReplenishmentAnalysisFilteredBeforePagingAndNotPartOfDraft(t *testing.T) {
	fx := newProcurementFixture(t)
	db := fx.DB
	require.NoError(t, db.AutoMigrate(&inventory.WarehouseTransfer{}, &inventory.WarehouseTransferItem{}, &inventory.OrderInventoryEffect{}))
	at := time.Now().UTC().Add(-35 * 24 * time.Hour)
	skuID, wh := fx.ProductSKU.ID, fx.Warehouse.ID
	require.NoError(t, db.Model(fx.ProductSKU).Update("warning_stock", 20).Error)
	require.NoError(t, db.Create(&product.ProductSKU{ProductID: fx.ProductSKU.ProductID, SKUCode: "AAA"}).Error)
	require.NoError(t, db.Create(&inventory.WarehouseStockBalance{HardDeleteBase: model.HardDeleteBase{CreatedAt: at}, TenantID: 1, WarehouseID: wh, ProductSKUID: skuID, OnHand: 10, Version: 1}).Error)
	require.NoError(t, db.Create(&inventory.InventoryMovement{HardDeleteBase: model.HardDeleteBase{CreatedAt: at}, TenantID: 1, WarehouseID: wh, ProductID: fx.ProductSKU.ProductID, ProductSKUID: skuID, MovementType: inventory.MovementLegacyImport, SourceType: "legacy_stock", SourceID: uuid.New(), BusinessEventKey: "legacy-flow", Quantity: 10, AfterOnHand: 10}).Error)
	q := ReplenishmentQuery{WarehouseID: wh, Status: "actionable", PageSize: 1}
	original, err := fx.Service.ListReplenishmentSuggestions(t.Context(), 1, q)
	require.NoError(t, err)
	require.Len(t, original.List, 1)
	require.Nil(t, original.List[0].Analysis)
	var legacy bytes.Buffer
	require.NoError(t, WriteReplenishmentCSV(&legacy, original.List))
	header, err := csv.NewReader(&legacy).Read()
	require.NoError(t, err)
	require.Len(t, header, 17)
	q.AnalysisDays = 30
	q.Risk = "no_outbound"
	q.Status = ""
	report, err := fx.Service.ListReplenishmentSuggestions(t.Context(), 1, q)
	require.NoError(t, err)
	require.Equal(t, 1, report.Total)
	require.Len(t, report.List, 1)
	line := report.List[0]
	require.Equal(t, skuID, line.ProductSKUID)
	require.Equal(t, original.List[0].SuggestionHash, line.SuggestionHash)
	require.Equal(t, original.List[0].SuggestedQuantity, line.SuggestedQuantity)
	q.AnalysisDays = 90
	q.Risk = "short_history"
	report, err = fx.Service.ListReplenishmentSuggestions(t.Context(), 1, q)
	require.NoError(t, err)
	require.Len(t, report.List, 1)
	require.Nil(t, report.List[0].Analysis.Outbound)
	var buf bytes.Buffer
	require.NoError(t, writeReplenishmentCSV(&buf, report.List, true))
	records, err := csv.NewReader(&buf).ReadAll()
	require.NoError(t, err)
	require.Len(t, records, 2)
	require.Contains(t, records[1], "short_history")
	require.Empty(t, records[1][19])
	router := purchaseReturnHTTPRouter(t, fx, 1, adminperm.RoleReadonly, uuid.New())
	path := "/api/v1/procurement/replenishment-suggestions?warehouseId=" + wh.String()
	for _, invalid := range []string{"&health=1", "&health=1&analysisDays=30&format=csv", "&health=bad&analysisDays=7", "&analysisDays=0", "&analysisDays=8", "&analysisDays=xyz", "&risk=lead_shortfall", "&analysisDays=30&risk=bad", "&analysisDays=30&risk=slow_moving"} {
		rec, _ := performPurchaseReturnRequest(t, router, http.MethodGet, path+invalid, "")
		require.Equal(t, 400, rec.Code)
	}
	rec, env := performPurchaseReturnRequest(t, router, http.MethodGet, path+"&analysisDays=30&risk=no_outbound", "")
	require.Equal(t, 200, rec.Code)
	var dto ReplenishmentResult
	require.NoError(t, json.Unmarshal(env.Data, &dto))
	require.Len(t, dto.List, 1)
	require.NotNil(t, dto.List[0].Analysis)
	require.Nil(t, dto.Health)
	rec, env = performPurchaseReturnRequest(t, router, http.MethodGet, path+"&analysisDays=30&risk=no_outbound&health=1&pageSize=1", "")
	require.Equal(t, 200, rec.Code)
	require.NoError(t, json.Unmarshal(env.Data, &dto))
	require.Equal(t, 1, dto.Total)
	require.NotNil(t, dto.Health)
	require.Equal(t, 2, dto.Health.Total)
	require.Equal(t, 1, dto.Health.Counts["no_outbound"])
	require.Equal(t, 1, dto.Health.Counts["ledger_gap"])
	require.Equal(t, original.List[0].SuggestionHash, dto.List[0].SuggestionHash)
	download := httptest.NewRecorder()
	router.ServeHTTP(download, httptest.NewRequest(http.MethodGet, path+"&analysisDays=30&risk=no_outbound&format=csv", nil))
	require.Equal(t, 200, download.Code)
	require.Contains(t, download.Body.String(), "no_outbound")
	var count int64
	require.NoError(t, db.Model(&PurchaseOrder{}).Count(&count).Error)
	require.Zero(t, count)
}

func TestStockAnalysisConservativeCoverageAndReferenceLimits(t *testing.T) {
	row := ReplenishmentSuggestion{AvailableStock: 1, SupplierOptions: []ReplenishmentSupplierOption{{LeadTimeDays: 30, MinOrderQty: 3}}}
	flow := inventory.WarehouseFlow{State: inventory.FlowVerified, Outbound: 7, AverageOnHand: 3}
	a := stockAnalysis(row, flow, 30)
	require.Equal(t, 4.28, *a.CoverageDays)
	require.Equal(t, int64(7), *a.LeadDemand)
	require.Equal(t, int64(6), *a.ReferenceQuantity)
	row.AvailableStock = 0
	require.Equal(t, "out_of_stock", stockAnalysis(row, flow, 30).Risk)
	row.AvailableStock = 7
	require.Equal(t, "covered", stockAnalysis(row, flow, 30).Risk)
	row.AvailableStock = 21
	require.Equal(t, "high_cover", stockAnalysis(row, flow, 30).Risk)
	flow.Outbound = maxQuantity + 21
	a = stockAnalysis(row, flow, 30)
	require.Equal(t, int64(maxQuantity), *a.LeadGap)
	require.Nil(t, a.ReferenceQuantity) // Rounding up to a multiple of three exceeds the draft limit.
	row.SupplierOptions[0].LeadTimeDays = 0
	a = stockAnalysis(row, flow, 30)
	require.Equal(t, "lead_unknown", a.Risk)
	require.Nil(t, a.LeadDemand)
	row.PendingPurchase = -1
	a = stockAnalysis(row, flow, 30)
	require.Equal(t, inventory.FlowMismatch, a.Risk)
	require.Nil(t, a.Outbound)
}

func TestReplenishmentAnalysisRequiresInventoryReadEvenOnExport(t *testing.T) {
	fx := newProcurementFixture(t)
	require.NoError(t, fx.DB.AutoMigrate(&inventory.WarehouseTransfer{}, &inventory.WarehouseTransferItem{}))
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(ctxkey.TenantID, int64(1))
		c.Set("adminperm.principal", &adminperm.Principal{TenantID: 1, Role: "r_0123456789abcdef01234567", Permissions: []string{adminperm.PermProcurementView}})
		c.Next()
	})
	Register(router.Group("/api/v1"), &Handler{Svc: fx.Service})
	path := "/api/v1/procurement/replenishment-suggestions?warehouseId=" + fx.Warehouse.ID.String()
	rec, _ := performPurchaseReturnRequest(t, router, http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, rec.Code)
	for _, suffix := range []string{"&analysisDays=7", "&analysisDays=90&health=1", "&analysisDays=90&risk=slow_moving&format=csv"} {
		rec, _ = performPurchaseReturnRequest(t, router, http.MethodGet, path+suffix, "")
		require.Equal(t, http.StatusForbidden, rec.Code)
	}
}

func TestReplenishmentUsesOnlyLiveInboundAndSupplierRecords(t *testing.T) {
	fx := newProcurementFixture(t)
	db := fx.DB
	require.NoError(t, db.AutoMigrate(&inventory.WarehouseTransfer{}, &inventory.WarehouseTransferItem{}))
	sku, wh := fx.ProductSKU.ID, fx.Warehouse.ID
	require.NoError(t, db.Model(fx.ProductSKU).Update("warning_stock", 12).Error)
	require.NoError(t, db.Create(&inventory.WarehouseStockBalance{TenantID: 1, WarehouseID: wh, ProductSKUID: sku, OnHand: 10}).Error)
	transfer := inventory.WarehouseTransfer{TenantID: 1, SourceWarehouseID: uuid.New(), TargetWarehouseID: wh, Status: inventory.TransferInTransit, TransferNo: "TR-INBOUND", IdempotencyKey: "transfer-inbound", PayloadHash: "hash"}
	require.NoError(t, db.Create(&transfer).Error)
	require.NoError(t, db.Create(&inventory.WarehouseTransferItem{TenantID: 1, TransferID: transfer.ID, ProductID: fx.ProductSKU.ProductID, ProductSKUID: sku, Quantity: 2}).Error)
	read := func() ReplenishmentSuggestion {
		result, err := fx.Service.ListReplenishmentSuggestions(t.Context(), 1, ReplenishmentQuery{WarehouseID: wh})
		require.NoError(t, err)
		require.Len(t, result.List, 1)
		return result.List[0]
	}
	require.Equal(t, "not_needed", read().Status)
	require.NoError(t, db.Delete(&transfer).Error)
	before := read()
	require.Equal(t, "actionable", before.Status)
	require.Zero(t, before.InTransitTransfer)
	require.NoError(t, db.Delete(fx.SupplierSKU).Error)
	after := read()
	require.Equal(t, "blocked_supplier_missing", after.Status)
	require.Empty(t, after.SupplierOptions)
	_, err := fx.Service.CreatePurchaseOrderFromReplenishment(t.Context(), 1, nil, CreateReplenishmentPurchaseOrderInput{
		IdempotencyKey: "stale-supplier-snapshot", WarehouseID: wh, SupplierID: fx.Supplier.ID,
		Items: []CreateReplenishmentPurchaseOrderItemInput{{ProductSKUID: sku, SupplierSKUID: &fx.SupplierSKU.ID, Quantity: before.SuggestedQuantity, SuggestionHash: before.SuggestionHash}},
	})
	require.ErrorIs(t, err, ErrReplenishmentStale)
}

func TestStockHealthSeparatesCurrencyAndMissingQuotes(t *testing.T) {
	row := func(risk string, price int64, currency string) ReplenishmentSuggestion {
		return ReplenishmentSuggestion{Analysis: &StockAnalysis{Risk: risk}, AvailableStock: 3, SupplierOptions: []ReplenishmentSupplierOption{{Currency: currency, UnitCostMinor: price}}}
	}
	missing := row("slow_moving", 1, "CNY")
	missing.SupplierOptions = nil
	multiple := row("high_cover", 25, "CNY")
	multiple.SupplierOptions = append(multiple.SupplierOptions, multiple.SupplierOptions[0])
	got := stockHealth([]ReplenishmentSuggestion{row("slow_moving", 20, "CNY"), row("high_cover", 0, "USD"), missing, multiple, row("short_history", 20, "USD"), row("no_outbound", 20, "CNY")})
	require.Equal(t, 6, got.Total)
	require.Equal(t, int64(12), got.ExcessUnits)
	require.Equal(t, 2, got.Unpriced)
	require.Equal(t, map[string]string{"CNY": "60", "USD": "0"}, got.QuoteMinor)
}
