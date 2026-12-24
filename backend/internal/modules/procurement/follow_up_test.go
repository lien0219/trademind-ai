package procurement

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/pkg/adminperm"
	"github.com/trademind-ai/trademind/backend/internal/pkg/ctxkey"
)

func makeFollowUpOrder(t *testing.T, fx *procurementFixture, key, currency string, price int64, approvedAt time.Time) *PurchaseOrder {
	t.Helper()
	ctx := t.Context()
	po, err := fx.Service.Create(ctx, 1, nil, CreatePurchaseOrderInput{
		IdempotencyKey: key, SupplierID: fx.Supplier.ID, WarehouseID: fx.Warehouse.ID, Currency: currency,
		Items: []CreatePurchaseOrderItemInput{{ProductSKUID: fx.ProductSKU.ID, Quantity: 10, UnitCostMinor: price}},
	})
	require.NoError(t, err)
	po, err = fx.Service.Submit(ctx, 1, po.ID, po.Revision)
	require.NoError(t, err)
	po, err = fx.Service.Approve(ctx, 1, po.ID, po.Revision, uuidPtr(uuid.New()))
	require.NoError(t, err)
	require.NoError(t, fx.DB.Model(&PurchaseOrder{}).Where("id = ?", po.ID).Updates(map[string]any{"approved_at": approvedAt, "created_at": approvedAt.Add(-time.Hour)}).Error)
	return po
}

func TestFollowUpUsesWholeDaysAndFiltersBeforePagination(t *testing.T) {
	fx := newProcurementFixture(t)
	now := time.Now().UTC().Truncate(time.Second)
	old := makeFollowUpOrder(t, fx, "followup-older", "CNY", 1200, now.Add(-7*24*time.Hour))
	_, err := fx.Service.Receive(t.Context(), 1, old.ID, nil, ReceivePurchaseOrderInput{ExpectedRevision: old.Revision, IdempotencyKey: "followup-receipt", Items: []ReceivePurchaseOrderItemInput{{PurchaseOrderItemID: old.Items[0].ID, Quantity: 4}}})
	require.NoError(t, err)
	makeFollowUpOrder(t, fx, "followup-newer", "CNY", 1400, now.Add(-7*24*time.Hour+time.Second))
	closed := makeFollowUpOrder(t, fx, "followup-closed", "CNY", 1100, now.Add(-15*24*time.Hour))
	_, err = fx.Service.Close(t.Context(), 1, closed.ID, closed.Revision)
	require.NoError(t, err)
	q := PurchaseOrderQuery{SupplierID: fx.Supplier.ID, WarehouseID: fx.Warehouse.ID, Page: 1, PageSize: 1, MinWaitingDays: 7}
	result, err := fx.Service.listOrders(t.Context(), 1, q, now)
	require.NoError(t, err)
	require.Equal(t, int64(1), result.Total)
	require.Len(t, result.List, 1)
	require.Equal(t, old.ID, result.List[0].ID)
	require.Empty(t, result.List[0].Items, "the list must remain lightweight")
	progress := result.List[0].Progress
	require.NotNil(t, progress)
	require.Equal(t, 7, *progress.WaitingDays)
	require.Equal(t, 10, progress.Ordered)
	require.Equal(t, 4, progress.Received)
	require.Equal(t, 6, progress.Outstanding)
	require.Equal(t, FollowUpSummary{Approved: 1, Partial: 1, WaitingSevenDays: 1}, result.FollowUp)
	q.MinWaitingDays = 0
	q.PendingSKUID = fx.ProductSKU.ID
	q.PageSize = 20
	result, err = fx.Service.listOrders(t.Context(), 1, q, now)
	require.NoError(t, err)
	require.Len(t, result.List, 2)
	totals, err := fx.Service.pendingPurchaseQuantities(t.Context(), 1, fx.Warehouse.ID, []uuid.UUID{fx.ProductSKU.ID})
	require.NoError(t, err)
	require.Equal(t, 16, totals[fx.ProductSKU.ID])
	require.Equal(t, int64(16), *result.FollowUp.PendingSKUQuantity)
	require.Equal(t, "SKU-001", result.FollowUp.PendingSKULabel)
	require.Equal(t, 16, *result.List[0].Progress.PendingSKUQuantity+*result.List[1].Progress.PendingSKUQuantity)
	q.PendingSKUID = uuid.Nil
	q.Status = StatusClosed
	result, err = fx.Service.listOrders(t.Context(), 1, q, now)
	require.NoError(t, err)
	require.Len(t, result.List, 1)
	require.Zero(t, result.List[0].Progress.Outstanding)
	require.Nil(t, result.List[0].Progress.WaitingDays)
	q.Status = ""
	q.OrderNo = "%"
	result, err = fx.Service.listOrders(t.Context(), 1, q, now)
	require.NoError(t, err)
	require.Zero(t, result.Total)
	q.OrderNo = old.PurchaseOrderNo
	result, err = fx.Service.listOrders(t.Context(), 2, q, now)
	require.NoError(t, err)
	require.Zero(t, result.Total)
	require.Empty(t, result.List)
}

