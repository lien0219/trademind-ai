//go:build inventorypostgres

package integration

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/trademind-ai/trademind/backend/internal/database"
	"github.com/trademind-ai/trademind/backend/internal/modules/idempotency"
	"github.com/trademind-ai/trademind/backend/internal/modules/inventory"
	"github.com/trademind-ai/trademind/backend/internal/modules/procurement"
	"github.com/trademind-ai/trademind/backend/internal/modules/product"
	"github.com/trademind-ai/trademind/backend/internal/modules/supplier"
	"github.com/trademind-ai/trademind/backend/internal/modules/warehouse"
	"github.com/trademind-ai/trademind/backend/internal/pkg/model"
	"github.com/trademind-ai/trademind/backend/internal/testing/postgrestest"
)

func TestPurchaseReturnPostgresSerializesReturnAllocation(t *testing.T) {
	harness := postgrestest.Require(t)
	harness.EmitMetadata(t)
	db := harness.DB
	require.NoError(t, database.AutoMigrate(db))
	ctx := context.Background()
	tenantID := int64(910303)

	warehouseService := &warehouse.Service{DB: db}
	supplierService := &supplier.Service{DB: db}
	warehouseRow, err := warehouseService.Create(ctx, tenantID, nil, warehouse.CreateInput{Code: "RETURN-PG", Name: "Return PostgreSQL warehouse", IsDefault: true})
	require.NoError(t, err)
	supplierRow, err := supplierService.Create(ctx, tenantID, nil, supplier.CreateInput{Code: "RETURN-PG-SUP", Name: "Return PostgreSQL supplier"})
	require.NoError(t, err)
	productRow := product.Product{TenantID: tenantID, Source: "test", Status: product.StatusDraft, Title: "Return PostgreSQL product"}
	require.NoError(t, db.Create(&productRow).Error)
	stock := 0
	sku := product.ProductSKU{ProductID: productRow.ID, SKUCode: "RETURN-PG-SKU", SKUName: "Return PostgreSQL SKU", Stock: &stock}
	require.NoError(t, db.Create(&sku).Error)

	service := &procurement.Service{DB: db, Warehouses: warehouseService, Suppliers: supplierService, Stock: inventory.WarehouseStockService{}}
	orderRow, err := service.Create(ctx, tenantID, nil, procurement.CreatePurchaseOrderInput{
		IdempotencyKey: "return-pg-order-create", SupplierID: supplierRow.ID, WarehouseID: warehouseRow.ID, Currency: "CNY",
		Items: []procurement.CreatePurchaseOrderItemInput{{ProductSKUID: sku.ID, Quantity: 5, UnitCostMinor: 100}},
	})
	require.NoError(t, err)
	orderRow, err = service.Submit(ctx, tenantID, orderRow.ID, orderRow.Revision)
	require.NoError(t, err)
	approver := uuid.New()
	orderRow, err = service.Approve(ctx, tenantID, orderRow.ID, orderRow.Revision, &approver)
	require.NoError(t, err)
	receipt, err := service.Receive(ctx, tenantID, orderRow.ID, nil, procurement.ReceivePurchaseOrderInput{
		ExpectedRevision: orderRow.Revision, IdempotencyKey: "return-pg-receipt-create",
		Items: []procurement.ReceivePurchaseOrderItemInput{{PurchaseOrderItemID: orderRow.Items[0].ID, Quantity: 5}},
	})
	require.NoError(t, err)
	require.Len(t, receipt.Receipt.Items, 1)

	start := make(chan struct{})
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			_, errs[index] = service.CreatePurchaseReturn(ctx, tenantID, nil, procurement.CreatePurchaseReturnInput{
				IdempotencyKey:  []string{"return-pg-allocation-one", "return-pg-allocation-two"}[index],
				PurchaseOrderID: orderRow.ID, Reason: "concurrent quality return",
				Items: []procurement.CreatePurchaseReturnItemInput{{GoodsReceiptItemID: receipt.Receipt.Items[0].ID, Quantity: 3}},
			})
		}(i)
	}
	close(start)
	wg.Wait()

	successes, overReturns := 0, 0
	for _, createErr := range errs {
		switch {
		case createErr == nil:
			successes++
		case errors.Is(createErr, procurement.ErrOverReturn):
			overReturns++
		default:
			t.Fatalf("unexpected concurrent return error: %v", createErr)
		}
	}
	require.Equal(t, 1, successes)
	require.Equal(t, 1, overReturns)
	var count int64
	var allocated int
	require.NoError(t, db.Model(&procurement.PurchaseReturn{}).Where("tenant_id = ? AND status <> ?", tenantID, procurement.ReturnStatusCancelled).Count(&count).Error)
	require.NoError(t, db.Model(&procurement.PurchaseReturnItem{}).Where("tenant_id = ? AND goods_receipt_item_id = ?", tenantID, receipt.Receipt.Items[0].ID).Select("COALESCE(SUM(quantity), 0)").Scan(&allocated).Error)
	require.Equal(t, int64(1), count)
	require.Equal(t, 3, allocated)
	// A reserved return is not yet a physical return. Check PostgreSQL
	// aggregation before and after completion against the same receipt.
	stats, err := service.SupplierPerformance(ctx, tenantID, supplierRow.ID)
	require.NoError(t, err)
	require.Len(t, stats.Currencies, 1)
	require.Equal(t, "500", stats.Currencies[0].AmountMinor)
	require.Equal(t, int64(0), stats.Currencies[0].Returned)
	var ret procurement.PurchaseReturn
	require.NoError(t, db.Where("tenant_id = ? AND purchase_order_id = ?", tenantID, orderRow.ID).First(&ret).Error)
	creator, reviewer, executor := uuid.New(), uuid.New(), uuid.New()
	_, err = service.SubmitPurchaseReturn(ctx, tenantID, ret.ID, &creator, procurement.PurchaseReturnActionInput{ExpectedRevision: 1, IdempotencyKey: "performance-submit"})
	require.NoError(t, err)
	_, err = service.ApprovePurchaseReturn(ctx, tenantID, ret.ID, &reviewer, procurement.PurchaseReturnActionInput{ExpectedRevision: 2, IdempotencyKey: "performance-approve"})
	require.NoError(t, err)
	_, err = service.CompletePurchaseReturn(ctx, tenantID, ret.ID, &executor, procurement.PurchaseReturnActionInput{ExpectedRevision: 3, IdempotencyKey: "performance-complete"})
	require.NoError(t, err)
	stats, err = service.SupplierPerformance(ctx, tenantID, supplierRow.ID)
	require.NoError(t, err)
	require.Len(t, stats.Currencies, 1)
	require.Equal(t, int64(3), stats.Currencies[0].Returned)
	require.Equal(t, 6000, *stats.Currencies[0].ReturnRateBps)
	list, err := service.ListPurchaseOrders(ctx, tenantID, procurement.PurchaseOrderQuery{SupplierID: supplierRow.ID, Status: procurement.StatusReceived})
	require.NoError(t, err)
	require.Len(t, list.List, 1)
	require.Equal(t, 5, list.List[0].Progress.Received)
	require.Zero(t, list.List[0].Progress.Outstanding)

}

func TestReplenishmentWarehouseFlowPostgres(t *testing.T) {
	db := postgrestest.Require(t).DB
	require.NoError(t, database.AutoMigrate(db))
	const tenantID int64 = 910304
	ctx := t.Context()
	wh, err := (&warehouse.Service{DB: db}).Create(ctx, tenantID, nil, warehouse.CreateInput{Code: "FLOW-PG", Name: "Flow warehouse", IsDefault: true})
	require.NoError(t, err)
	p := product.Product{TenantID: tenantID, Source: "test", Status: product.StatusDraft, Title: "Warehouse flow"}
	require.NoError(t, db.Create(&p).Error)
	stock := 8
	sku := product.ProductSKU{ProductID: p.ID, SKUCode: "FLOW-PG-SKU", Stock: &stock}
	require.NoError(t, db.Create(&sku).Error)
	opened := time.Now().UTC().Add(-35 * 24 * time.Hour)
	deducted := opened.Add(20 * 24 * time.Hour)
	order, item := uuid.New(), uuid.New()
	balance := inventory.WarehouseStockBalance{HardDeleteBase: model.HardDeleteBase{CreatedAt: opened}, TenantID: tenantID, WarehouseID: wh.ID, ProductSKUID: sku.ID, OnHand: stock, Version: 3}
	require.NoError(t, db.Create(&balance).Error)
	movements := []inventory.InventoryMovement{
		{HardDeleteBase: model.HardDeleteBase{CreatedAt: opened}, TenantID: tenantID, WarehouseID: wh.ID, ProductID: p.ID, ProductSKUID: sku.ID,
			MovementType: inventory.MovementPurchaseReceipt, SourceType: "purchase_receipt", SourceID: uuid.New(), BusinessEventKey: "flow-pg-receipt", AfterOnHand: 12, Quantity: 12},
		{HardDeleteBase: model.HardDeleteBase{CreatedAt: deducted}, TenantID: tenantID, WarehouseID: wh.ID, ProductID: p.ID, ProductSKUID: sku.ID,
			MovementType: inventory.MovementOrderDeduct, SourceType: "order_item", SourceID: item, BusinessEventKey: idempotency.InventoryDeduct(order.String(), item.String(), sku.ID.String()), BeforeOnHand: 12, AfterOnHand: stock, Quantity: -4},
	}
	require.NoError(t, db.Create(&movements).Error)
	effect := inventory.OrderInventoryEffect{HardDeleteBase: model.HardDeleteBase{CreatedAt: deducted}, TenantID: tenantID, WarehouseID: &wh.ID, ProductID: &p.ID, ProductSKUID: sku.ID,
		OrderID: order, OrderItemID: item, Status: inventory.InventoryEffectSuccess, EffectType: inventory.EffectTypeDeduct, Quantity: 4}
	require.NoError(t, db.Create(&effect).Error)
	svc := procurement.Service{DB: db}
	q := procurement.ReplenishmentQuery{WarehouseID: wh.ID, AnalysisDays: 30, Risk: "lead_unknown"}
	result, err := svc.ListReplenishmentSuggestions(ctx, tenantID, q)
	require.NoError(t, err)
	require.Len(t, result.List, 1)
	a := result.List[0].Analysis
	require.NotNil(t, a)
	require.Equal(t, int64(4), *a.Outbound)
	require.Equal(t, 10.0, *a.AverageOnHand)
	require.Equal(t, 60.0, *a.CoverageDays)
	require.NoError(t, db.Model(&effect).Update("quantity", 5).Error)
	q.Risk = inventory.FlowMismatch
	result, err = svc.ListReplenishmentSuggestions(ctx, tenantID, q)
	require.NoError(t, err)
	require.Len(t, result.List, 1)
	require.Nil(t, result.List[0].Analysis.Outbound)
}