func TestReadOnlyFollowUpAndSupplierHistoryHTTP(t *testing.T) {
	fx := newReceivedPurchaseFixture(t, 5)
	router := purchaseReturnHTTPRouter(t, fx.procurementFixture, 1, adminperm.RoleReadonly, uuid.New())
	for _, query := range []string{"status=invalid", "supplierId=bad", "warehouseId=bad", "minWaitingDays=0", "minWaitingDays=3651", "minWaitingDays=seven", "pendingSkuId=" + fx.ProductSKU.ID.String()} {
		rec, _ := performPurchaseReturnRequest(t, router, http.MethodGet, "/api/v1/purchase-orders?"+query, "")
		require.Equal(t, http.StatusBadRequest, rec.Code, query)
	}
	rec, env := performPurchaseReturnRequest(t, router, http.MethodGet, "/api/v1/purchase-orders?status=received&supplierId="+fx.Supplier.ID.String(), "")
	require.Equal(t, http.StatusOK, rec.Code)
	var list ListResult
	require.NoError(t, json.Unmarshal(env.Data, &list))
	require.Len(t, list.List, 1)
	require.Equal(t, 5, list.List[0].Progress.Received)
	path := "/api/v1/procurement/supplier-performance?supplierId=" + fx.Supplier.ID.String()
	rec, env = performPurchaseReturnRequest(t, router, http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, rec.Code)
	var stats SupplierPerformance
	require.NoError(t, json.Unmarshal(env.Data, &stats))
	require.Len(t, stats.Currencies, 1)
	require.Equal(t, "12500", stats.Currencies[0].AmountMinor)
	require.NotContains(t, string(env.Data), "idempotencyKey")
	require.NotContains(t, string(env.Data), "phone")
	rec, _ = performPurchaseReturnRequest(t, router, http.MethodGet, "/api/v1/procurement/supplier-performance", "")
	require.Equal(t, 400, rec.Code)
	other := purchaseReturnHTTPRouter(t, fx.procurementFixture, 2, adminperm.RoleAdmin, uuid.New())
	rec, _ = performPurchaseReturnRequest(t, other, http.MethodGet, path, "")
	require.Equal(t, 404, rec.Code)
}

func TestSupplierPerformanceSeparatesCurrenciesReturnsAndPriceChanges(t *testing.T) {
	fx := newReceivedPurchaseFixture(t, 5)
	now := time.Now().UTC()
	older := makeFollowUpOrder(t, fx.procurementFixture, "price-older", "CNY", 2200, now.Add(-10*24*time.Hour))
	makeFollowUpOrder(t, fx.procurementFixture, "price-usd", "USD", 300, now.Add(-24*time.Hour))
	cancelled := makeFollowUpOrder(t, fx.procurementFixture, "price-cancelled", "CNY", 1100, now.Add(-9*24*time.Hour))
	_, err := fx.Service.Cancel(t.Context(), 1, cancelled.ID, cancelled.Revision)
	require.NoError(t, err)
	creator, approver, executor := uuid.New(), uuid.New(), uuid.New()
	ret, err := fx.Service.CreatePurchaseReturn(t.Context(), 1, &creator, CreatePurchaseReturnInput{IdempotencyKey: "stats-ret-draft", PurchaseOrderID: fx.Order.ID, Reason: "quality", Items: []CreatePurchaseReturnItemInput{{GoodsReceiptItemID: fx.ReceiptItem.ID, Quantity: 2}}})
	require.NoError(t, err)
	read := func() *SupplierPerformance {
		result, err := fx.Service.SupplierPerformance(t.Context(), 1, fx.Supplier.ID)
		require.NoError(t, err)
		return result
	}
	before := read()
	require.Equal(t, 3, before.SampleSize)
	require.Len(t, before.Currencies, 2)
	require.Empty(t, before.Excluded)
	require.Equal(t, "34500", before.Currencies[0].AmountMinor)
	require.Equal(t, "3000", before.Currencies[1].AmountMinor)
	require.Zero(t, before.Currencies[0].Returned)
	require.Nil(t, before.Currencies[1].ReturnRateBps)
	require.Len(t, before.PriceChanges, 1)
	require.Equal(t, older.ID, before.PriceChanges[0].PreviousOrderID)
	require.Equal(t, int64(2500), before.PriceChanges[0].UnitCostMinor)
	_, err = fx.Service.SubmitPurchaseReturn(t.Context(), 1, ret.ID, &creator, PurchaseReturnActionInput{ExpectedRevision: 1, IdempotencyKey: "stats-ret-submit"})
	require.NoError(t, err)
	_, err = fx.Service.ApprovePurchaseReturn(t.Context(), 1, ret.ID, &approver, PurchaseReturnActionInput{ExpectedRevision: 2, IdempotencyKey: "stats-ret-approve"})
	require.NoError(t, err)
	_, err = fx.Service.CompletePurchaseReturn(t.Context(), 1, ret.ID, &executor, PurchaseReturnActionInput{ExpectedRevision: 3, IdempotencyKey: "stats-ret-complete"})
	require.NoError(t, err)
	stats := read()
	cny := stats.Currencies[0]
	require.Equal(t, int64(5), cny.Received)
	require.Equal(t, int64(2), cny.Returned)
	require.Equal(t, 4000, *cny.ReturnRateBps)
	require.Equal(t, int64(10), cny.Outstanding)
	require.Equal(t, 1, cny.FullyReceived)
	require.NotNil(t, cny.AverageReceiptHours)
	require.NoError(t, fx.DB.Model(&PurchaseOrderItem{}).Where("purchase_order_id = ?", fx.Order.ID).Update("received_quantity", 2).Error)
	incomplete := read()
	require.Len(t, incomplete.Excluded, 1)
	require.Equal(t, fx.Order.ID, incomplete.Excluded[0].ID)
	require.Equal(t, "receipt_mismatch", incomplete.Excluded[0].Reason)
	require.Empty(t, incomplete.PriceChanges)
}

func TestSupplierSampleBoundsLargeAmountsAndUncertainDates(t *testing.T) {
	fx := newProcurementFixture(t)
	now := time.Now().UTC().Add(-time.Hour)
	orders := make([]PurchaseOrder, supplierSampleLimit+1)
	for i := range orders {
		approved := now.Add(-time.Duration(i) * time.Hour)
		orders[i] = PurchaseOrder{
			TenantID: 1, PurchaseOrderNo: uuid.NewString(), IdempotencyKey: uuid.NewString(), SupplierID: fx.Supplier.ID, WarehouseID: fx.Warehouse.ID,
			Currency: "CNY", Status: StatusApproved, ApprovedAt: &approved, TotalAmountMinor: 1_000_000_000_000_000_000,
		}
		orders[i].CreatedAt = approved.Add(-time.Hour)
	}
	require.NoError(t, fx.DB.CreateInBatches(&orders, 20).Error)
	lines := make([]PurchaseOrderItem, len(orders))
	for i, po := range orders {
		lines[i] = PurchaseOrderItem{TenantID: 1, PurchaseOrderID: po.ID, ProductSKUID: fx.ProductSKU.ID, Quantity: maxQuantity, UnitCostMinor: maxUnitCost, LineAmountMinor: po.TotalAmountMinor}
	}
	require.NoError(t, fx.DB.CreateInBatches(&lines, 20).Error)
	result, err := fx.Service.SupplierPerformance(t.Context(), 1, fx.Supplier.ID)
	require.NoError(t, err)
	require.True(t, result.HasMore)
	require.Equal(t, 100, result.SampleSize)
	require.Len(t, result.Currencies, 1)
	require.Equal(t, "100000000000000000000", result.Currencies[0].AmountMinor)
	require.Nil(t, result.Currencies[0].AverageReceiptHours)
	require.Nil(t, result.Currencies[0].ReturnRateBps)
	require.NoError(t, fx.DB.Model(&orders[0]).Update("approved_at", nil).Error)
	list, err := fx.Service.ListPurchaseOrders(t.Context(), 1, PurchaseOrderQuery{OrderNo: orders[0].PurchaseOrderNo})
	require.NoError(t, err)
	require.Len(t, list.List, 1)
	require.Nil(t, list.List[0].Progress.WaitingDays)
	require.Zero(t, list.FollowUp.WaitingSevenDays)
}

func TestSupplierReceiptClockUsesFinalBatchAndNotMutableLeadTime(t *testing.T) {
	fx := newProcurementFixture(t)
	ctx := t.Context()
	approved := time.Now().UTC().Add(-8 * 24 * time.Hour)
	order := makeFollowUpOrder(t, fx, "split-receipt-order", "CNY", 500, approved)
	for i, qty := range []int{4, 6} {
		result, err := fx.Service.Receive(ctx, 1, order.ID, nil, ReceivePurchaseOrderInput{ExpectedRevision: order.Revision, IdempotencyKey: uuid.NewString(), Items: []ReceivePurchaseOrderItemInput{{PurchaseOrderItemID: order.Items[0].ID, Quantity: qty}}})
		require.NoError(t, err)
		order = result.PurchaseOrder
		receivedAt := approved.Add([]time.Duration{4 * time.Hour, 75 * time.Hour}[i])
		require.NoError(t, fx.DB.Model(&GoodsReceipt{}).Where("id = ?", result.Receipt.ID).Update("received_at", receivedAt).Error)
		report, err := fx.Service.SupplierPerformance(ctx, 1, fx.Supplier.ID)
		require.NoError(t, err)
		require.Len(t, report.Currencies, 1)
		if i == 0 {
			require.Nil(t, report.Currencies[0].AverageReceiptHours)
			require.Equal(t, int64(6), report.Currencies[0].Outstanding)
		}
	}
	require.NoError(t, fx.DB.Model(fx.SupplierSKU).Update("lead_time_days", 20).Error)
	result, err := fx.Service.SupplierPerformance(ctx, 1, fx.Supplier.ID)
	require.NoError(t, err)
	require.Len(t, result.Currencies, 1)
	require.Equal(t, int64(75), *result.Currencies[0].AverageReceiptHours)
	require.Equal(t, int64(10), result.Currencies[0].Received)
	require.Equal(t, 0, *result.Currencies[0].ReturnRateBps)
	require.NoError(t, fx.DB.Model(&PurchaseOrder{}).Where("id = ?", order.ID).Update("total_amount_minor", 1).Error)
	report, err := fx.Service.SupplierPerformance(ctx, 1, fx.Supplier.ID)
	require.NoError(t, err)
	require.Empty(t, report.Currencies)
	require.Len(t, report.Excluded, 1)
	require.Equal(t, "amount_mismatch", report.Excluded[0].Reason)
}

func TestSupplierPerformanceRequiresBothReadGrants(t *testing.T) {
	fx := newProcurementFixture(t)
	for _, grant := range []string{adminperm.PermSupplierView, adminperm.PermProcurementView} {
		router := gin.New()
		router.Use(func(c *gin.Context) {
			c.Set(ctxkey.TenantID, int64(1))
			c.Set("adminperm.principal", &adminperm.Principal{TenantID: 1, Role: "r_0123456789abcdef01234567", Permissions: []string{grant}})
			c.Next()
		})
		Register(router.Group("/api/v1"), &Handler{Svc: fx.Service})
		rec, _ := performPurchaseReturnRequest(t, router, http.MethodGet, "/api/v1/procurement/supplier-performance?supplierId="+fx.Supplier.ID.String(), "")
		require.Equal(t, http.StatusForbidden, rec.Code)
	}
}
